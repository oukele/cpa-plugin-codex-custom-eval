# 从 GitHub 最新正式版或本地发布目录安装到 CPA 的 plugins.dir。
[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [ValidateNotNullOrEmpty()]
    [string] $PluginsDir,

    [Parameter(Mandatory, ParameterSetName = 'Online')]
    [ValidatePattern('\A[A-Za-z0-9_-]+/[A-Za-z0-9_-][A-Za-z0-9_.-]*\z')]
    [string] $Repo,

    [Parameter(Mandatory, ParameterSetName = 'Local')]
    [ValidateNotNullOrEmpty()]
    [string] $Offline,

    [ValidateSet('amd64', 'arm64')]
    [string] $Arch
)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
if ($env:OS -ne 'Windows_NT') {
    throw '请在 Windows 上执行此脚本。'
}
# 默认沿用 PowerShell 进程架构。在 ARM64 上运行 x64 版 CPA 时可显式指定 -Arch amd64。
if (-not $Arch) {
    if ($env:PROCESSOR_ARCHITECTURE -notin @('AMD64', 'ARM64')) {
        throw '无法确定目标架构，请根据 CPA 进程指定 -Arch amd64 或 -Arch arm64。'
    }
    $Arch = $env:PROCESSOR_ARCHITECTURE
}
$Arch = $Arch.ToLowerInvariant()
$id = 'cpa-codex-custom-eval'
$plugins = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($PluginsDir)
$dir = [IO.Path]::Combine($plugins, 'windows', $Arch)

# 保留旧库，让升级者先停用插件并将旧库移出平台目录。
if (Test-Path -LiteralPath $dir) {
    $old = Get-ChildItem -LiteralPath $dir -Force |
        Where-Object { $_.Name -match '^cpa-codex-custom-eval(-v[0-9].*)?\.dll$' } |
        Select-Object -First 1
    if ($old) {
        throw "已存在 $($old.FullName)。请先停用插件，将旧库移出该目录后重试。"
    }
}

$tmp = Join-Path ([IO.Path]::GetTempPath()) "$id-$([Guid]::NewGuid())"
$stage = $null

# 在线读取指定发布附件，离线模式只读取本地文件，二者都校验临时副本。
function Copy-ReleaseAsset([string] $Name, [string] $ReleasePath) {
    $out = Join-Path $tmp $Name
    if ($Offline) {
        Copy-Item -LiteralPath (Join-Path $Offline $Name) -Destination $out
    } else {
        $url = "https://github.com/$Repo/releases/$ReleasePath/$Name"
        Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $out
    }
}

[void] [IO.Directory]::CreateDirectory($tmp)
try {
    Copy-ReleaseAsset 'checksums.txt' 'latest/download'
    # 只匹配目标架构，从校验清单锁定对应的发行版本。
    $pattern = '^([a-f0-9]{64})\s+(cpa-codex-custom-eval_(\d+\.\d+\.\d+)_windows_' + $Arch + '\.zip)$'
    $lines = @(Select-String -LiteralPath (Join-Path $tmp 'checksums.txt') -Pattern $pattern)
    if ($lines.Count -ne 1) {
        throw "checksums.txt 必须包含唯一的 windows_$Arch 安装包。"
    }
    $groups = $lines[0].Matches[0].Groups
    $expected = $groups[1].Value
    $asset = $groups[2].Value
    $version = $groups[3].Value
    Copy-ReleaseAsset $asset "download/v$version"
    $archive = Join-Path $tmp $asset
    if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $expected) {
        throw "$asset 的 SHA-256 校验失败。"
    }

    # 仅读取根目录的 DLL，临时文件和目标文件放在同一目录，安装时禁止覆盖。
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [IO.Compression.ZipFile]::OpenRead($archive)
    try {
        $entries = @($zip.Entries | Where-Object { $_.FullName -ceq "$id.dll" })
        if ($entries.Count -ne 1 -or $entries[0].Length -le 0) {
            throw "ZIP 根目录必须包含唯一且非空的 $id.dll。"
        }
        [void] [IO.Directory]::CreateDirectory($dir)
        $stage = Join-Path $dir ".$id-$([Guid]::NewGuid()).tmp"
        [IO.Compression.ZipFileExtensions]::ExtractToFile($entries[0], $stage, $false)
    } finally {
        $zip.Dispose()
    }
    # 两个平台的 DLL 同名。安装前读取 PE 文件头的 Machine 字段，避免安装打包时放错的库。
    $machine = @{amd64 = 0x8664; arm64 = 0xAA64}
    $reader = [IO.BinaryReader]::new([IO.File]::OpenRead($stage))
    try {
        $reader.BaseStream.Position = 0x3C
        $reader.BaseStream.Position = $reader.ReadUInt32()
        if ($reader.ReadUInt32() -ne 0x00004550 -or $reader.ReadUInt16() -ne $machine[$Arch]) {
            throw "安装包中的 DLL 与 windows_$Arch 架构不符。"
        }
    } finally {
        $reader.Dispose()
    }
    $target = Join-Path $dir "$id-v$version.dll"
    [IO.File]::Move($stage, $target)
    Write-Host "已安装 $target"
    Write-Host "请在 CPA 管理面板中启用 $id。"
} finally {
    if ($stage -and (Test-Path -LiteralPath $stage)) {
        Remove-Item -LiteralPath $stage -Force
    }
    Remove-Item -LiteralPath $tmp -Recurse -Force
}
