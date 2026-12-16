# 运行时镜像：前端与 Go 后端由 scripts/build_docker.py 在本机构建后复制进来。
# 不在镜像内克隆源码、安装 Go/Node 或重复编译，显著缩短构建时间。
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

COPY WebSql /app/WebSql
COPY static /app/static
COPY skills /app/skills
COPY migrations /app/migrations
COPY AGENTS.md /app/AGENTS.md
COPY .docker-config.json /app/config.json

RUN chmod +x /app/WebSql \
    && mkdir -p /app/data /app/logs /app/exports

EXPOSE 80

HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --retries=3 \
    CMD curl -fsS http://127.0.0.1:80/api/healthCheck || exit 1

CMD ["/app/WebSql", "-port", "80"]
