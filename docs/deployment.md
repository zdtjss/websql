# 部署与构建

本文是 WebSQL 的完整部署与构建指南，项目总览见 [README](../README.md)。

***

## 双形态部署架构

WebSQL 提供 **Web 版**与 **桌面版** 两种部署形态，共享同一套 Go 后端服务与 Vue 前端界面，功能完全一致：

| 维度        | Web 版                          | 桌面版                                     |
| --------- | ------------------------------ | --------------------------------------- |
| **部署形态**  | 解压即用的单服务，部署于服务器                | 原生桌面窗口，双击即用                             |
| **访问方式**  | 浏览器访问 HTTP / HTTPS（TLS 由前置代理终止） | Wails v3 WebView2 原生窗口                  |
| **用户认证**  | 密码 / 指纹·面容 / 第三方 Token         | 免登录，自动以本地用户身份运行                         |
| **权限模式**  | 四级 RBAC 权限控制                  | 本地模式，拥有全部权限                             |
| **管理库**   | MySQL / MariaDB / SQLite       | SQLite（纯 Go 实现，零外部依赖）                    |
| **报告排版**  | Go 原生渲染；Python 可选（Skill / 高级导出） | Go 原生渲染；构建时可选捆绑 Python 运行时                |
| **内网数据库** | SSH 跳板机隧道（TCP 类连接）             | SSH 跳板机隧道（TCP 类连接）                      |
| **数据持久化** | 服务器本地存储                        | exe 同目录的 SQLite 管理库 + 用户数据后端 KV 同步，重启不丢失  |
| **协作模式**  | 多用户共享，团队协作                     | 单用户本地使用                                 |
| **适用场景**  | 企业团队共享、远程运维、多用户权限管控            | 个人开发者、本地快速操作、涉密离线环境                     |

### Web 版

- **解压即用，零外部运行时**：纯 Go 编译（`CGO_ENABLED=0`），无 CGO、无 JVM、无 Node 依赖；SQLite 迁移脚本随二进制内嵌，前端静态资源与技能包随发行包分发；标准报告导出不依赖 Python
- **跨平台编译**：支持在任意平台交叉编译 Windows / Linux / macOS（amd64 / arm64）产物
- **TLS 由前置反向代理终止**：生产环境建议由 nginx 提供 HTTPS（受信任证书、HTTP→HTTPS 跳转、HSTS），本服务仅监听 HTTP，配置见下方「nginx 反向代理配置示例」
- **容器化友好**：仓库内置 `Dockerfile`，一条命令构建镜像

### 桌面版

基于 [Wails v3](https://wails.io/) 构建，将 Web 前端包装为原生桌面应用：

- **原生窗口体验**：Windows Mica 背景效果、系统主题跟随、任务栏闪烁提醒
- **单实例运行**：同一时间仅允许运行一个实例，重复启动时激活已有窗口
- **全量内嵌**：前端资源、配置与迁移脚本均通过 `go:embed` 嵌入二进制；`skills/` 随包分发，Python 运行时构建时可选捆绑（默认不捆绑）；标准报告导出无需 Python，真正的开箱即用
- **零配置启动**：无需安装数据库驱动、无需配置文件，双击即可使用；本地监听随机可用端口，避免端口冲突
- **进程级资源清理**：Windows 下通过 Job Object 在主进程退出时自动终止 WebView2 子进程，无残留
- **支持平台**：Windows / macOS / Linux（因 Wails 依赖 CGO，需在目标平台构建，Wails v3.0.0）

> **关于发行包下载**：预编译的 Web 发行包发布在 [GitHub Releases](https://github.com/zdtjss/websql/releases/latest)，推送 `v*` 标签后由 GitHub Actions 自动构建并上传；Gitee 镜像仓库因单文件大小限制不放置二进制，只提供源码。也可以按下方指引自行编译打包，整个过程已脚本化。

***

## 一、环境准备

### 通用环境（Web 版与桌面版均需要）

| 工具          | 版本要求      | 安装说明                                                          |
| ----------- | --------- | ------------------------------------------------------------- |
| **Go**      | 1.27+     | https://go.dev/dl/ ；未安装或版本不足时打包脚本会自动下载并解压到用户级缓存（`~/.websql-toolchain`） |
| **Node.js** | 22.18+（Vite 8 最低 20.19，部分构建依赖要求 22.18+） | https://nodejs.org/ ；未安装或版本不足时打包脚本会自动下载并使用 |
| **npm**     | 随 Node.js | 用于构建前端                                                       |
| **Python**  | 3.8+      | 仅用于执行打包脚本 `scripts/build_release.py`；Skill / docx·pdf 解析为可选项 |

> 自动下载缓存目录可用 `WEBSQL_TOOLCHAIN_DIR` 覆盖；国内网络可用 `WEBSQL_GO_MIRROR`、`WEBSQL_NODE_MIRROR` 指定镜像地址。

### 桌面版额外环境（Wails v3 依赖 CGO，无法交叉编译）

| 平台        | 额外依赖                                                                          |
| --------- | ----------------------------------------------------------------------------- |
| **Windows** | WebView2 Runtime（Win10/11 通常自带，缺失可从微软官网下载）                                    |
| **macOS** | Xcode Command Line Tools（`xcode-select --install`）                            |
| **Linux** | `libgtk-3-dev`、`libwebkit2gtk-4.1-dev`（Debian/Ubuntu：`apt install`；CentOS：`dnf install`） |

桌面版默认使用 `go build -tags=desktop` 直接编译，无需预先安装 Wails v3 CLI；若在交互菜单中选择 `wails3 build` 方式，脚本会在缺失时自动执行 `go install github.com/wailsapp/wails/v3/cmd/wails3@latest`。

> Go 与 Node.js 无需手动预装：打包脚本启动时会自动检测，不满足版本要求时自动下载、解压到 `~/.websql-toolchain` 并加入本次构建的 PATH。

***

## 二、获取源码

```bash
git clone https://github.com/zdtjss/websql.git
cd websql
# 国内访问不便时可使用 Gitee 镜像：
# git clone https://gitee.com/nway/websql.git
```

***

## 三、编译打包 Web 版

Web 版采用 `CGO_ENABLED=0` 纯 Go 编译，SQLite 迁移脚本通过 `go:embed` 嵌入二进制。**可在任意平台交叉编译全部目标平台**，无需在目标平台运行。

**推荐：使用统一交互式打包脚本 `scripts/build_release.py`（Windows / Linux / macOS 均可运行，同时支持 Web 版与桌面版）：**

```bash
python scripts/build_release.py
```

脚本不接受命令行参数，按交互提示依次选择：

1. 构建产物：Web 版 / 桌面版（仅当前平台）/ Web 版 + 桌面版；
2. Web 版目标平台（Windows / Linux / macOS / 全部）；
3. 是否携带 `skills/` 目录、Python 运行时打包模式（外置 / 内置）；
4. 桌面版是否捆绑 Python 运行时、是否使用 `wails3 build`；
5. 是否跳过前端构建。

自动化场景（如 CI）可通过环境变量控制，无需命令行参数：
`WEBSQL_BUILD_NONINTERACTIVE=1`、`WEBSQL_BUILD_TARGET=web|desktop|both`、`WEBSQL_BUILD_PLATFORMS=all`、`WEBSQL_BUILD_PYTHON_MODE=external|bundle`、`WEBSQL_BUILD_VERSION=v1.0.0`、`WEBSQL_BUILD_SKIP_FRONTEND=1` 等（完整列表见脚本文件头注释）。

### Python 运行时打包模式

交互式询问，默认外置：

| 模式 | 包内 Python 资源 | 首次启动 | 适用场景 |
| --- | --- | --- | --- |
| `external` | 不含运行时，附 `python_bootstrap.py` + `setup-python.bat/.ps1/.sh` | 自动检测并下载 Python、安装依赖，写 `python-runtime.json` | 可联网环境、包体敏感、全平台（Windows/Linux/macOS） |
| `bundle` | 内置 `python/` 运行时（Python 3.15.2） | 解压即用，无需联网 | 内网/离线、拷贝即用；当前仅 Windows 目标，优先使用本地 embeddable 包，缺失时自动下载独立运行时 |

- 外置模式启动脚本会自动执行 `setup-python.sh|bat --ensure`，无需人工操作；首次下载需要访问
  `python-build-standalone` 发布源，内网可通过 `WEBSQL_PYTHON_MIRROR` 指定镜像，pip 可通过
  `WEBSQL_PIP_INDEX_URL` 指定内网 PyPI。
- 两种模式都可用 `WEBSQL_PYTHON` 显式指定解释器；应用启动按
  `WEBSQL_PYTHON` → `python-runtime.json` → 随包 `python/` → 系统 `PATH` 的顺序发现 Python。
- 内网离线部署：在可联网机器执行一次 `setup-python.bat|sh`，把生成的 `python/` 与
  `python-runtime.json` 一并拷贝到目标机即可，目标机不会再次下载。
- 每个发行包内都包含 `PYTHON-RUNTIME.md`，标注当前模式、两种模式的差异、安装命令与注意事项。

### Windows 批处理脚本（备选）

`scripts\release.bat` 仅做基础打包，不含 Python 运行时相关资源，需要 Python 能力请使用 `build_release.py`：

```bat
scripts\release.bat              :: 交互式选择目标平台
scripts\release.bat windows      :: 仅 Windows
scripts\release.bat linux        :: 仅 Linux
scripts\release.bat macos        :: 仅 macOS（amd64 + arm64）
scripts\release.bat all          :: 全部平台
```

### 支持的 Web 版目标平台

| 平台标识            | 说明                  |
| --------------- | ------------------- |
| `windows-amd64` | Windows x86_64      |
| `linux-amd64`   | Linux x86_64        |
| `linux-arm64`   | Linux ARM64         |
| `macos-amd64`   | macOS Intel         |
| `macos-arm64`   | macOS Apple Silicon |

**产物：** `dist-pack/websql-web-{platform}.zip`，包内含可执行文件、前端静态资源（`static/`）、迁移脚本（`migrations/`）、配置文件（`config.json`）、预置 SQLite 管理库（`nway.sqlite3.db`）、`db_migrate.py` 升级工具、`skills/` 目录、`AGENTS.md` 运行时规范、`startup` 启动脚本及 `PYTHON-RUNTIME.md` 模式说明，解压即可运行；外置模式另含 Python 自动安装脚本，内置模式另含 `python/` 运行时。

### 手动单平台快速编译（不打包，仅产出二进制）

```bash
# Linux / macOS
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o WebSql main.go

# Windows（PowerShell）
$env:CGO_ENABLED=0; $env:GOOS="windows"; $env:GOARCH="amd64"; go build -o WebSql.exe main.go
```

> 注：手动编译产出的裸二进制已内嵌 SQLite 迁移脚本，但**不包含前端静态资源与配置文件**（Web 版前端为外置 `static/` 目录），需自行准备 `static/`、`config.json` 等附属文件才能正常运行。生产部署推荐使用打包脚本。

***

## 四、编译打包桌面版

桌面版基于 Wails v3，依赖 CGO，**必须在目标平台原生构建**，无法交叉编译。已合并进统一脚本 `scripts/build_release.py`（原 `build_desktop.py` 已移除）：

```bash
python scripts/build_release.py
# 交互选择「2. 桌面版」或「3. Web 版 + 桌面版」，脚本自动检测当前平台
```

- 是否捆绑 Python 运行时在构建过程中交互式询问（`[y/N]`，默认不捆绑）；选择捆绑时优先使用本地 embeddable 包，缺失时自动下载 python-build-standalone 独立运行时并安装导出依赖（可用 `WEBSQL_PYTHON_MIRROR` 指定镜像）；
- 构建方式可选择直接 `go build`（默认，无需 Wails CLI）或 `wails3 build`（缺失时自动 `go install`）；
- 跳过捆绑时标准报告导出仍由 Go 原生引擎完成，Skill 脚本与 pdf 解析需 Python（使用系统 Python）；docx 解析优先 Python、缺失时回退内置 Go 实现。

**产物：** `dist-pack/websql-desktop-{platform}.zip`，包内为单个可执行文件（前端资源、配置、迁移脚本均通过 `go:embed` 嵌入）、随包分发的 `skills/` 技能目录，以及可选捆绑的 `python/` 运行时。

***

## 五、启动与部署（Web 版）

### 使用打包产物部署（推荐）

```bash
# 解压产物（包内已含预置 SQLite 管理库，开箱即用）
unzip websql-web-linux-amd64.zip -d websql
cd websql

# 启动服务（默认端口 80，可通过 -port 指定）
./WebSql -port 8080

# 后台运行（Linux）
nohup ./WebSql -port 8080 > websql.log 2>&1 &

# 或使用包内 startup 脚本
./startup.sh    # Linux / macOS
startup.bat     # Windows
```

### 使用 MySQL / MariaDB 作为管理库（可选）

打包产物默认使用 SQLite 管理库（`nway.sqlite3.db`），开箱即用无需配置。如需切换为 MySQL / MariaDB 管理库，需手动执行全量初始化脚本并修改 `config.json`：

```bash
# 1. 在 MySQL 中创建数据库并执行全量初始化脚本
mysql -u root -p -e "CREATE DATABASE websql DEFAULT CHARSET utf8mb4;"
mysql -u root -p websql < migrations/mysql_full.sql

# 2. 修改 config.json，将 db.type 改为 "mysql"，db.dsn 改为 MySQL 连接串
# {
#   "isRemote": true,
#   "db": {
#     "type": "mysql",
#     "dsn": "user:password@tcp(127.0.0.1:3306)/websql?charset=utf8mb4&parseTime=true",
#     ...
#   }
# }

# 3. 启动服务（后续版本升级时，由系统管理员手动执行增量脚本）
./WebSql -port 8080
```

> 注：SQLite 管理库的版本升级由程序启动时自动执行迁移脚本完成；MySQL / MariaDB 管理库的版本升级需要系统管理员手动执行 `migrations/mysql_full.sql` 中的增量部分。

### 可选配置（`config.json`）

- `db.connectTimeoutSec`：受管数据库连接超时（秒），默认 10
- `db.queryTimeoutSec`：受管数据库语句超时（秒），默认 300
- `security.aesKey`：非本地（远程）模式必填，base64 编码的 16 / 24 / 32 字节密钥，缺失时拒绝启动
- `security.trustedProxies`：远程模式经反向代理部署时的受信代理 IP/CIDR 列表（如 `["127.0.0.1/32", "::1/128"]`）。配置后按 `X-Forwarded-For` 解析客户端 IP；留空时安全默认只取 TCP 对端地址（忽略转发头，防止伪造 IP 绕过白名单与限流）

只读标记与 SSH 跳板机配置保存在管理库 `t_system_config`（key 前缀分别为 `conn.readOnly.`、`conn.ssh.`），不新增表 / 列，升级无需额外迁移。

### nginx 反向代理配置示例（生产推荐）

本服务仅监听 HTTP，不再内置 HTTPS；生产环境由 nginx 终止 TLS，并承担证书管理、HTTP→HTTPS 跳转与 HSTS。假设 WebSQL 监听 `8080`，示例配置如下：

```nginx
# /etc/nginx/conf.d/websql.conf
server {
    listen 80;
    server_name websql.example.com;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl;
    http2 on;
    server_name websql.example.com;

    ssl_certificate     /etc/nginx/ssl/websql.crt;
    ssl_certificate_key /etc/nginx/ssl/websql.key;
    ssl_protocols       TLSv1.2 TLSv1.3;
    ssl_session_cache   shared:SSL:10m;

    # 确认 HTTPS 稳定后可开启 HSTS
    # add_header Strict-Transport-Security "max-age=31536000" always;

    # 与后端上传请求体硬上限（100MB）对齐
    client_max_body_size 100m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;

        # 必须保留原始 Host：远程模式跨站校验用 Host 与 Origin 比对，改写 Host 会误拒 POST
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # SSE 流式接口（AI 对话、树流式加载、导出等）不能缓冲；
        # 读超时需覆盖后端 10 分钟的 WriteTimeout，避免长任务被提前断开
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 600s;
        proxy_send_timeout 600s;
    }
}
```

部署要点：

- **配置 `security.trustedProxies`**：如 `["127.0.0.1/32", "::1/128"]`（Docker 场景填 nginx 所在容器网段，如 `["172.18.0.0/16"]`）。不配置时服务会忽略 `X-Forwarded-For`，登录限流、IP 白名单与审计日志里的客户端 IP 全部变成 nginx 地址。
- **只对外暴露 443**：后端端口（如 `8080`）仅允许 nginx 访问（防火墙 / 安全组限制）。服务本身不校验 `X-Forwarded-Proto`，无法阻止绕过代理直连明文端口。
- **WebAuthn 指纹 / 面容登录**要求浏览器信任的 HTTPS 证书，需使用受信任 CA 签发（公网 CA 或内网受信 CA），自签证书无法使用该功能。
- **Docker 场景**：`proxy_pass` 指向宿主机映射端口（如 `http://127.0.0.1:8080`）或同一 Docker 网络内的服务名（如 `http://websql:80`），其余指令相同。

***

## 六、Docker 容器化部署（Web 版）

Docker 镜像**不在容器内编译源码**：前端与 Linux 后端由 `scripts/build_docker.py` 在本机构建，`Dockerfile` 只负责把产物复制进基于 `python:3.15-slim` 的运行镜像（预装 Skill 导出与 docx/pdf 解析所需 Python 依赖），构建快且可复用本机工具链。

```bash
python scripts/build_docker.py      # 交互式：构建前端/后端 + 可选建 MySQL 管理库 + 本地或远程构建镜像 + 重启容器
```

脚本可选本地或远程构建（默认 `2` 远程构建）：前后端始终在本机编译，本地方式在本机构建镜像，远程方式只把编译产物与运行时资源打包上传到远端，由远端 `docker build` 并启动容器。关键产物与约定：

- 本机交叉编译 `CGO_ENABLED=0 GOOS=linux` 的后端到根目录 `WebSql`，前端 `web-src/dist` 同步为根目录 `static/`；
- 可选创建 MySQL 管理库与专用账号并导入 `migrations/mysql_full.sql`，同时生成 `config.docker.json`（含密码，已加入 `.gitignore`）；
- 实际送入镜像的配置为 `.docker-config.json`，SQLite 默认落 `/app/data/nway.sqlite3.db`；默认管理员 `admin` / `123456`，首次登录后请立即修改；
- 容器挂载 `websql-data`、`websql-exports`、`websql-logs` 三个命名卷，启动后用 `/api/healthCheck` 做健康检查；
- 推送 `v*` 标签时，[Release 工作流](../.github/workflows/release.yml) 会分别构建 `linux/amd64` 与 `linux/arm64` 产物并合并多架构镜像推送到 GHCR（`latest` 与版本标签）。

如需手动执行，等价命令为：

```bash
python scripts/build_docker.py   # 已生成 WebSql、static/、.docker-config.json
docker build -t websql .
docker run -d --name websql -p 8080:80 \
  -v websql-data:/app/data -v websql-exports:/app/exports -v websql-logs:/app/logs websql
```

> 持久化说明：管理库、上传文件、导出文件与日志分别位于 `/app/data`、`/app/exports`、`/app/logs`，挂载上述命名卷即可持久化；使用 MySQL 管理库时由 `config.docker.json` 中的 DSN 决定，容器通过 `host.docker.internal` 访问宿主机数据库。

### 数据库与 Redis（配置文件指定）

`scripts/build_docker.py` 不会自动安装或拉取 MySQL / MariaDB / Redis。连接信息全部由 `config.docker.json`（或 `config.json`）的 `db`、`redis` 段决定；推荐的依赖版本为 **mariadb:12** 与 **redis:8**，容器由使用者自行启动：

```bash
docker run -d --name mariadb -e MARIADB_ROOT_PASSWORD=<密码> -p 3306:3306 \
  -v mariadb-data:/var/lib/mysql mariadb:12
docker run -d --name redis -p 6379:6379 -v redis-data:/data redis:8
```

```json
{
  "db": {
    "type": "mysql",
    "dsn": "websql:<密码>@tcp(host.docker.internal:3306)/websql?charset=utf8mb4&parseTime=true"
  },
  "redis": { "addr": "host.docker.internal:6379", "password": "", "db": 0 }
}
```

Redis 配置只从 `config.json`（或 `config.docker.json`）读取，不再读取管理库 `t_system_config`。远程模式下：未配置 `redis.addr` 时仅打印提示并降级为本地内存缓存；地址格式非法或连接失败时进程直接启动失败，需修正配置文件后重启。

若本机既没有 MySQL/MariaDB 客户端、也没有正在运行的 `mysql`/`mariadb` 容器，脚本会在初始化管理库前提示安装客户端或自行启动 `mariadb:12` 容器后退出，不会代为安装。

### 自定义配置：外接 MySQL / Redis 与日志持久化

镜像默认使用 SQLite 管理库（`/app/data`），开箱即用。需要外接 MySQL/MariaDB 管理库、Redis 缓存或自定义安全密钥时，挂载自己的 `config.json` 到 `/app/config.json`。示例（运行前替换 `aesKey`、数据库密码等占位内容）：

```json
{
  "isRemote": true,
  "security": {
    "aesKey": "<openssl rand -base64 32 生成的密钥>"
  },
  "db": {
    "type": "mariadb",
    "dsn": "websql:change-me@tcp(mariadb:3306)/websql?charset=utf8mb4&parseTime=true&loc=Asia%2FShanghai",
    "maxOpenConns": 10,
    "maxIdleConns": 3
  },
  "redis": {
    "addr": "redis:6379",
    "password": "",
    "db": 0
  },
  "export": {
    "dir": "./exports"
  }
}
```

- **外接数据库（`db`）**：`type` 填 `mysql` 或 `mariadb`；`dsn` 格式为 `用户:密码@tcp(主机:端口)/库名?charset=utf8mb4&parseTime=true&loc=Asia%2FShanghai`，同一 Docker 网络内主机填容器/服务名，连接宿主机服务填 `host.docker.internal:3306`（Linux 需加 `--add-host=host.docker.internal:host-gateway`）。全新 MySQL/MariaDB 管理库需先建库并导入全量脚本（镜像内 `/app/migrations/mysql_full.sql`，也可从仓库获取）：
  ```bash
  mysql -h <数据库主机> -u root -p -e "CREATE DATABASE IF NOT EXISTS websql DEFAULT CHARSET utf8mb4;"
  mysql -h <数据库主机> -u root -p websql < migrations/mysql_full.sql
  ```
  MySQL/MariaDB 管理库**不会自动迁移**，后续版本升级需管理员手动执行增量脚本；SQLite 管理库自动迁移。
- **Redis（`redis`）**：远程模式下可选；`addr` 留空时仅提示并降级为本地内存缓存（多实例部署时登录会话与权限缓存不共享），地址非法或连接失败会拒绝启动。
- **日志**：容器内固定写入 `/app/logs`（工作目录 `./logs`），按天轮转文件名 `websql-YYYY-MM-DD.log`，自动保留 7 天；应用日志写入文件而非标准输出，因此 `docker logs` 看不到业务日志；需持久化或改存宿主机目录时挂载 `/app/logs`。
- **数据与导出**：`/app/data` 保存管理库（SQLite）、上传文件等运行时数据，`/app/exports` 保存导出文件，建议按需挂载到宿主机目录。

挂载自定义配置与宿主机目录的完整示例：

```bash
docker run -d --name websql -p 8080:80 \
  -v /data/websql/config.json:/app/config.json:ro \
  -v /data/websql/data:/app/data \
  -v /data/websql/exports:/app/exports \
  -v /data/websql/logs:/app/logs \
  websql:latest
```

也可用 `docker-compose.yml` 一并启动 WebSQL、MariaDB 与 Redis（配置文件为上面的 `config.json`，首次初始化自动导入 `migrations/mysql_full.sql`）：

```yaml
services:
  websql:
    image: websql:latest   # 或 ghcr.io/zdtjss/websql:latest
    container_name: websql
    ports:
      - "8080:80"
    volumes:
      - ./config.json:/app/config.json:ro
      - ./data:/app/data
      - ./exports:/app/exports
      - ./logs:/app/logs
    depends_on:
      - mariadb
      - redis
    restart: unless-stopped

  mariadb:
    image: mariadb:12
    container_name: websql-mariadb
    environment:
      MARIADB_ROOT_PASSWORD: change-me-root
      MARIADB_DATABASE: websql
      MARIADB_USER: websql
      MARIADB_PASSWORD: change-me
    volumes:
      - ./mariadb-data:/var/lib/mysql
      - ./migrations/mysql_full.sql:/docker-entrypoint-initdb.d/01-websql.sql:ro
    restart: unless-stopped

  redis:
    image: redis:8
    container_name: websql-redis
    volumes:
      - ./redis-data:/data
    restart: unless-stopped
```

> 生产环境请务必替换 `config.json` 中的 `security.aesKey`（`openssl rand -base64 32` 生成）；远程模式下缺失或非法会直接拒绝启动，内置默认密钥仅用于开箱试用。

### 国内镜像站拉取

国内网络无法直连 `ghcr.io` 时，可通过 NJU 镜像站拉取并打成本地短标签 `websql:latest`（`v*` 发版同时提供版本标签，如 `ghcr.nju.edu.cn/zdtjss/websql:v1.0.0`）：

```bash
docker pull ghcr.nju.edu.cn/zdtjss/websql:latest
docker tag ghcr.nju.edu.cn/zdtjss/websql:latest websql:latest
# 可选：删除代理标签，仅保留本地短名（镜像层仍被 websql:latest 引用）
docker rmi ghcr.nju.edu.cn/zdtjss/websql:latest
```

***

## 七、前端二次开发

```bash
cd web-src && npm install
npm run dev     # 启动开发服务器（热重载）
npm run build   # 构建生产产物到 web-src/dist/
```

> 前端构建产物默认位于 `web-src/dist/`，Web 版将其作为外置 `static/` 目录随包分发，桌面版通过 `scripts/build_release.py` 自动复制到 `cmd/desktop/static/` 并内嵌进二进制。

***

## 八、升级与数据保留

- **Web 版**：重新拉取代码并打包，替换部署目录中的二进制与 `static/`、`migrations/` 目录，保留 `config.json` 与 `nway.sqlite3.db`（或 MySQL 管理库），重启服务。SQLite 管理库会自动迁移；MySQL/MariaDB 管理库需手动执行增量脚本。只读标记与 SSH 配置保存在 `t_system_config`，升级无需额外迁移。
- **桌面版**：重新构建并替换可执行文件即可，用户数据保存在 exe 同目录（`nway.sqlite3.db` 管理库、`logs/` 日志，exe 目录无写权限时日志回退到 `%APPDATA%/WebSQL/logs`），不会丢失。
