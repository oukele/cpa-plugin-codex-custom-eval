#!/bin/sh
# 从 GitHub 最新正式版或本地发布目录安装到 CPA 的 plugins.dir。
set -eu

fail() { printf '%s\n' "$*" >&2; exit 1; }
usage() {
  printf '%s\n' '用法  sh install.sh --plugins-dir 目录 (--repo OWNER/REPO | --offline 发布目录)'
}

repo=''
offline=''
plugins=''
while [ "$#" -gt 0 ]; do
  case "$1" in
    --help|-h) usage; exit 0 ;;
    --repo|--offline|--plugins-dir)
      [ "$#" -ge 2 ] && [ -n "$2" ] || fail "$1 缺少参数"
      case "$1" in
        --repo) repo=$2 ;;
        --offline) offline=$2 ;;
        --plugins-dir) plugins=$2 ;;
      esac
      shift 2 ;;
    *) usage >&2; fail "未知参数 $1" ;;
  esac
done
[ -n "$plugins" ] || fail '请用 --plugins-dir 指定 CPA 的插件目录'
if [ -n "$repo" ]; then
  [ -z "$offline" ] || fail '--repo 和 --offline 只能选择一项'
  case "$repo" in *[!A-Za-z0-9_./-]*) fail '仓库格式应为 OWNER/REPO' ;; esac
  printf '%s\n' "$repo" | grep -Eq '^[A-Za-z0-9_-]+/[A-Za-z0-9_-][A-Za-z0-9_.-]*$' || fail '仓库格式应为 OWNER/REPO'
else
  [ -d "$offline" ] || fail '请提供 --repo 或用 --offline 指定包含 ZIP 和 checksums.txt 的目录'
fi

case "$(uname -s)" in
  Linux) os=linux; ext=so ;;
  Darwin) os=darwin; ext=dylib ;;
  *) fail '仅支持 macOS 和 Linux，Windows 请使用 install.ps1' ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) fail '仅支持 amd64 和 arm64' ;;
esac
command -v unzip >/dev/null || fail '需要安装 unzip'
case "$plugins" in /*) ;; *) plugins="$PWD/$plugins" ;; esac
id=cpa-codex-custom-eval
dir="$plugins/$os/$arch"

# 让升级者先停用插件并移走旧库，防止多版本并存或丢失回滚文件。
for old in "$dir/$id.$ext" "$dir/$id-v"[0-9]*."$ext"; do
  if [ -e "$old" ] || [ -L "$old" ]; then
    fail "已存在 ${old}。请先停用插件，将旧库移出该目录后重试。"
  fi
done

tmp=$(mktemp -d)
stage=''
cleanup() {
  if [ -n "$stage" ]; then rm -f "$stage"; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

# 以校验清单中的版本锁定下载地址，避免发布切换时混入其他版本。
obtain() {
  if [ -n "$offline" ]; then
    [ -f "$offline/$1" ] || fail "缺少 $offline/$1"
    cat < "$offline/$1" > "$tmp/$1"
  else
    curl --proto '=https' --proto-redir '=https' -fsSL \
      "https://github.com/$repo/releases/$2/$1" -o "$tmp/$1"
  fi
}
obtain checksums.txt latest/download
suffix="_${os}_${arch}.zip"
row=$(awk -v suffix="$suffix" '
  { sub(/\r$/, "") }
  NF == 2 && $2 ~ /^cpa-codex-custom-eval_[0-9]+\.[0-9]+\.[0-9]+_[a-z]+_[a-z0-9]+\.zip$/ &&
    substr($2, length($2) - length(suffix) + 1) == suffix { print $1, $2; count++ }
  END { if (count != 1) exit 1 }
' "$tmp/checksums.txt") || fail "checksums.txt 必须包含唯一的 $os/$arch 安装包"
expected=${row%% *}
asset=${row#* }
version=${asset#cpa-codex-custom-eval_}
version=${version%%_*}
obtain "$asset" "download/v$version"
if command -v sha256sum >/dev/null; then
  digest=$(sha256sum < "$tmp/$asset")
elif command -v shasum >/dev/null; then
  digest=$(shasum -a 256 < "$tmp/$asset")
else
  fail '需要安装 sha256sum 或 shasum'
fi
[ "${digest%% *}" = "$expected" ] || fail "$asset 的 SHA-256 校验失败"

# 仅读取 ZIP 根目录内唯一的指定库，不解压任意路径。校验完毕后以硬链接原子安装，避免覆盖并发创建的文件。
library="$id.$ext"
entries=$(unzip -Z1 "$tmp/$asset")
[ "$(printf '%s\n' "$entries" | grep -Fxc "$library")" = 1 ] || fail "ZIP 根目录必须包含唯一的 $library"
mkdir -p "$dir"
stage=$(mktemp "$dir/.$id.XXXXXXXX")
unzip -p "$tmp/$asset" "$library" > "$stage"
[ -s "$stage" ] || fail '动态库为空'
chmod 644 "$stage"
target="$dir/$id-v$version.$ext"
ln "$stage" "$target" || fail "无法安装到 ${target}，请检查目录权限、硬链接支持及重复文件"
printf '已安装 %s\n请在 CPA 管理面板中启用 %s。\n' "$target" "$id"
