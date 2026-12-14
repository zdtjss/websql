#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""WebSQL 交互式构建脚本：前端、后端、Docker 镜像与 MySQL 管理库。

流程：
  1. 在本机执行 npm run build，并交叉编译 Linux/amd64 后端；
  2. 将 Linux 后端编译为根目录 WebSql，把 web-src/dist 同步到 static/，
     再使用项目根目录作为 Docker 构建上下文制作镜像；
  3. 可选创建 MySQL 管理库与专用账号、导入 migrations/full/mysql_full.sql；
  4. 可选生成 config.docker.json（已加入 .gitignore），供 Docker 构建使用；
  5. 可选删除并重建容器，通过 /api/healthCheck 检查启动状态。

所有配置项集中在文件顶部的配置区，按需修改后运行；运行时只按 y/n 确认步骤，
直接回车采用方括号中的默认值。

用法：
  python build.py
"""

import base64
import json
import os
import re
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime
from pathlib import Path
from typing import List, Optional, Sequence, Tuple

ROOT = Path(__file__).resolve().parent
WEB_DIR = ROOT / "web-src"
WEB_DIST = WEB_DIR / "dist"
AGENTS_MD = ROOT / "AGENTS.md"
EMBEDDED_AGENTS_MD = ROOT / "internal" / "ai" / "agent" / "_embedded_agents.md"
CONFIG_FILE = ROOT / "config.json"
DOCKER_CONFIG_FILE = ROOT / "config.docker.json"
MYSQL_FULL_SQL = ROOT / "migrations" / "full" / "mysql_full.sql"
BACKEND_BINARY = ROOT / "WebSql"
STATIC_DIR = ROOT / "static"
EFFECTIVE_DOCKER_CONFIG = ROOT / ".docker-config.json"

# ------------------------------ 配置区（按需修改） ------------------------------
# 镜像与容器
IMAGE_NAME = "websql:latest"
CONTAINER_NAME = "websql"
CONTAINER_PORT = 80   # 容器内 HTTP 端口
HOST_PORT = 8080      # 宿主机映射端口

# MySQL 管理库（建库初始化、config.docker.json 生成与 Docker 配置改写共用）
MYSQL_HOST = "192.168.56.105"
MYSQL_PORT = 3306
MYSQL_ADMIN_USER = "root"
MYSQL_ADMIN_PASSWORD = "Nway123"  # 管理员密码，按实际环境填写
MYSQL_DB_NAME = "websql"
MYSQL_APP_USER = "websql"
MYSQL_APP_PASSWORD = "WebSQL@123456"
# 容器内访问 MySQL 的地址；留空时按 MYSQL_HOST 自动推导
DOCKER_MYSQL_HOST = ""

HEALTH_TIMEOUT_SECONDS = 180
HEALTH_INTERVAL_SECONDS = 3
IDENTIFIER_RE = re.compile(r"^[A-Za-z0-9_]+$")


def log(message: str) -> None:
    print("\n[build] " + message, flush=True)


def warn(message: str) -> None:
    print("[build][警告] " + message, flush=True)


def confirm(prompt: str, default: bool) -> bool:
    hint = "[Y/n]" if default else "[y/N]"
    while True:
        try:
            answer = input("{} {}: ".format(prompt, hint)).strip().lower()
        except EOFError:
            return default
        if not answer:
            return default
        if answer in ("y", "yes", "是"):
            return True
        if answer in ("n", "no", "否"):
            return False
        print("请输入 y 或 n")


def find_tool(name: str) -> str:
    path = shutil.which(name)
    if not path:
        sys.exit("[build] 未找到命令 {}，请先安装并加入 PATH".format(name))
    return path


def run(command: Sequence[str], cwd: Path, env: Optional[dict] = None) -> None:
    log("执行：{}  (cwd={})".format(" ".join(str(part) for part in command), cwd))
    merged_env = dict(os.environ)
    if env:
        merged_env.update(env)
    try:
        subprocess.run(list(command), cwd=str(cwd), check=True, env=merged_env)
    except FileNotFoundError:
        sys.exit("[build] 无法执行：{}".format(command[0]))
    except subprocess.CalledProcessError as exc:
        sys.exit("[build] 命令执行失败（exit={}）：{}".format(
            exc.returncode, " ".join(str(part) for part in command)))


def validate_identifier(value: str, label: str) -> str:
    if not IDENTIFIER_RE.fullmatch(value):
        sys.exit("[build] {} 只能包含字母、数字和下划线：{}".format(label, value))
    return value


def sql_literal(value: str) -> str:
    # 同时处理反斜杠，避免 MySQL 默认转义模式下改写密码或绕过引号闭合。
    escaped = value.replace("\\", "\\\\").replace("'", "''")
    return "'" + escaped + "'"


def build_frontend() -> None:
    npm = find_tool("npm")
    if not (WEB_DIR / "node_modules").is_dir():
        log("未发现 node_modules，先安装前端依赖")
        install_cmd = [npm, "install", "--no-audit", "--no-fund"]
        run(install_cmd, WEB_DIR)
    run([npm, "run", "build"], WEB_DIR)
    if not (WEB_DIST / "index.html").is_file():
        sys.exit("[build] 前端构建完成但未找到 {}".format(WEB_DIST / "index.html"))


def prepare_agents_md() -> None:
    """与 build_release.py 一致：go:embed 需要 agent 包内的副本。"""
    if AGENTS_MD.is_file():
        shutil.copy2(AGENTS_MD, EMBEDDED_AGENTS_MD)
    elif not EMBEDDED_AGENTS_MD.is_file():
        sys.exit("[build] 缺少 AGENTS.md，且内嵌副本不存在")


def build_backend(version: str, goarch: str) -> None:
    go = find_tool("go")
    prepare_agents_md()
    ldflags = "-s -w -X internal/version.Version={}".format(version)
    env = {
        "CGO_ENABLED": "0",
        "GOOS": "linux",
        "GOARCH": goarch,
    }
    run([go, "build", "-ldflags", ldflags, "-o", str(BACKEND_BINARY), "main.go"],
        ROOT, env=env)
    if not BACKEND_BINARY.is_file():
        sys.exit("[build] 后端编译失败，未找到 {}".format(BACKEND_BINARY))


def sync_directory(source: Path, target: Path) -> None:
    if not source.is_dir():
        sys.exit("[build] 缺少目录：{}".format(source))
    if target.exists():
        shutil.rmtree(target)
    shutil.copytree(source, target)


def validate_aes_key(config: dict, path: Path) -> None:
    if not config.get("isRemote") or config.get("isDesktop") is True:
        return
    key = config.get("security", {}).get("aesKey", "")
    try:
        raw = base64.b64decode(key, validate=True)
    except Exception:
        raw = b""
    if len(raw) not in (16, 24, 32):
        sys.exit("[build] {} 缺少合法的 security.aesKey（base64 编码的 16/24/32 字节密钥）".format(path))


def mysql_dsn(host: str, port: int, database: str, user: str,
              password: str) -> str:
    return ("{}:{}@tcp({}:{})/{}?charset=utf8mb4&parseTime=true"
            "&loc=Asia%2FShanghai").format(user, password, host, port, database)


def stage_config(config_path: Path) -> None:
    if not config_path.is_file():
        sys.exit("[build] 配置文件不存在：{}".format(config_path))
    try:
        config = json.loads(config_path.read_text(encoding="utf-8"))
    except (OSError, ValueError) as exc:
        sys.exit("[build] 无法读取配置 {}：{}".format(config_path, exc))
    validate_aes_key(config, config_path)

    # 管理/配置库默认使用脚本顶部配置的 MySQL/MariaDB；
    # 仅当配置仍是本地 SQLite 占位值时才改写，显式配置的 DSN 保持原样。
    db = config.setdefault("db", {})
    if db.get("type") in ("", "sqlite", "sqlite3") and db.get("dsn") in (
            "", "./nway.sqlite3.db", "nway.sqlite3.db"):
        db_host = DOCKER_MYSQL_HOST or container_db_host(MYSQL_HOST)
        db["type"] = "mysql"
        db["dsn"] = mysql_dsn(db_host, MYSQL_PORT, MYSQL_DB_NAME,
                              MYSQL_APP_USER, MYSQL_APP_PASSWORD)
        log("Docker 配置：管理/配置库使用 MySQL {}:{}/{}".format(
            db_host, MYSQL_PORT, MYSQL_DB_NAME))

    EFFECTIVE_DOCKER_CONFIG.write_text(
        json.dumps(config, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def validate_linux_binary() -> None:
    """提前识别误用 Windows 二进制的情况，避免容器启动时 exec format error。"""
    try:
        with BACKEND_BINARY.open("rb") as handle:
            header = handle.read(20)
    except OSError as exc:
        sys.exit("[build] 无法读取后端二进制 {}：{}".format(BACKEND_BINARY, exc))
    if len(header) < 20 or header[:4] != b"\x7fELF":
        sys.exit("[build] {} 不是 Linux ELF 程序，请重新构建后端".format(BACKEND_BINARY))
    machine = int.from_bytes(header[18:20], "little")
    if machine != 62:
        sys.exit("[build] {} 不是 Linux amd64 程序（e_machine={}），请重新构建后端".format(
            BACKEND_BINARY, machine))


def stage_runtime_files(config_path: Path) -> None:
    if not BACKEND_BINARY.is_file():
        sys.exit("[build] 缺少 Linux 后端二进制：{}（请先构建后端）".format(BACKEND_BINARY))
    validate_linux_binary()

    if (WEB_DIST / "index.html").is_file():
        sync_directory(WEB_DIST, STATIC_DIR)
    elif (STATIC_DIR / "index.html").is_file():
        warn("web-src/dist 不存在，复用已有 static/ 目录")
    else:
        sys.exit("[build] 缺少前端产物：请先构建前端，或准备 static/ 与 web-src/dist/")

    required_paths = [
        ROOT / "skills", ROOT / "migrations", AGENTS_MD,
    ]
    missing = [str(path) for path in required_paths if not path.exists()]
    if missing:
        sys.exit("[build] Docker 构建缺少必需资源：{}".format(", ".join(missing)))
    stage_config(config_path)


def docker_command() -> str:
    return find_tool("docker")


def build_docker_image(image: str, no_cache: bool) -> None:
    docker = docker_command()
    dockerfile = ROOT / "Dockerfile"
    if not dockerfile.is_file():
        sys.exit("[build] 未找到 {}".format(dockerfile))
    command = [docker, "build", "-f", str(dockerfile), "-t", image]
    if no_cache:
        command.append("--no-cache")
    command.append(".")
    run(command, ROOT)


def container_running(docker: str, name: str) -> bool:
    result = subprocess.run(
        [docker, "inspect", "-f", "{{.State.Running}}", name],
        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True,
    )
    return result.returncode == 0 and result.stdout.strip() == "true"


def docker_container_image(docker: str, name: str) -> str:
    result = subprocess.run(
        [docker, "inspect", "-f", "{{.Config.Image}}", name],
        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True,
    )
    return result.stdout.strip().lower() if result.returncode == 0 else ""


class MySQLClient:
    """MySQL 客户端抽象：本机命令或 Docker 中的临时客户端。"""

    def __init__(self, host: str, port: int, user: str, password: str):
        self.host = host
        self.port = port
        self.user = user
        self.password = password
        self.env = dict(os.environ)
        self.env["MYSQL_PWD"] = password
        self.prefix, self.kind = self._resolve_prefix()

    def _resolve_prefix(self) -> Tuple[List[str], str]:
        local = shutil.which("mysql") or shutil.which("mariadb")
        if local:
            return [local], "local"

        docker = shutil.which("docker")
        if not docker:
            sys.exit("[build] 未找到 mysql/mariadb 客户端，也未找到 docker；"
                     "请安装 MySQL 客户端后重试")

        for name in ("mysql", "mariadb"):
            if container_running(docker, name):
                image = docker_container_image(docker, name)
                exe = "mariadb" if "mariadb" in image else "mysql"
                return [docker, "exec", "-i", "-e", "MYSQL_PWD", name, exe], "container"

        sys.exit(
            "[build] 未找到本机 MySQL/MariaDB 客户端，也未检测到运行中的 mysql/mariadb 容器。\n"
            "        请任选其一后重试（脚本不会自动安装或拉取）：\n"
            "        1) 安装客户端：apt install default-mysql-client / brew install mariadb-client；\n"
            "        2) 自行启动 MariaDB 容器（推荐镜像 mariadb:12）：\n"
            "           docker run -d --name mariadb -e MARIADB_ROOT_PASSWORD=<密码> -p 3306:3306 mariadb:12\n"
            "        数据库连接信息也可直接在 config.docker.json 的 db 段指定。")

    def command(self, database: Optional[str] = None,
                batch: bool = False) -> List[str]:
        command = list(self.prefix)
        local_host = self.host
        local_port = self.port

        if self.kind == "container" and self.host in ("127.0.0.1", "localhost") \
                and self.port == 3306:
            # 复用本机 MySQL 容器时走容器内 socket，避免宿主端口映射不一致。
            pass
        else:
            command.extend(["-h", local_host, "-P", str(local_port)])

        command.extend(["-u", self.user, "--default-character-set=utf8mb4",
                         "--connect-timeout=5"])
        if batch:
            command.extend(["--batch", "--skip-column-names"])
        if database:
            command.append(database)
        return command

    def run_sql(self, sql: str = "", sql_file: Optional[Path] = None,
                database: Optional[str] = None, batch: bool = False,
                check: bool = True) -> str:
        if sql_file is not None:
            data = sql_file.read_bytes()
            display = str(sql_file)
        else:
            data = sql.encode("utf-8")
            display = sql.strip().splitlines()[0] if sql.strip() else ""

        command = self.command(database=database, batch=batch)
        log("执行 MySQL：{}{}".format(
            " ".join(command), " < " + display if sql_file is not None else ""))
        try:
            result = subprocess.run(
                command, input=data, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                env=self.env, cwd=str(ROOT),
            )
        except FileNotFoundError:
            sys.exit("[build] 无法执行 MySQL 客户端：{}".format(command[0]))

        stdout = result.stdout.decode("utf-8", errors="replace")
        stderr = result.stderr.decode("utf-8", errors="replace")
        if result.returncode != 0:
            if not check:
                return stdout
            print(stderr.strip(), file=sys.stderr)
            sys.exit("[build] MySQL 执行失败（exit={}）：{}".format(
                result.returncode, display[:200]))
        if stderr.strip():
            # mysql 客户端的 warning 不应中断构建，但保留可见性。
            print(stderr.strip(), file=sys.stderr)
        return stdout

    def can_connect(self) -> bool:
        command = self.command(batch=True) + ["-e", "SELECT 1"]
        result = subprocess.run(
            command, input=b"", stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
            env=self.env, cwd=str(ROOT),
        )
        return result.returncode == 0


def init_mysql_database() -> dict:
    log("创建/初始化 MySQL 管理库")
    host = MYSQL_HOST
    port = MYSQL_PORT
    db_name = validate_identifier(MYSQL_DB_NAME, "数据库名")
    app_user = validate_identifier(MYSQL_APP_USER, "账号")
    app_password = MYSQL_APP_PASSWORD
    if "/" in app_password:
        # go-sql-driver 的 DSN 不反转义密码中的 '/'，它会被当作网络/库名分隔符。
        sys.exit("[build] 为避免 Go DSN 解析歧义，专用账号密码不能包含 '/'")

    admin = MySQLClient(host, port, MYSQL_ADMIN_USER, MYSQL_ADMIN_PASSWORD)
    if not admin.can_connect():
        sys.exit("[build] 无法连接 MySQL {}:{}，请检查脚本顶部配置区的地址、端口、账号和密码".format(
            host, port))
    log("MySQL 管理员连接成功")

    reset = confirm(
        "如果管理库已有业务表，是否 DROP 并重建（清空全部数据，不可恢复）", default=False)

    create_sql = (
        "CREATE DATABASE IF NOT EXISTS `{db}` DEFAULT CHARACTER SET utf8mb4 "
        "COLLATE utf8mb4_general_ci;\n"
        "CREATE USER IF NOT EXISTS '{user}'@'%' IDENTIFIED BY {password};\n"
        "ALTER USER '{user}'@'%' IDENTIFIED BY {password};\n"
        "GRANT ALL PRIVILEGES ON `{db}`.* TO '{user}'@'%';\n"
        "FLUSH PRIVILEGES;\n"
    ).format(db=db_name, user=app_user, password=sql_literal(app_password))
    admin.run_sql(create_sql)

    table_count_sql = (
        "SELECT COUNT(*) FROM information_schema.tables "
        "WHERE table_schema = {db} AND table_name IN ('t_conn', 't_user');"
    ).format(db=sql_literal(db_name))
    output = admin.run_sql(table_count_sql, batch=True).strip()
    try:
        existing_tables = int(output.splitlines()[-1]) if output else 0
    except ValueError:
        existing_tables = 1  # 无法判定时按已有库处理，绝不贸然重放/清库

    if existing_tables and not reset:
        warn("检测到 {} 中已有业务表，跳过全量 SQL 导入，保留现有数据".format(db_name))
        log("如需重建，请重新运行并在检测到已有库时选择 y")
    else:
        if existing_tables and reset:
            log("开始 DROP 并重建数据库 {}".format(db_name))
            admin.run_sql("DROP DATABASE IF EXISTS `{}`;".format(db_name))
            admin.run_sql(
                "CREATE DATABASE `{}` DEFAULT CHARACTER SET utf8mb4 "
                "COLLATE utf8mb4_general_ci;".format(db_name))
            admin.run_sql(
                "GRANT ALL PRIVILEGES ON `{db}`.* TO '{user}'@'%';\n"
                "FLUSH PRIVILEGES;".format(db=db_name, user=app_user))

        if not MYSQL_FULL_SQL.is_file():
            sys.exit("[build] 未找到 MySQL 全量脚本：{}".format(MYSQL_FULL_SQL))
        log("导入全量脚本：{}".format(MYSQL_FULL_SQL))
        admin.run_sql(sql_file=MYSQL_FULL_SQL, database=db_name)
        log("MySQL 管理库初始化完成")

    # 用专用账号验证一次，确保后续 WebSQL 配置可连接。
    app_client = MySQLClient(host, port, app_user, app_password)
    if not app_client.can_connect():
        sys.exit("[build] 专用账号 {} 连接验证失败".format(app_user))
    log("专用账号连接验证成功")

    return {
        "host": host,
        "port": port,
        "database": db_name,
        "user": app_user,
        "password": app_password,
    }


def container_db_host(host: str) -> str:
    """容器内访问宿主机 MySQL 的地址；Linux 由 --add-host host-gateway 支撑。"""
    if host not in ("127.0.0.1", "localhost"):
        return host
    return "host.docker.internal"


def generate_docker_config(db_info: dict) -> Path:
    if not CONFIG_FILE.is_file():
        sys.exit("[build] 缺少基础配置 {}".format(CONFIG_FILE))
    try:
        config = json.loads(CONFIG_FILE.read_text(encoding="utf-8"))
    except (OSError, ValueError) as exc:
        sys.exit("[build] 无法解析 {}：{}".format(CONFIG_FILE, exc))

    security = config.setdefault("security", {})
    try:
        key_len = len(base64.b64decode(security.get("aesKey", ""), validate=True))
    except Exception:
        key_len = 0
    if key_len not in (16, 24, 32):
        security["aesKey"] = base64.b64encode(os.urandom(32)).decode("ascii")
        warn("原配置缺少合法 aesKey，已生成新密钥；请妥善保留，否则已加密的连接密码无法解密")

    db_host = DOCKER_MYSQL_HOST or container_db_host(db_info["host"])
    dsn = mysql_dsn(db_host, db_info["port"], db_info["database"],
                    db_info["user"], db_info["password"])
    config["isRemote"] = True
    db_config = config.setdefault("db", {})
    db_config.update({
        "type": "mysql",
        "dsn": dsn,
        "maxOpenConns": db_config.get("maxOpenConns", 20),
        "maxIdleConns": db_config.get("maxIdleConns", 10),
    })

    DOCKER_CONFIG_FILE.write_text(
        json.dumps(config, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    log("已生成 {}（含数据库密码，请勿提交到 Git）".format(DOCKER_CONFIG_FILE.name))
    return DOCKER_CONFIG_FILE


def wait_until_healthy(docker: str, port: int) -> bool:
    url = "http://127.0.0.1:{}/api/healthCheck".format(port)
    deadline = time.monotonic() + HEALTH_TIMEOUT_SECONDS
    while time.monotonic() < deadline:
        if not container_running(docker, CONTAINER_NAME):
            return False
        try:
            with urllib.request.urlopen(url, timeout=5) as response:
                payload = json.loads(response.read().decode("utf-8"))
            data = payload.get("data", {})
            if payload.get("code") == 200 and data.get("status") == "ok":
                return True
        except (urllib.error.URLError, ValueError, TimeoutError, OSError):
            pass
        time.sleep(HEALTH_INTERVAL_SECONDS)
    return False


def print_container_logs(docker: str, tail: int = 80) -> None:
    result = subprocess.run(
        [docker, "logs", "--tail", str(tail), CONTAINER_NAME],
        stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
        text=True, encoding="utf-8", errors="replace",
    )
    if result.returncode == 0 and result.stdout.strip():
        log("容器最近 {} 行日志：\n{}".format(tail, result.stdout.rstrip()))


def restart_container(image: str, host_port: int) -> None:
    docker = docker_command()
    exists = subprocess.run(
        [docker, "inspect", CONTAINER_NAME],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    ).returncode == 0
    if exists:
        log("删除已有容器 {}".format(CONTAINER_NAME))
        run([docker, "rm", "-f", CONTAINER_NAME], ROOT)

    command = [
        docker, "run", "-d", "--name", CONTAINER_NAME,
        "--restart", "unless-stopped",
        "-p", "{}:{}".format(host_port, CONTAINER_PORT),
        "-v", "websql-data:/app/data",
        "-v", "websql-exports:/app/exports",
        "-v", "websql-logs:/app/logs",
    ]
    if sys.platform.startswith("linux"):
        command.extend(["--add-host", "host.docker.internal:host-gateway"])
    command.append(image)
    run(command, ROOT)

    if wait_until_healthy(docker, host_port):
        log("服务启动成功：http://127.0.0.1:{}".format(host_port))
        return

    print_container_logs(docker)
    sys.exit("[build] 容器未在 {} 秒内通过健康检查，容器已保留；"
             "请执行 docker logs {} 查看".format(HEALTH_TIMEOUT_SECONDS, CONTAINER_NAME))


def main() -> None:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")

    print("=" * 60)
    print("  WebSQL 构建脚本（本机编译 + Docker 打包 + MySQL 管理库）")
    print("  项目目录：{}".format(ROOT))
    print("  镜像：{}  容器：{}  宿主机端口：{}".format(
        IMAGE_NAME, CONTAINER_NAME, HOST_PORT))
    print("=" * 60)

    build_fe = confirm("是否在本机构建前端", default=True)
    build_be = confirm("是否在本机交叉编译 Linux 后端", default=True)
    build_docker = confirm("是否构建 Docker 镜像", default=True)

    # 提前检查复用产物，避免完成危险的数据库重建后才发现 Docker 无法组装。
    if build_docker:
        if not build_be and not BACKEND_BINARY.is_file():
            sys.exit("[build] 已跳过后端构建，但缺少 {}；请先构建后端".format(BACKEND_BINARY))
        if not build_fe and not WEB_DIST.is_dir() and not (STATIC_DIR / "index.html").is_file():
            sys.exit("[build] 已跳过前端构建，但缺少 {}；请先构建前端".format(WEB_DIST))

    init_db = confirm("是否创建/初始化 MySQL 管理库", default=False)
    use_docker_config = False
    if build_docker and DOCKER_CONFIG_FILE.is_file() and not init_db:
        use_docker_config = confirm(
            "检测到 config.docker.json，是否用于本次 Docker 构建", default=True)

    no_cache = build_docker and confirm("docker build 是否使用 --no-cache", default=False)
    restart = build_docker and confirm("镜像构建完成后是否重启/唤起容器", default=True)

    version = datetime.now().strftime("%Y%m%d%H%M")
    if build_fe:
        build_frontend()
    else:
        log("跳过前端构建")
    if build_be:
        build_backend(version, "amd64")
    else:
        log("跳过后端构建，复用 {}".format(BACKEND_BINARY))

    # 数据库重建放在编译成功之后，避免前端/后端构建失败却先清空了管理库。
    config_path = DOCKER_CONFIG_FILE if use_docker_config else CONFIG_FILE
    if init_db:
        db_info = init_mysql_database()
        if build_docker and confirm("是否生成 config.docker.json 并用于本次镜像构建", default=True):
            config_path = generate_docker_config(db_info)

    if build_docker:
        stage_runtime_files(config_path)
        log("Docker 构建产物已就绪")
        build_docker_image(IMAGE_NAME, no_cache)
        if restart:
            restart_container(IMAGE_NAME, HOST_PORT)
        else:
            log("未重启容器；可稍后执行：docker run -d --name {} -p {}:{} {}".format(
                CONTAINER_NAME, HOST_PORT, CONTAINER_PORT, IMAGE_NAME))

    log("全部完成")


if __name__ == "__main__":
    main()
