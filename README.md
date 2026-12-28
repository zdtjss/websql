# WebSQL

**开源自托管 · 面向团队的 AI 原生数据库管理与智能分析平台**

简体中文 | [English](README.en.md)

[![GitHub Release](https://img.shields.io/github/v/release/zdtjss/websql?display_name=tag&sort=semver)](https://github.com/zdtjss/websql/releases/latest)
[![License](https://img.shields.io/github/license/zdtjss/websql)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go)](go.mod)
[![Vue](https://img.shields.io/badge/Vue-3.5-4FC08D?logo=vue.js)](web-src/package.json)
[![Docker](https://img.shields.io/badge/GHCR-ghcr.io%2Fzdtjss%2Fwebsql-2496ED?logo=docker)](https://github.com/zdtjss/websql/pkgs/container/websql)
[![Gitee](https://img.shields.io/badge/Gitee-nway%2Fwebsql-C71D23?logo=gitee)](https://gitee.com/nway/websql)

部署一次，团队在浏览器中直接使用：连接、用户与权限集中存放在服务端管理库，支持连接 → Schema → 表 → 列四级 RBAC 与全链路操作审计；用一句话完成问数、制图与报告导出，AI 写库前经权限智能体审核与防篡改审批。

**为什么选择 WebSQL**

- **一句话出报告**：自然语言问数 → 自动取数 → 九种原生图表 → 直接下载 Excel / PPT / Word / HTML，Go 原生渲染，不依赖 Python。
- **敢让 AI 写库**：权限智能体逐次审核 + 危险 SQL 中断审批（SQL 由服务端保管，前端不可篡改）+ 四级 RBAC + 全链路审计。
- **团队共享、零安装**：Web 版部署一次，成员浏览器直接共用连接与权限；桌面版供个人单机与离线使用。
- **管理驾驶舱一屏掌握**：管理员专属视图汇总使用情况、多实例运行状态、管理库与连接池趋势，并可直接切换数据库实时监控，接口仅返回聚合数据。
- **完整经典 DBA 能力**：MySQL / MariaDB / Oracle / SQLite，SSH 隧道、ER 图、数据字典、结构对比、数据同步、备份恢复、只读连接等。

快速入口：[快速开始](#快速开始) · [核心能力](#核心能力) · [数据库支持](#数据库支持) · [下载发行包](https://github.com/zdtjss/websql/releases/latest) · [详细能力](docs/features.md) · [Gitee 镜像](https://gitee.com/nway/websql)

> 与 Navicat / DBeaver / DataGrip、Chat2DB、Vanna 等工具的差异见 [对标分析](docs/comparison.md)。

***

## 界面预览

管理驾驶舱：系统使用概览、近 7 日操作趋势、实例运行指标与连接池趋势

![管理驾驶舱](docs/管理员驾驶舱.png)


**AI 智能对话**（真实运行截图：自然语言问数 → 图表可视化 → 写操作审批 → 报告导出 → 图像理解）

| 自然语言问数：自动取数、结果表格与趋势结论 | 智能可视化：先结论后 Mermaid 图表 |
| --- | --- |
| ![自然语言问数](docs/AI对话-自然语言问数.png) | ![Mermaid 图表可视化](docs/AI对话-图表可视化.png) |

| 危险写操作中断审批：SQL 由服务端保管，前端只能确认或取消 | 报告级导出：一句话生成可下载的 PPT |
| --- | --- |
| ![写操作审批中断](docs/AI对话-写操作审批.png) | ![报告级导出](docs/AI对话-报告导出.png) |

图像理解：上传截图，多模态模型识别界面要素并逐项说明

![图像理解](docs/AI对话-图像理解.png)

> 截图均为真实运行效果（模型：`nemotron-3-ultra:cloud` 文本、`gemma4:cloud` 文本 + 图像，OpenAI 兼容协议），未做后期处理。

**经典数据库管理**

| Schema 感知智能补全 | 批量导表 |
| --- | --- |
| ![Schema 感知智能补全](docs/自动提示.png) | ![批量导表](docs/导表.png) |

| 表结构在线编辑 | 指纹 / 面容快捷登录 |
| --- | --- |
| ![表结构在线编辑](docs/修改表定义.png) | ![指纹识别登录](docs/指纹识别对话框.png) |

***

## 快速开始

### 方式一：下载发行包（推荐）

在 [GitHub Releases](https://github.com/zdtjss/websql/releases/latest) 下载对应平台的 Web 版压缩包（无需安装 Go / Node）：

| 平台 | 产物 |
| --- | --- |
| Windows (amd64) | `websql-web-windows-amd64.zip` |
| Linux (amd64 / arm64) | `websql-web-linux-amd64.zip` / `websql-web-linux-arm64.zip` |
| macOS (amd64 / arm64) | `websql-web-macos-amd64.zip` / `websql-web-macos-arm64.zip` |

```bash
# 解压后启动（Windows 为 WebSql.exe，也可双击 startup.bat）
./WebSql -port 8080
# 浏览器访问 http://localhost:8080，默认管理员 admin / 123456，首次登录后请立即修改密码
```

发行包内含预置 SQLite 管理库、迁移脚本、前端资源与 `skills/`，解压即可启动。Skill 导出与 docx/pdf 解析需要 Python：首次启动时 `setup-python.sh` / `setup-python.bat` 会自动下载安装并可跳过；标准报告导出由 Go 原生渲染，不安装 Python 也可正常使用。

### 方式二：Docker 一键启动

镜像托管在 GHCR，支持 `linux/amd64` 与 `linux/arm64`：

```bash
docker run -d --name websql \
  -p 8080:80 \
  -v websql-data:/app/data \
  -v websql-exports:/app/exports \
  -v websql-logs:/app/logs \
  ghcr.nju.edu.cn/zdtjss/websql:latest
```

浏览器访问 `http://localhost:8080`，默认管理员 `admin` / `123456`，**首次登录后请立即修改密码**。

镜像默认使用 SQLite 管理库，开箱即用。外接 MySQL / MariaDB 管理库、Redis、自定义 `security.aesKey`、日志持久化与 docker-compose 示例见 [部署与构建](docs/deployment.md)；生产环境请务必替换 `security.aesKey`（`openssl rand -base64 32` 生成）。

### 方式三：源码构建

**环境要求**：Go 1.27+、Node.js 22.18+、Python 3.8+（Go / Node 缺失或版本不足时，打包脚本会自动下载）。

```bash
git clone https://github.com/zdtjss/websql.git
cd websql

python scripts/build_release.py   # 交互式构建 Web 版 / 桌面版发行包
python scripts/build_docker.py    # 构建 Docker 镜像
```

桌面版（Wails v3）依赖 CGO，需在目标平台构建；完整参数、Python 打包模式与升级说明见 [部署与构建](docs/deployment.md)。

***

## 部署形态：Web 版与桌面版

Web 版面向团队协作与多用户权限管控，桌面版面向个人单机与离线场景，两者共享同一套前后端代码。

| 维度 | Web 版（团队首选） | 桌面版（个人 / 离线） |
| --- | --- | --- |
| 访问方式 | 浏览器访问（生产由前置 nginx 终止 TLS） | Wails v3 原生窗口，双击即用 |
| 用户与权限 | 密码 / 指纹·面容 / 第三方 Token；四级 RBAC | 免登录，本地模式拥有全部权限 |
| 连接与审计 | 连接集中管理、团队共享；操作全链路审计 | 连接保存在本地 SQLite；单用户本地运行 |
| 管理库 | MySQL / MariaDB / SQLite | SQLite（纯 Go 实现，零外部依赖） |
| 适用场景 | 企业团队共享、远程运维、多用户权限管控 | 个人开发者、本地快速操作、涉密离线环境 |

***

## 核心能力

### AI 智能分析

- 自然语言提问自动获取表结构、生成方言 SQL 并执行，SSE 流式呈现分析过程与工具进度
- 跨库关联分析（`cross_db_join`）在服务端完成 Hash Join，仅回传匹配统计、聚合指标与少量样本
- 上传的 xlsx / csv / docx / pdf / 图片 / 视频按需解析，可与数据库查询结果关联对比
- 工具执行失败自动分析原因并纠正，模型调用按错误类型退避重试

### 安全与权限

- PermissionAgent 独立审核每次数据操作，按连接 → Schema → 表 → 列四级校验
- 危险写操作立即中断审批：SQL 与原始参数由服务端保管，前端只能确认或取消，无法改写 SQL；多条危险 SQL 可逐条勾选
- 登录、AI 对话、SQL 执行与写操作审批全链路审计，审计开关独立、默认保留 90 天
- 密码 / WebAuthn 指纹·面容 / 第三方 Token 三种认证方式（WebAuthn 需浏览器信任的 HTTPS 证书，生产环境由前置 nginx 提供）；本地模式免登录

### 智能报告

- 支持 Excel（含图表）/ PPT / Word / HTML 四种格式，九种原生图表（Word / PPT / Excel 中可编辑，HTML 为内联 SVG）
- Go 原生渲染（OOXML / excelize / 内联 SVG），离线可用，不依赖 Python
- 报告支持 KPI 指标卡、图表、数据表、提示框与分页等扩展语法
- 桌面 / 本地模式下，满足 Python 与 OS 级隔离条件时可用 `export_by_code` 导出 PDF / CSV / Markdown / XML / ZIP

### 经典数据库管理

- CodeMirror 6 SQL 编辑器：Schema 感知补全、EXPLAIN 与 AI 优化面板、服务端取消
- 数据浏览 / 筛选 / 导入导出、结果分页、表结构变更预览与执行、只读连接与 5 分钟临时写解锁
- SSH 跳板机隧道、数据库账号与权限管理（MySQL / MariaDB / Oracle）
- ER 图、数据字典、备份恢复、结构对比、数据同步、全局搜索、实时性能监控（MySQL / MariaDB）、SQL 收藏夹

### 管理驾驶舱

- 系统使用情况：用户 / 角色 / 连接、AI 会话、今日执行、失败操作与近 24 小时活跃用户，附近 7 日操作趋势
- 多实例运行状态：心跳聚合全部实例的在线状态与宿主 / 容器口径的 CPU、内存、负载、IO、网络、Goroutine 指标，支持 1 小时 / 6 小时 / 24 小时 / 7 天趋势
- 管理库与连接池：管理库状态、版本与连接池占用一屏呈现，连接池趋势按连接展示数据库版本与所属目录
- 数据库监控：驾驶舱内切换连接 / 数据库，直接复用实时性能监控页签（MySQL / MariaDB）
- 管理员专属视图：接口只返回聚合数据，不暴露 SQL 文本、用户名、连接地址与 API Key 等敏感信息

> 完整能力清单、工具列表与实现说明见 **[核心能力详解](docs/features.md)**。

***

## 数据库支持

| 数据库 | 查询 | 写操作 | 导入导出 | 结构编辑与 DDL | 性能监控 | 用户与权限管理 | AI 方言适配 |
| --------------- | -- | --- | ---- | --------- | ---- | ------- | ------- |
| MySQL / MariaDB | ✓  | ✓   | ✓    | ✓         | ✓    | ✓       | ✓       |
| Oracle          | ✓  | ✓   | ✓    | ✓         | —    | ✓       | ✓       |
| SQLite          | ✓  | ✓   | ✓    | ✓         | —    | —       | ✓       |

> 性能监控仅支持 MySQL / MariaDB；用户与权限管理支持 MySQL / MariaDB / Oracle；SQLite 无用户体系与存储过程。只读连接适用于全部受管数据库，SSH 隧道适用于 MySQL / MariaDB / Oracle 等 TCP 连接。
>
> 已知限制：「表管理」中的新建表 / 重命名 / 清空表在 SQLite 下暂不可用（Oracle 待补测）；字段 / 索引类结构变更走服务端方言生成，不受影响。

***

## 技术栈

Go 1.27 + Gin · Vue 3.5 + TypeScript + Element Plus · Wails v3 · Eino ADK · CodeMirror 6 · ECharts / AntV X6 / Mermaid · SQLite / MySQL / MariaDB / Oracle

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
```

> 前端改动需 `npm run build` 后将 `dist/` 同步到 Web 版的 `static/` 或桌面版的 `cmd/desktop/static/` 才会生效。

Web 版与桌面版共享同一套业务代码，新增功能需同时考虑两种形态；智能体运行时约定见 [AGENTS.md](AGENTS.md)。推送 `v*` 标签会触发 [Release 工作流](.github/workflows/release.yml) 构建全平台发行包并推送 GHCR 镜像；PR 与主干提交由 [CI 工作流](.github/workflows/ci.yml) 执行后端测试、前端检查与 Docker 构建校验。

***

## 文档导航

| 文档 | 内容 |
| --------------------------------- | ------------------------ |
| [核心能力详解](docs/features.md) | 能力清单、智能体工具、关键实现索引 |
| [部署与构建](docs/deployment.md) | 环境准备、打包脚本、Python 模式、Docker、升级 |
| [常见问题](docs/faq.md) | 构建、启动、模型、Python、只读连接、SSH 等高频问题 |
| [对标分析](docs/comparison.md) | 与传统工具的逐项对比、开源与自主可控优势 |
| [SECURITY.md](SECURITY.md) | 安全策略与漏洞报告方式 |
| [CHANGELOG.md](CHANGELOG.md) | 版本变更记录 |
| [AGENTS.md](AGENTS.md) | AI 智能体运行时规范 |

***

## 贡献与安全

欢迎通过 Issues / Pull Requests 参与改进。提交前请确保 `go test ./...`、`npm run test`、`npm run type-check` 通过，并保持 Web 版与桌面版的兼容性。

发现安全漏洞请勿公开提交 Issue，按 [SECURITY.md](SECURITY.md) 中的方式联系维护者。

如果 WebSQL 对你有帮助，欢迎点一个 Star，或分享给正在为「AI 查库 / 写库安全」选型的同事。

***

## License

[MIT](LICENSE)
