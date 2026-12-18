"""构建本机动态库、CPA 安装包和可独立使用的源码包。"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
from zipfile import ZIP_DEFLATED, ZipFile


ROOT = Path(__file__).resolve().parents[1]
DIST = ROOT / "dist"
PLUGIN = "cpa-codex-custom-eval"
TARGETS = ("darwin_amd64", "darwin_arm64", "linux_amd64", "linux_arm64", "windows_amd64", "windows_arm64")
EXT = {"darwin": "dylib", "linux": "so", "windows": "dll"}


def version():
    # 由插件注册信息决定版本，避免标签、安装包和界面展示不同版本。
    source = (ROOT / "internal/plugin/plugin.go").read_text(encoding="utf-8")
    match = re.search(r'^\s*pluginVersion\s*=\s*"(\d+\.\d+\.\d+)"$', source, re.M)
    if not match:
        raise SystemExit("pluginVersion 必须使用主版本.次版本.修订号")
    return match[1]


def repository_name(value):
    if not value or not re.fullmatch(r"[A-Za-z0-9_-]+/[A-Za-z0-9_-][A-Za-z0-9_.-]*", value):
        raise SystemExit("请用 --repo OWNER/REPO 指定 GitHub 仓库")
    return value


def prepare(repo):
    # 在已确定公开仓库地址后生成商店索引和徽章。此步骤仅写本地文件。
    repo = repository_name(repo)
    url = f"https://github.com/{repo}"
    registry = {"schema_version": 1, "plugins": [{
        "id": PLUGIN, "name": "降智自定义检测", "author": repo.split("/")[0],
        "description": "Compare raw Codex replies across selected accounts with custom prompts and two request modes.",
        "repository": url, "homepage": url, "license": "MIT",
        "logo": f"https://raw.githubusercontent.com/{repo}/main/internal/plugin/web/logo.svg",
        "tags": ["Management", "Codex", "Evaluation"],
        "locales": {"zh-CN": {"description": "用自定义题目对照多个 Codex 账号的原始回复，支持轻量和 Codex 两种请求模式，不保存检测历史。"}},
    }]}
    readme = ROOT / "README.md"
    before, start, rest = readme.read_text(encoding="utf-8").partition("<!-- badges -->")
    _, end, after = rest.partition("<!-- /badges -->")
    if not start or not end:
        raise SystemExit("README 缺少徽章区块")
    badges = (
        f"[![最新版本](https://img.shields.io/github/v/release/{repo})]({url}/releases/latest) "
        f"[![附件下载量](https://img.shields.io/github/downloads/{repo}/total)]({url}/releases)"
    )
    path = ROOT / "registry.json"
    content = json.dumps(registry, ensure_ascii=False, indent=2) + "\n"
    if path.is_symlink() or readme.is_symlink() or (path.exists() and path.read_text(encoding="utf-8") != content):
        raise SystemExit("请检查 README 和现有 registry.json，避免覆盖已有内容或修改链接文件")
    path.write_text(content, encoding="utf-8")
    readme.write_text(before + start + "\n" + badges + "\n" + end + after, encoding="utf-8")
    print(f"商店源地址 https://raw.githubusercontent.com/{repo}/main/registry.json")


def build(rev, target):
    # c-shared 需要与 CPA 进程架构一致的 C 工具链。
    system, arch = target.split("_")
    name = f"{PLUGIN}-v{rev}.{EXT[system]}"
    output = ROOT / "build" / name
    output.parent.mkdir(exist_ok=True)
    env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="1")
    flags = "-s -w"
    if env.get("GITHUB_ACTIONS") == "true":
        repo = repository_name(env["GITHUB_REPOSITORY"])
        pkg = f"{PLUGIN}/internal/plugin"
        flags += f" -X {pkg}.repository=https://github.com/{repo} -X {pkg}.author={repo.split('/')[0]}"
    subprocess.run([
        "go", "build", "-trimpath", "-buildvcs=false", "-tags", "cshared",
        "-buildmode=c-shared", "-ldflags", flags, "-o", str(output), f"./cmd/{PLUGIN}",
    ], cwd=ROOT, env=env, check=True)
    if system == "darwin":
        subprocess.run(["codesign", "--force", "--sign", "-", str(output)], check=True)
        subprocess.run(["codesign", "--verify", str(output)], check=True)
    print(output)
    return output


def archive(path, entries):
    # 仅收录指定文件，拒绝链接到项目外的文件。使用临时文件避免产生半个压缩包。
    DIST.mkdir(exist_ok=True)
    temporary = path.with_suffix(".tmp")
    with ZipFile(temporary, "w", ZIP_DEFLATED) as package:
        for entry, name in entries:
            if entry.resolve() != entry or not entry.is_file():
                raise SystemExit(f"无法打包 {entry}")
            package.write(entry, name)
    temporary.replace(path)
    print(path)


def source(rev):
    # 源码包可在首次提交前生成，不读取上级 CPA 目录或本机运行数据。
    entries = [ROOT / p for p in (
        "go.mod", "Makefile", "README.md", "LICENSE", ".gitignore", "install.sh", "install.ps1",
        "internal/plugin/data/codex_context.json", "internal/plugin/web/logo.svg", "docs/preview.png", "docs/modes.png",
        ".github/workflows/release.yml", "scripts/release.py", "scripts/login.test.cjs",
    )]
    if (ROOT / "registry.json").exists():
        entries.append(ROOT / "registry.json")
    for folder in (f"cmd/{PLUGIN}", "internal/plugin", "internal/plugin/web"):
        entries.extend(sorted(p for p in (ROOT / folder).iterdir()
                              if p.suffix in {".go", ".js", ".html", ".css"} and not p.name.startswith(".")))
    prefix = f"cpa-plugin-codex-custom-eval-{rev}"
    archive(DIST / f"{PLUGIN}_{rev}_source.zip",
            [(p, f"{prefix}/{p.relative_to(ROOT).as_posix()}") for p in entries])


def checksums(paths):
    # 文件名和两个空格分隔的 SHA-256 格式与 CPA 插件商店一致。
    lines = [f"{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.name}\n" for p in sorted(paths)]
    (DIST / "checksums.txt").write_bytes("".join(lines).encode("ascii"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("prepare", "build", "package", "source", "check-tag", "checksums"))
    parser.add_argument("--target", choices=TARGETS)
    parser.add_argument("--tag")
    parser.add_argument("--repo")
    args = parser.parse_args()
    rev = version()
    if args.action == "prepare":
        prepare(args.repo)
    elif args.action == "check-tag":
        if args.tag != f"v{rev}":
            raise SystemExit(f"Git 标签必须与插件版本 v{rev} 一致")
    elif args.action == "source":
        source(rev)
    elif args.action == "checksums":
        # 发布前核对六个平台，缺包或混入其他版本时终止。
        paths = {DIST / f"{PLUGIN}_{rev}_{target}.zip" for target in TARGETS}
        if set(DIST.glob("*.zip")) != paths:
            raise SystemExit("请核对六个平台的 ZIP 名称和版本")
        checksums(paths)
    else:
        target = args.target or "_".join(subprocess.check_output(
            ["go", "env", "GOOS", "GOARCH"], cwd=ROOT, text=True).splitlines())
        if target not in TARGETS:
            raise SystemExit(f"暂不提供此构建目标 {target}")
        library = build(rev, target)
        if args.action == "package":
            path = DIST / f"{PLUGIN}_{rev}_{target}.zip"
            # 商店要求 ZIP 根目录只有一个匹配插件 ID 的动态库。手动安装时由脚本补版本号。
            entries = [(library, PLUGIN + library.suffix)]
            entries.extend((ROOT / name, name) for name in (
                "LICENSE", "README.md", "install.sh", "install.ps1", "docs/preview.png", "docs/modes.png",
                "internal/plugin/web/logo.svg",
            ))
            archive(path, entries)
            checksums([path])


if __name__ == "__main__":
    main()
