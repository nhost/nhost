"""Run skills without GitHub credentials, host access or outbound networking."""

import http.server
import json
import os
from pathlib import Path
import socketserver
import subprocess
import tempfile
import threading

from triage import RESULT, ROOT, STATE, TEMP, gateway, output


class Completion(http.server.BaseHTTPRequestHandler):
    """The sandbox can only send a bounded chat request to one fixed model."""

    def log_message(self, *args):
        pass  # Never log model input, provider headers or GitHub content.

    def do_POST(self):
        size = int(self.headers.get("Content-Length", "0"))
        with self.server.lock:
            self.server.remaining -= 1
            if (self.path != "/v1/chat/completions" or not 0 < size <= 4_000_000
                    or self.server.remaining < 0):
                self.send_error(403)
                return
        body = json.loads(self.rfile.read(size))
        fields = ("messages", "tools", "stream", "tool_choice", "temperature")
        request = {key: body[key] for key in fields if key in body}
        with gateway(dict(request, max_tokens=16384)) as response:
            self.send_response(200)
            self.send_header("Content-Type", response.headers["Content-Type"])
            self.end_headers()
            while chunk := response.read1(65536):
                self.wfile.write(chunk)


class Bridge(socketserver.ThreadingUnixStreamServer):
    daemon_threads = True
    remaining = 120
    lock = threading.Lock()

    def handle_error(self, *args):
        print("Model request failed. Check gateway access and limits.")


def sandbox(work, socket, state):
    tools = (TEMP / "triage-tools").read_text().splitlines()
    package = os.environ["NHOST_CODE"]
    roots = subprocess.check_output(
        ["nix", "path-info", "-r", package, *tools], text=True
    ).splitlines()
    bins = ":".join(f"{p}/bin" for p in [package, *tools])

    def find(name):
        return str(next(Path(p) / "bin" / name for p in tools
                        if (Path(p) / "bin" / name).exists()))

    passwd = work.parent / "passwd"
    passwd.write_text(f"agent:x:{os.getuid()}:{os.getgid()}:agent:/home/agent:/bin/bash\n")
    args = [find("bwrap"), "--unshare-all", "--die-with-parent", "--new-session",
            "--clearenv", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp",
            "--dir", "/home/agent", "--bind", str(work), "/work", "--chdir", "/work",
            "--setenv", "HOME", "/home/agent", "--setenv", "PATH", bins,
            "--setenv", "LANG", "C.UTF-8", "--setenv", "CI", "true",
            "--ro-bind", str(Path.cwd() / ".git"), "/source.git",
            "--ro-bind", str(ROOT / "run.sh"), "/run.sh",
            "--ro-bind", str(STATE), "/request.json",
            "--ro-bind", str(socket), "/model.sock", "--ro-bind", str(passwd), "/etc/passwd",
            "--symlink", find("bash"), "/bin/bash",
            "--symlink", find("bash"), "/bin/sh", "--symlink", find("env"), "/usr/bin/env"]
    for path in roots:
        args.extend(["--ro-bind", path, path])
    # Pipe a single untrusted JSON document out. Never execute, source, log or
    # read files from a worktree returned by an agent on the host.
    with tempfile.TemporaryFile() as result:
        subprocess.run([*args, find("bash"), "/run.sh"], check=True, stdout=result,
                       stderr=subprocess.DEVNULL, timeout=5400, stdin=subprocess.DEVNULL)
        result.seek(0)
        raw = result.read(200001)
        if len(raw) > 200000:
            raise ValueError("Oversized agent result")
        data = json.loads(raw)
    field = "review" if state["data"]["kind"] == "pr" else "patch"
    if set(data) != {field} or not isinstance(data[field], str) or not data[field].strip():
        raise ValueError("Missing or invalid agent result")
    RESULT.write_text(json.dumps(data))
    if field == "patch":
        output("patch", "true")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as temp:
        path = Path(temp)
        work = path / "work"
        work.mkdir()
        socket = path / "model.sock"
        with Bridge(str(socket), Completion) as bridge:
            threading.Thread(target=bridge.serve_forever, daemon=True).start()
            try:
                sandbox(work, socket, json.loads(STATE.read_text()))
            finally:
                bridge.shutdown()
