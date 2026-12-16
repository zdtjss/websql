# WebSQL

**Open-source, self-hosted, team-ready AI-native database management and analytics platform**

English | [简体中文](README.md)

[![GitHub Release](https://img.shields.io/github/v/release/zdtjss/websql?display_name=tag&sort=semver)](https://github.com/zdtjss/websql/releases/latest)
[![License](https://img.shields.io/github/license/zdtjss/websql)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go)](go.mod)
[![Vue](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vue.js)](web-src/package.json)
[![Docker](https://img.shields.io/badge/GHCR-ghcr.io%2Fzdtjss%2Fwebsql-2496ED?logo=docker)](https://github.com/zdtjss/websql/pkgs/container/websql)
[![Gitee](https://img.shields.io/badge/Gitee-nway%2Fwebsql-C71D23?logo=gitee)](https://gitee.com/nway/websql)

**Deploy once, let the whole team use it from the browser.** Shared database connections, zero client installation, four-level RBAC, and a full audit trail. Ask questions in natural language to get charts and downloadable Excel / PPT / Word / HTML reports. AI write operations are reviewed by a permission agent and protected by tamper-proof approval — **safe enough to let AI write to production databases**.

**Quick links:** [Quick Start](#quick-start) · [One-command Docker](#option-2-docker-one-command) · [Download releases](https://github.com/zdtjss/websql/releases/latest) · [Core features](docs/features.md) · [Gitee mirror](https://gitee.com/nway/websql)

## Why the Web edition is the team default

- **Shared connections, zero installation**: database connections, users, and permissions live in the server-side management database. Deploy once and the whole team uses it from a browser — no client installation or duplicate connection setup.
- **Permissions and audit**: fine-grained RBAC at connection → schema → table → column level. Logins, AI conversations, SQL executions, and write approvals are all recorded for per-user traceability.
- **Convenient, stronger authentication**: password, third-party token, and WebAuthn fingerprint / face quick login. Serve the platform over HTTPS with a browser-trusted certificate (a trusted self-signed certificate or a CA-issued certificate) to enable WebAuthn.
- **Private and offline**: deploy on your own server or intranet, run local Ollama models or any OpenAI-compatible API, with zero telemetry — your data never leaves your infrastructure.
- **Single pure-Go binary**: no JVM or Node runtime required; available as Docker images and multi-platform release packages. The desktop edition (Wails v3) targets individual, fully offline scenarios and shares the same Go backend and Vue frontend.

**Three core differentiators:**

- **Reports in one sentence**: natural language question → automatic data retrieval → nine native chart types → direct download as Excel / PPT / Word / HTML, rendered natively in Go without Python.
- **Bold enough to let AI write**: a permission agent reviews every operation, risky SQL triggers an interrupt-and-approve flow (the SQL is held by the server and cannot be altered by the frontend), four-level RBAC, and full audit logging.
- **Complete classic DBA toolkit**: MySQL / MariaDB / Oracle / SQLite, SSH bastion tunnels, ER diagrams, data dictionaries, schema diff, data sync, backup and restore, read-only connections, and temporary write unlock.

**Real screenshots of AI conversations** (natural language Q&A → chart visualization → write approval → report export → image understanding)

| Natural language Q&A: automatic retrieval, result table, and trend summary | Smart visualization: conclusion first, then Mermaid charts |
| --- | --- |
| ![Natural language Q&A](docs/AI对话-自然语言问数.png) | ![Mermaid chart visualization](docs/AI对话-图表可视化.png) |

| Risky write interrupted for approval: SQL stays on the server, the frontend can only confirm or cancel | Report-grade export: generate a downloadable PPT deck in one sentence |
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

**Navigation:** [Comparison](#how-we-differ) · [Quick Start](#quick-start) · [Deployment forms](#deployment-forms-web-team-default-and-desktop) · [Core features](#core-features) · [Database support](#database-support) · [Tech stack](#tech-stack) · [Development and testing](#development-and-testing) · [Documentation](#documentation)

***

## How we differ

| Tool | Typical positioning | Where WebSQL differs |
| --- | --- | --- |
| Navicat / DBeaver / DataGrip | Mature desktop database clients; AI capabilities depend on edition or plugins | Deploy the Web edition once and the whole team shares it in a browser; AI writes come with permission review, tamper-proof approval, and four-level RBAC; desktop and web editions share one codebase; MIT license |
| Chat2DB and similar AI SQL tools | AI SQL generation as the entry point, with some capabilities in commercial editions | Fully MIT open source; focused on a **safe AI write loop** (permission agent, server-held SQL, column-level permissions, audit); Ollama offline support and a single pure-Go self-hosted binary |
| NL2SQL frameworks (Vanna, etc.) | SDKs for developers to build Q&A / data retrieval | A complete out-of-the-box platform: connection management, DDL, import/export, RBAC, audit, cross-database joins, and report export in one system |

> This table is a selection-oriented positioning comparison. Capabilities of comparable projects are subject to their official public information and current releases. For a detailed feature-by-feature comparison, see [comparison](docs/comparison.md).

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
# 1. Extract and start the server (WebSql.exe on Windows)
./WebSql -port 8080
# 2. Open http://localhost:8080 in your browser (or double-click startup.bat on Windows)
```

The package ships with a fresh SQLite management database, migration scripts, frontend assets, and `skills/` — extract and run. Skill export and docx/pdf parsing require Python: `setup-python.sh` / `setup-python.bat` downloads and installs it on first launch (skippable). Standard report export works without Python because it is rendered natively in Go.

> The desktop edition (Wails v3) depends on CGO and must be built on the target platform; see [Deployment and build](docs/deployment.md).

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

Open `http://localhost:8080` in your browser. The default administrator is `admin` with initial password `Nway@12345` — **change it immediately after the first login**.

- The image uses a SQLite management database by default and works out of the box. To use MySQL / MariaDB management database, Redis, or a custom `security.aesKey`, mount your own config file:
  ```bash
  docker run -d --name websql -p 8080:80 \
    -v /path/to/config.json:/app/config.json:ro \
    -v websql-data:/app/data ghcr.io/zdtjss/websql:latest
  ```
- In production, replace `security.aesKey` in `config.json` (generate with `openssl rand -base64 32`); the built-in value is for quick trials only.

### Option 3: Build from source

**Requirements**: Go 1.27+, Node.js 22.18+, Python 3.8+.

```bash
git clone https://github.com/zdtjss/websql.git
cd websql

# Interactive all-in-one packaging (Web / desktop; downloads Go and Node automatically if missing)
python scripts/build_release.py

# Docker image (multi-stage build, no pre-compilation required)
docker build --build-arg VERSION=dev -t websql .
```

For full parameters, Python packaging modes, and desktop build commands, see **[Deployment and build](docs/deployment.md)**.

***

## Deployment forms: Web (team default) and Desktop

> Choose the **Web edition** for team collaboration, multi-user permission control, and operation audit. The desktop edition suits individual, fully offline use; both share the same backend and frontend code.

| Dimension | Web edition (team default) | Desktop edition (personal / offline) |
| --------- | ------------------------------ | --------------------------------------- |
| **Access** | Browser over HTTP / HTTPS | Wails v3 WebView2 native window |
| **Installation** | Zero client install: deploy the server once and team members use it from a browser | Install the desktop client (double-click to run; Windows requires the WebView2 runtime) |
| **Authentication** | Password / fingerprint · face / third-party token | No login; runs automatically as the local user |
| **Permission model** | Four-level RBAC | Local mode with full permissions |
| **Connection management** | Connections are stored centrally in the server management database, shared across the team, isolated by permissions — no per-user setup | Connections are stored in local SQLite and only visible on this machine |
| **Operation audit** | Logins, AI conversations, SQL executions, and write approvals are all recorded per user | — (single local user; no cross-user traceability) |
| **Management database** | MySQL / MariaDB / SQLite | SQLite (pure Go, zero external dependencies) |
| **Report rendering** | Native Go rendering; Python optional | Native Go rendering; optional bundled Python runtime at build time |
| **Data persistence** | Server-side local storage | SQLite management database next to the executable; survives restarts |
| **Typical scenarios** | Enterprise team sharing, remote operations, multi-user permission control | Individual developers, quick local operations, air-gapped environments |

The Web edition is compiled in pure Go (`CGO_ENABLED=0`); migration scripts and frontend assets ship with the package, cross-compilation to Windows / Linux / macOS is supported, and a runtime `Dockerfile` is included. Users, connections, permissions, and audit data are stored in the server management database and isolated by four-level permissions on a shared instance. The desktop edition is built on Wails v3, embeds all assets via `go:embed`, runs as a single instance, and starts with a double-click.

***

## Core features

### AI analytics engine

Built on ByteDance **Eino ADK v0.9.22** `ChatModelAgent`, covering the end-to-end loop of understanding → generation → execution → error recovery → presentation:

- Natural language questions automatically fetch table schemas, generate dialect-correct SQL, and execute it; SSE streams analysis progress and tool calls
- `cross_db_join` performs a server-side hash join across two connections and returns only match statistics, aggregates, and a small sample
- Uploaded files are validated and stored first, then parsed on demand (xlsx / csv / docx / pdf / images / videos) and can be correlated with database results
- Model capabilities (`vision` / `video`) prefer explicit configuration with name-based fallback; two-stage gating on upload and send
- ReAct self-correction plus error-type-aware retry with backoff for model calls (429 / 5xx / timeout retried; 401 / 403 not retried)
- Context engineering: summary compression, offloading large results to disk, dataset materialization, and automatic repair of dangling tool_calls

### Dual-agent security

- The **SQLAgent** main agent runs a **15-layer middleware chain** (13 always-on + 2 filesystem / skill layers assembled by environment), covering tool calls, permissions, approval, error recovery, context governance, and sandbox isolation
- The **PermissionAgent** independently reviews every data operation against connection → schema → table → column permissions; when the LLM is unavailable or times out it falls back to programmatic checks, and high-risk writes are reviewed again by code at table level
- **Tamper-proof approval flow**: write operations are interrupted immediately; the original parameters are kept in a server-side CheckPoint, and the frontend can only confirm or cancel — it cannot rewrite SQL. Multiple risky statements can be selected individually
- **Audit trail**: AI writes, agent tool calls, and SQL editor executions each have independent switches, retained for 90 days by default

### Smart report generation

- Four formats — Excel (with charts) / PPT / Word / HTML — and nine native chart types (editable in Word / PPT / Excel, inline SVG in HTML)
- Native Go rendering (OOXML / excelize / inline SVG), works offline without Python
- Extended Markdown syntax: `kpi` metric cards, `chart`, `table`, callouts, and page breaks
- Advanced export `export_by_code` generates PDF / CSV / Markdown / XML / ZIP only in desktop / local mode with Python and OS-level isolation available (not registered in remote mode)

### Classic database management

- CodeMirror 6 SQL editor with schema-aware autocomplete, EXPLAIN and AI optimization panels, and server-side cancellation
- Data browsing / filtering / import-export, result pagination, table structure change preview and execution, read-only connections, and 5-minute temporary write unlock
- SSH bastion tunnels, database account and privilege management (MySQL / MariaDB / Oracle)
- Bidirectional ER diagrams, data dictionaries, backup and restore, schema diff, data sync, global search, real-time performance monitoring, and SQL favorites

### Permissions, authentication, and audit

- Four-level RBAC (connection — schema — table — column), most-specific-wins; permission descriptions are injected into the AI prompt
- Three authentication methods: password / WebAuthn fingerprint · face / third-party token (WebAuthn requires an HTTPS certificate trusted by the browser); local mode requires no login
- Tiered rate limits for login, AI, and regular APIs; connection strings and sensitive error parameters are masked before logging (query results and exported files keep original data)
- Driver errors are normalized into stable `WEBSQL-DB-xxxx` error codes; raw messages stay in server logs only

For the complete capability list, the 15-layer middleware table, tool list, and code index, see **[Core features in detail](docs/features.md)**.

***

## Database support

| Database | Query | Write | Import / Export | Schema editing & DDL | Performance monitoring | User & privilege management | AI dialect support |
| --------------- | -- | --- | ---- | --------- | ---- | ------- | ------- |
| MySQL / MariaDB | ✓  | ✓   | ✓    | ✓         | ✓    | ✓       | ✓       |
| Oracle          | ✓  | ✓   | ✓    | ✓         | —    | ✓       | ✓       |
| SQLite          | ✓  | ✓   | ✓    | ✓         | —    | —       | ✓       |

> Performance monitoring is MySQL / MariaDB only; user and privilege management supports MySQL / MariaDB / Oracle; SQLite has no user system or stored procedures. Read-only connections work with all supported databases; SSH tunnels work with TCP connections such as MySQL / MariaDB / Oracle.
>
> Known limitation (tracked as defect DEF-001 in `docs/测试用例/00-总览与覆盖矩阵.md`): creating, renaming, or truncating tables under "Table Management" currently uses MySQL dialect and fails on SQLite (Oracle not yet tested); dropping tables works on SQLite. Field and index changes use server-side dialect generation and are not affected.

***

## Tech stack

| Area | Choice |
| ------- | --------------------------------------------------- |
| **Agent framework** | ByteDance Eino ADK (ChatModelAgent + interrupt/resume + CheckPoint + middleware chain) |
| **LLM support** | OpenAI-compatible APIs + local Ollama, with vision / video capability declarations and error-type retry backoff |
| **Backend** | Go 1.27; management database SQLite / MySQL / MariaDB; managed databases MySQL / MariaDB / Oracle / SQLite |
| **Desktop framework** | Wails v3 (Go + WebView2, single instance, system theme, taskbar notifications) |
| **Frontend** | Vue 3.5 + TypeScript 6 + Element Plus + Vite 8 |
| **SQL editor** | CodeMirror 6 + lang-sql |
| **Visualization** | ECharts 6 + AntV X6 + Mermaid + KaTeX |
| **Report rendering** | Native Go (excelize / OOXML / inline SVG) + optional Python Skills (python-pptx / python-docx / matplotlib) |
| **Transport & security** | HTTP / SSE, AES, WebAuthn passkeys, SSH tunnels (x/crypto/ssh) |

***

## Project structure

```text
cmd/desktop/      Desktop entry (Wails v3), assets embedded via go:embed
docker/          Default Docker image config (SQLite management database)
internal/
  ai/agent/      Agent wiring, permission review, approval interrupts, report export
  app/           Connections, SQL, DDL, monitoring, permissions, system settings, etc.
  audit/         Audit logs
web-src/         Vue 3 + TypeScript frontend source
static/          Web frontend static assets
skills/          Skill packages (template layout, cross-database analysis, etc.)
migrations/      Management database migrations (auto-applied on SQLite)
scripts/         Build, packaging, and migration scripts
docs/            Screenshots, design and deployment docs
.github/         CI and release workflows
```

Code size: 252 Go source files (~66k lines, plus 106 test files) and 132 frontend source files (65 `.vue` + 67 `.ts`, ~38k lines). No telemetry code.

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

# Release packages and images (interactive; Web or desktop; Go / Node.js prepared automatically)
python scripts/build_release.py
docker build -t websql .
```

> Frontend changes require `npm run build` to produce `dist/`, then syncing to `static/` for the Web edition and `cmd/desktop/static/` for the desktop edition before they take effect on a running server.

The desktop and Web editions share the same business code; new features should consider both. See [AGENTS.md](AGENTS.md) (Chinese) for agent runtime conventions.

### Release process

Pushing a `v*` tag triggers the [Release workflow](.github/workflows/release.yml): it builds Web release packages for all platforms, creates a GitHub Release, and pushes `linux/amd64` and `linux/arm64` images to GHCR (tags `latest` and the version number). PRs and main-branch commits run backend tests, frontend checks, and Docker build validation via the [CI workflow](.github/workflows/ci.yml).

***

## Documentation

> Docs are currently written in Chinese.

| Document | Contents |
| --------------------------------- | ------------------------ |
| [Core features in detail](docs/features.md) | Feature list, 15-layer middleware, tool list, key implementation index |
| [Deployment and build](docs/deployment.md) | Prerequisites, packaging script, Python modes, Docker, upgrades |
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
