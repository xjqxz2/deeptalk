"""代码执行器：只接受本机 Unix socket 请求，按语言执行一小段代码。

安全边界：
- 容器用 --network none 启动，代码无法访问任何网络（含宿主机与其它容器）；
- 以非 root 用户运行，根文件系统只读，只有 /tmp 可写；
- 每次执行都用 rlimit 限制 CPU 时间、地址空间与文件大小，并强制超时；
- 输出有上限，避免把巨量数据回传。

它是"最内层"的防护，外层还有 Docker 的资源限制（--memory / --cpus / --pids-limit）。
"""
import json
import os
import resource
import shutil
import subprocess
import sys
import tempfile
import time
from http.server import BaseHTTPRequestHandler
from socketserver import ThreadingUnixStreamServer

SOCKET_PATH = os.environ.get("SANDBOX_SOCKET", "/run/sandbox/sandbox.sock")
MAX_SOURCE = 16 * 1024
MAX_OUTPUT = 16 * 1024
MAX_TIMEOUT_MS = 10_000
DEFAULT_TIMEOUT_MS = 5_000
MEMORY_LIMIT = 256 * 1024 * 1024  # 单次执行可用地址空间 256MB

# 语言到「源文件名 + 执行命令」的映射。
# 只用镜像里自带解释器，不联网安装任何依赖。
LANGUAGES = {
    "python": ("main.py", ["python3", "-I", "-S"]),
    "bash": ("main.sh", ["bash"]),
}


def set_limits(memory_limit: int) -> None:
    """在子进程里设置资源上限；失败不阻断执行（容器层还有限制）。"""
    try:
        resource.setrlimit(resource.RLIMIT_AS, (memory_limit, memory_limit))
        resource.setrlimit(resource.RLIMIT_CPU, (MAX_TIMEOUT_MS // 1000 + 2, MAX_TIMEOUT_MS // 1000 + 3))
        resource.setrlimit(resource.RLIMIT_FSIZE, (MAX_OUTPUT * 4, MAX_OUTPUT * 4))
        resource.setrlimit(resource.RLIMIT_NOFILE, (64, 64))
        resource.setrlimit(resource.RLIMIT_NPROC, (64, 64))
    except (ValueError, OSError):
        pass


def run_code(language: str, code: str, timeout_ms: int) -> dict:
    """在临时目录里执行代码，返回 stdout/stderr/退出码/耗时。"""
    if language not in LANGUAGES:
        return {"error": f"unsupported language: {language}"}
    if not code:
        return {"error": "code is empty"}
    if len(code.encode()) > MAX_SOURCE:
        return {"error": "code is too large"}
    timeout_ms = max(500, min(timeout_ms or DEFAULT_TIMEOUT_MS, MAX_TIMEOUT_MS))
    filename, command = LANGUAGES[language]

    workdir = tempfile.mkdtemp(prefix="run-", dir="/tmp")
    try:
        path = os.path.join(workdir, filename)
        with open(path, "w", encoding="utf-8") as handle:
            handle.write(code)
        started = time.time()
        try:
            completed = subprocess.run(
                command + [path],
                cwd=workdir,
                capture_output=True,
                timeout=timeout_ms / 1000.0,
                preexec_fn=lambda: set_limits(MEMORY_LIMIT),
                env={"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": workdir, "LANG": "C.UTF-8"},
                text=True,
                errors="replace",
            )
            elapsed = int((time.time() - started) * 1000)
            return {
                "stdout": completed.stdout[:MAX_OUTPUT],
                "stderr": completed.stderr[:MAX_OUTPUT],
                "exit_code": completed.returncode,
                "duration_ms": elapsed,
                "truncated": len(completed.stdout) > MAX_OUTPUT or len(completed.stderr) > MAX_OUTPUT,
            }
        except subprocess.TimeoutExpired as exc:
            elapsed = int((time.time() - started) * 1000)
            # 超时也要把已产生的输出带回去，便于排查死循环在哪
            partial_out = exc.stdout or b""
            if isinstance(partial_out, bytes):
                partial_out = partial_out.decode("utf-8", "replace")
            return {
                "stdout": partial_out[:MAX_OUTPUT],
                "stderr": f"执行超时（上限 {timeout_ms} ms）" + (("\n" + (exc.stderr.decode("utf-8", "replace") if isinstance(exc.stderr, bytes) else (exc.stderr or ""))[:MAX_OUTPUT]) if exc.stderr else ""),
                "exit_code": 124,
                "duration_ms": elapsed,
                "truncated": False,
            }
    finally:
        shutil.rmtree(workdir, ignore_errors=True)


class Handler(BaseHTTPRequestHandler):
    """极简 HTTP：只处理 POST /execute 与 GET /health。"""

    def _send(self, status: int, payload: dict) -> None:
        body = json.dumps(payload, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self) -> None:  # noqa: N802 - BaseHTTPRequestHandler 的约定命名
        if self.path == "/health":
            self._send(200, {"status": "ok", "languages": sorted(LANGUAGES)})
            return
        self._send(404, {"error": "not found"})

    def do_POST(self) -> None:  # noqa: N802
        if self.path != "/execute":
            self._send(404, {"error": "not found"})
            return
        length = int(self.headers.get("Content-Length") or 0)
        if length <= 0 or length > MAX_SOURCE + 1024:
            self._send(400, {"error": "invalid body size"})
            return
        try:
            payload = json.loads(self.rfile.read(length))
        except (ValueError, UnicodeDecodeError):
            self._send(400, {"error": "invalid json"})
            return
        result = run_code(
            str(payload.get("language", "")).lower(),
            payload.get("code", ""),
            int(payload.get("timeout_ms") or DEFAULT_TIMEOUT_MS),
        )
        if "error" in result:
            self._send(400, result)
            return
        self._send(200, result)

    def log_message(self, fmt: str, *args) -> None:
        # 默认实现会把每次请求打到 stderr，这里只保留错误
        pass


class Server(ThreadingUnixStreamServer):
    daemon_threads = True


def main() -> None:
    socket_dir = os.path.dirname(SOCKET_PATH)
    os.makedirs(socket_dir, exist_ok=True)
    # 1777（sticky，同 /tmp）：主服务以另一个 uid 运行，需要对目录有写权限
    # 才能 connect 到 socket。目录属主是执行器，但两边都能进入与创建。
    os.chmod(socket_dir, 0o1777)
    if os.path.exists(SOCKET_PATH):
        os.unlink(SOCKET_PATH)
    with Server(SOCKET_PATH, Handler) as server:
        os.chmod(SOCKET_PATH, 0o666)  # 应用容器以另一个 uid 访问，需要可读写
        print(f"sandbox listening on {SOCKET_PATH}", flush=True)
        try:
            server.serve_forever()
        except KeyboardInterrupt:
            pass


if __name__ == "__main__":
    main()
