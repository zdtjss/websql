#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
WebSQL 一体化发行包构建脚本（Web 版 + 桌面版）

交互式构建，不接受命令行参数：
  python scripts/build_release.py

流程：
  1. 自动检查 Go / Node.js；系统未安装或版本不足时，自动下载官方压缩包、
     解压到用户级缓存目录（默认 ~/.websql-toolchain）并加入 PATH 使用；
     下载源可用 WEBSQL_GO_MIRROR / WEBSQL_NODE_MIRROR 覆盖；
  2. 交互选择构建产物：Web 版 / 桌面版（Wails v3，仅当前平台）/ 两者都要；
  3. Web 版：交互选择目标平台与 Python 运行时模式，交叉编译并生成
     dist-pack/websql-web-{platform}.zip；
  4. 桌面版：交互选择是否捆绑 Python 运行时（缺失时自动下载
     python-build-standalone 并安装依赖）、是否使用 wails3 build，
     生成 dist-pack/websql-desktop-{platform}.zip。

Web 版 Python 运行时模式:
  external  不内置 Python；包内附 python_bootstrap.py 与 setup-python.*，
            首次启动自动检测/下载运行时、安装依赖，并写入 python-runtime.json
  bundle    随包内置 Python 运行时（解压即用、无需联网；当前仅 Windows 目标）

桌面版说明:
  使用 CGO 与 Wails v3，必须在目标平台构建，无法交叉编译；
  Windows 需 WebView2 Runtime / C 编译器，macOS 需 Xcode CLT，
  Linux 需 libgtk-3-dev 与 libwebkit2gtk-4.1-dev。

环境变量（仅用于 CI / 自动化；日常使用直接交互输入即可）:
  WEBSQL_BUILD_NONINTERACTIVE=1   强制非交互，按下列变量或默认值执行
  WEBSQL_BUILD_TARGET=web|desktop|both
  WEBSQL_BUILD_PLATFORMS=windows|linux|macos|all 或逗号分隔的 platform key
  WEBSQL_BUILD_INCLUDE_SKILLS=1|0
  WEBSQL_BUILD_PYTHON_MODE=external|bundle
  WEBSQL_BUILD_DESKTOP_PYTHON=1|0
  WEBSQL_BUILD_DESKTOP_WAILS=1|0
  WEBSQL_BUILD_SKIP_FRONTEND=1|0
  WEBSQL_BUILD_SKIP_DB=1|0
  WEBSQL_BUILD_SKIP_BUILD=1|0
  WEBSQL_BUILD_VERSION=v1.0.0
  WEBSQL_BUILD_CONFIG=/path/to/config.json
  WEBSQL_TOOLCHAIN_DIR=/path/to/cache
"""

import glob
import io
import os
import platform
import shutil
import site
import sqlite3
import subprocess
import sys
import tempfile
import zipfile
from datetime import datetime
from types import SimpleNamespace

_SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
if _SCRIPT_DIR not in sys.path:
    sys.path.insert(0, _SCRIPT_DIR)

from python_bootstrap import (  # noqa: E402
    BootstrapError,
    MIN_PYTHON_VERSION_STR,
    PIP_DEPS,
    PYTHON_FULL_VERSION,
    REQUIRED_MODULES,
    STANDALONE_RELEASE,
    install_dependencies,
    install_managed_runtime,
    missing_modules,
    probe_runtime,
    runtime_executable,
)
from toolchain import (  # noqa: E402
    ToolchainError,
    ensure_build_toolchains,
    toolchain_root,
)

PYTHON_BOOTSTRAP_FILE = os.path.join(_SCRIPT_DIR, "python_bootstrap.py")
SETUP_BAT_FILE = os.path.join(_SCRIPT_DIR, "setup-python.bat")
SETUP_PS1_FILE = os.path.join(_SCRIPT_DIR, "setup-python.ps1")
SETUP_SH_FILE = os.path.join(_SCRIPT_DIR, "setup-python.sh")

PYTHON_MODE_ASK = "ask"
PYTHON_MODE_BUNDLE = "bundle"
PYTHON_MODE_EXTERNAL = "external"
PYTHON_MODES = (PYTHON_MODE_ASK, PYTHON_MODE_BUNDLE, PYTHON_MODE_EXTERNAL)


def _configure_stdout():
    """仅在作为脚本运行时统一输出编码（作为模块导入时不改动调用方 stdout）。"""
    if sys.stdout.encoding != "utf-8":
        sys.stdout = io.TextIOWrapper(sys.stdout.buffer, encoding="utf-8", errors="replace")
        sys.stderr = io.TextIOWrapper(sys.stderr.buffer, encoding="utf-8", errors="replace")


PROJECT_ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DIST_PACK_DIR = os.path.join(PROJECT_ROOT, "dist-pack")
WEB_SRC_DIR = os.path.join(PROJECT_ROOT, "web-src")
DIST_DIR = os.path.join(WEB_SRC_DIR, "dist")
SKILLS_DIR = os.path.join(PROJECT_ROOT, "skills")
# 发行包默认配置：使用 SQLite 管理库，避免把开发者本地 config.json 中的连接信息打进发行包
CONFIG_FILE = os.path.join(PROJECT_ROOT, "config.package.json")
DB_MIGRATE_SCRIPT = os.path.join(PROJECT_ROOT, "scripts", "db_migrate.py")
MIGRATIONS_DIR = os.path.join(PROJECT_ROOT, "migrations")
SQLITE_FULL_SQL = os.path.join(MIGRATIONS_DIR, "full", "sqlite_full.sql")
MYSQL_FULL_SQL = os.path.join(MIGRATIONS_DIR, "full", "mysql_full.sql")

APP_NAME = "WebSql"
DB_NAME = "nway.sqlite3.db"
VERSION = datetime.now().strftime("%Y%m%d%H%M")

EXCLUDE_DIRS = {"__pycache__", ".git", "node_modules"}

# Web 版平台配置
PLATFORMS = {
    "windows-amd64": {"goos": "windows", "goarch": "amd64", "ext": ".exe"},
    "linux-amd64":   {"goos": "linux",   "goarch": "amd64", "ext": ""},
    "linux-arm64":   {"goos": "linux",   "goarch": "arm64", "ext": ""},
    "macos-amd64":   {"goos": "darwin",  "goarch": "amd64", "ext": ""},
    "macos-arm64":   {"goos": "darwin",  "goarch": "arm64", "ext": ""},
}

# 交互式选项到平台列表的映射
PLATFORM_GROUPS = {
    "windows": ["windows-amd64"],
    "linux":   ["linux-amd64", "linux-arm64"],
    "macos":   ["macos-amd64", "macos-arm64"],
    "all":     list(PLATFORMS.keys()),
}

# ══════════════════════════════════════════════════════════════════
# 桌面版（Wails v3）配置
# ══════════════════════════════════════════════════════════════════

WAILS3_CLI = "wails3"
DESKTOP_DIR = os.path.join(PROJECT_ROOT, "cmd", "desktop")
EMBED_STATIC_DIR = os.path.join(DESKTOP_DIR, "static")

DESKTOP_PLATFORMS = {
    "windows-amd64": {"goos": "windows", "goarch": "amd64", "ext": ".exe",
                      "ldflags_extra": ["-H=windowsgui"], "syso": True},
    "macos-amd64":   {"goos": "darwin",  "goarch": "amd64", "ext": "",
                      "ldflags_extra": [], "syso": False},
    "macos-arm64":   {"goos": "darwin",  "goarch": "arm64", "ext": "",
                      "ldflags_extra": [], "syso": False},
    "linux-amd64":   {"goos": "linux",   "goarch": "amd64", "ext": "",
                      "ldflags_extra": [], "syso": False},
}


def _detect_macos_arch():
    return "macos-arm64" if platform.machine().lower() in ("arm64", "aarch64") else "macos-amd64"


def detect_current_platform():
    if sys.platform == "win32":
        return "windows-amd64"
    if sys.platform == "darwin":
        return _detect_macos_arch()
    if sys.platform.startswith("linux"):
        machine = platform.machine().lower()
        if machine in ("aarch64", "arm64"):
            return "linux-arm64"
        return "linux-amd64"
    return "unknown"


# 桌面版捆绑 Python 运行时暂存目录（zip 内为 python/，与可执行文件同级）
BUNDLE_PYTHON_DIR = os.path.join(DIST_PACK_DIR, "python")

# Windows 官方 embeddable 包（可选：存在时优先用于离线快速构建）
EMBEDDABLE_PY_FULL_VERSION = PYTHON_FULL_VERSION
EMBEDDABLE_ZIP = os.path.join(
    _SCRIPT_DIR, f"python-{EMBEDDABLE_PY_FULL_VERSION}-embed-amd64.zip")
EMBEDDABLE_PY_VERSION = ".".join(EMBEDDABLE_PY_FULL_VERSION.split(".")[:2])  # pip --python-version 3.15
EMBEDDABLE_ABI = "cp" + "".join(EMBEDDABLE_PY_FULL_VERSION.split(".")[:2])    # --abi cp315
EMBEDDABLE_PLATFORM = "win_amd64"

PYTHON_EXCLUDE_DIRS = {
    "__pycache__", "test", "tests", "tkinter", "idlelib", "turtledemo",
    "lib2to3", "ensurepip", "venv", "include", "share", "Doc", "Tools",
    "tcl", "__pypackages__",
}

USER_SITE_EXCLUDE = {
    "win32", "win32com", "win32comext", "Pythonwin", "pywin32_system32",
    "adodbapi", "isapi", "pythonwin", "servicemanager", "win32ctypes",
}

BUNDLE_REQUIRED_MODULES = list(REQUIRED_MODULES)
BUNDLE_PIP_DEPS = list(PIP_DEPS)

# ══════════════════════════════════════════════════════════════════
# 交互输入辅助
# ══════════════════════════════════════════════════════════════════

def is_non_interactive():
    if os.environ.get("WEBSQL_BUILD_NONINTERACTIVE", "").strip().lower() in ("1", "true", "yes"):
        return True
    try:
        return not sys.stdin.isatty()
    except Exception:
        return True


def env_bool(name, default):
    value = os.environ.get(name)
    if value is None or not value.strip():
        return default
    return value.strip().lower() in ("1", "true", "yes", "on", "y")


def env_text(name, default=""):
    value = os.environ.get(name)
    if value is None:
        return default
    return value.strip()


def ask_yes_no(prompt, default=True, non_interactive_default=None):
    if is_non_interactive():
        return default if non_interactive_default is None else non_interactive_default
    hint = "[Y/n]" if default else "[y/N]"
    while True:
        try:
            answer = input(f"{prompt} {hint}: ").strip().lower()
        except EOFError:
            return default
        if not answer:
            return default
        if answer in ("y", "yes", "是", "1"):
            return True
        if answer in ("n", "no", "否", "0"):
            return False
        print("  请输入 y 或 n")


# ══════════════════════════════════════════════════════════════════
# Web 版：启动脚本 / Python 运行时说明
# ══════════════════════════════════════════════════════════════════

def startup_bat_content(python_mode):
    """Windows 启动脚本：外置模式下先确保 Python 运行时可用。"""
    lines = [
        "@ECHO OFF",
        'cd /d "%~dp0"',
    ]
    if python_mode == PYTHON_MODE_EXTERNAL:
        lines.append('call "%~dp0setup-python.bat" --ensure')
    lines.append(
        '%1 start mshta vbscript:createobject("wscript.shell").run("""%~0"" ::",0)(window.close)&&exit')
    if python_mode == PYTHON_MODE_EXTERNAL:
        lines.append('if exist "%~dp0python-env.bat" call "%~dp0python-env.bat"')
    lines.extend([
        'tskill WebSql >nul 2>&1',
        'start /b "" WebSql.exe',
    ])
    # .bat 必须使用 CRLF：仅 LF 换行的批处理在部分 Windows 版本上会被整段误解析
    return "\r\n".join(lines) + "\r\n"


def startup_sh_content(python_mode):
    """Linux / macOS 启动脚本：外置模式下先确保 Python 运行时可用。"""
    lines = [
        "#!/bin/bash",
        'cd "$(dirname "$0")"',
    ]
    if python_mode == PYTHON_MODE_EXTERNAL:
        lines.extend([
            'chmod +x ./setup-python.sh 2>/dev/null || true',
            './setup-python.sh --ensure || echo "[WebSQL][WARN] Python 运行时检查未通过，应用将以降级模式运行"',
            'if [ -f "./python-env.sh" ]; then . ./python-env.sh; fi',
        ])
    lines.extend([
        'pkill -f WebSql 2>/dev/null || true',
        'sleep 1',
        'chmod +x WebSql',
        'nohup ./WebSql > websql.log 2>&1 &',
        'echo "WebSql started (PID: $!)"',
        'echo "Log file: websql.log"',
    ])
    return "\n".join(lines) + "\n"


def python_runtime_doc(platform_key, python_mode):
    """生成发行包内的 Python 运行时模式说明（两种模式的差异/场景/注意事项）。"""
    cfg = PLATFORMS[platform_key]
    goos = cfg["goos"]
    is_bundle = python_mode == PYTHON_MODE_BUNDLE
    current = "内置 Python 运行时（bundle）" if is_bundle else "外置自动下载（external）"
    startup = "startup.bat" if goos == "windows" else "startup.sh"
    setup_cmd = "setup-python.bat --ensure" if goos == "windows" else "./setup-python.sh --ensure"
    dep_list = "\n".join(f"- `{item}`" for item in PIP_DEPS)
    module_list = ", ".join(REQUIRED_MODULES)

    bundle_section = """\
### 内置模式（bundle，本包{flag}）
- 发行包内含 `python/` 独立运行时（Python {py_version}），解压即可用，**无需联网**。
- 包体通常增加数百 MB；当前仅 Windows 目标由本地 embeddable 包构建，Linux/macOS 请使用外置模式。
- 适合内网、离线、无外网出口的生产环境，或希望“拷贝即用”的部署方式。
""".format(py_version=PYTHON_FULL_VERSION, flag="采用" if is_bundle else "未采用")

    external_section = """\
### 外置模式（external，本包{flag}）
- 发行包不含 Python 运行时，包体小；首次启动会自动检测、下载运行时并安装依赖。
- 需要目标机器可访问 python-build-standalone GitHub Releases（或通过
  `WEBSQL_PYTHON_MIRROR` 指向内网镜像），并具备安装目录的写权限。
- 适合可联网环境、希望减小安装包体积或统一由运维预置 Python 的场景。
- 离线部署：在可联网机器执行一次安装脚本生成 `python/` 目录与
  `python-runtime.json`，再整体拷贝到目标机即可；目标机不会再次下载。
""".format(flag="采用" if not is_bundle else "未采用")

    if is_bundle:
        maintenance = """\
内置模式已随包提供运行时，无需执行安装命令。
如需重建：删除 `python/` 后重新解压发行包即可；`python-env.*` 仅在外置模式下由安装脚本生成。
"""
    else:
        maintenance = """\
```bash
# 检查运行时与依赖状态（不下载、不安装）
{check_cmd}

# 安装/修复（幂等；依赖缺失时自动补齐）
{ensure_cmd}

# 强制重新下载运行时
{force_cmd}
```

Windows 使用 `setup-python.bat <参数>`；Linux/macOS 使用 `./setup-python.sh <参数>`。
""".format(
            check_cmd="setup-python.bat --check" if goos == "windows" else "./setup-python.sh --check",
            ensure_cmd=setup_cmd,
            force_cmd="setup-python.bat --force" if goos == "windows" else "./setup-python.sh --force",
        )

    return """\
# WebSQL Python 运行时说明（{platform}）

本发行包采用的模式：**{current}**

## 一、两种模式对比

| 维度 | 内置模式（bundle） | 外置模式（external） |
| --- | --- | --- |
| 包体大小 | 大（+数百 MB） | 小 |
| 首次启动 | 开箱即用 | 自动下载运行时并安装依赖（需联网） |
| 网络要求 | 无需联网 | 首次启动需访问下载源/镜像 |
| 运行时版本 | 固定 {py_version} | 固定 {py_version}（下载同一版本，版本一致） |
| 适用平台 | 当前仅 Windows | Windows / Linux / macOS 全平台 |
| 适用场景 | 内网、离线、拷贝即用 | 公网部署、体积敏感、运维统一预置 |

## 二、本包的行为

- 启动入口：`{startup}`{startup_note}
- 运行时定位顺序（应用启动时自动判断）：
  1. 环境变量 `WEBSQL_PYTHON`（显式指定解释器绝对路径）
  2. `python-runtime.json`（安装脚本写入的解释器清单）
  3. 随包 `python/` 目录（内置模式或外置模式自动下载后的产物）
  4. 系统 `PATH` 中的 `python3` / `python`
- 都找不到时应用仍可启动，但 Skill 导出与 docx/pdf 解析会降级（其余功能不受影响）。

## 三、安装与维护

{maintenance}

## 四、依赖清单

运行时最低版本：Python {min_version}+；安装脚本会安装以下固定版本依赖：

{deps}

安装完成后会逐个验证模块：`{modules}`。

## 五、环境变量

| 变量 | 作用 |
| --- | --- |
| `WEBSQL_PYTHON` | 指定解释器路径，优先级最高（也可跳过自动安装） |
| `WEBSQL_PYTHON_MIRROR` | 独立运行时下载镜像基地址（内网镜像） |
| `WEBSQL_PIP_INDEX_URL` | pip 索引地址（内网 PyPI 镜像） |

## 六、注意事项

1. 外置模式首次启动需要网络；若下载失败，设置 `WEBSQL_PYTHON_MIRROR` 或改用离线预置方式。
2. 系统 Python 版本低于 {min_version} 时，脚本会自动下载托管运行时，不会修改系统 Python。
3. 使用系统 Python 且无写入权限时，脚本自动回退 `pip install --user`。
4. 删除 `python/` 与 `python-runtime.json` 可回到“未安装”状态，重新执行安装命令即可重建。
5. 内置模式的 `python/` 目录由打包机产出，请勿手工替换为不同版本的解释器。

{bundle_section}
{external_section}
""".format(
        platform=platform_key,
        current=current,
        py_version=PYTHON_FULL_VERSION,
        startup=startup,
        startup_note="（外置模式会自动调用安装脚本）" if not is_bundle else "（直接启动，无需安装步骤）",
        maintenance=maintenance,
        min_version=MIN_PYTHON_VERSION_STR,
        deps=dep_list,
        modules=module_list,
        bundle_section=bundle_section,
        external_section=external_section,
    )


# ══════════════════════════════════════════════════════════════════
# Web 版：打包辅助
# ══════════════════════════════════════════════════════════════════

def _write_text_entry(zipf, arcname, content, executable=False):
    """写入文本文件；Unix 目标需要显式设置可执行权限位。"""
    info = zipfile.ZipInfo(arcname, date_time=datetime.now().timetuple()[:6])
    info.create_system = 3  # Unix，external_attr 才会被解压工具识别
    info.compress_type = zipfile.ZIP_DEFLATED
    info.external_attr = (0o755 if executable else 0o644) << 16
    zipf.writestr(info, content)


def _read_script(path, crlf=False, bom=False):
    """读取脚本文本并统一换行/编码，避免受仓库 autocrlf 设置影响。

    - .bat 需要 CRLF；.ps1 需要 CRLF + UTF-8 BOM（PowerShell 5.1 才能正确解析中文）
    - .sh 需要 LF，保证 Linux/macOS 的 shebang 与解释器正常工作
    """
    with open(path, "r", encoding="utf-8-sig") as handle:
        text = handle.read().replace("\r\n", "\n").replace("\r", "\n")
    if crlf:
        text = text.replace("\n", "\r\n")
    if bom:
        text = "\ufeff" + text
    return text


def add_external_python_assets(zipf, goos):
    """外置模式资源：引导脚本 + 各平台一键安装脚本（缺一不可）。"""
    required = [PYTHON_BOOTSTRAP_FILE]
    required.append(SETUP_BAT_FILE if goos == "windows" else SETUP_SH_FILE)
    if goos == "windows":
        required.append(SETUP_PS1_FILE)
    missing = [path for path in required if not os.path.isfile(path)]
    if missing:
        print(f"  [FAIL] 缺少外置模式资源: {', '.join(missing)}")
        sys.exit(1)

    zipf.write(PYTHON_BOOTSTRAP_FILE, "python_bootstrap.py")
    if goos == "windows":
        _write_text_entry(zipf, "setup-python.bat",
                          _read_script(SETUP_BAT_FILE, crlf=True))
        _write_text_entry(zipf, "setup-python.ps1",
                          _read_script(SETUP_PS1_FILE, crlf=True, bom=True))
    else:
        _write_text_entry(zipf, "setup-python.sh",
                          _read_script(SETUP_SH_FILE), executable=True)


def run(cmd, cwd=None, env=None):
    merged_env = {**os.environ, **(env or {})}
    print(f"  > {cmd}")
    proc = subprocess.run(cmd, shell=True, cwd=cwd, env=merged_env)
    if proc.returncode != 0:
        print(f"  [FAIL] 命令执行失败: {cmd}")
        sys.exit(1)


def parse_platform_selection(selection):
    """解析平台选择文本，返回平台 key 列表；无法识别返回空列表。"""
    selection = (selection or "").strip().lower()
    if not selection:
        return []
    if selection in PLATFORM_GROUPS:
        return list(PLATFORM_GROUPS[selection])
    if selection in PLATFORMS:
        return [selection]
    targets = []
    for item in selection.split(","):
        item = item.strip()
        if not item:
            continue
        if item in PLATFORM_GROUPS:
            for key in PLATFORM_GROUPS[item]:
                if key not in targets:
                    targets.append(key)
        elif item in PLATFORMS:
            if item not in targets:
                targets.append(item)
        else:
            print(f"[WARN] 未知平台: {item}")
    return targets


def select_platforms():
    """交互式选择 Web 版目标平台（非交互环境读取 WEBSQL_BUILD_PLATFORMS）。"""
    if is_non_interactive():
        selection = env_text("WEBSQL_BUILD_PLATFORMS", "all")
        targets = parse_platform_selection(selection)
        if not targets:
            print(f"[FAIL] 非交互模式下平台配置无效: {selection}")
            sys.exit(1)
        return targets

    print("\n请选择 Web 版目标平台:")
    options = [
        ("1", "Windows (amd64)", "windows"),
        ("2", "Linux (amd64 + arm64)", "linux"),
        ("3", "macOS (amd64 + arm64)", "macos"),
        ("4", "全部平台", "all"),
    ]
    for num, desc, _ in options:
        print(f"  {num}. {desc}")

    while True:
        try:
            choice = input("请输入选项 [1-4] (默认 4): ").strip()
        except EOFError:
            return list(PLATFORM_GROUPS["all"])
        if not choice:
            choice = "4"
        for num, _, key in options:
            if choice == num:
                return list(PLATFORM_GROUPS[key])
        print("  无效输入，请重试")


def select_build_targets():
    """交互式选择构建产物：web / desktop / both。"""
    value = env_text("WEBSQL_BUILD_TARGET", "").lower()
    if value in ("web", "1"):
        return ["web"]
    if value in ("desktop", "2"):
        return ["desktop"]
    if value in ("both", "all", "3"):
        return ["web", "desktop"]
    if is_non_interactive():
        return ["web"]

    print("\n请选择要构建的产物:")
    print("  1. Web 版（可交叉编译 Windows / Linux / macOS）")
    print("  2. 桌面版（Wails v3，仅当前平台）")
    print("  3. Web 版 + 桌面版")
    while True:
        try:
            choice = input("请输入选项 [1-3] (默认 1): ").strip() or "1"
        except EOFError:
            return ["web"]
        if choice == "1":
            return ["web"]
        if choice == "2":
            return ["desktop"]
        if choice == "3":
            return ["web", "desktop"]
        print("  无效输入，请重试")


def build_frontend():
    print("\n[1/4] 构建前端...")
    lock_file = os.path.join(WEB_SRC_DIR, "package-lock.json")
    node_modules = os.path.join(WEB_SRC_DIR, "node_modules")
    if os.environ.get("CI") and os.path.isfile(lock_file):
        # CI 环境按 lock 文件精确安装，保证构建可复现；失败（如 Windows 文件占用）时回退 npm install
        print("  CI 环境使用 npm ci 安装依赖...")
        proc = subprocess.run("npm ci", shell=True, cwd=WEB_SRC_DIR)
        if proc.returncode != 0:
            print("  [WARN] npm ci 失败，回退 npm install ...")
            run("npm install", cwd=WEB_SRC_DIR)
    elif not os.path.isdir(node_modules) or not os.listdir(node_modules):
        print("  安装 npm 依赖...")
        run("npm install", cwd=WEB_SRC_DIR)
    run("npm run build", cwd=WEB_SRC_DIR)
    if not os.path.isdir(DIST_DIR):
        print(f"  [FAIL] 前端构建失败，未找到 {DIST_DIR}")
        sys.exit(1)
    print("  [OK] 前端构建完成")


def get_sqlite_migration_versions():
    """读取 SQLite 增量迁移版本号（与程序内 Migrator 的 version 命名一致）。"""
    sqlite_dir = os.path.join(MIGRATIONS_DIR, "sqlite")
    if not os.path.isdir(sqlite_dir):
        return []
    return sorted(f[: -len(".sql")] for f in os.listdir(sqlite_dir) if f.endswith(".sql"))


def create_fresh_db():
    """从全量 SQL 脚本创建全新数据库，用于首次部署开箱即用。"""
    print("\n[2/4] 创建全新数据库...")
    if not os.path.isfile(SQLITE_FULL_SQL):
        print(f"  [FAIL] 未找到 {SQLITE_FULL_SQL}")
        sys.exit(1)

    tmp_dir = tempfile.mkdtemp(prefix="websql_build_")
    db_path = os.path.join(tmp_dir, DB_NAME)

    conn = sqlite3.connect(db_path)
    conn.execute("PRAGMA journal_mode=WAL")
    conn.execute("PRAGMA synchronous=NORMAL")

    with open(SQLITE_FULL_SQL, "r", encoding="utf-8") as f:
        sql_script = f.read()

    conn.executescript(sql_script)

    # 全量脚本已包含最新 schema，必须同时登记全部增量迁移版本，
    # 否则首次启动会被识别为「存量库」并重放增量脚本，触发 duplicate column 错误。
    versions = get_sqlite_migration_versions()
    if versions:
        conn.executemany(
            "INSERT OR IGNORE INTO t_schema_migration (version, description, checksum) VALUES (?, ?, ?)",
            [(v, "applied via full init", "") for v in versions],
        )
        conn.commit()

    conn.execute("PRAGMA wal_checkpoint(TRUNCATE)")
    conn.execute("PRAGMA journal_mode=DELETE")
    conn.close()

    size_kb = os.path.getsize(db_path) / 1024
    print(f"  [OK] 数据库创建完成: {DB_NAME} ({size_kb:.1f} KB)，已登记 {len(versions)} 个迁移版本")
    return db_path, tmp_dir


def cleanup_fresh_db(tmp_dir):
    if tmp_dir and os.path.isdir(tmp_dir):
        shutil.rmtree(tmp_dir, ignore_errors=True)


def generate_agents_md_embed():
    """将 AGENTS.md 复制到 agent 包供 go:embed 嵌入。"""
    agents_md_src = os.path.join(PROJECT_ROOT, "AGENTS.md")
    agents_md_dst = os.path.join(PROJECT_ROOT, "internal", "ai", "agent", "_embedded_agents.md")
    if not os.path.isfile(agents_md_src):
        print(f"  [WARN] 未找到 {agents_md_src}，跳过 AGENTS.md 嵌入")
        return
    shutil.copy2(agents_md_src, agents_md_dst)
    print(f"  [OK] AGENTS.md 嵌入文件已生成 ({os.path.getsize(agents_md_dst)} 字节)")


def ensure_go_sum():
    """仓库未提交 go.sum 时，构建前自动生成依赖校验文件。"""
    go_sum = os.path.join(PROJECT_ROOT, "go.sum")
    if os.path.isfile(go_sum):
        return
    print("[工具链] 未找到 go.sum，执行 go mod download 生成依赖校验 ...")
    run("go mod download", cwd=PROJECT_ROOT)


def compile_go(platform_key):
    cfg = PLATFORMS[platform_key]
    goos, goarch, ext = cfg["goos"], cfg["goarch"], cfg["ext"]
    binary_name = APP_NAME + ext

    env = {"CGO_ENABLED": "0", "GOOS": goos, "GOARCH": goarch}
    ldflags = f"-s -w -X websql/internal/version.Version={VERSION}"

    print(f"  编译 {goos}/{goarch}...")
    run(f'go build -ldflags "{ldflags}" -o {binary_name} main.go', cwd=PROJECT_ROOT, env=env)

    binary_path = os.path.join(PROJECT_ROOT, binary_name)
    if not os.path.isfile(binary_path):
        print(f"  [FAIL] 编译失败，未找到 {binary_path}")
        sys.exit(1)

    size_mb = os.path.getsize(binary_path) / 1024 / 1024
    print(f"  [OK] 编译完成: {binary_name} ({size_mb:.1f} MB)")
    return binary_path


def _zip_compress(file_path):
    """大文件（dll/pyd/模板）不压缩，加速打包并避免体积膨胀。"""
    return zipfile.ZIP_STORED if os.path.getsize(file_path) > 1 * 1024 * 1024 else zipfile.ZIP_DEFLATED


def create_package(platform_key, binary_path, db_path, include_skills=True,
                   python_mode=PYTHON_MODE_EXTERNAL):
    """组装独立可运行的 Web 版 zip 发行包（按 python_mode 写入不同运行时资源）。"""
    cfg = PLATFORMS[platform_key]
    goos, goarch, ext = cfg["goos"], cfg["goarch"], cfg["ext"]

    effective_mode = python_mode
    has_python = False
    if python_mode == PYTHON_MODE_BUNDLE:
        has_python = bool(BUNDLE_PYTHON_DIR) and os.path.isdir(BUNDLE_PYTHON_DIR)
        if not has_python:
            print("  [WARN] 内置模式未找到 python/ 运行时，退化为外置自动下载模式")
            effective_mode = PYTHON_MODE_EXTERNAL

    zip_name = f"websql-web-{platform_key}.zip"
    zip_path = os.path.join(DIST_PACK_DIR, zip_name)
    has_skills = include_skills and os.path.isdir(SKILLS_DIR)

    with zipfile.ZipFile(zip_path, "w", zipfile.ZIP_DEFLATED) as zipf:
        # 二进制
        zipf.write(binary_path, APP_NAME + ext)

        # 全新数据库（首次部署开箱即用）
        if db_path and os.path.isfile(db_path):
            zipf.write(db_path, DB_NAME)

        # 前端静态文件
        if os.path.isdir(DIST_DIR):
            for root, dirs, files in os.walk(DIST_DIR):
                dirs[:] = [d for d in dirs if d not in EXCLUDE_DIRS]
                for f in files:
                    file_path = os.path.join(root, f)
                    arcname = os.path.join("static", os.path.relpath(file_path, DIST_DIR))
                    zipf.write(file_path, arcname)

        # 迁移脚本
        sqlite_dir = os.path.join(MIGRATIONS_DIR, "sqlite")
        if os.path.isdir(sqlite_dir):
            for f in os.listdir(sqlite_dir):
                if f.endswith(".sql"):
                    zipf.write(os.path.join(sqlite_dir, f), os.path.join("migrations", "sqlite", f))

        if os.path.isfile(SQLITE_FULL_SQL):
            zipf.write(SQLITE_FULL_SQL, "migrations/full/sqlite_full.sql")
        if os.path.isfile(MYSQL_FULL_SQL):
            zipf.write(MYSQL_FULL_SQL, "migrations/full/mysql_full.sql")

        # 配置文件
        if os.path.isfile(CONFIG_FILE):
            zipf.write(CONFIG_FILE, "config.json")

        # 数据库迁移工具
        if os.path.isfile(DB_MIGRATE_SCRIPT):
            zipf.write(DB_MIGRATE_SCRIPT, "db_migrate.py")

        # skills 目录（Skill 脚本与模板，可选）
        if has_skills:
            for root, dirs, files in os.walk(SKILLS_DIR):
                dirs[:] = [d for d in dirs if d not in EXCLUDE_DIRS]
                for f in files:
                    file_path = os.path.join(root, f)
                    arcname = os.path.join("skills", os.path.relpath(file_path, SKILLS_DIR))
                    zipf.write(file_path, arcname, compress_type=_zip_compress(file_path))

        # 内置模式：捆绑 Python 运行时（解压后 python/ 与可执行文件同级，启动时自动发现）
        if has_python:
            for root, dirs, files in os.walk(BUNDLE_PYTHON_DIR):
                dirs[:] = [d for d in dirs if d not in EXCLUDE_DIRS]
                for f in files:
                    file_path = os.path.join(root, f)
                    rel = os.path.relpath(file_path, BUNDLE_PYTHON_DIR).replace(os.sep, "/")
                    zipf.write(file_path, "python/" + rel, compress_type=_zip_compress(file_path))

        # 外置模式：自动下载/安装脚本（全平台适配）
        if effective_mode == PYTHON_MODE_EXTERNAL:
            add_external_python_assets(zipf, goos)

        # Python 运行时模式说明（两种模式的差异、适用场景与注意事项）
        _write_text_entry(zipf, "PYTHON-RUNTIME.md",
                          python_runtime_doc(platform_key, effective_mode))

        # AGENTS.md（运行时可热更新覆盖嵌入内容）
        agents_md = os.path.join(PROJECT_ROOT, "AGENTS.md")
        if os.path.isfile(agents_md):
            zipf.write(agents_md, "AGENTS.md")

        # 启动脚本（外置模式下自动确保 Python 运行时可用）
        if goos == "windows":
            _write_text_entry(zipf, "startup.bat", startup_bat_content(effective_mode))
        else:
            _write_text_entry(zipf, "startup.sh", startup_sh_content(effective_mode),
                              executable=True)

    size_mb = os.path.getsize(zip_path) / 1024 / 1024
    parts = ["skills" if has_skills else "无 skills"]
    if has_python:
        parts.append("内置 Python {}".format(PYTHON_FULL_VERSION))
    elif effective_mode == PYTHON_MODE_EXTERNAL:
        parts.append("外置自动下载 Python")
    parts.append("模式说明 PYTHON-RUNTIME.md")
    print(f"  [OK] 打包完成: {zip_name} ({size_mb:.1f} MB, 含: {' + '.join(parts)})")
    return zip_path


def ask_include_skills():
    """交互式询问是否携带 skills 目录（默认携带；非交互环境回退为携带）。"""
    prompt = "[Package] 是否携带 skills 目录（Skill 脚本与模板，导出功能依赖）? [Y/n]: "
    try:
        answer = input(prompt)
    except EOFError:
        print("  -> 非交互环境，默认携带 skills")
        return True
    return answer.strip().lower() not in ("n", "no")


def python_bundle_targets(targets):
    """返回可捆绑 Python 运行时的目标平台。

    内置模式面向 Windows embeddable/独立运行时，因此当前仅 windows-amd64 支持内置；
    其余平台由外置自动下载模式覆盖。
    """
    return [key for key in targets if key == "windows-amd64"]


def resolve_python_mode(requested):
    """解析 Python 打包模式：显式参数优先，否则交互式询问（默认外置）。"""
    if requested in (PYTHON_MODE_BUNDLE, PYTHON_MODE_EXTERNAL):
        return requested

    print("\n请选择 Python 运行时打包模式:")
    print("  1. 外置自动下载（推荐：包体小，首次启动自动下载并安装依赖）")
    print("  2. 内置运行时（开箱即用、无需联网；包体 +数百 MB，当前仅 Windows）")
    while True:
        try:
            choice = input("请输入选项 [1-2] (默认 1): ").strip() or "1"
        except EOFError:
            print("  -> 非交互环境，默认外置自动下载模式")
            return PYTHON_MODE_EXTERNAL
        if choice in ("1", "external", "e"):
            return PYTHON_MODE_EXTERNAL
        if choice in ("2", "bundle", "b"):
            return PYTHON_MODE_BUNDLE
        print("  无效输入，请重试")


def platform_python_mode(platform_key, requested_mode, bundle_ready):
    """单个目标平台最终采用的模式（内置不可用时自动退化为外置）。"""
    if requested_mode == PYTHON_MODE_BUNDLE and bundle_ready \
            and platform_key in python_bundle_targets([platform_key]):
        return PYTHON_MODE_BUNDLE
    return PYTHON_MODE_EXTERNAL


# ══════════════════════════════════════════════════════════════════
# 桌面版：前端/资源准备与编译
# ══════════════════════════════════════════════════════════════════

def copy_frontend_to_embed():
    print("\n[Desktop] 复制前端产物到嵌入目录...")
    if not os.path.isdir(DIST_DIR):
        print(f"[FAIL] 前端产物目录不存在: {DIST_DIR}")
        sys.exit(1)
    if os.path.isdir(EMBED_STATIC_DIR):
        for entry in os.listdir(EMBED_STATIC_DIR):
            if entry == ".gitkeep":
                continue
            path = os.path.join(EMBED_STATIC_DIR, entry)
            if os.path.isdir(path):
                shutil.rmtree(path, ignore_errors=True)
            else:
                os.remove(path)
    os.makedirs(EMBED_STATIC_DIR, exist_ok=True)
    for entry in os.listdir(DIST_DIR):
        src = os.path.join(DIST_DIR, entry)
        dst = os.path.join(EMBED_STATIC_DIR, entry)
        if os.path.isdir(src):
            shutil.copytree(src, dst, dirs_exist_ok=True)
        else:
            shutil.copy2(src, dst)
    print(f"[OK] 前端产物已复制到 {EMBED_STATIC_DIR}")


def copy_syso_to_desktop():
    src_syso = os.path.join(PROJECT_ROOT, "wails.exe.syso")
    if os.path.isfile(src_syso):
        shutil.copy2(src_syso, os.path.join(DESKTOP_DIR, "wails.exe.syso"))
        print("[OK] 已复制 wails.exe.syso 到 cmd/desktop/")
    else:
        print("[WARN] 未找到 wails.exe.syso，可执行文件将无 Windows 图标")


def copy_migrations_to_desktop():
    """将迁移脚本复制到 cmd/desktop/ 供 //go:embed 嵌入。"""
    src_dir = os.path.join(MIGRATIONS_DIR, "sqlite")
    dst_dir = os.path.join(DESKTOP_DIR, "migrations", "sqlite")
    if not os.path.isdir(src_dir):
        print(f"[FAIL] 未找到迁移脚本目录: {src_dir}")
        sys.exit(1)
    os.makedirs(dst_dir, exist_ok=True)
    for f in os.listdir(dst_dir):
        os.remove(os.path.join(dst_dir, f))
    for f in os.listdir(src_dir):
        if f.endswith(".sql"):
            shutil.copy2(os.path.join(src_dir, f), os.path.join(dst_dir, f))
    print(f"[OK] 已复制增量迁移脚本到 {dst_dir}")

    full_src_dir = os.path.join(MIGRATIONS_DIR, "full")
    full_dst_dir = os.path.join(DESKTOP_DIR, "migrations", "full")
    if not os.path.isdir(full_src_dir):
        print(f"[FAIL] 未找到全量脚本目录: {full_src_dir}")
        sys.exit(1)
    os.makedirs(full_dst_dir, exist_ok=True)
    for f in os.listdir(full_dst_dir):
        os.remove(os.path.join(full_dst_dir, f))
    for f in os.listdir(full_src_dir):
        if f.endswith(".sql"):
            shutil.copy2(os.path.join(full_src_dir, f), os.path.join(full_dst_dir, f))
    print(f"[OK] 已复制全量初始化脚本到 {full_dst_dir}")


def build_desktop_go(platform_key):
    cfg = DESKTOP_PLATFORMS[platform_key]
    ext = cfg["ext"]
    goos, goarch = cfg["goos"], cfg["goarch"]

    print(f"\n[Desktop] 构建 Go 桌面版二进制 ({goos}/{goarch})...")
    bin_dir = os.path.join(PROJECT_ROOT, "build", "bin")
    os.makedirs(bin_dir, exist_ok=True)
    output = os.path.join(bin_dir, f"WebSQL{ext}")
    ldflags_parts = [f"-X websql/internal/version.Version={VERSION}"]
    ldflags_parts.extend(cfg["ldflags_extra"])
    ldflags = " ".join(ldflags_parts)

    env = {**os.environ, "GOOS": goos, "GOARCH": goarch, "CGO_ENABLED": "1"}
    cmd = f'go build -tags=desktop -o "{output}" -ldflags "{ldflags}" ./cmd/desktop/'
    print(f"> {cmd}")
    result = subprocess.run(cmd, shell=True, cwd=PROJECT_ROOT, env=env)
    if result.returncode != 0:
        print(f"[FAIL] 构建 {platform_key} 失败 (exit={result.returncode})，请查看上方 go build 错误输出")
        print("  提示: Wails 依赖 CGO，需在目标平台运行且 C 编译器在 PATH 中；")
        print("        Windows 可检查 MinGW/MSYS2，Linux 需安装 libgtk-3-dev 与 libwebkit2gtk-4.1-dev")
        sys.exit(1)
    print(f"[Build] 二进制产物: {output} (version={VERSION})")
    return output


def ensure_wails3():
    """确保 wails3 CLI 可用；缺失时通过 go install 自动安装。"""
    found = shutil.which(WAILS3_CLI)
    if found:
        return found
    print(f"[Desktop] 未检测到 {WAILS3_CLI} CLI，执行 go install 自动安装...")
    run("go install github.com/wailsapp/wails/v3/cmd/wails3@latest", cwd=PROJECT_ROOT)
    try:
        gopath = subprocess.check_output(["go", "env", "GOPATH"], text=True).strip()
    except (OSError, subprocess.SubprocessError):
        gopath = ""
    if gopath:
        bin_dir = os.path.join(gopath, "bin")
        if os.path.isdir(bin_dir) and bin_dir not in os.environ.get("PATH", "").split(os.pathsep):
            os.environ["PATH"] = bin_dir + os.pathsep + os.environ.get("PATH", "")
    found = shutil.which(WAILS3_CLI)
    if not found:
        print(f"[FAIL] 自动安装后仍未找到 {WAILS3_CLI}，请检查 GOPATH/bin 是否在 PATH 中")
        sys.exit(1)
    return found


# ══════════════════════════════════════════════════════════════════
# 桌面版：捆绑 Python 运行时（支持自动下载 / 依赖安装 / 校验）
# ══════════════════════════════════════════════════════════════════

def _copy_tree_filtered(src, dst, exclude_dirs):
    """复制目录树，跳过 exclude_dirs 与 __pycache__/*.pyc。"""
    for root, dirs, files in os.walk(src):
        dirs[:] = [d for d in dirs
                   if d not in exclude_dirs and d != "__pycache__"]
        rel_root = os.path.relpath(root, src)
        target = dst if rel_root == "." else os.path.join(dst, rel_root)
        os.makedirs(target, exist_ok=True)
        for f in files:
            if f.endswith(".pyc"):
                continue
            shutil.copy2(os.path.join(root, f), os.path.join(target, f))


def find_local_python_root():
    """定位本机 Python 安装根目录（从当前解释器推导）。"""
    prefix = sys.prefix
    if os.path.isfile(os.path.join(prefix, "python.exe")):
        return prefix
    return None


def find_user_site_packages():
    """定位用户级 site-packages（pip install --user 的包）。"""
    p = site.getusersitepackages()
    if p and os.path.isdir(p):
        return p
    return None


def _probe_python_version(exe=None):
    """读取捆绑运行时的版本号，不可用时返回 None。"""
    exe = exe or runtime_executable(BUNDLE_PYTHON_DIR)
    if not os.path.isfile(exe):
        return None
    try:
        out = subprocess.run([exe, "-c", "import sys; print(sys.version.split()[0])"],
                             capture_output=True, text=True, timeout=120)
        if out.returncode != 0:
            return None
        return out.stdout.strip() or None
    except Exception:
        return None


def _python_runtime_args():
    return SimpleNamespace(
        python_version=PYTHON_FULL_VERSION,
        release=STANDALONE_RELEASE,
        download_base=None,
        timeout=900,
        quiet=False,
        index_url=os.environ.get("WEBSQL_PIP_INDEX_URL", ""),
    )


def _prepare_downloaded_python():
    """下载（或复用缓存）当前平台的独立 Python 运行时并安装依赖，返回缓存目录。"""
    cache_dir = os.path.join(toolchain_root(), "python-{}".format(PYTHON_FULL_VERSION))
    args = _python_runtime_args()
    exe = runtime_executable(cache_dir)
    version = probe_runtime(exe, 120) if os.path.isfile(exe) else ""
    if version != PYTHON_FULL_VERSION:
        print(f"\n[Python] 自动下载独立运行时 Python {PYTHON_FULL_VERSION} ...")
        try:
            exe, version = install_managed_runtime(
                os.path.dirname(cache_dir), cache_dir, args)
        except (BootstrapError, Exception) as exc:
            print(f"[WARN] 自动下载 Python 运行时失败: {exc}")
            return None
    print(f"[Python] 使用缓存运行时: {cache_dir} (Python {version})")

    try:
        missing = missing_modules(exe, 120)
        if missing:
            print("[Python] 为捆绑运行时安装依赖: {}".format(" ".join(missing)))
            install_dependencies(exe, args)
            missing = missing_modules(exe, 120)
        if missing:
            print(f"[WARN] 捆绑运行时依赖仍缺失: {', '.join(missing)}")
            return None
    except Exception as exc:
        print(f"[WARN] 捆绑运行时依赖安装失败: {exc}")
        return None
    return cache_dir


def _build_from_embeddable():
    """从本地 embeddable zip 构建捆绑运行时（解压 + _pth + 交叉安装依赖）。"""
    print(f"\n[Python] 从 embeddable 包构建捆绑运行时 ({EMBEDDABLE_ZIP})...")

    with zipfile.ZipFile(EMBEDDABLE_ZIP) as z:
        z.extractall(BUNDLE_PYTHON_DIR)
    if not os.path.isfile(os.path.join(BUNDLE_PYTHON_DIR, "python.exe")):
        print("[FAIL] embeddable 包缺少 python.exe")
        return False

    pth_files = glob.glob(os.path.join(BUNDLE_PYTHON_DIR, "python3*._pth"))
    if not pth_files:
        print("[FAIL] embeddable 包缺少 ._pth 文件")
        return False
    pth = pth_files[0]
    with open(pth, "r", encoding="utf-8") as f:
        content = f.read()
    if "#import site" in content:
        content = content.replace("#import site", "import site")
        with open(pth, "w", encoding="utf-8") as f:
            f.write(content)

    dst_sp = os.path.join(BUNDLE_PYTHON_DIR, "Lib", "site-packages")
    os.makedirs(dst_sp, exist_ok=True)
    cross = (EMBEDDABLE_PLATFORM, EMBEDDABLE_PY_VERSION, EMBEDDABLE_ABI)
    if not _install_deps_via_pip(dst_sp, cross=cross):
        return False
    return _verify_bundled_python()


def _build_from_download():
    """自动下载官方独立运行时到缓存，复制并校验为捆绑运行时。"""
    cache_dir = _prepare_downloaded_python()
    if not cache_dir:
        return False
    if os.path.isdir(BUNDLE_PYTHON_DIR):
        shutil.rmtree(BUNDLE_PYTHON_DIR, ignore_errors=True)
    print(f"[Python] 复制独立运行时到打包暂存目录: {BUNDLE_PYTHON_DIR}")
    try:
        shutil.copytree(cache_dir, BUNDLE_PYTHON_DIR, symlinks=True)
    except OSError as exc:
        print(f"[FAIL] 复制 Python 运行时失败: {exc}")
        return False
    return _verify_bundled_python()


def _build_from_local():
    """回退路径：本机 Python 精简复制 + 合并本机 site-packages。"""
    src = find_local_python_root()
    if not src:
        print("[FAIL] 未找到本机 Python 安装目录，无法捆绑运行时")
        return False

    print(f"\n[Python] 收集捆绑运行时 (回退路径，来源: {src})...")
    exclude = set(PYTHON_EXCLUDE_DIRS)
    exclude.add("site-packages")
    _copy_tree_filtered(src, BUNDLE_PYTHON_DIR, exclude)

    dst_sp = os.path.join(BUNDLE_PYTHON_DIR, "Lib", "site-packages")
    os.makedirs(dst_sp, exist_ok=True)
    if not _install_deps_via_pip(dst_sp):
        print("[WARN] pip 安装依赖失败，回退复制本机 site-packages（体积较大）")
        _copy_tree_filtered(os.path.join(src, "Lib", "site-packages"),
                            dst_sp, {"pip", "setuptools", "pkg_resources"})
        user_sp = find_user_site_packages()
        if user_sp:
            _copy_tree_filtered(user_sp, dst_sp, USER_SITE_EXCLUDE)
    return _verify_bundled_python(expected_version=None)


def collect_python_runtime(allow_local_fallback=False):
    """收集捆绑 Python 运行时到 dist-pack/python/。

    优先级：
      1. 已存在的缓存目录（版本匹配时复用）；
      2. 本地官方 embeddable 包（scripts/python-3.15.2-embed-amd64.zip，存在才用）；
      3. 自动下载 python-build-standalone 独立运行时并安装依赖（可用 WEBSQL_PYTHON_MIRROR）；
      4. 仅在 allow_local_fallback=True 时回退复制本机 Python。
    """
    if os.path.isdir(BUNDLE_PYTHON_DIR):
        cached = _probe_python_version()
        if cached == EMBEDDABLE_PY_FULL_VERSION:
            print(f"[Python] 复用已有捆绑运行时: {BUNDLE_PYTHON_DIR} (Python {cached})")
            return True
        print(f"[WARN] 已有捆绑运行时版本不符（期望 {EMBEDDABLE_PY_FULL_VERSION}，"
              f"实际 {cached or '不可执行'}），删除后重新构建")
        shutil.rmtree(BUNDLE_PYTHON_DIR, ignore_errors=True)

    # 本地 embeddable 包优先（Windows 离线快速路径）
    if os.path.isfile(EMBEDDABLE_ZIP):
        if _build_from_embeddable():
            return True
        shutil.rmtree(BUNDLE_PYTHON_DIR, ignore_errors=True)
        print("[WARN] 本地 embeddable 构建失败，尝试自动下载独立运行时 ...")

    if _build_from_download():
        return True
    shutil.rmtree(BUNDLE_PYTHON_DIR, ignore_errors=True)

    if allow_local_fallback:
        print(f"[WARN] 自动下载失败，回退本机 Python 复制"
              f"（实际 {sys.version.split()[0]}，与预期 {EMBEDDABLE_PY_FULL_VERSION} 不一致）")
        return _build_from_local()

    print("[FAIL] 捆绑 Python 运行时不可用（本地 embeddable 不存在且自动下载/依赖安装失败）")
    print("  可设置 WEBSQL_PYTHON_MIRROR 指向可用镜像后重试，或接受不捆绑 Python（Go 基础版导出可用）")
    return False


def _verify_bundled_python(expected_version=EMBEDDABLE_PY_FULL_VERSION):
    """验证捆绑运行时可用性（版本 + 全部导出依赖 import）。"""
    exe = runtime_executable(BUNDLE_PYTHON_DIR)
    if not os.path.isfile(exe):
        print(f"[FAIL] 捆绑运行时缺少可执行文件: {exe}")
        return False
    try:
        version = _probe_python_version(exe)
        if not version:
            print("[FAIL] 捆绑运行时无法执行")
            shutil.rmtree(BUNDLE_PYTHON_DIR, ignore_errors=True)
            return False
        if expected_version and version != expected_version:
            print(f"[FAIL] 捆绑运行时版本不符（期望 {expected_version}，实际 {version}）")
            shutil.rmtree(BUNDLE_PYTHON_DIR, ignore_errors=True)
            return False
        missing = []
        for mod in BUNDLE_REQUIRED_MODULES:
            r = subprocess.run([exe, "-c", f"import {mod}"],
                               capture_output=True, timeout=120)
            if r.returncode != 0:
                missing.append(mod)
        if missing:
            print(f"[WARN] 捆绑运行时缺少依赖 {missing}，将不打包 python/")
            shutil.rmtree(BUNDLE_PYTHON_DIR, ignore_errors=True)
            return False
        size_mb = _dir_size_mb(BUNDLE_PYTHON_DIR)
        print(f"[OK] 捆绑运行时可用 (Python {version}, {size_mb:.1f} MB, 依赖完整)")
        return True
    except Exception as e:
        print(f"[FAIL] 捆绑运行时验证失败: {e}")
        shutil.rmtree(BUNDLE_PYTHON_DIR, ignore_errors=True)
        return False


def _install_deps_via_pip(dst_sp, cross=None):
    """用 pip 安装导出渲染依赖闭包到指定目录。

    cross: (platform, python_version, abi) 元组——embeddable 无 pip 且目标
    解释器与打包机不同（如 cp315 vs cp313），用 pip 交叉安装参数拉取
    目标 ABI 的 wheel；None 表示按当前解释器安装。
    """
    print(f"[Python] pip 安装依赖: {' '.join(BUNDLE_PIP_DEPS)}")
    cmd = [sys.executable, "-m", "pip", "install", "--target", dst_sp,
           "--no-compile", "--disable-pip-version-check"]
    if cross:
        platform_tag, pyver, abi = cross
        cmd += ["--platform", platform_tag, "--python-version", pyver,
                "--implementation", "cp", "--abi", abi,
                "--only-binary=:all:"]
    cmd += BUNDLE_PIP_DEPS
    try:
        r = subprocess.run(cmd, capture_output=True, text=True, timeout=600)
        if r.returncode != 0:
            print(f"  pip 安装失败 (exit={r.returncode})")
            tail = (r.stderr or r.stdout or "").strip()[-1500:]
            if tail:
                print(f"  pip 输出尾部: {tail}")
            return False
        return True
    except Exception as e:
        print(f"  pip 执行失败: {e}")
        return False


def _dir_size_mb(path):
    total = 0
    for root, _, files in os.walk(path):
        for f in files:
            try:
                total += os.path.getsize(os.path.join(root, f))
            except OSError:
                pass
    return total / 1024 / 1024


def cleanup_python_bundle():
    """打包完成后清理 dist-pack/python/ 暂存目录。"""
    if os.path.isdir(BUNDLE_PYTHON_DIR):
        shutil.rmtree(BUNDLE_PYTHON_DIR, ignore_errors=True)
        print(f"[Cleanup] 已清理捆绑运行时暂存目录: {BUNDLE_PYTHON_DIR}")


def create_desktop_zip(binary_path, platform_key, include_python=True):
    """将桌面版二进制 + skills + 捆绑 Python 打包为独立可发行 zip。"""
    cfg = DESKTOP_PLATFORMS[platform_key]
    ext = cfg["ext"]
    zip_name = f"websql-desktop-{platform_key}.zip"
    zip_path = os.path.join(DIST_PACK_DIR, zip_name)
    os.makedirs(DIST_PACK_DIR, exist_ok=True)

    has_python = include_python and os.path.isdir(BUNDLE_PYTHON_DIR)
    has_skills = os.path.isdir(SKILLS_DIR)

    with zipfile.ZipFile(zip_path, "w", zipfile.ZIP_DEFLATED) as zipf:
        zipf.write(binary_path, f"WebSQL{ext}")

        if has_skills:
            for root, dirs, files in os.walk(SKILLS_DIR):
                dirs[:] = [d for d in dirs if d != "__pycache__"]
                for f in files:
                    full = os.path.join(root, f)
                    rel = os.path.relpath(full, PROJECT_ROOT).replace(os.sep, "/")
                    zipf.write(full, rel, compress_type=_zip_compress(full))

        if has_python:
            for root, dirs, files in os.walk(BUNDLE_PYTHON_DIR):
                dirs[:] = [d for d in dirs if d != "__pycache__"]
                for f in files:
                    full = os.path.join(root, f)
                    rel = "python/" + os.path.relpath(full, BUNDLE_PYTHON_DIR).replace(os.sep, "/")
                    zipf.write(full, rel, compress_type=_zip_compress(full))

    zip_size = os.path.getsize(zip_path)
    parts = ["WebSQL 可执行文件"]
    if has_skills:
        parts.append("skills")
    if has_python:
        parts.append("捆绑 Python")
    else:
        parts.append("无捆绑 Python（导出将降级 Go 基础版）")
    print(f"[OK] {zip_name} ({zip_size / 1024 / 1024:.2f} MB, 含: {' + '.join(parts)})")
    return zip_path


def ask_bundle_python():
    """交互式询问桌面版是否捆绑 Python 运行时（默认否）。"""
    if is_non_interactive():
        return env_bool("WEBSQL_BUILD_DESKTOP_PYTHON", False)
    prompt = ("[Python] 是否打包捆绑 Python 运行时"
              "（Skill 导出开箱即用，体积增加数百 MB）? [y/N]: ")
    try:
        answer = input(prompt)
    except EOFError:
        print("  -> 非交互环境，默认不打包 Python 运行时")
        return False
    return answer.strip().lower() in ("y", "yes")


def ask_desktop_use_wails():
    """交互式询问桌面版构建方式（直接 go build 或 wails3 build）。"""
    if is_non_interactive():
        return env_bool("WEBSQL_BUILD_DESKTOP_WAILS", False)
    print("\n桌面版构建方式:")
    print("  1. go build（推荐，无需 wails3 CLI）")
    print("  2. wails3 build（需要 wails3 CLI，缺失时自动安装）")
    while True:
        try:
            choice = input("请输入选项 [1-2] (默认 1): ").strip() or "1"
        except EOFError:
            return False
        if choice == "1":
            return False
        if choice == "2":
            return True
        print("  无效输入，请重试")


def build_desktop_package(platform_key, skip_frontend, use_wails, include_python=False,
                          allow_local_python=False):
    """构建并打包桌面版（Wails v3，当前平台）。"""
    cfg = DESKTOP_PLATFORMS[platform_key]

    if not skip_frontend:
        copy_frontend_to_embed()
    else:
        print("[Build] 跳过前端构建")
        if not os.path.isdir(EMBED_STATIC_DIR) or \
                len([f for f in os.listdir(EMBED_STATIC_DIR) if f != ".gitkeep"]) == 0:
            print("[FAIL] 跳过前端构建但嵌入目录为空，请先运行完整构建")
            sys.exit(1)

    if cfg["syso"]:
        copy_syso_to_desktop()
    copy_migrations_to_desktop()

    if include_python:
        if not collect_python_runtime(allow_local_fallback=allow_local_python):
            print("[WARN] 捆绑 Python 不可用，zip 将不含 python/（导出自动降级 Go 基础版）")
            include_python = False
    else:
        print("[Python] 不打包捆绑 Python 运行时，导出将使用系统 Python 或降级 Go 基础版")

    try:
        if use_wails:
            ensure_wails3()
            print("\n[Build] 调用 wails3 build 完成完整构建与打包...")
            run(f"{WAILS3_CLI} build", cwd=PROJECT_ROOT)
            bin_dir = os.path.join(PROJECT_ROOT, "build", "bin")
            binary_path = None
            if os.path.isdir(bin_dir):
                for name in os.listdir(bin_dir):
                    if os.path.isfile(os.path.join(bin_dir, name)) and not name.endswith(".zip"):
                        binary_path = os.path.join(bin_dir, name)
                        break
            if not binary_path:
                print("[FAIL] wails3 build 完成后未找到桌面版可执行文件")
                sys.exit(1)
            create_desktop_zip(binary_path, platform_key, include_python=include_python)
        else:
            binary_path = build_desktop_go(platform_key)
            print("\n[Build] 打包桌面版 zip ...")
            create_desktop_zip(binary_path, platform_key, include_python=include_python)
    finally:
        cleanup_python_bundle()


# ══════════════════════════════════════════════════════════════════
# 主流程
# ══════════════════════════════════════════════════════════════════

def _parse_python_mode_env():
    value = env_text("WEBSQL_BUILD_PYTHON_MODE", "").lower()
    if value in (PYTHON_MODE_BUNDLE, PYTHON_MODE_EXTERNAL):
        return value
    return PYTHON_MODE_ASK


def build_web_targets(targets, include_skills, python_mode, skip_frontend, skip_db, skip_build):
    """执行 Web 版打包，返回产物路径列表。"""
    print("\n[Web] 开始打包 Web 版...")
    if skip_frontend:
        print("\n[1/4] 跳过前端构建")
        if not os.path.isdir(DIST_DIR):
            print(f"  [FAIL] 未找到前端构建产物 {DIST_DIR}，请先构建前端")
            sys.exit(1)
    else:
        print("\n[1/4] 前端已构建")

    db_path = None
    tmp_dir = None
    try:
        if not skip_db:
            db_path, tmp_dir = create_fresh_db()
        else:
            print("\n[2/4] 跳过全新数据库创建")

        os.makedirs(DIST_PACK_DIR, exist_ok=True)

        bundle_ready = False
        if python_mode == PYTHON_MODE_BUNDLE:
            supported = python_bundle_targets(targets)
            if not supported:
                print("[Python] 目标平台不包含 windows-amd64，内置模式不可用，"
                      "全部目标改用外置自动下载模式")
                python_mode = PYTHON_MODE_EXTERNAL
            else:
                unsupported = [key for key in targets if key not in supported]
                if unsupported:
                    print("[Python] 内置模式当前仅支持 windows-amd64，"
                          f"{', '.join(unsupported)} 将使用外置自动下载模式")
                # 非 Windows 宿主机且缺少本地 embeddable 包时，自动下载得到的是当前平台
                # 运行时，不能打进 Windows 发行包，因此退化为外置模式。
                if os.name != "nt" and not os.path.isfile(EMBEDDABLE_ZIP):
                    print("[Python] 非 Windows 宿主机且缺少本地 embeddable 包，"
                          "内置模式改用外置自动下载模式")
                    python_mode = PYTHON_MODE_EXTERNAL
                else:
                    if collect_python_runtime():
                        bundle_ready = True
                    else:
                        print("[WARN] 内置 Python 运行时构建失败，全部目标改用外置自动下载模式")
                        python_mode = PYTHON_MODE_EXTERNAL

        print("\n[3/4] 交叉编译 Go 二进制...")
        packages = []
        for platform_key in targets:
            cfg = PLATFORMS[platform_key]

            if skip_build:
                binary_path = os.path.join(PROJECT_ROOT, APP_NAME + cfg["ext"])
                if not os.path.isfile(binary_path):
                    print(f"  [FAIL] 未找到已有二进制: {binary_path}")
                    sys.exit(1)
                print(f"  使用已有二进制: {APP_NAME + cfg['ext']}")
            else:
                binary_path = compile_go(platform_key)

            print(f"\n[4/4] 打包 {platform_key} ...")
            zip_path = create_package(
                platform_key, binary_path, db_path,
                include_skills=include_skills,
                python_mode=platform_python_mode(platform_key, python_mode, bundle_ready))
            packages.append(zip_path)

            if not skip_build and os.path.isfile(binary_path):
                os.remove(binary_path)
        return packages
    finally:
        cleanup_fresh_db(tmp_dir)
        if os.path.isdir(BUNDLE_PYTHON_DIR):
            cleanup_python_bundle()


def main():
    _configure_stdout()
    if len(sys.argv) > 1:
        print("[FAIL] 本脚本为交互式构建，不接受命令行参数。")
        print("       请直接运行: python scripts/build_release.py")
        sys.exit(1)

    global VERSION, CONFIG_FILE
    env_version = env_text("WEBSQL_BUILD_VERSION")
    if env_version:
        VERSION = env_version
    env_config = env_text("WEBSQL_BUILD_CONFIG")
    if env_config:
        CONFIG_FILE = os.path.abspath(env_config)
        if not os.path.isfile(CONFIG_FILE):
            print(f"[FAIL] 指定的配置文件不存在: {CONFIG_FILE}")
            sys.exit(1)

    print()
    print("=" * 55)
    print("  WebSQL 一体化打包脚本（Web 版 + 桌面版）")
    print(f"  Version: {VERSION}")
    print("  提示: 直接运行本脚本即可，无需命令行参数")
    print("=" * 55)

    targets_mode = select_build_targets()
    need_web = "web" in targets_mode
    need_desktop = "desktop" in targets_mode

    # 自动准备 Go / Node.js（缺失或版本不足时下载并解压到用户级缓存）
    print()
    try:
        ensure_build_toolchains(PROJECT_ROOT)
    except ToolchainError as exc:
        print(f"[FAIL] {exc}")
        sys.exit(1)
    ensure_go_sum()

    web_targets = []
    include_skills = True
    python_mode = PYTHON_MODE_EXTERNAL
    if need_web:
        web_targets = select_platforms()
        print(f"  目标平台: {', '.join(web_targets)}")
        if is_non_interactive():
            include_skills = env_bool("WEBSQL_BUILD_INCLUDE_SKILLS", True)
        else:
            include_skills = ask_include_skills()
        requested_mode = _parse_python_mode_env()
        if is_non_interactive() and requested_mode == PYTHON_MODE_ASK:
            python_mode = PYTHON_MODE_EXTERNAL
        else:
            python_mode = resolve_python_mode(requested_mode)
        print(f"[Python] Python 运行时打包模式: {python_mode}")

    desktop_platform = ""
    desktop_include_python = False
    desktop_use_wails = False
    allow_local_python = env_bool("WEBSQL_ALLOW_LOCAL_PYTHON", False)
    if need_desktop:
        desktop_platform = detect_current_platform()
        if desktop_platform not in DESKTOP_PLATFORMS:
            print(f"[FAIL] 桌面版不支持当前平台: {desktop_platform}")
            print("  支持平台: Windows (amd64)、macOS (amd64/arm64)、Linux (amd64)")
            sys.exit(1)
        print(f"\n[Desktop] 桌面版目标平台: {desktop_platform}（Wails 依赖 CGO，仅支持当前平台构建）")
        desktop_include_python = ask_bundle_python()
        desktop_use_wails = ask_desktop_use_wails()

    if is_non_interactive():
        skip_frontend = env_bool("WEBSQL_BUILD_SKIP_FRONTEND", False)
    else:
        skip_frontend = ask_yes_no("\n是否跳过前端构建（复用 web-src/dist 已有产物）?", default=False)

    skip_db = env_bool("WEBSQL_BUILD_SKIP_DB", False)
    skip_build = env_bool("WEBSQL_BUILD_SKIP_BUILD", False)

    if not skip_frontend:
        build_frontend()
    else:
        print("\n[1/4] 跳过前端构建")

    generate_agents_md_embed()

    packages = []
    if need_web:
        packages.extend(build_web_targets(
            web_targets, include_skills, python_mode,
            skip_frontend, skip_db, skip_build))
    if need_desktop:
        build_desktop_package(
            desktop_platform,
            skip_frontend=skip_frontend,
            use_wails=desktop_use_wails,
            include_python=desktop_include_python,
            allow_local_python=allow_local_python,
        )
        zip_name = f"websql-desktop-{desktop_platform}.zip"
        desktop_zip = os.path.join(DIST_PACK_DIR, zip_name)
        if os.path.isfile(desktop_zip):
            packages.append(desktop_zip)

    print("\n" + "=" * 55)
    print("  打包完成! 发行包列表:")
    print("=" * 55)
    for zp in packages:
        if not os.path.isfile(zp):
            continue
        size_mb = os.path.getsize(zp) / 1024 / 1024
        print(f"    {os.path.basename(zp):40s} {size_mb:6.1f} MB")
        if zp.endswith(".zip") and os.path.basename(zp).startswith("websql-web-"):
            print("      说明: 包内 PYTHON-RUNTIME.md 标注了 Python 运行时模式与注意事项")
    print(f"\n  输出目录: {DIST_PACK_DIR}")
    print()


if __name__ == "__main__":
    main()
