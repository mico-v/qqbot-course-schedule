#!/usr/bin/env python3
"""Collect original dependency notices for the two supported release targets."""

import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

ROOT = Path(__file__).resolve().parent.parent
NOTICE_NAME = re.compile(r"^(licen[cs]es?|copying|notice|copyright|authors)(?:$|[._-])", re.I)
TARGET_ARCHES = ("amd64", "arm64")


def json_stream(text):
    """Decode the concatenated JSON objects emitted by go list."""
    decoder = json.JSONDecoder()
    while text.strip():
        value, end = decoder.raw_decode(text.lstrip())
        yield value
        text = text.lstrip()[end:]


def copy_notices(source, destination):
    """Copy notice files and directories without modifying their text."""
    destination.mkdir(parents=True, exist_ok=True)
    count = 0
    for entry in sorted(source.iterdir()):
        if NOTICE_NAME.match(entry.name) and entry.suffix.lower() not in {".go", ".js", ".ts", ".py"}:
            if entry.is_dir():
                copied = destination / entry.name
                shutil.copytree(entry, copied)
                # Go module-cache directories are read-only; staged copies must be removable.
                copied.chmod(0o755)
                for directory in copied.rglob("*"):
                    if directory.is_dir():
                        directory.chmod(0o755)
            elif entry.is_file():
                shutil.copy2(entry, destination / entry.name)
            count += 1
    return count


def copy_web_notices(source, destination):
    """Preserve npm notices, with a reviewed exception for an upstream omission."""
    metadata = json.loads((source / "package.json").read_text())
    if not copy_notices(source, destination):
        if (metadata.get("name"), metadata.get("version"), metadata.get("license"),
                metadata.get("author")) != ("lodash-unified", "1.0.3", "MIT", "Jack Works"):
            raise ValueError(f"Web 依赖缺少许可文件：{source.name}")
        shutil.copy2(ROOT / "assets/licenses/lodash-unified-1.0.3.txt", destination / "LICENSE.txt")
    shutil.copy2(source / "package.json", destination / "package.json")


def copy_toolchain_notices(goroot, destination, system_licenses=Path("/usr/share/licenses/go")):
    """Support official Go archives and Linux distributions relocating Go's LICENSE."""
    copy_notices(goroot, destination)
    if not (destination / "LICENSE").is_file() and system_licenses.is_dir():
        copy_notices(system_licenses, destination)
    if not (destination / "LICENSE").is_file():
        raise ValueError("Go 工具链缺少 LICENSE，无法打包")


def collect(destination):
    """Collect module, npm, font, and Go toolchain license files."""
    modules = {}
    for arch in TARGET_ARCHES:
        environment = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH=arch)
        packages = subprocess.check_output(
            ["go", "list", "-deps", "-json", "./cmd/bot"],
            cwd=ROOT, env=environment, text=True,
        )
        for package in json_stream(packages):
            module = package.get("Module", {})
            if module and not module.get("Main"):
                if module.get("Replace"):
                    raise ValueError("发布依赖不允许本地 replace")
                modules[module["Path"]] = module
    for name, module in sorted(modules.items()):
        target = destination / "go" / f"{name}@{module['Version']}"
        if not copy_notices(Path(module["Dir"]), target):
            raise ValueError(f"Go 依赖缺少许可文件：{name}")
        (target / "module.json").write_text(
            json.dumps({"path": name, "version": module["Version"]}, indent=2) + "\n"
        )

    lock = json.loads((ROOT / "web/package-lock.json").read_text())
    for path, package in sorted(lock["packages"].items()):
        if not path or package.get("dev"):
            continue
        # Only locked node_modules coordinates can be included in an archive.
        coordinate = Path(path)
        if coordinate.is_absolute() or ".." in coordinate.parts or coordinate.parts[0] != "node_modules":
            raise ValueError(f"无效的 npm 依赖路径：{path}")
        source = ROOT / "web" / coordinate
        if not source.is_dir() and package.get("optional"):
            continue
        target = destination / "web" / coordinate
        copy_web_notices(source, target)

    copy_toolchain_notices(
        Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip()),
        destination / "toolchain",
    )
    fonts = destination / "fonts"
    fonts.mkdir(parents=True)
    for notice in sorted((ROOT / "assets/fonts").glob("*-LICENSE.txt")):
        shutil.copy2(notice, fonts / notice.name)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("用法：python3 scripts/collect-licenses.py 输出目录")
    collect(Path(sys.argv[1]))
