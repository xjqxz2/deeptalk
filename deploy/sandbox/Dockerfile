# 代码执行器镜像：只带解释器与执行入口，不含任何业务代码。
# 运行约束由 compose 提供：--network none、只读根文件系统、内存/PID 限制。
FROM python:3.12-slim

# 只装 bash：nodejs 在 Debian 上要额外拉 105MB 依赖，
# 在这台 2 核小机上构建太慢，而且 Python 已覆盖绝大多数场景。
# 需要 JavaScript 时再单独加 nodejs 并重构建。
RUN apt-get update \
    && apt-get install -y --no-install-recommends bash \
    && rm -rf /var/lib/apt/lists/*

# 以非 root 运行；uid 固定，方便 compose 里对齐
RUN useradd --uid 10002 --create-home --shell /usr/sbin/nologin runner

COPY server.py /opt/sandbox/server.py
# 目录设为 1777：socket 由执行器创建，但主服务以另一个 uid 连接，
# 需要对目录有写权限（unix socket 的 connect 要求这点）。
RUN mkdir -p /run/sandbox && chmod 1777 /run/sandbox

USER runner
ENV SANDBOX_SOCKET=/run/sandbox/sandbox.sock
EXPOSE 0
CMD ["python3", "-u", "/opt/sandbox/server.py"]
