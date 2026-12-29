#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""WebSQL 交互式构建脚本：前端、后端、Docker 镜像与 MySQL 管理库。

支持两种构建方式（运行时选择，默认 2 远程构建），前后端编译始终在本机完成，区别只在 Docker 环节：
  1) 本地构建：在本机构建镜像并启动容器；
  2) 远程构建：把编译产物与运行时资源打包上传到 lab@192.168.56.105:/data/workspace/websql/build，
     在远端构建镜像并启动容器（远端只需 docker、tar、gzip）。

流程：
  1. 选择构建方式；
  2. 前端 npm run build；后端交叉编译为根目录 WebSql；
  3. 把 web-src/dist 同步到 static/，以项目根目录作为 Docker 构建上下文制作镜像；
  4. 可选创建 MySQL 管理库与专用账号、导入 migrations/mysql_full.sql
     （远程构建方式下优先复用远端 MySQL/MariaDB 容器内的客户端，本机无需安装
     mysql 或 docker；本地方式或远端无容器时才使用本机客户端）；
  5. 可选生成 config.docker.json（已加入 .gitignore），供 Docker 构建使用；
  6. 可选删除并重建容器，通过 /api/healthCheck 检查启动状态（远程方式在远端检查）。

远程构建依赖：远端需具备 docker、tar、gzip；docker 守护进程仅 root 可用时脚本会用 su 切换到
root 执行（root 密码运行时输入，不回显）；SSH 密码同样在运行时输入（不回显），
也可通过环境变量 WEBSQL_REMOTE_PASSWORD 或配置区 REMOTE_PASSWORD 预置。

所有配置项集中在文件顶部的配置区，按需修改后运行；运行时只按 y/n 确认步骤，
直接回车采用方括号中的默认值。

用法：
  python scripts/build_docker.py
"""

import base64
import getpass
import json
import os
import posixpath
import re
import shlex
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.request
from datetime import datetime
from pathlib import Path
from typing import List, Optional, Sequence, Tuple

ROOT = Path(__file__).resolve().parent.parent
WEB_DIR = ROOT / "web-src"
WEB_DIST = WEB_DIR / "dist"
AGENTS_MD = ROOT / "AGENTS.md"
EMBEDDED_AGENTS_MD = ROOT / "internal" / "ai" / "agent" / "_embedded_agents.md"
CONFIG_FILE = ROOT / "config.json"
DOCKER_CONFIG_FILE = ROOT / "config.docker.json"
MYSQL_FULL_SQL = ROOT / "migrations" / "mysql_full.sql"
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
# 远端构建时用于执行建库/导入 SQL 的 MySQL 容器名；留空则自动探测运行中的
# MySQL/MariaDB 容器（本机没有 mysql/docker 客户端时依赖此项）
REMOTE_MYSQL_CONTAINER = ""

# 远程构建（构建方式 2）：本机编译产物上传到远端，在那里构建镜像并启动容器
REMOTE_HOST = "192.168.56.105"
REMOTE_PORT = 22
REMOTE_USER = "lab"
REMOTE_DIR = "/data/workspace/websql/build"
REMOTE_PASSWORD = ""            # 留空则运行时输入密码（不回显）
# 远端 docker 守护进程仅 root 可用时，用 su 切换到 root 执行 docker 命令（Debian 默认无 sudo）
REMOTE_DOCKER_USE_SU = True
REMOTE_ROOT_PASSWORD = ""       # root 密码；留空则运行时输入（不回显）
CONTEXT_ARCHIVE_NAME = ".websql-context.tar.gz"

# 远端 Docker 构建上下文：本机编译产物与运行时资源（.dockerignore 只放行这些条目）
DOCKER_CONTEXT_ENTRIES = (
    "Dockerfile", ".dockerignore", "WebSql", "static", "skills", "migrations",
    "AGENTS.md", EFFECTIVE_DOCKER_CONFIG.name,
)

HEALTH_TIMEOUT_SECONDS = 180
HEALTH_INTERVAL_SECONDS = 3
IDENTIFIER_RE = re.compile(r"^[A-Za-z0-9_]+$")
SU_PROMPT_RE = re.compile(r"(?im)^[ \t]*(password|密码)[^\n:：]{0,30}[:：]")
SU_AUTH_FAIL_RE = re.compile(r"(?i)authentication failure|incorrect password|认证失败")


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
    ldflags = "-s -w -X websql/internal/version.Version={}".format(version)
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
            "        3) 选择远程构建方式：脚本会复用远端运行中的 MySQL/MariaDB 容器内的客户端，\n"
            "           也可在配置区 REMOTE_MYSQL_CONTAINER 指定容器名；\n"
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


def find_remote_mysql_container(remote: "RemoteHost") -> Tuple[str, str]:
    """探测远端运行中的 MySQL/MariaDB 容器，返回 (容器名, 镜像)，找不到时返回空串。"""
    if REMOTE_MYSQL_CONTAINER:
        name = REMOTE_MYSQL_CONTAINER
        code, output = remote.capture(
            "docker inspect -f '{{.Config.Image}}' " + shlex.quote(name),
            privileged=True)
        image = output.strip().splitlines()[-1].strip().lower() if code == 0 and output.strip() else ""
        if not image:
            sys.exit("[build] 远端容器 {} 不存在或无法读取镜像信息，"
                     "请检查配置区 REMOTE_MYSQL_CONTAINER".format(name))
        return name, image

    code, output = remote.capture(
        "docker ps --format '{{.Names}}|{{.Image}}'", privileged=True)
    if code != 0:
        return "", ""

    candidates = []
    for line in output.splitlines():
        name, sep, image = line.strip().partition("|")
        if not sep:
            continue
        image = image.strip().lower()
        if "mysql" not in image and "mariadb" not in image:
            continue
        candidates.append((name.strip(), image))
    if not candidates:
        return "", ""
    for name, image in candidates:
        if "mysql" in name.lower() or "mariadb" in name.lower():
            return name, image
    return candidates[0]


class RemoteMySQLClient:
    """在远端 MySQL 容器内执行客户端：本机无需安装 mysql 或 docker。

    SQL 统一写入本机临时文件后经 SFTP 上传，再在远端用重定向喂给容器内的客户端，
    这样 SQL 里的引号、换行都不需要额外转义。
    """

    def __init__(self, remote: "RemoteHost", container: str, image: str,
                 host: str, port: int, user: str, password: str):
        self.remote = remote
        self.container = container
        self.host = host
        self.port = port
        self.user = user
        self.password = password
        self._exe = "mariadb" if "mariadb" in image else "mysql"
        # 与本地容器复用逻辑一致：容器即数据库服务端且地址指向远端本机时走容器内
        # socket，避免宿主端口映射不一致导致的连接失败。
        server = "mysql" in image or "mariadb" in image
        self.use_socket = server and host in (
            "127.0.0.1", "localhost", REMOTE_HOST) and port == 3306

    def _client_args(self, database: Optional[str] = None,
                     batch: bool = False) -> List[str]:
        args = [self._exe]
        if not self.use_socket:
            args.extend(["-h", self.host, "-P", str(self.port)])
        args.extend(["-u", self.user, "--default-character-set=utf8mb4",
                     "--connect-timeout=5"])
        if batch:
            args.extend(["--batch", "--skip-column-names"])
        if database:
            args.append(database)
        return args

    def _script(self, args: Sequence[str], sql_file: Optional[str] = None) -> str:
        # 密码由容器环境变量注入，不出现在 mysql 命令行；仅 docker exec 参数在远端
        # ps 中短暂可见，与脚本顶部明文配置同级，不额外引入凭据文件。
        command = "docker exec -i -e {} {} {}".format(
            shlex.quote("MYSQL_PWD=" + self.password),
            shlex.quote(self.container),
            " ".join(shlex.quote(part) for part in args))
        if sql_file:
            command += " < " + shlex.quote(sql_file)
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

        remote_file = "/tmp/websql-{}-{}.sql".format(
            os.getpid(), os.urandom(4).hex())
        handle, temp_name = tempfile.mkstemp(prefix="websql-sql-", suffix=".sql")
        os.close(handle)
        local_file = Path(temp_name)
        log("执行 MySQL（远端容器 {}）：{}".format(self.container, display))
        try:
            local_file.write_bytes(data)
            self.remote.sftp.put(str(local_file), remote_file)
            script = self._script(self._client_args(database, batch), remote_file)
            if batch:
                code, output = self.remote.capture(script, privileged=True)
            else:
                code = self.remote.execute(script, privileged=True)
                output = ""
        finally:
            local_file.unlink(missing_ok=True)
            self.remote.capture("rm -f " + shlex.quote(remote_file), privileged=True)

        if code != 0:
            if not check:
                return output
            sys.exit("[build] MySQL 执行失败（exit={}）：{}".format(code, display[:200]))
        return output

    def can_connect(self) -> bool:
        args = self._client_args(batch=True) + ["-e", "SELECT 1"]
        code, _ = self.remote.capture(self._script(args), privileged=True)
        return code == 0


def init_mysql_database(remote: Optional["RemoteHost"] = None) -> dict:
    log("创建/初始化 MySQL 管理库")
    host = MYSQL_HOST
    port = MYSQL_PORT
    db_name = validate_identifier(MYSQL_DB_NAME, "数据库名")
    app_user = validate_identifier(MYSQL_APP_USER, "账号")
    app_password = MYSQL_APP_PASSWORD
    if "/" in app_password:
        # go-sql-driver 的 DSN 不反转义密码中的 '/'，它会被当作网络/库名分隔符。
        sys.exit("[build] 为避免 Go DSN 解析歧义，专用账号密码不能包含 '/'")

    remote_target = find_remote_mysql_container(remote) if remote else ("", "")
    if remote is not None:
        if remote_target[0]:
            log("使用远端容器 {}（{}）内的 MySQL 客户端".format(*remote_target))
        else:
            warn("远端未发现运行中的 MySQL/MariaDB 容器，改用本机 MySQL 客户端")

    def new_client(user: str, password: str):
        if remote is not None and remote_target[0]:
            return RemoteMySQLClient(remote, remote_target[0], remote_target[1],
                                     host, port, user, password)
        return MySQLClient(host, port, user, password)

    admin = new_client(MYSQL_ADMIN_USER, MYSQL_ADMIN_PASSWORD)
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
    existing_tables = 1  # 无法判定时按已有库处理，绝不贸然重放/清库
    for line in reversed(output.splitlines()):
        line = line.strip()
        if line.isdigit():
            existing_tables = int(line)
            break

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
    app_client = new_client(app_user, app_password)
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


def print_container_logs(docker: str, tail: int = 40) -> None:
    result = subprocess.run(
        [docker, "logs", "--tail", str(tail), CONTAINER_NAME],
        stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
        text=True, encoding="utf-8", errors="replace",
    )
    if result.returncode == 0 and result.stdout.strip():
        log("容器最近 {} 行日志：\n{}".format(tail, result.stdout.rstrip()))
    print_app_logs(docker)


def print_app_logs(docker: str, tail: int = 80) -> None:
    """输出容器内 /app/logs 的应用日志。

    应用启动最早阶段会把标准 log 与 gin 输出重定向到该目录（日志卷），
    因此 docker logs 只能看到日志初始化之前的几行，启动失败原因只在应用日志里。
    """
    result = subprocess.run(
        [docker, "run", "--rm", "--entrypoint", "sh",
         "-v", "websql-logs:/logs", IMAGE_NAME,
         "-c", "tail -n {} /logs/websql-*.log 2>/dev/null".format(tail)],
        stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
        text=True, encoding="utf-8", errors="replace",
    )
    if result.returncode == 0 and result.stdout.strip():
        log("容器应用日志（/app/logs 最近 {} 行）：\n{}".format(tail, result.stdout.rstrip()))


def container_run_args(image: str, host_port: int, add_host_gateway: bool,
                       executable: str = "docker") -> List[str]:
    command = [
        executable, "run", "-d", "--name", CONTAINER_NAME,
        "--restart", "unless-stopped",
        "-p", "{}:{}".format(host_port, CONTAINER_PORT),
        "-v", "websql-data:/app/data",
        "-v", "websql-exports:/app/exports",
        "-v", "websql-logs:/app/logs",
        "--cpus", "0.3",
        "--memory", "128m",
    ]
    if add_host_gateway:
        command.extend(["--add-host", "host.docker.internal:host-gateway"])
    command.append(image)
    return command


def restart_container(image: str, host_port: int) -> None:
    docker = docker_command()
    exists = subprocess.run(
        [docker, "inspect", CONTAINER_NAME],
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    ).returncode == 0
    if exists:
        log("删除已有容器 {}".format(CONTAINER_NAME))
        run([docker, "rm", "-f", CONTAINER_NAME], ROOT)

    run(container_run_args(image, host_port,
                           sys.platform.startswith("linux"), docker), ROOT)

    if wait_until_healthy(docker, host_port):
        log("服务启动成功：http://127.0.0.1:{}".format(host_port))
        return

    print_container_logs(docker)
    sys.exit("[build] 容器未在 {} 秒内通过健康检查，容器已保留；"
             "请执行 docker logs {} 查看".format(HEALTH_TIMEOUT_SECONDS, CONTAINER_NAME))


# ------------------------------ 远程构建 ------------------------------
_REMOTE_PASSWORD_CACHE = ""
_ROOT_PASSWORD_CACHE = ""


def ask_password(prompt: str) -> str:
    global _REMOTE_PASSWORD_CACHE
    if REMOTE_PASSWORD:
        return REMOTE_PASSWORD
    if _REMOTE_PASSWORD_CACHE:
        return _REMOTE_PASSWORD_CACHE
    env_password = os.environ.get("WEBSQL_REMOTE_PASSWORD", "")
    if env_password:
        log("使用环境变量 WEBSQL_REMOTE_PASSWORD 作为远端登录密码")
        _REMOTE_PASSWORD_CACHE = env_password
        return env_password
    while True:
        try:
            password = getpass.getpass("{}: ".format(prompt))
        except EOFError:
            sys.exit("[build] 已取消：未输入远端登录密码")
        if password:
            _REMOTE_PASSWORD_CACHE = password
            return password
        print("密码不能为空")


def ask_root_password() -> str:
    """su 切换 root 所需密码：配置优先，其次环境变量，最后运行时输入。"""
    global _ROOT_PASSWORD_CACHE
    if REMOTE_ROOT_PASSWORD:
        return REMOTE_ROOT_PASSWORD
    if _ROOT_PASSWORD_CACHE:
        return _ROOT_PASSWORD_CACHE
    env_password = os.environ.get("WEBSQL_REMOTE_ROOT_PASSWORD", "")
    if env_password:
        log("使用环境变量 WEBSQL_REMOTE_ROOT_PASSWORD 作为远端 root 密码")
        _ROOT_PASSWORD_CACHE = env_password
        return env_password
    while True:
        try:
            password = getpass.getpass(
                "远程主机 {} 的 root 密码（su 切换，不回显）: ".format(REMOTE_HOST))
        except EOFError:
            sys.exit("[build] 已取消：未输入远端 root 密码")
        if password:
            _ROOT_PASSWORD_CACHE = password
            return password
        print("密码不能为空")


def create_context_archive() -> Path:
    """打包 Docker 构建上下文（已编译产物 + 运行时资源）供远端构建使用。"""
    missing = [name for name in DOCKER_CONTEXT_ENTRIES if not (ROOT / name).exists()]
    if missing:
        sys.exit("[build] Docker 构建上下文缺少：{}".format(", ".join(missing)))
    handle, temp_name = tempfile.mkstemp(prefix="websql-context-", suffix=".tar.gz")
    os.close(handle)
    archive = Path(temp_name)
    log("打包 Docker 构建上下文：{}".format(", ".join(DOCKER_CONTEXT_ENTRIES)))
    with tarfile.open(archive, "w:gz") as tar:
        for name in DOCKER_CONTEXT_ENTRIES:
            tar.add(str(ROOT / name), arcname=name)
    return archive


class RemoteHost:
    """SSH/SFTP 通道：上传构建上下文并在远端执行镜像构建命令。"""

    def __init__(self, host: str, port: int, user: str, password: str):
        try:
            import paramiko
        except ImportError:
            sys.exit("[build] 远程构建需要 paramiko，请先执行：python -m pip install paramiko")
        self.host = host
        self.port = port
        log("连接远程主机 {}@{}:{}".format(user, host, port))
        self.client = paramiko.SSHClient()
        self.client.set_missing_host_key_policy(paramiko.AutoAddPolicy())
        try:
            self.client.connect(
                host, port=port, username=user, password=password,
                timeout=15, banner_timeout=30, auth_timeout=30,
                look_for_keys=False, allow_agent=False)
        except paramiko.AuthenticationException:
            sys.exit("[build] 远程认证失败，请检查用户名和密码")
        except Exception as exc:
            sys.exit("[build] 无法连接远程主机 {}:{}：{}".format(host, port, exc))
        self.root_password = ""     # 需要 su 时向用户索取
        self.use_su = False         # detect_docker_privilege 检测后置为 True
        self.sftp = self.client.open_sftp()
        # 连接会跨越本机前端/后端编译阶段，靠 keepalive 避免被服务端空闲断开。
        self.client.get_transport().set_keepalive(30)

    def ensure_root_password(self) -> str:
        if not self.root_password:
            self.root_password = ask_root_password()
        return self.root_password

    def _run_privileged(self, command: str, stream: bool,
                        timeout: Optional[float]) -> Tuple[int, str]:
        """给命令分配 pty 后通过 su 切换到 root 执行。

        su 需要终端才能读取密码，因此这里必须申请 pty，并在出现密码提示时回填；
        密码不会出现在远端命令行（避免暴露在 ps 中）。
        """
        inner = "export BUILDKIT_PROGRESS=plain; " + command
        wrapped = "LC_ALL=C su - root -c {}".format(shlex.quote(inner))
        log("远程执行（su root）：{}".format(command))

        password = self.ensure_root_password()
        password_bytes = password.encode("utf-8")
        channel = self.client.get_transport().open_session()
        channel.get_pty(term="dumb", width=200, height=50)
        channel.exec_command(wrapped)

        collected = bytearray()
        prompt_buffer = ""
        holdback = b""      # 跨块的密码回显脱敏缓冲
        attempts = 0
        auth_deadline = 0.0
        started = time.monotonic()
        deadline = started + timeout if timeout else None
        prompt_deadline = started + 60

        def feed(data: bytes) -> bytes:
            nonlocal holdback
            merged = holdback + data
            keep = len(password_bytes) - 1
            if keep <= 0:
                holdback = b""
                return merged.replace(password_bytes, b"******")
            if len(merged) <= keep:
                holdback = merged
                return b""
            holdback = merged[-keep:]
            return merged[:-keep].replace(password_bytes, b"******")

        def handle_prompts(data: bytes) -> None:
            """在原始输出上识别密码提示（脱敏缓冲会延迟输出，不能用于识别）。"""
            nonlocal prompt_buffer, attempts, auth_deadline
            text = prompt_buffer + data.decode("utf-8", "replace")
            while True:
                match = SU_PROMPT_RE.search(text)
                if not match:
                    # 保留尾部，兼容提示被拆到多个数据块的情况。
                    prompt_buffer = text[-64:]
                    return
                text = text[match.end():]
                if not attempts:
                    channel.send(password + "\n")
                    attempts = 1
                    auth_deadline = time.monotonic() + 10
                    continue
                if time.monotonic() <= auth_deadline:
                    # 回填后短时间内再次提示说明密码错误，停止输入，交给 su 退出。
                    channel.shutdown_write()
                    prompt_buffer = ""
                    return
                # 认证之后出现的 password 字样视为命令输出，忽略。

        def emit(chunk: bytes) -> None:
            if not chunk:
                return
            collected.extend(chunk)
            if stream:
                sys.stdout.write(chunk.decode("utf-8", "replace"))
                sys.stdout.flush()

        try:
            while True:
                if channel.recv_ready():
                    data = channel.recv(4096)
                    if not data:
                        break
                    handle_prompts(data)
                    emit(feed(data))
                    continue
                if channel.exit_status_ready():
                    break
                if attempts == 0 and time.monotonic() > prompt_deadline:
                    # 未识别到密码提示时主动结束，避免 su 一直等待输入。
                    channel.shutdown_write()
                if deadline and time.monotonic() > deadline:
                    channel.close()
                    return 124, collected.decode("utf-8", "replace")
                time.sleep(0.05)
            while channel.recv_ready():
                emit(feed(channel.recv(4096)))
            emit(holdback.replace(password_bytes, b"******"))
            holdback = b""
            code = channel.recv_exit_status()
        finally:
            channel.close()
        return code, collected.decode("utf-8", "replace")

    def execute(self, command: str, cwd: Optional[str] = None,
                privileged: bool = False) -> int:
        remote_command = command if cwd is None else "cd {} && {}".format(
            shlex.quote(cwd), command)
        if privileged and self.use_su:
            return self._run_privileged(remote_command, True, None)[0]
        log("远程执行：{}".format(remote_command))
        channel = self.client.get_transport().open_session()
        channel.set_combine_stderr(True)
        channel.exec_command(remote_command)
        stream = channel.makefile("rb")
        try:
            for raw in iter(stream.readline, b""):
                sys.stdout.write(raw.decode("utf-8", "replace"))
                sys.stdout.flush()
        finally:
            stream.close()
        code = channel.recv_exit_status()
        channel.close()
        return code

    def capture(self, command: str, privileged: bool = False) -> Tuple[int, str]:
        if privileged and self.use_su:
            return self._run_privileged(command, False, 60)
        stdin, stdout, stderr = self.client.exec_command(command, timeout=60)
        stdin.close()
        output = stdout.read().decode("utf-8", "replace")
        error = stderr.read().decode("utf-8", "replace")
        return stdout.channel.recv_exit_status(), (output + error).strip()

    def detect_docker_privilege(self) -> Optional[str]:
        """确认 docker 可用；当前账号无权限时用 su 切换到 root。成功返回 None。"""
        code, output = self.capture("docker ps")
        if code == 0:
            return None
        if not REMOTE_DOCKER_USE_SU:
            return output

        self.use_su = True
        code, su_output = self.capture("docker ps", privileged=True)
        if code == 0:
            log("远端 docker 需要 root 权限，已通过 su 切换 root 执行")
            return None
        self.use_su = False
        if SU_AUTH_FAIL_RE.search(su_output):
            return "su 切换 root 失败：root 密码错误"
        return su_output or output

    def upload(self, local: Path, remote_name: str) -> None:
        target = posixpath.join(REMOTE_DIR, remote_name)
        log("上传 {} → {}:{}（{:.1f} MB）".format(
            local.name, self.host, target, local.stat().st_size / (1024 * 1024)))
        try:
            self.sftp.put(str(local), target)
        except PermissionError:
            try:
                self.sftp.remove(target)
            except IOError:
                pass
            sys.exit("[build] 上传失败：远端目录 {} 对账号 {} 不可写（属主可能是 root）。"
                     "请在 {} 上以 root 执行：chown -R {}:{} {}".format(
                         REMOTE_DIR, REMOTE_USER, self.host,
                         REMOTE_USER, REMOTE_USER, REMOTE_DIR))

    def ensure_dir(self, path: str) -> None:
        current = ""
        for part in [segment for segment in path.split("/") if segment]:
            current += "/" + part
            try:
                self.sftp.stat(current)
            except IOError:
                self.sftp.mkdir(current)

    def ensure_writable(self, path: str) -> None:
        """确认登录账号可写目标目录；目录被 root 建过时以 root 移交属主。"""
        if self._probe_writable(path):
            return
        if self.use_su:
            log("远端目录 {} 对 {} 不可写，以 root 移交属主".format(path, REMOTE_USER))
            self.execute("chown {0} {1}".format(shlex.quote(REMOTE_USER), shlex.quote(path)),
                         privileged=True)
            if self._probe_writable(path):
                return
        sys.exit("[build] 远端目录 {} 对账号 {} 不可写；请在 {} 上以 root 执行："
                 "chown -R {}:{} {}".format(
                     path, REMOTE_USER, self.host, REMOTE_USER, REMOTE_USER, path))

    def _probe_writable(self, path: str) -> bool:
        probe = posixpath.join(path, ".websql-write-probe")
        try:
            with self.sftp.open(probe, "wb"):
                pass
            self.sftp.remove(probe)
            return True
        except IOError:
            return False

    def close(self) -> None:
        for closer in (getattr(self, "sftp", None), self.client):
            try:
                closer.close()
            except Exception:
                pass


def check_remote_tools(remote: RemoteHost) -> None:
    missing = []
    for tool in ("docker", "tar", "gzip"):
        code, _ = remote.capture("command -v {}".format(tool))
        if code != 0:
            missing.append(tool)
    if missing:
        sys.exit("[build] 远端缺少命令：{}，请先在 {} 上安装".format(
            ", ".join(missing), REMOTE_HOST))

    error = remote.detect_docker_privilege()
    if error:
        sys.exit("[build] 远端 docker 不可用（守护进程未启动或 su 切换 root 失败）：{}".format(error))


def open_remote() -> "RemoteHost":
    """提前验证 SSH 登录与远端依赖，并保留连接供后续管理库初始化与镜像构建复用。"""
    remote = RemoteHost(REMOTE_HOST, REMOTE_PORT, REMOTE_USER, ask_password(
        "远程主机 {}@{} 的 SSH 密码".format(REMOTE_USER, REMOTE_HOST)))
    try:
        remote.ensure_dir(REMOTE_DIR)
        check_remote_tools(remote)
    except BaseException:
        remote.close()
        raise
    log("远端已就绪：{}:{}".format(REMOTE_HOST, REMOTE_DIR))
    return remote


def clean_remote_dir(remote: RemoteHost) -> None:
    """清空远端构建目录，避免上一次的残留产物混入新镜像。

    目录里可能残留 root 创建的文件（如以 root 运行 docker 时产生的子目录），
    普通账号无权删除，因此清理走与 docker 相同提权路径；无需 root 时照常以登录账号执行。
    清空内容不会改变目录属主，故清理后还要确认登录账号可写，否则后续上传/解压会 Permission denied。
    """
    if remote.execute("find . -mindepth 1 -maxdepth 1 -exec rm -rf {} +",
                      cwd=REMOTE_DIR, privileged=True) != 0:
        sys.exit("[build] 远端构建目录清理失败：{}（若仍有 root 残留文件，"
                 "请手动以 root 清空后重试）".format(REMOTE_DIR))
    remote.ensure_writable(REMOTE_DIR)


def remote_build_image(remote: RemoteHost, image: str, no_cache: bool) -> None:
    command = ["docker", "build", "-f", "Dockerfile", "-t", image]
    if no_cache:
        command.append("--no-cache")
    command.append(".")
    script = " ".join(shlex.quote(part) for part in command)
    if remote.execute(script, cwd=REMOTE_DIR, privileged=True) != 0:
        sys.exit("[build] 远端 Docker 镜像构建失败")


def remote_restart_container(remote: RemoteHost, image: str, host_port: int) -> None:
    run_args = " ".join(shlex.quote(part) for part in container_run_args(
        image, host_port, add_host_gateway=True))
    script = "docker rm -f {} >/dev/null 2>&1 || true; {}".format(CONTAINER_NAME, run_args)
    if remote.execute(script, cwd=REMOTE_DIR, privileged=True) != 0:
        sys.exit("[build] 远端容器启动失败")


def remote_wait_until_healthy(remote: RemoteHost, host_port: int) -> bool:
    url = "http://127.0.0.1:{}/api/healthCheck".format(host_port)
    attempts = max(1, HEALTH_TIMEOUT_SECONDS // HEALTH_INTERVAL_SECONDS)
    script = (
        'url="{url}"\n'
        'i=0\n'
        'while [ "$i" -lt {attempts} ]; do\n'
        '  body=""\n'
        '  if command -v curl >/dev/null 2>&1; then\n'
        '    body=$(curl -fsS "$url" 2>/dev/null)\n'
        '  elif command -v python3 >/dev/null 2>&1; then\n'
        '    body=$(python3 -c "import sys,urllib.request;'
        'print(urllib.request.urlopen(sys.argv[1],timeout=5).read().decode())" '
        '"$url" 2>/dev/null)\n'
        '  fi\n'
        '  if printf \'%s\' "$body" | grep -q \'"status":"ok"\'; then\n'
        '    echo "健康检查通过：$url"\n'
        '    exit 0\n'
        '  fi\n'
        '  i=$((i+1))\n'
        '  sleep {interval}\n'
        'done\n'
        'exit 1\n'
    ).format(url=url, attempts=attempts, interval=HEALTH_INTERVAL_SECONDS)
    return remote.execute(script) == 0


def remote_print_app_logs(remote: RemoteHost, image: str, tail: int = 80) -> None:
    """输出远端容器内 /app/logs 的应用日志（docker logs 看不到启动失败原因）。"""
    command = " ".join(shlex.quote(part) for part in (
        "docker", "run", "--rm", "--entrypoint", "sh",
        "-v", "websql-logs:/logs", image,
        "-c", "tail -n {} /logs/websql-*.log 2>/dev/null".format(tail),
    ))
    code, output = remote.capture(command, privileged=True)
    if code == 0 and output.strip():
        log("容器应用日志（/app/logs 最近 {} 行）：\n{}".format(tail, output.rstrip()))


def remote_build(image: str, host_port: int, config_path: Path,
                 no_cache: bool, restart: bool,
                 remote: Optional["RemoteHost"] = None) -> None:
    # 产物全部在本机准备：WebSql、static/、config 等，远端只负责 docker build/run。
    stage_runtime_files(config_path)
    remote_build_archive = create_context_archive()
    owns_remote = remote is None
    try:
        if remote is None:
            remote = open_remote()
        remote.ensure_dir(REMOTE_DIR)
        log("远端构建目录：{}:{}".format(REMOTE_HOST, REMOTE_DIR))
        check_remote_tools(remote)
        clean_remote_dir(remote)

        remote.upload(remote_build_archive, CONTEXT_ARCHIVE_NAME)
        if remote.execute("tar -xzf {0} && rm -f {0}".format(CONTEXT_ARCHIVE_NAME),
                          cwd=REMOTE_DIR) != 0:
            sys.exit("[build] 远端解压构建上下文失败")

        remote_build_image(remote, image, no_cache)
        if restart:
            remote_restart_container(remote, image, host_port)
            if not remote_wait_until_healthy(remote, host_port):
                remote.execute("docker logs --tail 40 {}".format(CONTAINER_NAME),
                               privileged=True)
                remote_print_app_logs(remote, image)
                sys.exit("[build] 远端容器未在 {} 秒内通过健康检查；应用日志已在上方输出，"
                         "如需完整日志请{}执行 docker exec {} sh -c "
                         "'tail -n 200 /app/logs/websql-*.log'".format(
                             HEALTH_TIMEOUT_SECONDS,
                             "ssh {}@{} 后 su 到 root ".format(
                                 REMOTE_USER, REMOTE_HOST) if remote.use_su else
                             "ssh {}@{} ".format(REMOTE_USER, REMOTE_HOST),
                             CONTAINER_NAME))
            log("服务启动成功：http://{}:{}".format(REMOTE_HOST, host_port))
        else:
            hint = " ".join(container_run_args(image, host_port, True))
            log("未重启远端容器；可稍后{}执行：{}".format(
                "su 到 root 后" if remote.use_su else "", hint))
    finally:
        remote_build_archive.unlink(missing_ok=True)
        if owns_remote and remote is not None:
            remote.close()


def choose_build_mode() -> str:
    print("\n请选择构建方式（默认 2 远程构建；前后端均在本机编译）：")
    print("  1) 本地构建：在本机构建 Docker 镜像并启动容器")
    print("  2) 远程构建：上传构建产物到 {}@{}:{}，在远端构建镜像并启动容器".format(
        REMOTE_USER, REMOTE_HOST, REMOTE_DIR))
    while True:
        try:
            answer = input("构建方式 [2]: ").strip()
        except EOFError:
            return "remote"
        if not answer or answer == "2":
            return "remote"
        if answer == "1":
            return "local"
        print("请输入 1 或 2")


def main() -> None:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")
        sys.stderr.reconfigure(encoding="utf-8", errors="replace")

    print("=" * 60)
    print("  WebSQL 构建脚本（本机编译 + 本地/远程 Docker + MySQL 管理库）")
    print("  项目目录：{}".format(ROOT))
    print("  镜像：{}  容器：{}  宿主机端口：{}".format(
        IMAGE_NAME, CONTAINER_NAME, HOST_PORT))
    print("=" * 60)

    mode = choose_build_mode()

    build_fe = confirm("是否在本机构建前端", default=True)
    build_be = confirm("是否在本机交叉编译 Linux 后端", default=True)
    remote: Optional[RemoteHost] = None
    if mode == "remote":
        build_docker = confirm("是否在远端构建 Docker 镜像并启动容器", default=True)
        log("远程构建：镜像与容器在 {} 上执行".format(REMOTE_HOST))
        remote = open_remote()
    else:
        build_docker = confirm("是否在本机构建 Docker 镜像", default=True)

    try:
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
            db_info = init_mysql_database(remote)
            if build_docker and confirm("是否生成 config.docker.json 并用于本次镜像构建", default=True):
                config_path = generate_docker_config(db_info)

        if mode == "remote":
            remote_build(IMAGE_NAME, HOST_PORT, config_path, no_cache, restart, remote)
        elif build_docker:
            stage_runtime_files(config_path)
            log("Docker 构建产物已就绪")
            build_docker_image(IMAGE_NAME, no_cache)
            if restart:
                restart_container(IMAGE_NAME, HOST_PORT)
            else:
                log("未重启容器；可稍后执行：docker run -d --name {} -p {}:{} {}".format(
                    CONTAINER_NAME, HOST_PORT, CONTAINER_PORT, IMAGE_NAME))
    finally:
        if remote is not None:
            remote.close()

    log("全部完成")


if __name__ == "__main__":
    main()
