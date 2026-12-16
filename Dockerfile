# syntax=docker/dockerfile:1
# 多阶段构建：任一平台只需 `docker build` 即可完成 前端 + Go 后端 + 运行镜像，
# 无需在宿主机预装 Go / Node 或提前编译 WebSql。

ARG GO_VERSION=1.27
ARG NODE_VERSION=22

# ---------- 前端构建（在构建机架构上执行，避免多平台重复构建） ----------
FROM --platform=$BUILDPLATFORM node:${NODE_VERSION}-bookworm-slim AS web-builder
WORKDIR /src/web-src
COPY web-src/package.json ./
RUN npm install
COPY web-src/ ./
RUN npm run build-only

# ---------- Go 后端交叉编译 ----------
FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-bookworm AS backend-builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
WORKDIR /src
# go.sum 未入库时由 go mod download 在构建阶段生成
COPY go.mod ./
RUN go mod download
COPY main.go ./
COPY internal ./internal
COPY migrations ./migrations
COPY AGENTS.md ./
# AGENTS.md 通过 go:embed 嵌入二进制，构建前生成嵌入文件（与打包脚本保持一致）
RUN cp AGENTS.md internal/ai/agent/_embedded_agents.md \
    && CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
       go build -trimpath -ldflags "-s -w -X websql/internal/version.Version=${VERSION}" \
       -o /out/WebSql main.go

# ---------- 运行镜像 ----------
FROM python:3.15-slim

ENV TZ=Asia/Shanghai \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    WEBSQL_PYTHON=/usr/local/bin/python

WORKDIR /app

# curl 仅用于容器健康检查；其余 Python 依赖供 Skill 导出与 docx/pdf 解析使用。
# 先把 apt 源换成清华镜像（兼容 deb822 的 debian.sources 与旧版 sources.list），再更新索引。
RUN set -eux; \
    for f in /etc/apt/sources.list /etc/apt/sources.list.d/debian.sources; do \
        if [ -f "$f" ]; then \
            sed -i 's|deb.debian.org|mirrors.tuna.tsinghua.edu.cn|g; s|security.debian.org|mirrors.tuna.tsinghua.edu.cn|g' "$f"; \
        fi; \
    done; \
    apt-get update -y \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates curl tzdata \
    && ln -snf /usr/share/zoneinfo/$TZ /etc/localtime \
    && echo $TZ > /etc/timezone \
    && rm -rf /var/lib/apt/lists/* \
    && pip3 install --no-cache-dir \
        --index-url https://pypi.tuna.tsinghua.edu.cn/simple \
        python-pptx==1.0.2 \
        python-docx==1.2.0 \
        docxtpl==0.20.2 \
        matplotlib==3.11.2 \
        numpy==2.5.2 \
        Pillow==12.3.0 \
        pdfplumber==0.11.7

COPY --from=backend-builder /out/WebSql /app/WebSql
COPY --from=web-builder /src/web-src/dist/ /app/static/
COPY skills /app/skills
COPY migrations /app/migrations
COPY AGENTS.md /app/AGENTS.md
# 默认配置使用 SQLite 管理库，开箱即可运行；生产部署请挂载自定义 config.json 并替换 aesKey
COPY docker/config.json /app/config.json

RUN chmod +x /app/WebSql \
    && mkdir -p /app/data /app/logs /app/exports

EXPOSE 80

HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --retries=3 \
    CMD curl -fsS http://127.0.0.1:80/api/healthCheck || exit 1

CMD ["/app/WebSql", "-port", "80"]
