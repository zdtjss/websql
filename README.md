# WebSQL

**开源自托管 · 面向团队的 AI 原生数据库管理与智能分析平台**

简体中文 | [English](README.en.md)

[![GitHub Release](https://img.shields.io/github/v/release/zdtjss/websql?display_name=tag&sort=semver)](https://github.com/zdtjss/websql/releases/latest)
[![License](https://img.shields.io/github/license/zdtjss/websql)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go)](go.mod)
[![Vue](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vue.js)](web-src/package.json)
[![Docker](https://img.shields.io/badge/GHCR-ghcr.io%2Fzdtjss%2Fwebsql-2496ED?logo=docker)](https://github.com/zdtjss/websql/pkgs/container/websql)
[![Gitee](https://img.shields.io/badge/Gitee-nway%2Fwebsql-C71D23?logo=gitee)](https://gitee.com/nway/websql)

部署一次即可供团队共用：连接、用户与权限集中存放在服务端管理库，成员零安装，支持连接 → Schema → 表 → 列四级 RBAC 与全链路操作审计；自然语言问数可生成图表并导出 Excel / PPT / Word / HTML 报告，AI 写操作经权限智能体审核与防篡改审批后执行。

***

## 同类工具对比优势

**一句话定位**：传统桌面客户端（Navicat / DBeaver / DataGrip）成熟但缺 AI 与团队级权限，AI SQL 工具（Chat2DB 等）多止步于「生成 SQL」且部分能力在商业版，NL2SQL 框架（Vanna 等）只是取数 SDK；WebSQL 把 **AI 安全写库、一句话出报告、团队共享与完整 DBA 能力** 做进同一套 MIT 开源的自托管平台。

**四大核心优势：**

- **一句话出报告**：自然语言问数 → 自动取数 → 九种原生图表 → Excel / PPT / Word / HTML 直接下载；Go 原生渲染、不依赖 Python，无需像传统工具那样导出数据后手工做表制图。
- **敢让 AI 写库**：权限智能体逐次审核 + 危险 SQL 中断审批（SQL 由服务端保管，前端无法篡改）+ 连接 → Schema → 表 → 列四级 RBAC + 全链路审计，把「AI 生成 SQL 直接执行」升级为可放心的写入闭环。
- **团队共享、零安装**：Web 版部署一次，连接、用户、权限与审计集中在服务端管理库，成员浏览器直接共用；传统客户端需逐台安装、各自维护连接，权限通常只到连接级。
- **完整的经典 DBA 能力**：MySQL / MariaDB / Oracle / SQLite，SSH 跳板机、ER 图、数据字典、结构对比、数据同步、备份恢复、只读连接与临时写解锁，不因强调 AI 而牺牲传统数据库管理体验。

| 对比维度 | 同类工具常见情况 | WebSQL 优势 |
| --- | --- | --- |
| AI 写操作安全 | 生成 SQL 后直接执行，安全依赖操作人员自觉 | 权限智能体审核 + 防篡改审批 + 四级 RBAC + 审计留痕，可放心开放写权限 |
| 报告产出 | 导出数据，手工制图并拼装文档 | 一句话生成含图表的 Excel / PPT / Word / HTML，Go 原生渲染 |
| 协作与部署 | 桌面客户端逐台安装、连接各自维护 | 部署一次全员浏览器共用，连接与权限服务端集中管理；另有桌面版供个人离线使用 |
| 权限与认证 | 以连接级权限为主 | 连接—Schema—表—列四级 RBAC + 密码 / WebAuthn 指纹·面容 / 第三方 Token |
| 开源与自主可控 | 商业授权或社区版功能受限，部分能力需上云 | MIT 全功能开源、无「企业版」限制、零遥测；数据不出服务器，可接本地推理模型离线运行 |
| 经典 DBA 能力 | AI 工具偏问答取数，传统工具缺 AI 深度 | 两类能力同一平台：DDL、导入导出、ER 图、结构对比、数据同步、备份恢复一应俱全 |

> 以上为选型视角的优势对比，各同类项目的具体能力以其官方公开信息与实际版本为准。更细的逐项对比见 [对标分析](docs/comparison.md)。

***

快速入口：[快速开始](#快速开始) · [Docker 一键启动](#方式二docker-一键启动) · [下载发行包](https://github.com/zdtjss/websql/releases/latest) · [核心能力](docs/features.md) · [Gitee 镜像](https://gitee.com/nway/websql)

***

**AI 智能对话实拍**（自然语言问数 → 图表可视化 → 写操作审批 → 报告导出 → 图像理解）

| 自然语言问数：自动取数、结果表格与趋势结论 | 智能可视化：先结论后 Mermaid 图表 |
| --- | --- |
| ![自然语言问数](docs/AI对话-自然语言问数.png) | ![Mermaid 图表可视化](docs/AI对话-图表可视化.png) |

| 危险写操作中断审批：SQL 由服务端保管，前端只能确认或取消 | 报告级导出：一句话生成可下载的 PPT 汇报材料 |
| --- | --- |
| ![写操作审批中断](docs/AI对话-写操作审批.png) | ![报告级导出](docs/AI对话-报告导出.png) |

图像理解：上传截图，多模态模型识别界面要素并逐项说明

![图像理解](docs/AI对话-图像理解.png)

> 以上截图均为真实运行效果（模型：`nemotron-3-ultra:cloud` 文本、`gemma4:cloud` 文本 + 图像，OpenAI 兼容协议），未做后期处理。

**经典数据库管理**

| Schema 感知智能补全 | 批量导表 |
| --- | --- |
| ![Schema 感知智能补全](docs/自动提示.png) | ![批量导表](docs/导表.png) |

| 表结构在线编辑 | 指纹 / 面容快捷登录 |
| --- | --- |
| ![表结构在线编辑](docs/修改表定义.png) | ![指纹识别登录](docs/指纹识别对话框.png) |

**快速导航**：[同类工具对比优势](#同类工具对比优势) · [快速开始](#快速开始) · [部署形态](#部署形态web-版团队首选与桌面版) · [核心能力](#核心能力) · [数据库支持](#数据库支持) · [技术栈](#技术栈) · [开发与测试](#开发与测试) · [文档导航](#文档导航)

## 快速开始

### 方式一：下载发行包（推荐）

在 [GitHub Releases](https://github.com/zdtjss/websql/releases/latest) 下载对应平台的 Web 版压缩包（无需安装 Go / Node）：

| 平台 | 产物 |
| --- | --- |
| Windows (amd64) | `websql-web-windows-amd64.zip` |
| Linux (amd64 / arm64) | `websql-web-linux-amd64.zip` / `websql-web-linux-arm64.zip` |
| macOS (amd64 / arm64) | `websql-web-macos-amd64.zip` / `websql-web-macos-arm64.zip` |

```bash
# 1. 解压后进入目录，启动（Windows 为 WebSql.exe）
./WebSql -port 8080
# 2. 浏览器访问 http://localhost:8080（Windows 也可双击 startup.bat）
```

发行包内含全新 SQLite 管理库、迁移脚本、前端静态资源与 `skills/`，解压即可启动。Skill 导出与 docx/pdf 解析需要 Python：包内 `setup-python.sh` / `setup-python.bat` 首次启动时自动下载安装并可跳过，不安装时标准报告导出仍可正常使用（Go 原生渲染）。

> 桌面版（Wails v3）因依赖 CGO 需在目标平台构建，见 [部署与构建](docs/deployment.md)。

### 方式二：Docker 一键启动

镜像托管在 GHCR，支持 `linux/amd64` 与 `linux/arm64`：

```bash
docker run -d --name websql \
  -p 8080:80 \
  -v websql-data:/app/data \
  -v websql-exports:/app/exports \
  -v websql-logs:/app/logs \
  ghcr.io/zdtjss/websql:latest
```

浏览器打开 `http://localhost:8080`，默认管理员账号 `admin`，初始密码 `Nway@12345`，**首次登录后请立即修改密码**。

- 镜像默认使用 SQLite 管理库，开箱即用；需要 MySQL / MariaDB 管理库、Redis 或自定义 `security.aesKey` 时，挂载自己的配置文件：
  ```bash
  docker run -d --name websql -p 8080:80 \
    -v /path/to/config.json:/app/config.json:ro \
    -v websql-data:/app/data ghcr.io/zdtjss/websql:latest
  ```
- 生产环境请替换 `config.json` 中的 `security.aesKey`（`openssl rand -base64 32` 生成），内置值仅用于开箱试用。

### 方式三：源码构建

**环境要求**：Go 1.27+、Node.js 22.18+、Python 3.8+。

```bash
git clone https://github.com/zdtjss/websql.git
cd websql

# 一体化交互式打包（Web 版 / 桌面版；Go、Node 缺失时自动下载解压使用）
python scripts/build_release.py

# Docker 镜像（前后端由 scripts/build_docker.py 本机构建后打包，镜像内不编译源码）
python scripts/build_docker.py
```

完整参数、Python 打包模式与桌面版构建命令见 **[部署与构建](docs/deployment.md)**。

***

## 部署形态：Web 版（团队首选）与桌面版

> 团队协作、多用户权限管控与操作审计请选择 **Web 版**：部署一次、成员零安装，用浏览器即可共享服务端集中管理的连接与四级 RBAC 权限，全链路审计按用户追溯，并支持 WebAuthn 指纹 / 面容快捷登录（需配置浏览器信任的 HTTPS 证书）；桌面版适合个人单机与完全离线场景，两者共享同一套前后端代码。

| 维度 | Web 版（团队首选） | 桌面版（个人 / 离线） |
| --------- | ------------------------------ | --------------------------------------- |
| **访问方式** | 浏览器访问 HTTP / HTTPS | Wails v3 WebView2 原生窗口 |
| **安装部署** | 客户端零安装：服务端部署一次，成员用浏览器直接使用 | 需安装桌面客户端（双击即用，Windows 需 WebView2 运行时） |
| **用户认证** | 密码 / 指纹·面容 / 第三方 Token | 免登录，自动以本地用户身份运行 |
| **权限模式** | 四级 RBAC 权限控制 | 本地模式，拥有全部权限 |
| **连接管理** | 连接集中存放在服务端管理库，团队共享复用并按权限隔离，无需每人重复配置 | 连接保存在本地 SQLite，仅本机使用 |
| **操作审计** | 登录、AI 对话、SQL 执行与写操作审批全链路留痕，可按用户追溯 | —（单用户本地运行，无跨用户追溯场景） |
| **管理库** | MySQL / MariaDB / SQLite | SQLite（纯 Go 实现，零外部依赖） |
| **报告排版** | Go 原生渲染；Python 可选 | Go 原生渲染；构建时可选捆绑 Python 运行时 |
| **数据持久化** | 服务器本地存储 | exe 同目录 SQLite 管理库，重启不丢失 |
| **适用场景** | 企业团队共享、远程运维、多用户权限管控 | 个人开发者、本地快速操作、涉密离线环境 |

Web 版纯 Go 编译（`CGO_ENABLED=0`），迁移脚本与前端资源随包分发，支持 Windows / Linux / macOS 交叉编译，内置运行时 `Dockerfile`（本机构建产物后打包）；用户、连接、权限与审计数据统一落在服务端管理库，多人共享同一实例并按四级权限隔离。桌面版基于 Wails v3，资源通过 `go:embed` 全量内嵌，单实例运行，双击即用。

***

## 核心能力

### AI 智能分析引擎

以字节跳动 **Eino ADK v0.9.22** 的 `ChatModelAgent` 为内核，构建「理解 → 生成 → 执行 → 纠错 → 呈现」的端到端链路：

- 自然语言提问自动获取表结构、生成方言 SQL 并执行；SSE 流式输出分析过程与工具进度
- `cross_db_join` 在服务端完成跨库 Hash Join，仅回传匹配统计、聚合指标与少量样本
- 文件上传只做校验落盘，读取时按需解析 xlsx / csv / docx / pdf / 图片 / 视频，并与数据库结果关联对比
- 模型能力（`vision` / `video`）显式配置优先、名称推断兜底，上传与发送两级门禁
- ReAct 自纠错 + 模型调用按错误类型退避重试（429 / 5xx / 超时重试，401 / 403 不重试）
- 上下文工程：摘要压缩、大结果落盘回读、数据集物化、dangling tool_calls 自动修补

### 双智能体安全体系

- **SQLAgent 主智能体**装配 **15 层中间件链**（13 层常驻 + 文件系统 / 技能 2 层按环境装配），覆盖工具调用、权限、审批、错误恢复、上下文治理与沙箱隔离
- **PermissionAgent 权限智能体**独立审核每一次数据操作，按连接 → Schema → 表 → 列四级校验；LLM 不可用或超时自动降级为程序化检查，高风险写操作再由程序做表级复核
- **防篡改审批流**：识别写操作立即中断，原始参数由服务端 CheckPoint 保管，前端只能确认或取消，无法改写 SQL；多条危险 SQL 支持逐条勾选
- **审计留痕**：AI 写操作、Agent 工具调用、SQL 编辑器执行均可独立开关，默认保留 90 天

### 智能报告生成

- Excel（含图表）/ PPT / Word / HTML 四大格式，九种原生图表（Word / PPT / Excel 中可编辑，HTML 为内联 SVG）
- Go 原生渲染（OOXML / excelize / 内联 SVG），离线可用，不依赖 Python
- 扩展 Markdown 语法：`kpi` 指标卡、`chart` 图表、`table` 数据表、提示框与分页
- 高级导出 `export_by_code` 仅在桌面/本地模式、且 Python 与 OS 级隔离可用时生成 PDF / CSV / Markdown / XML / ZIP（远程模式不注册）

### 经典数据库管理

- CodeMirror 6 智能 SQL 编辑器：Schema 感知补全、EXPLAIN 与 AI 优化面板、服务端取消
- 数据浏览 / 筛选 / 导入导出、结果分页、表结构变更预览执行、只读连接与 5 分钟临时写解锁
- SSH 跳板机隧道、数据库账号与权限管理（MySQL / MariaDB / Oracle）
- ER 图双向工程、数据字典、备份恢复、结构对比、数据同步、全局搜索、实时性能监控、SQL 收藏夹

### 权限、认证与审计

- 四级 RBAC（连接—Schema—表—列），最具体优先；权限描述注入 AI 提示词
- 密码 / WebAuthn 指纹·面容 / 第三方 Token 三种认证（WebAuthn 需使用浏览器信任的 HTTPS 证书）；本地模式免登录
- 登录、AI、普通 API 分级限流；连接串与错误参数写日志前脱敏（仅凭据类信息；查询结果与导出文件保留数据原貌）
- 驱动错误统一为 `WEBSQL-DB-xxxx` 稳定错误码，原文仅写服务端日志

完整能力清单、15 层中间件表、工具清单与代码索引见 **[核心能力详解](docs/features.md)**。

***

## 数据库支持

| 数据库 | 查询 | 写操作 | 导入导出 | 结构编辑与 DDL | 性能监控 | 用户与权限管理 | AI 方言适配 |
| --------------- | -- | --- | ---- | --------- | ---- | ------- | ------- |
| MySQL / MariaDB | ✓  | ✓   | ✓    | ✓         | ✓    | ✓       | ✓       |
| Oracle          | ✓  | ✓   | ✓    | ✓         | —    | ✓       | ✓       |
| SQLite          | ✓  | ✓   | ✓    | ✓         | —    | —       | ✓       |

> 性能监控为 MySQL / MariaDB 专属能力；用户与权限管理支持 MySQL / MariaDB / Oracle；SQLite 无用户体系与存储过程。只读连接适用于全部受管数据库，SSH 隧道适用于 MySQL / MariaDB / Oracle 等 TCP 连接。
>
> 已知限制（待修，见 `docs/测试用例/00-总览与覆盖矩阵.md` 缺陷 DEF-001）：「表管理」的新建表 / 重命名 / 清空表当前使用 MySQL 方言拼接语句，在 SQLite 下实测失败（Oracle 待补测）；删除表在 SQLite 可用。字段/索引类结构变更走服务端方言生成，不受此限制。

***

## 技术栈

| 维度 | 技术选型 |
| ------- | --------------------------------------------------- |
| **智能体框架** | 字节跳动 Eino ADK（ChatModelAgent + 中断恢复 + CheckPoint + 中间件链） |
| **大模型支持** | OpenAI 兼容 API（云端 / 本地私有化推理），支持 vision / video 能力声明与按错误类型退避重试 |
| **后端** | Go 1.27 + Gin；管理库支持 SQLite / MySQL / MariaDB，受管库支持 MySQL / MariaDB / Oracle / SQLite |
| **桌面框架** | Wails v3（Go + WebView2，单实例、系统主题、任务栏通知） |
| **前端** | Vue 3.5 + TypeScript 6 + Element Plus + Vite 8 |
| **SQL 编辑器** | CodeMirror 6 + lang-sql |
| **数据可视化** | ECharts 6 + AntV X6 + Mermaid + KaTeX |
| **报表渲染** | Go 原生（excelize / OOXML / 内联 SVG）+ 可选 Python Skill（python-pptx / python-docx / matplotlib） |
| **通信与安全** | HTTP / SSE、AES、WebAuthn 通行密钥、SSH 隧道（x/crypto/ssh） |

***

## 项目结构

```text
cmd/desktop/     桌面版入口（Wails v3），资源通过 go:embed 内嵌
docker/          Docker 镜像默认配置（SQLite 管理库）
internal/
  ai/agent/      智能体装配、权限审核、审批中断、报告导出
  app/           连接、SQL、DDL、监控、权限、系统设置等业务模块
  audit/         审计日志
web-src/         Vue 3 + TypeScript 前端源码
static/          Web 版前端静态资源
skills/          技能包（模板排版、跨库深度分析等）
migrations/      管理库迁移脚本（SQLite 自动执行）
scripts/         构建、打包、迁移脚本
docs/            截图、设计与部署文档
.github/         CI 与 Release 工作流
```

代码规模：252 个 Go 源文件（约 6.6 万行，另有 106 个测试文件）、132 个前端源文件（65 个 `.vue` + 67 个 `.ts`，约 3.8 万行），无遥测代码。

***

## 开发与测试

```bash
# 后端
go test ./...

# 前端
cd web-src
npm install
npm run dev         # 热重载开发服务器
npm run test        # vitest
npm run type-check  # vue-tsc
npm run build       # 构建到 web-src/dist/

# 发行包（脚本为交互式，支持 Web 版与桌面版；Go / Node.js 自动准备）
python scripts/build_release.py
# Docker 镜像（交互式构建前后端并打包镜像，默认远程构建）
python scripts/build_docker.py
```

> 前端改动需 `npm run build` 产出 `dist/`，Web 版同步到 `static/`，桌面版同步到 `cmd/desktop/static/` 后才对运行中的服务生效。

桌面版与 Web 版共享同一套业务代码，新增功能需同时考虑两种形态的可用性。智能体运行时约定见 [AGENTS.md](AGENTS.md)。

### 发布流程

推送 `v*` 标签会触发 [Release 工作流](.github/workflows/release.yml)：自动构建全平台 Web 发行包并创建 GitHub Release，同时构建 `linux/amd64`、`linux/arm64` 镜像推送到 GHCR（标签 `latest` 与版本号）。PR 与主干提交由 [CI 工作流](.github/workflows/ci.yml) 执行后端测试、前端检查与 Docker 构建校验。

***

## 文档导航

| 文档 | 内容 |
| --------------------------------- | ------------------------ |
| [核心能力详解](docs/features.md) | 能力清单、15 层中间件、工具列表、关键实现索引 |
| [部署与构建](docs/deployment.md) | 环境准备、打包脚本、Python 模式、Docker、升级 |
| [常见问题](docs/faq.md) | 构建、启动、模型、Python、只读连接、SSH 等高频问题 |
| [对标分析](docs/comparison.md) | 与传统工具的逐项对比、开源与自主可控优势 |
| [SECURITY.md](SECURITY.md) | 安全策略与漏洞报告方式 |
| [CHANGELOG.md](CHANGELOG.md) | 版本变更记录 |
| [AGENTS.md](AGENTS.md) | AI 智能体运行时规范 |

***

## 贡献与安全

欢迎通过 Issues / Pull Requests 参与改进。提交前请确保 `go test ./...` 与 `npm run test`、`npm run type-check` 通过，并保持 Web 版与桌面版的兼容性。

发现安全漏洞请勿公开提交 Issue，按 [SECURITY.md](SECURITY.md) 中的方式联系维护者。

如果 WebSQL 对你有帮助，欢迎点一个 Star，或分享给正在为「AI 查库 / 写库安全」选型的同事。

***

## License

[MIT](LICENSE)
