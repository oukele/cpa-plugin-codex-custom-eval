<p align="center"><img src="internal/plugin/web/logo.svg" width="72" alt=""></p>
<h1 align="center">CPA 降智自定义检测</h1>

<!-- badges -->
[![最新版本](https://img.shields.io/github/v/release/oukele/cpa-plugin-codex-custom-eval)](https://github.com/oukele/cpa-plugin-codex-custom-eval/releases/latest) [![附件下载量](https://img.shields.io/github/downloads/oukele/cpa-plugin-codex-custom-eval/total)](https://github.com/oukele/cpa-plugin-codex-custom-eval/releases)
<!-- /badges -->

在 [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) 管理面板里，给选定的 Codex 账号发送同一道题，逐条对照模型原文。支持单账号测试和手动勾选批量运行。插件不自动评分，不保存回复历史。

![同一账号的三次回复按顺序分块展示](docs/preview.png)

图中账号、回复、耗时及用量均为演示数据。

## 选择请求模式

![两种请求模式的输入内容与 Token 用量对比](docs/modes.png)

| 模式 | 发送内容 | 使用场景 |
| --- | --- | --- |
| 轻量模式（默认） | 简短系统指令 `You are a helpful assistant.` 和题目原文 | 快速检查问候、短问答及自定义指令 |
| Codex 模式 | 内嵌的 Codex CLI 基础指令、开发者消息、工具定义、示例工作环境和题目原文 | 对照较长的编程助手上下文对回复的影响 |

两种模式均通过 CPA 指定账号发起独立请求。Codex 模式参考糖果插件 v0.4.8 的首轮请求模板，使用 Responses Lite 格式，输入 Token 消耗较高。模板中的工作目录为 `/home/user/workspace`，日期取 UTC 当天。插件不读取本地工程或启动 Codex CLI。若模型只返回工具请求，界面会提示未收到文本，插件不会执行工具。

检测设置下方并排说明两种模式，并标出「当前选择」。切换模式只影响下一批的请求上下文，账号、模型和推理强度保持不变。已收到的回复保留原模式标签。首次打开使用轻量模式，之后恢复上次选择。

## 安装

GitHub 仓库名为 `cpa-plugin-codex-custom-eval`，CPA 插件 ID 为 `cpa-codex-custom-eval`。插件按 CPA v8.0.60 的原生插件接口开发，使用 C ABI 1 和 RPC schema 6。安装前确认 CPA 已开启管理功能，且有可用的 Codex 账号。

### CPA 插件商店

在管理面板的插件商店添加下方[自定义源](https://raw.githubusercontent.com/oukele/cpa-plugin-codex-custom-eval/main/registry.json)，刷新后搜索「降智自定义检测」，安装并启用。安装包来自 [GitHub 最新正式版](https://github.com/oukele/cpa-plugin-codex-custom-eval/releases/latest)。

```text
https://raw.githubusercontent.com/oukele/cpa-plugin-codex-custom-eval/main/registry.json
```

### 脚本安装

下载 [macOS / Linux 安装脚本](install.sh) 或 [Windows 安装脚本](install.ps1)，将示例插件目录改为当前 CPA 的 `plugins.dir`。脚本会下载最新正式版和校验文件，核对 SHA-256，安装到系统和架构对应的目录。已有动态库时会提示先移出旧版本。

macOS 和 Linux 需要 curl、unzip、shasum 或 sha256sum。使用与 CPA 进程相同的架构运行脚本。

```sh
sh install.sh --repo oukele/cpa-plugin-codex-custom-eval --plugins-dir /path/to/plugins
```

Windows 默认使用当前 PowerShell 进程的架构。如果 CPA 与 PowerShell 架构不同，请按 CPA 进程指定 `-Arch arm64` 或 `-Arch amd64`。例如在 Windows ARM64 上运行 x64 版 CPA 时，使用 `-Arch amd64`。安装前脚本还会检查 DLL 的实际架构。

```powershell
.\install.ps1 -Repo oukele/cpa-plugin-codex-custom-eval -PluginsDir 'C:\CPA\plugins'
```

离线安装时，将 ZIP 与同版本的 `checksums.txt` 放在同一目录，用 `--offline ./dist` 或 `-Offline .\dist` 替换仓库参数。脚本完成后，在 CPA 中启用插件。

### 手动安装

1. 按 **CPA 进程** 的系统和架构选择 ZIP。例如 Apple Silicon 原生版 CPA 对应 `cpa-codex-custom-eval_0.0.3_darwin_arm64.zip`。使用发布包时，将 ZIP 的 SHA-256 与同版本的 `checksums.txt` 核对。
2. 解压 ZIP，将根目录的动态库重命名为 `cpa-codex-custom-eval-v<版本号>.<扩展名>`，例如 `cpa-codex-custom-eval-v0.0.3.dylib`，放进下表对应目录。目录以现有 `plugins.dir` 为起点。默认的相对路径 `plugins` 从 CPA 进程的工作目录解析。Homebrew 服务建议使用绝对路径。
3. 合并下方配置。保留原有插件条目和目录设置。若已启用插件功能，可在管理面板中直接启用本插件。
4. 刷新管理面板，打开「降智自定义检测」。若面板尚未加载插件，重启 CPA 并检查插件加载日志。

| CPA 平台 | ZIP 文件名后缀 | 放置目录 | 动态库扩展名 |
| --- | --- | --- | --- |
| macOS Apple Silicon | `darwin_arm64.zip` | `darwin/arm64/` | `.dylib` |
| macOS Intel | `darwin_amd64.zip` | `darwin/amd64/` | `.dylib` |
| Linux x64 | `linux_amd64.zip` | `linux/amd64/` | `.so` |
| Linux ARM64 | `linux_arm64.zip` | `linux/arm64/` | `.so` |
| Windows x64 | `windows_amd64.zip` | `windows/amd64/` | `.dll` |
| Windows ARM64 | `windows_arm64.zip` | `windows/arm64/` | `.dll` |

```yaml
plugins:
  enabled: true
  dir: "plugins"
  configs:
    cpa-codex-custom-eval:
      enabled: true
```

升级时先等检测结束，停用插件，将旧动态库移出对应平台目录，放入新版后再启用。Windows 如遇文件占用，先停止 CPA。停用或移除动态库会保留题库。

## 登录

在面板中首次打开插件时，用 CPA 管理密钥登录。也可独立打开插件页面，默认地址为 [localhost:8317](http://localhost:8317/v0/resource/plugins/cpa-codex-custom-eval/ui)。登录只读取状态。

- 默认只在页面内存中使用密钥。勾选「在此标签页记住登录」后，验证成功才写入本插件的 `sessionStorage`。在同一标签页切换菜单或刷新插件时会重新校验。
- 暂存的密钥为明文，同源页面和插件可读取。仅在可信环境使用。点击「退出插件」可主动清除。CPA 拒绝授权时插件也会清除登录信息，并停止自动请求。
- [官方管理面板的插件页](https://github.com/router-for-me/Cli-Proxy-API-Management-Center/blob/main/src/features/plugins/PluginResourcePage.tsx) 使用 iframe 展示插件。插件独立登录，退出管理面板前请先退出插件。

## 使用

1. 选择「Ciallo 问候」或新增题目。检测题目、模型、请求模式、推理强度和账号筛选这五个下拉框都支持输入关键词搜索，点击候选项或用上下键和回车选定。账号列表会标出不支持该模型的账号，选择「仅可测试」可以隐藏这些账号。
2. 首次使用时手动选择模型，推理强度默认为 `low`。同一浏览器访问同一 CPA 地址时，会恢复上次选定的模型、请求模式、推理强度和并发账号数。「Ciallo 问候」默认发送 3 次 `cialllo`。工具栏修改的次数只用于本轮，结束后恢复题目默认值。需要长期调整时，点击「编辑」修改题目。
3. 「并发账号数」默认是 3，可设为 1–10。不同账号可同时检测，同一账号按轮次依次执行。一个账号完成全部轮次后，下一个等待的账号就会开始。设为 1 时逐个检测。遇到限流时可调低并发数。
4. 点击账号行的「测试」单独运行，保留原来的勾选。批量运行时，手动勾选账号并核对请求数，点击「测试所选」。表头复选框只操作当前列表可测试的账号，筛选外已勾选的账号也计入批次。
5. 请求被接受后，「测试结果」自动打开。每个账号一张卡片，各次回复按顺序分块展示。例如，每账号测试 3 次时，同一张卡片会同时显示第 1、2、3 次的结果。卡片上的「已完成」表示已收到文本，内容由你判断。

## 比较回复

- 点击书签标记想复查的账号，开启「仅看标记」可集中查看。
- 点击最小化后，用右下角的进度按钮恢复。点击「关闭」或按 Esc 后，在账号列表上方点「查看结果」重新打开。关闭弹窗和最小化都不会中止检测。
- 账号行内保留每次回复。「仅本次检测」只显示本批参与的账号。弹窗和账号行内均直接显示回复原文，保留空格和换行。
- 「停止检测」会同时取消所有进行中的请求，后续账号和轮次不再启动，已接收的回复仍可查看。点击「清空回复」、开始新批次或重新加载页面会清除本批回复和标记。

模型、请求模式、推理强度和并发账号数分别保存在浏览器本地，与是否勾选「在此标签页记住登录」无关。并发账号数输入有效值后即保存。下拉框选定候选项即保存，直接输入完整模型 ID 时在检测被接受后保存。搜索词和临时次数不会写入偏好。上次的模型暂不可用时，页面提示重新选择，不会自动改用其他模型。

## 刷新状态

「刷新状态」不会发送模型请求或清空本页回复。

- 空闲时，重新读取账号、模型、题库和任务进度。
- 本页检测时，立即获取进度和新回复。网络恢复后可点击此按钮继续接收。
- 其他页面发起的检测可在本页查看进度和停止，回复只在原页面显示。

## 运行与数据

- 推理强度与糖果插件 v0.4.8 使用相同的固定选项，依次为 `none`、`low`、`medium`、`high`、`xhigh`、`max`。选择 `none` 时，请求省略 `reasoning.effort`，由 CPA 和上游模型决定强度。其余选项按所选值传给 CPA。切换模型或刷新状态不会改变本页选中的强度。
- 可选模型来自 CPA 的 Codex 账号目录，排除 ID 中含有 `image` 的模型，忽略大小写。后端会在每批开始前重新检查账号可用性和模型支持情况。如果所选账号有不支持当前模型的，请切换模型或在「仅已选」中取消对应勾选。
- 每账号 1–10 次，单批最多 500 次。每次请求独立发送。真实请求消耗所选账号额度。单次超时为两分钟，流上限为 4 MiB，单条回复上限为 32 KiB。
- 关闭或重新加载页面后，已发起的批次仍会继续，原页面的回复无法恢复。
- 插件只将题库和修订号写入题库文件。回复仅在发起检测的页面展示。插件在内存中临时传递回复，页面确认接收后释放。如果页面已关闭或断网，剩余回复会在批次结束两分钟后或下一批开始时释放。

### 题库位置

题库默认保存在 `<plugins.dir>/data/cpa-codex-custom-eval/questions.json`。插件从 CPA 加载动态库的 `.shadow` 目录定位插件根目录。更换插件版本或平台时，只要根目录不变，就会继续使用同一份题库。

首次启用时，若目标文件不存在，插件会创建只含「Ciallo 问候」的题库。从 v0.0.2 起，插件不读取、迁移或删除 v0.0.1 的题库。

容器挂载或只读安装可为 CPA 进程设置环境变量 `CPA_CODEX_CUSTOM_EVAL_DATA_DIR`，指定可写的绝对目录。设置后，题库保存在该目录下的 `questions.json`。如果 CPA 从系统临时缓存加载动态库，插件无法定位安装目录，会提示设置此变量。

## 开发与打包

需要 Go 1.24 或更高版本、Python 3.9 或更高版本以及适配目标平台的 C 编译器。macOS 使用 Xcode Command Line Tools，Linux 使用 GCC，Windows x64 使用 MinGW-w64，Windows ARM64 使用 [LLVM-MinGW](https://github.com/mstorsjo/llvm-mingw/releases)。在 Windows ARM64 上将工具链的 `bin` 目录加入 PATH，并在 PowerShell 中设置 `$env:CC = 'aarch64-w64-mingw32-clang'`。下列命令在项目根目录执行，Windows 可将 `python3` 换成 `py -3`。

```sh
python3 scripts/release.py build
python3 scripts/release.py package
python3 scripts/release.py source
```

- `build` 将本机动态库写入 `build/`。macOS 构建执行本地临时签名。
- `package` 重新构建并生成本机平台 ZIP 和 `dist/checksums.txt`。安装包根目录的动态库使用插件 ID 命名，包内另附安装脚本、说明、插图与许可。
- `source` 将源码、测试、发布工作流和文档打包到 `dist/`，无需先创建 Git 提交。
- 安装了 Make 时可分别执行 `make build`、`make package` 和 `make source`。

本地检查使用 Go 和 Node.js 20 以上版本。登录测试模拟浏览器存储和 HTTP 响应，题库测试使用临时目录。

```sh
go vet -tags cshared ./...
go test -race ./...
node --test scripts/login.test.cjs
```

`cmd/cpa-codex-custom-eval` 提供动态库入口。`internal/plugin` 管理 CPA 路由、题库、批次和回复。界面源码位于 `internal/plugin/web`，由 Go 嵌入动态库。

## GitHub 发布流程

[发布工作流](.github/workflows/release.yml) 使用六个构建目标。Linux 两种架构使用 manylinux2014，Windows x64 使用 MSYS2 UCRT64，Windows ARM64 在原生 ARM64 运行器上使用 LLVM-MinGW。GitHub 构建自动写入仓库地址和所有者。本地构建使用本地标识。

确定 GitHub 仓库地址后，在项目根目录执行以下命令。将 `OWNER` 替换为 GitHub 用户名或组织名。本地命令生成 `registry.json` 并在 README 中写入最新版本和附件下载量徽章，默认仓库分支为 `main`。

```sh
python3 scripts/release.py prepare --repo OWNER/cpa-plugin-codex-custom-eval
```

1. 在 `internal/plugin/plugin.go` 更新 `pluginVersion`，例如 `0.0.3`。页面版本、动态库和压缩包名称均从这里读取。
2. 在 GitHub Actions 手动运行 **Build CPA plugin**，下载 `release-assets`，核对六个 ZIP 和 `checksums.txt`。手动运行仅生成工作流产物。
3. 准备发布时，为待发布的提交推送对应版本标签，例如 `v0.0.3`。工作流检查版本、运行测试、打包并创建 [GitHub Release 草稿](https://cli.github.com/manual/gh_release_create)。核对附件和说明后，维护者在 GitHub 手动发布。

### 接入 CPA 商店

首次正式发布后，可在 `plugins.store-sources` 中添加上述命令输出的注册表地址。申请[官方插件商店](https://github.com/router-for-me/CLIProxyAPI-Plugins-Store#adding-a-plugin)收录时，将生成的 `plugins` 数组中的条目加入官方 `registry.json`，在 PR 中附上仓库、正式版本、安装包和校验文件链接。收录后，常规升级只需发布新的正式版本。

## 许可与致谢

原生 C ABI 桥接、管理接口骨架、Codex 请求编码及固定上下文模板来自或改编自 [Hao Wang 的 cpa-plugin-codex-candy-eval v0.4.8](https://github.com/haowang02/cpa-plugin-codex-candy-eval/tree/v0.4.8)，保留原项目的 [MIT 许可](LICENSE)。
