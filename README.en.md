# WebSQL

**Open-source, self-hosted, team-ready AI-native database management and analytics platform**

English | [简体中文](README.md)

[![GitHub Release](https://img.shields.io/github/v/release/zdtjss/websql?display_name=tag&sort=semver)](https://github.com/zdtjss/websql/releases/latest)
[![License](https://img.shields.io/github/license/zdtjss/websql)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go)](go.mod)
[![Vue](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vue.js)](web-src/package.json)
[![Docker](https://img.shields.io/badge/GHCR-ghcr.io%2Fzdtjss%2Fwebsql-2496ED?logo=docker)](https://github.com/zdtjss/websql/pkgs/container/websql)
[![Gitee](https://img.shields.io/badge/Gitee-nway%2Fwebsql-C71D23?logo=gitee)](https://gitee.com/nway/websql)

Deploy once and the whole team uses it from a browser: connections, users, and permissions live in the server management database, with four-level RBAC (connection → schema → table → column) and a full audit trail. Ask in natural language to get charts and downloadable Excel / PPT / Word / HTML reports; AI write operations run only after permission-agent review and tamper-proof approval.

**Why WebSQL**

- **Reports in one sentence**: natural language question → automatic data retrieval → nine native chart types → direct download as Excel / PPT / Word / HTML, rendered natively in Go without Python.
- **Safe AI writes**: a permission agent reviews every operation + interrupt-and-approve flow for risky SQL (the SQL is held by the server and cannot be altered by the frontend) + four-level RBAC + full audit trail.
- **Team-ready, zero install**: deploy the Web edition once and members share connections and permissions in a browser; the desktop edition is for personal offline use.
- **Admin cockpit at a glance**: an admin-only view of usage stats, multi-instance runtime status, management DB and connection pool trends, with direct access to live database monitoring — aggregated data only.
- **Complete classic DBA toolkit**: MySQL / MariaDB / Oracle / SQLite, SSH tunnels, ER diagrams, data dictionaries, schema diff, data sync, backup and restore, read-only connections, and more.

Quick links: [Quick Start](#quick-start) · [Core features](#core-features) · [Database support](#database-support) · [Download releases](https://github.com/zdtjss/websql/releases/latest) · [Feature details](docs/features.md) · [Gitee mirror](https://gitee.com/nway/websql)

> For differences from Navicat / DBeaver / DataGrip, Chat2DB, Vanna, and similar tools, see [Comparison](docs/comparison.md).

***

## Screenshots

**AI conversations** (real screenshots: natural language Q&A → chart visualization → write approval → report export → image understanding)

| Natural language Q&A: automatic retrieval, result table, and trend summary | Smart visualization: conclusion first, then Mermaid charts |
| --- | --- |
| ![Natural language Q&A](docs/AI对话-自然语言问数.png) | ![Mermaid chart visualization](docs/AI对话-图表可视化.png) |

| Risky write interrupted for approval: SQL stays on the server, the frontend can only confirm or cancel | Report-grade export: generate a downloadable PPT in one sentence |
| --- | --- |
| ![Write operation approval](docs/AI对话-写操作审批.png) | ![Report export](docs/AI对话-报告导出.png) |

Image understanding: upload a screenshot and a multimodal model identifies UI elements and explains them one by one

![Image understanding](docs/AI对话-图像理解.png)

> All screenshots are from real runs (text model: `nemotron-3-ultra:cloud`; text + image model: `gemma4:cloud`; OpenAI-compatible API), with no post-processing.

**Classic database management**

| Schema-aware autocomplete | Batch data import |
| --- | --- |
| ![Schema-aware autocomplete](docs/自动提示.png) | ![Batch import](docs/导表.png) |

| Online table structure editing | Fingerprint / face quick login |
| --- | --- |
| ![Edit table definition](docs/修改表定义.png) | ![Fingerprint login dialog](docs/指纹识别对话框.png) |

Admin cockpit: usage overview, 7-day operation trend, instance runtime metrics, and connection pool trends

![Admin cockpit](docs/管理员驾驶舱.png)

***

## Quick Start

### Option 1: Download a release package (recommended)

Download the Web edition package for your platform from [GitHub Releases](https://github.com/zdtjss/websql/releases/latest) (no Go / Node installation required):

| Platform | Artifact |
| --- | --- |
| Windows (amd64) | `websql-web-windows-amd64.zip` |
| Linux (amd64 / arm64) | `websql-web-linux-amd64.zip` / `websql-web-linux-arm64.zip` |
| macOS (amd64 / arm64) | `websql-web-macos-amd64.zip` / `websql-web-macos-arm64.zip` |

```bash
# Extract and start (WebSql.exe on Windows; or double-click startup.bat)
./WebSql -port 8080
# Open http://localhost:8080 — default admin admin / 123456; change the password immediately after first login
```

The package ships with a pre-populated SQLite management database, migration scripts, frontend assets, and `skills/` — extract and run. Skill export and docx/pdf parsing require Python: `setup-python.sh` / `setup-python.bat` downloads and installs it on first launch (skippable). Standard report export is rendered natively in Go and works without Python.

### Option 2: Docker one-command

Images are hosted on GHCR for `linux/amd64` and `linux/arm64`:

```bash
docker run -d --name websql \
  -p 8080:80 \
  -v websql-data:/app/data \
  -v websql-exports:/app/exports \
  -v websql-logs:/app/logs \
  ghcr.io/zdtjss/websql:latest
```

If `ghcr.io` is unreachable, pull from the mirror and tag it locally (`v*` releases also publish version tags such as `ghcr.nju.edu.cn/zdtjss/websql:v1.0.0`):

```bash
docker pull ghcr.nju.edu.cn/zdtjss/websql:latest
docker tag ghcr.nju.edu.cn/zdtjss/websql:latest websql:latest
```

Open `http://localhost:8080` in your browser. The default administrator is `admin` with initial password `123456` — **change it immediately after the first login**.

The image uses a SQLite management database by default and works out of the box. For an external MySQL / MariaDB management database, Redis, a custom `security.aesKey`, log persistence, and a docker-compose example, see [Deployment and build](docs/deployment.md). In production, always replace `security.aesKey` (generate with `openssl rand -base64 32`).

### Option 3: Build from source

**Requirements**: Go 1.27+, Node.js 22.18+, Python 3.8+ (the packaging script downloads Go / Node automatically if missing or outdated).

```bash
git clone https://github.com/zdtjss/websql.git
cd websql

python scripts/build_release.py   # interactive build for Web / desktop packages
python scripts/build_docker.py    # build the Docker image
```

The desktop edition (Wails v3) depends on CGO and must be built on the target platform. For full parameters, Python packaging modes, and upgrades, see [Deployment and build](docs/deployment.md).

***

## Deployment forms: Web (team default) and Desktop

The Web edition targets team collaboration and multi-user permission control; the desktop edition targets personal, offline use. Both share the same backend and frontend code.

| Dimension | Web edition (team default) | Desktop edition (personal / offline) |
| --- | --- | --- |
| Access | Browser (TLS terminated by a front nginx in production) | Wails v3 native window, double-click to run |
| Users & permissions | Password / fingerprint · face / third-party token; four-level RBAC | No login; local mode with full permissions |
| Connections & audit | Centrally managed, team-shared connections; full audit trail | Connections stored in local SQLite; single local user |
| Management database | MySQL / MariaDB / SQLite | SQLite (pure Go, zero external dependencies) |
| Typical scenarios | Team sharing, remote operations, multi-user permission control | Individual developers, local operations, air-gapped environments |

***

## Core features

### AI analytics

- Natural language questions automatically fetch table schemas, generate dialect-correct SQL, and execute it; SSE streams analysis progress and tool calls
- Cross-database joins (`cross_db_join`) run a server-side Hash Join and return only match statistics, aggregates, and a small sample
- Uploaded xlsx / csv / docx / pdf / images / videos are parsed on demand and can be correlated with database query results
- Failed tool calls are analyzed and corrected automatically; model calls retry with backoff by error type

### Security and permissions

- PermissionAgent independently reviews every data operation against connection → schema → table → column permissions
- Risky write operations are interrupted for approval: SQL and original parameters are held by the server, the frontend can only confirm or cancel and cannot alter SQL; multiple risky statements can be selected individually
- Logins, AI conversations, SQL executions, and write approvals are all audited with independent switches and a 90-day default retention
- Three authentication methods: password / WebAuthn fingerprint · face / third-party token (WebAuthn requires an HTTPS certificate trusted by the browser, provided by a front nginx in production); local mode requires no login

### Smart reports

- Four formats — Excel (with charts) / PPT / Word / HTML — and nine native chart types (editable in Word / PPT / Excel, inline SVG in HTML)
- Native Go rendering (OOXML / excelize / inline SVG), works offline without Python
- Reports support extended syntax such as KPI cards, charts, data tables, callouts, and page breaks
- In desktop / local mode with Python and OS-level isolation available, `export_by_code` generates PDF / CSV / Markdown / XML / ZIP

### Classic database management

- CodeMirror 6 SQL editor with schema-aware autocomplete, EXPLAIN and AI optimization panels, and server-side cancellation
- Data browsing / filtering / import-export, result pagination, table structure change preview and execution, read-only connections, and 5-minute temporary write unlock
- SSH bastion tunnels and database account / privilege management (MySQL / MariaDB / Oracle)
- ER diagrams, data dictionaries, backup and restore, schema diff, data sync, global search, real-time performance monitoring (MySQL / MariaDB), and SQL favorites

### Admin cockpit

- Usage overview: users / roles / connections, AI sessions, today's executions, failed operations, and 24-hour active users, plus a 7-day operation trend
- Multi-instance runtime: heartbeats aggregate all instances with online status and host / container CPU, memory, load, IO, network, and Goroutine metrics across 1h / 6h / 24h / 7d trends
- Management DB & connection pools: status, version, and pool usage on one screen; pool trends per connection with database version and directory
- Database monitoring: switch connections / databases inside the cockpit and reuse the live performance monitoring tabs (MySQL / MariaDB)
- Admin-only view: the API returns aggregated data only, never SQL text, usernames, connection addresses, or API keys

> For the complete capability list, tool list, and implementation notes, see **[Core features in detail](docs/features.md)**.

***

## Database support

| Database | Query | Write | Import / Export | Schema editing & DDL | Performance monitoring | User & privilege management | AI dialect support |
| --------------- | -- | --- | ---- | --------- | ---- | ------- | ------- |
| MySQL / MariaDB | ✓  | ✓   | ✓    | ✓         | ✓    | ✓       | ✓       |
| Oracle          | ✓  | ✓   | ✓    | ✓         | —    | ✓       | ✓       |
| SQLite          | ✓  | ✓   | ✓    | ✓         | —    | —       | ✓       |

> Performance monitoring is MySQL / MariaDB only; user and privilege management supports MySQL / MariaDB / Oracle; SQLite has no user system or stored procedures. Read-only connections work with all supported databases; SSH tunnels work with TCP connections such as MySQL / MariaDB / Oracle.
>
> Known limitation: creating, renaming, or truncating tables under "Table Management" is currently unavailable on SQLite (Oracle not yet tested); field and index changes use server-side dialect generation and are not affected.

***

## Tech stack

Go 1.27 + Gin · Vue 3.5 + TypeScript + Element Plus · Wails v3 · Eino ADK · CodeMirror 6 · ECharts / AntV X6 / Mermaid · SQLite / MySQL / MariaDB / Oracle

***

## Development and testing

```bash
# Backend
go test ./...

# Frontend
cd web-src
npm install
npm run dev         # hot-reload dev server
npm run test        # vitest
npm run type-check  # vue-tsc
npm run build       # outputs to web-src/dist/
```

> Frontend changes require `npm run build` and syncing `dist/` to `static/` for the Web edition or `cmd/desktop/static/` for the desktop edition to take effect.

The desktop and Web editions share the same business code; new features should consider both. For agent runtime conventions, see [AGENTS.md](AGENTS.md) (Chinese). Pushing a `v*` tag triggers the [Release workflow](.github/workflows/release.yml) to build all-platform packages and push GHCR images; PRs and main-branch commits run backend tests, frontend checks, and Docker build validation via the [CI workflow](.github/workflows/ci.yml).

***

## Documentation

> Docs are currently written in Chinese.

| Document | Contents |
| --------------------------------- | ------------------------ |
| [Core features in detail](docs/features.md) | Feature list, agent tools, key implementation index |
| [Deployment and build](docs/deployment.md) | Prerequisites, packaging scripts, Python modes, Docker, upgrades |
| [FAQ](docs/faq.md) | Build, startup, models, Python, read-only connections, SSH, etc. |
| [Comparison](docs/comparison.md) | Feature-by-feature comparison with traditional tools, open-source and self-control advantages |
| [SECURITY.md](SECURITY.md) | Security policy and vulnerability reporting |
| [CHANGELOG.md](CHANGELOG.md) | Release notes |
| [AGENTS.md](AGENTS.md) | AI agent runtime conventions |

***

## Contributing and security

Issues and Pull Requests are welcome. Before submitting, make sure `go test ./...`, `npm run test`, and `npm run type-check` pass, and keep both the Web and desktop editions compatible.

Please do not open public issues for security vulnerabilities; follow [SECURITY.md](SECURITY.md) to contact the maintainers privately.

If WebSQL helps you, please give it a Star and share it with colleagues choosing an AI database tool that can safely query and write data.

***

## License

[MIT](LICENSE)
