#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""WebSQL 构建工具链自动准备（Go / Node.js）。

构建脚本启动时自动检测系统 PATH 中的 Go / Node.js 是否满足版本要求：
  - 满足：直接使用系统已安装版本；
  - 不满足或未安装：自动下载官方压缩包、解压到用户级缓存目录并加入 PATH 使用。

缓存目录默认 ~/.websql-toolchain，可用环境变量 WEBSQL_TOOLCHAIN_DIR 覆盖。
下载源可用环境变量覆盖（适配国内网络）：
  WEBSQL_GO_MIRROR    Go 下载基地址，默认 https://go.dev/dl
  WEBSQL_NODE_MIRROR  Node.js 下载基地址，默认 https://nodejs.org/dist
"""

import os
import platform
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.error
import urllib.request
import zipfile

# 下载使用的固定版本（系统已有更高/满足最低要求的版本时优先复用系统版本）
GO_DOWNLOAD_VERSION = "1.27.0"
NODE_MIN_VERSION = "22.18.0"
NODE_DOWNLOAD_VERSION = "22.18.0"

GO_DEFAULT_MIRROR = "https://go.dev/dl"
NODE_DEFAULT_MIRROR = "https://nodejs.org/dist"
TOOLCHAIN_DIR_ENV = "WEBSQL_TOOLCHAIN_DIR"


class ToolchainError(Exception):
    """工具链下载/解压/校验等可预期失败。"""


def _configure_stdout():
    if sys.stdout is not None and getattr(sys.stdout, "encoding", "utf-8").lower() != "utf-8":
        try:
            import io
            sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding="utf-8", errors="replace")
            sys.stderr = io.TextIOWrapper(sys.stderr.buffer, encoding="utf-8", errors="replace")
        except Exception:
            pass


def parse_version(text):
    """从任意版本文本中解析 (major, minor, patch)，解析失败返回空元组。"""
    match = re.search(r"(\d+)\.(\d+)(?:\.(\d+))?", str(text or ""))
    if not match:
        return ()
    parts = [int(match.group(1)), int(match.group(2))]
    if match.group(3) is not None:
        parts.append(int(match.group(3)))
    return tuple(parts)


def version_at_least(current, required):
    """比较版本元组，缺失的段按 0 补齐。"""
    if not current:
        return False
    if not required:
        return True
    cur = tuple(current) + (0,) * max(0, 3 - len(current))
    req = tuple(required) + (0,) * max(0, 3 - len(required))
    return cur[:3] >= req[:3]


def required_go_version(project_root):
    """从 go.mod 读取 go 指令要求的版本，读取失败时回退到下载版本。"""
    gomod = os.path.join(project_root, "go.mod")
    try:
        with open(gomod, "r", encoding="utf-8") as handle:
            for line in handle:
                match = re.match(r"\s*go\s+(\d+\.\d+(?:\.\d+)?)\s*$", line)
                if match:
                    return match.group(1)
    except OSError:
        pass
    return GO_DOWNLOAD_VERSION


def toolchain_root():
    root = (os.environ.get(TOOLCHAIN_DIR_ENV) or "").strip()
    if not root:
        root = os.path.join(os.path.expanduser("~"), ".websql-toolchain")
    os.makedirs(root, exist_ok=True)
    return root


def _prepend_path(directory):
    directory = os.path.abspath(directory)
    current = os.environ.get("PATH", "")
    entries = current.split(os.pathsep) if current else []
    entries = [os.path.abspath(item) for item in entries if item]
    if entries and entries[0] == directory:
        return
    if directory in entries:
        entries.remove(directory)
    os.environ["PATH"] = os.pathsep.join([directory] + entries)


def _run_capture(cmd):
    try:
        result = subprocess.run(cmd, capture_output=True, text=True, timeout=120)
    except (OSError, subprocess.SubprocessError):
        return ""
    if result.returncode != 0:
        return ""
    return (result.stdout or result.stderr or "").strip()


def _go_version_text(go_exe):
    output = _run_capture([go_exe, "version"])
    match = re.search(r"go(\d+\.\d+(?:\.\d+)?)", output)
    return match.group(1) if match else ""


def _node_version_text(node_exe):
    output = _run_capture([node_exe, "--version"])
    match = re.search(r"v?(\d+\.\d+(?:\.\d+)?)", output)
    return match.group(1) if match else ""


def _normalize_os_arch():
    system = sys.platform.lower()
    if system.startswith("win"):
        goos = "windows"
    elif system == "darwin":
        goos = "darwin"
    elif system.startswith("linux"):
        goos = "linux"
    else:
        raise ToolchainError("不支持的操作系统: {}".format(platform.system()))
    machine = platform.machine().lower()
    if machine in ("amd64", "x86_64", "x64"):
        goarch = "amd64"
    elif machine in ("arm64", "aarch64"):
        goarch = "arm64"
    else:
        raise ToolchainError("不支持的 CPU 架构: {}".format(platform.machine()))
    return goos, goarch


def _go_exe_name():
    return "go.exe" if os.name == "nt" else "go"


def _node_exe_name():
    return "node.exe" if os.name == "nt" else "node"


def _download(url, destination):
    print("  下载: {}".format(url))
    request = urllib.request.Request(url, headers={"User-Agent": "WebSQL-Build-Toolchain/1.0"})
    try:
        response = urllib.request.urlopen(request, timeout=180)
    except (urllib.error.URLError, OSError) as exc:
        raise ToolchainError("下载失败: {}（{}）".format(url, exc))
    with response:
        total = int(response.headers.get("Content-Length") or 0)
        received = 0
        next_report = 10
        with open(destination, "wb") as handle:
            while True:
                chunk = response.read(1024 * 256)
                if not chunk:
                    break
                handle.write(chunk)
                received += len(chunk)
                if total > 0:
                    percent = received * 100 // total
                    if percent >= next_report:
                        print("  已下载 {}% ({:.1f} / {:.1f} MB)".format(
                            percent, received / 1048576, total / 1048576))
                        next_report = percent - percent % 10 + 10
        if total and received < total:
            raise ToolchainError("下载不完整（{}/{} 字节）".format(received, total))
    print("  下载完成: {:.1f} MB".format(received / 1048576))


def _safe_extract(archive, destination):
    base = os.path.abspath(destination)
    if archive.lower().endswith(".zip"):
        with zipfile.ZipFile(archive) as zf:
            for name in zf.namelist():
                target = os.path.abspath(os.path.join(base, name))
                if os.path.commonpath([target, base]) != base:
                    raise ToolchainError("压缩包包含非法路径: {}".format(name))
            zf.extractall(destination)
        return
    try:
        with tarfile.open(archive, "r:*") as tar:
            for member in tar.getmembers():
                target = os.path.abspath(os.path.join(base, member.name))
                if os.path.commonpath([target, base]) != base:
                    raise ToolchainError("压缩包包含非法路径: {}".format(member.name))
            if hasattr(tarfile, "data_filter"):
                tar.extractall(destination, filter="data")
            else:
                tar.extractall(destination)
    except (tarfile.TarError, OSError, ValueError) as exc:
        raise ToolchainError("解压失败: {}".format(exc))


def _install_archive(url, archive_name, target_dir):
    """下载并解压工具链到 target_dir（先解压到临时目录，再替换目标目录）。"""
    tmp_dir = tempfile.mkdtemp(prefix="websql_toolchain_")
    try:
        archive = os.path.join(tmp_dir, archive_name)
        _download(url, archive)
        extract_dir = os.path.join(tmp_dir, "extract")
        os.makedirs(extract_dir)
        _safe_extract(archive, extract_dir)

        entries = [entry for entry in os.listdir(extract_dir) if not entry.startswith(".")]
        source = extract_dir
        if len(entries) == 1 and os.path.isdir(os.path.join(extract_dir, entries[0])):
            source = os.path.join(extract_dir, entries[0])

        if os.path.isdir(target_dir):
            shutil.rmtree(target_dir, ignore_errors=True)
        os.makedirs(os.path.dirname(target_dir), exist_ok=True)
        shutil.move(source, target_dir)
    finally:
        shutil.rmtree(tmp_dir, ignore_errors=True)


# ══════════════════════════════════════════════════════════════════
# Go
# ══════════════════════════════════════════════════════════════════

def _go_home(go_root):
    return go_root


def _go_bin_dir(go_root):
    return os.path.join(go_root, "bin")


def _check_go_install(go_root, required):
    go_exe = os.path.join(_go_bin_dir(go_root), _go_exe_name())
    if not os.path.isfile(go_exe):
        return None
    version_text = _go_version_text(go_exe)
    if not version_text or not version_at_least(parse_version(version_text), required):
        return None
    return {
        "version": version_text,
        "bin_dir": _go_bin_dir(go_root),
        "goroot": go_root,
        "go_exe": go_exe,
    }


def _activate_go(info, source):
    _prepend_path(info["bin_dir"])
    if info.get("goroot"):
        os.environ["GOROOT"] = info["goroot"]
    info["source"] = source
    print("[工具链] Go {}（{}）: {}".format(info["version"], source, info["go_exe"]))
    return info


def ensure_go(project_root, required_version=None):
    """确保可用的 Go：优先系统 PATH，其次缓存/自动下载官方发行包。"""
    required_text = required_version or required_go_version(project_root)
    required = parse_version(required_text)
    print("[工具链] 检查 Go（要求 >= {}）...".format(required_text))

    system_go = shutil.which("go")
    if system_go:
        version_text = _go_version_text(system_go)
        if version_text and version_at_least(parse_version(version_text), required):
            return _activate_go({
                "version": version_text,
                "bin_dir": os.path.dirname(os.path.abspath(system_go)),
                "goroot": None,
                "go_exe": system_go,
            }, "系统 PATH")

    # 下载版本与 go.mod 要求保持一致（go.mod 仅写 x.y 时补 .0）
    download_version = required_text if required_text.count(".") >= 2 else required_text + ".0"
    cache_dir = os.path.join(toolchain_root(), "go-{}".format(download_version))
    cached = _check_go_install(cache_dir, required)
    if cached:
        return _activate_go(cached, "本地缓存")

    if system_go:
        print("  系统 Go 版本不足（当前 {}），自动下载 Go {} ...".format(
            _go_version_text(system_go) or "未知", download_version))
    else:
        print("  未检测到 Go，自动下载 Go {} ...".format(download_version))

    goos, goarch = _normalize_os_arch()
    ext = "zip" if goos == "windows" else "tar.gz"
    filename = "go{}.{}-{}.{}".format(download_version, goos, goarch, ext)
    base = (os.environ.get("WEBSQL_GO_MIRROR") or GO_DEFAULT_MIRROR).rstrip("/")
    url = "{}/{}".format(base, filename)
    try:
        _install_archive(url, filename, cache_dir)
    except ToolchainError as exc:
        raise ToolchainError(
            "{}\n  可安装 Go {}+ 后重试，或设置 WEBSQL_GO_MIRROR 指向可用镜像".format(
                exc, required_text))

    installed = _check_go_install(cache_dir, required)
    if not installed:
        raise ToolchainError("Go 下载解压后校验失败: {}".format(cache_dir))
    return _activate_go(installed, "自动下载")


# ══════════════════════════════════════════════════════════════════
# Node.js
# ══════════════════════════════════════════════════════════════════

def _node_bin_dir(node_root):
    if os.name == "nt":
        return node_root
    return os.path.join(node_root, "bin")


def _check_node_install(node_root, required):
    bin_dir = _node_bin_dir(node_root)
    node_exe = os.path.join(bin_dir, _node_exe_name())
    if not os.path.isfile(node_exe):
        return None
    version_text = _node_version_text(node_exe)
    if not version_text or not version_at_least(parse_version(version_text), required):
        return None
    npm_name = "npm.cmd" if os.name == "nt" else "npm"
    if not os.path.isfile(os.path.join(bin_dir, npm_name)):
        return None
    return {
        "version": version_text,
        "bin_dir": bin_dir,
        "node_exe": node_exe,
    }


def _activate_node(info, source):
    _prepend_path(info["bin_dir"])
    info["source"] = source
    print("[工具链] Node.js {}（{}）: {}".format(info["version"], source, info["node_exe"]))
    return info


def _node_archive_name(version, goos, goarch):
    node_os = {"windows": "win", "darwin": "darwin", "linux": "linux"}[goos]
    node_arch = {"amd64": "x64", "arm64": "arm64"}[goarch]
    if goos == "windows":
        ext = "zip"
    elif goos == "darwin":
        ext = "tar.gz"
    else:
        ext = "tar.xz"
    return "node-v{}-{}-{}.{}".format(version, node_os, node_arch, ext)


def ensure_node(project_root, required_version=None):
    """确保可用的 Node.js：优先系统 PATH，其次缓存/自动下载官方发行包。"""
    del project_root  # 预留参数，便于后续从 package.json 读取要求
    required_text = required_version or NODE_MIN_VERSION
    required = parse_version(required_text)
    print("[工具链] 检查 Node.js（要求 >= {}）...".format(required_text))

    system_node = shutil.which("node")
    if system_node:
        version_text = _node_version_text(system_node)
        if version_text and version_at_least(parse_version(version_text), required):
            return _activate_node({
                "version": version_text,
                "bin_dir": os.path.dirname(os.path.abspath(system_node)),
                "node_exe": system_node,
            }, "系统 PATH")

    download_version = NODE_DOWNLOAD_VERSION
    cache_dir = os.path.join(toolchain_root(), "node-v{}".format(download_version))
    cached = _check_node_install(cache_dir, required)
    if cached:
        return _activate_node(cached, "本地缓存")

    if system_node:
        print("  系统 Node.js 版本不足（当前 {}），自动下载 Node.js {} ...".format(
            _node_version_text(system_node) or "未知", download_version))
    else:
        print("  未检测到 Node.js，自动下载 Node.js {} ...".format(download_version))

    goos, goarch = _normalize_os_arch()
    filename = _node_archive_name(download_version, goos, goarch)
    base = (os.environ.get("WEBSQL_NODE_MIRROR") or NODE_DEFAULT_MIRROR).rstrip("/")
    url = "{}/v{}/{}".format(base, download_version, filename)
    try:
        _install_archive(url, filename, cache_dir)
    except ToolchainError as exc:
        raise ToolchainError(
            "{}\n  可安装 Node.js {}+ 后重试，或设置 WEBSQL_NODE_MIRROR 指向可用镜像".format(
                exc, required_text))

    installed = _check_node_install(cache_dir, required)
    if not installed:
        raise ToolchainError("Node.js 下载解压后校验失败: {}".format(cache_dir))
    return _activate_node(installed, "自动下载")


def ensure_build_toolchains(project_root):
    """准备构建所需的 Go 与 Node.js，返回各自的信息字典。"""
    return {
        "go": ensure_go(project_root),
        "node": ensure_node(project_root),
    }


if __name__ == "__main__":
    _configure_stdout()
    try:
        info = ensure_build_toolchains(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
        print("Go: {} | Node.js: {}".format(info["go"]["version"], info["node"]["version"]))
    except ToolchainError as exc:
        print("[FAIL] {}".format(exc))
        sys.exit(1)
