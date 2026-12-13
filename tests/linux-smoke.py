#!/usr/bin/env python3
"""Exercise a fresh, disposable systemd host using a local signed package."""
import base64
import errno
import hashlib
import http.client
import http.server
import grp
import json
import os
from pathlib import Path
import pty
import secrets
import select
import signal
import socket
import sqlite3
import stat
import subprocess
import sys
import termios
import threading
import time
import urllib.error
import urllib.request

ORIGIN = "http://127.0.0.1:8088"
USERNAME = "smoke-admin"


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def install_interactive(installer, env, password):
    prompts = [
        (b"Username: ", USERNAME.encode(), False),
        (b"Password (at least 12 bytes): ", password, True),
        (b"Confirm password: ", password, True),
    ]
    child, terminal = pty.fork()
    if child == 0:
        os.execvpe("bash", ["bash", str(installer)], env)

    output = bytearray()
    scanned = 0
    deadline = time.monotonic() + 120
    child_status = None
    try:
        while time.monotonic() < deadline:
            ready, _, _ = select.select([terminal], [], [], 1)
            if not ready:
                continue
            try:
                chunk = os.read(terminal, 8192)
            except OSError as error:
                if error.errno != errno.EIO:
                    raise
                chunk = b""
            if not chunk:
                _, child_status = os.waitpid(child, 0)
                break
            output.extend(chunk)
            if prompts:
                prompt, value, secret = prompts[0]
                offset = output.find(prompt, scanned)
                if offset >= 0:
                    scanned = offset + len(prompt)
                    if secret:
                        echo_deadline = time.monotonic() + 3
                        while termios.tcgetattr(terminal)[3] & termios.ECHO:
                            require(time.monotonic() < echo_deadline, "Password prompt kept echo enabled")
                            time.sleep(0.01)
                    os.write(terminal, value + b"\n")
                    prompts.pop(0)
    finally:
        os.close(terminal)
        if child_status is None:
            try:
                os.kill(child, signal.SIGKILL)
            except ProcessLookupError:
                pass
            os.waitpid(child, 0)
        print(output.replace(password, b"[redacted]").decode(errors="replace"), flush=True)

    require(child_status is not None, "Interactive installer timed out")
    require(os.waitstatus_to_exitcode(child_status) == 0, "Interactive installer failed")
    require(not prompts, "Installer did not collect all three inputs")
    require(password not in output, "Installer echoed the test password")


def request(path, method="GET", payload=None, headers=None, expect=200):
    header = {"Origin": ORIGIN, **(headers or {})}
    if isinstance(payload, dict):
        payload = json.dumps(payload).encode()
        header["Content-Type"] = "application/json"
    req = urllib.request.Request(ORIGIN + path, payload, header, method=method)
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        response = opener.open(req, timeout=10)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        require(response.status == expect, f"{method} {path}: HTTP {response.status}, expected {expect}")
        return response.headers, response.read()



def recovery_smoke(auth, check):
    name = "alpha-acceptance-smoke.service"
    unit = Path("/etc/systemd/system") / name
    marker = Path("/run/oppsai-acceptance-ready")
    allowlist = Path("/etc/oppsai/managed-units")
    original = allowlist.read_bytes()
    require(not unit.exists() and not marker.exists(), "Recovery test fixture already exists")
    try:
        unit.write_text(
            "[Unit]\nDescription=OppsAi disposable test service\n"
            "[Service]\nType=simple\n"
            "ExecStart=/bin/sh -c 'test -e /run/oppsai-acceptance-ready && exec /bin/sleep 120'\n"
        )
        allowlist.write_bytes(original + name.encode() + b"\n")
        subprocess.run(["systemctl", "daemon-reload"], check=True, timeout=10)
        subprocess.run(["systemctl", "restart", "oppsai-agent.service"], check=True, timeout=10)
        subprocess.run(["systemctl", "start", name], check=False, timeout=10)

        incident = None
        deadline = time.monotonic() + 45
        while time.monotonic() < deadline:
            _, data = request("/api/incidents", headers=auth)
            incident = next((i for i in json.loads(data) if i.get("service") == name and i["status"] == "active"), None)
            if incident:
                break
            time.sleep(1)
        require(incident is not None, "Failed test service did not create an active incident")
        request(f"/api/services/{name}/logs", headers=auth)
        root = f"/api/incidents/{incident['id']}/recovery"
        _, data = request(root, "POST", {}, check)
        plan = json.loads(data)
        require(plan["service"] == name and plan["action"] == "restart", "Plan target or action changed")

        marker.touch()
        approval = f"{root}/{plan['id']}/approve"
        _, data = request(approval, "POST", {"confirmed": True}, check)
        result = json.loads(data)
        require(result["status"] == "verified" and result["service"] == name and result["verifiedAt"], "Recovery outcome was not verified")
        request(approval, "POST", {"confirmed": True}, check, expect=409)
        request(f"/api/services/{name}/actions", "POST", {"action": "stop"}, check, expect=204)
    finally:
        subprocess.run(["systemctl", "stop", name], check=False, timeout=10)
        subprocess.run(["systemctl", "reset-failed", name], check=False, timeout=10, stderr=subprocess.DEVNULL)
        unit.unlink(missing_ok=True)
        marker.unlink(missing_ok=True)
        allowlist.write_bytes(original)
        subprocess.run(["systemctl", "daemon-reload"], check=True, timeout=10)
        subprocess.run(["systemctl", "restart", "oppsai-agent.service"], check=True, timeout=10)



def terminal_smoke(auth):
    path = "acceptance-project"
    nonce = base64.b64encode(os.urandom(16)).decode()
    with socket.create_connection(("127.0.0.1", 8088), timeout=5) as conn, conn.makefile("rb") as reader:
        handshake = (
            f"GET /api/terminal/ws?path={path} HTTP/1.1\r\n"
            "Host: 127.0.0.1:8088\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n"
            f"Origin: {ORIGIN}\r\nCookie: {auth['Cookie']}\r\n"
            f"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: {nonce}\r\n\r\n"
        )
        conn.sendall(handshake.encode())
        require(b" 101 " in reader.readline(4096), "Terminal WebSocket did not upgrade")
        headers = {}
        for _ in range(50):
            line = reader.readline(4096)
            if line == b"\r\n":
                break
            key, value = line.rstrip().split(b":", 1)
            headers[key.lower()] = value.strip()
        expected = base64.b64encode(hashlib.sha1((nonce + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest())
        require(headers.get(b"sec-websocket-accept") == expected, "Invalid terminal handshake")

        command = b"id -un; pwd\n"
        mask = os.urandom(4)
        conn.sendall(bytes((0x82, 0x80 | len(command))) + mask + bytes(b ^ mask[i % 4] for i, b in enumerate(command)))
        output = b""
        for _ in range(40):
            frame = reader.read(2)
            require(len(frame) == 2, "Terminal closed before producing output")
            kind, length = frame[0] & 15, frame[1] & 127
            if length in (126, 127):
                length = int.from_bytes(reader.read(2 if length == 126 else 8), "big")
            require(length <= 64 * 1024, "Terminal frame too large")
            payload = reader.read(length)
            require(kind != 8, "Linux terminal closed before producing output")
            if kind == 2:
                output += payload
            if b"oppsai-shell\r\n" in output and f"/srv/oppsai/projects/{path}\r\n".encode() in output:
                return
        raise RuntimeError("Terminal did not report the dedicated account and project working directory")



def project_health_smoke(auth, check, project_id):
    failing = threading.Event()

    class App(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(503 if failing.is_set() else 204)
            self.end_headers()

        def log_message(self, *args):
            pass

    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), App) as service:
        worker = threading.Thread(target=service.serve_forever, daemon=True)
        worker.start()
        route = f"/api/projects/{project_id}/health"
        try:
            request(route, "PUT", {"port": 8088, "path": "/healthz"}, check, expect=400)
            request(route, "PUT", {"port": service.server_port, "path": "/healthz"}, check)
            for _ in range(35):
                _, result = request(route, headers=auth)
                if json.loads(result)["status"] == "up":
                    break
                time.sleep(1)
            else:
                raise RuntimeError("Project health check did not observe the local service")
            failing.set()
            for _ in range(65):
                _, result = request("/api/incidents", headers=auth)
                if any(i["title"] == "Acceptance project health check failed" and i["status"] == "active" for i in json.loads(result)):
                    break
                time.sleep(1)
            else:
                raise RuntimeError("Consecutive HTTP failures did not create an incident")
            request(route, "DELETE", headers=check, expect=204)
            _, result = request("/api/incidents", headers=auth)
            require(any(i["title"] == "Acceptance project health check failed" and i["status"] == "resolved" for i in json.loads(result)),
                    "Disabling the health check did not resolve the incident")
        finally:
            service.shutdown()
            worker.join(timeout=5)


def deployment_smoke(auth, check):
    config = Path("/etc/oppsai/config.json")
    original = config.read_bytes()
    enabled = json.loads(original)
    enabled.update(staticListen="127.0.0.1:8090", staticOrigin="https://sites.oppsai.test")
    original_html = b"<!doctype html><title>First deployment</title>"
    updated_html = b"<!doctype html><title>Second deployment</title>"

    def restart():
        subprocess.run(["systemctl", "restart", "oppsai.service"], check=True, timeout=15)
        for _ in range(30):
            try:
                request("/healthz")
                return
            except (urllib.error.URLError, OSError):
                time.sleep(0.1)
        raise RuntimeError("Dashboard did not restart")

    def static(path, host, wanted, expected=None):
        conn = http.client.HTTPConnection("127.0.0.1", 8090, timeout=5)
        try:
            conn.request("GET", path, headers={"Host": host, "X-Forwarded-Host": "sites.oppsai.test"})
            result = conn.getresponse()
            require(result.status == wanted, f"Unexpected static response HTTP {result.status}")
            if expected is not None:
                require(result.read() == expected, "Static listener returned the wrong deployment")
        finally:
            conn.close()

    try:
        config.write_text(json.dumps(enabled))
        restart()
        _, capabilities = request("/api/projects/capabilities", headers=auth)
        require(json.loads(capabilities)["deploy"], "Static deployment capability did not enable")
        request("/api/files/operations", "POST", {"action": "mkdir", "path": "static-acceptance"}, check, expect=204)
        file_path = "/api/files/content?path=static-acceptance/index.html"
        request(file_path, "PUT", original_html, check, expect=204)
        _, result = request("/api/projects", "POST", {"name": "Static acceptance", "path": "static-acceptance", "method": "import"}, check, expect=201)
        project = json.loads(result)
        require(project["runtime"] == "static", "Static runtime was not detected")
        route = f"/api/projects/{project['id']}/deployment"
        public_path = f"/p/{project['id']}/"
        host = "sites.oppsai.test"
        _, result = request(route, "POST", {"action": "deploy"}, check)
        first = json.loads(result)
        require(first["url"] == "https://" + host + public_path and first["active"], "Unexpected first deployment")
        static(public_path, host, 200, original_html)
        static(public_path, "127.0.0.1:8088", 404)
        static("/api/session", host, 404)
        _, other = request(public_path, headers=auth)
        require(other != original_html, "Project HTML was served on the dashboard port")

        partial = "Static deployment failed for static-acceptance"
        request(file_path, "PUT", b"", check, expect=204)
        request(route, "POST", {"action": "deploy"}, check, expect=422)
        _, result = request("/api/incidents", headers=auth)
        require(any(i["title"] == partial and i["status"] == "active" for i in json.loads(result)),
                "Failed static deployment did not create an incident")
        static(public_path, host, 200, original_html)

        request(file_path, "PUT", updated_html, check, expect=204)
        _, result = request(route, "POST", {"action": "deploy"}, check)
        second = json.loads(result)
        require(second["active"] != first["active"] and second["previous"] == first["active"], "Deployment state did not rotate")
        static(public_path, host, 200, updated_html)
        request(route, "POST", {"action": "rollback"}, check)
        static(public_path, host, 200, original_html)
    finally:
        config.write_bytes(original)
        restart()


def backend_smoke(password):
    _, health = request("/healthz")
    require(json.loads(health) == {"status": "ok", "version": "v0.1.0-alpha"}, "Unexpected health response")
    headers, page = request("/")
    require(headers.get_content_type() == "text/html" and b"_app/immutable" in page, "Production frontend was not embedded")

    request("/api/session", expect=401)
    headers, body = request("/api/login", "POST", {"username": USERNAME, "password": password.decode()})
    session = json.loads(body)
    cookie = headers["Set-Cookie"]
    require(session["username"] == USERNAME, "Login did not return the configured administrator")
    require("Secure" in cookie and "HttpOnly" in cookie and "SameSite=Strict" in cookie, "Session cookie lost its security flags")
    auth = {"Cookie": cookie.split(";", 1)[0]}
    check = {**auth, "X-CSRF-Token": session["csrf"]}

    _, overview = request("/api/overview", headers=auth)
    require(bool(json.loads(overview)["hostname"]), "Overview did not report a hostname")
    _, services = request("/api/services", headers=auth)
    require(isinstance(json.loads(services), list) and bool(json.loads(services)), "No host services returned")
    request("/api/files/content?path=smoke.txt", "PUT", payload=b"fixture", headers=auth, expect=403)
    request("/api/files/content?path=smoke.txt", "PUT", payload=b"fixture", headers=check, expect=204)
    _, file_data = request("/api/files/content?path=smoke.txt", headers=auth)
    require(file_data == b"fixture", "Uploaded file was not returned")
    _, items = request("/api/files?path=.", headers=auth)
    require(any(item["name"] == "smoke.txt" for item in json.loads(items)), "Uploaded file was not listed")
    _, created = request("/api/projects", "POST", {"name":"Acceptance project","path":"acceptance-project","method":"empty"}, check, expect=201)
    require(json.loads(created)["path"] == "acceptance-project", "Project creation did not return a workspace path")
    terminal_smoke(auth)
    project_health_smoke(auth, check, json.loads(created)["id"])
    recovery_smoke(auth, check)
    deployment_smoke(auth, check)
    snapshot = Path("/var/lib/oppsai/acceptance-snapshot.db")
    subprocess.run(["runuser", "-u", "oppsai", "--", "/usr/local/bin/oppsai", "backup", "--output", str(snapshot)], check=True, timeout=30)
    with sqlite3.connect(f"file:{snapshot}?mode=ro", uri=True) as backup:
        require(backup.execute("PRAGMA quick_check").fetchone() == ("ok",), "SQLite snapshot did not verify")
    request("/api/logout", "POST", headers=check, expect=204)
    request("/api/session", headers=auth, expect=401)


def main():
    require(len(sys.argv) == 2, "Usage: linux-smoke.py FIXTURE_DIRECTORY")
    require(os.getenv("OPPSAI_DISPOSABLE_TEST") == "1", "This test requires an explicitly disposable systemd host")
    require(os.geteuid() == 0 and Path("/run/systemd/system").is_dir(), "Run as root on a disposable systemd host")
    require(not os.path.lexists("/usr/local/lib/oppsai"), "Expected a fresh host without OppsAi")
    fixture = Path(sys.argv[1]).resolve(strict=True)
    installer = fixture / "payload" / "install.sh"
    env = {**os.environ, "OPPSAI_RELEASE_DIR": str(fixture)}
    password = secrets.token_urlsafe(32).encode()

    install_interactive(installer, env, password)
    socket_info = Path("/run/oppsai-agent/agent.sock").stat()
    require(
        stat.S_ISSOCK(socket_info.st_mode) and stat.S_IMODE(socket_info.st_mode) == 0o660
        and socket_info.st_uid == 0 and socket_info.st_gid == grp.getgrnam("oppsai").gr_gid,
        "Agent socket ownership or permissions differ from the protected contract",
    )

    for unit in ("oppsai.service", "oppsai-agent.service"):
        subprocess.run(["systemctl", "is-enabled", "--quiet", unit], check=True, timeout=10)
    config = Path("/etc/oppsai/config.json")
    original_config = config.read_bytes()
    subprocess.run(["bash", str(installer)], env=env, stdin=subprocess.DEVNULL, start_new_session=True, check=True, timeout=60)
    require(config.read_bytes() == original_config, "Reinstall changed the existing configuration")
    same_version = subprocess.run(
        ["bash", str(installer), "--update", "v0.1.0-alpha"],
        env=env, stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=20,
    )
    require(same_version.returncode != 0 and "Choose a version newer" in same_version.stderr
            and "dpkg: warning" not in same_version.stderr, "Installer did not cleanly reject a same-version upgrade")
    backend_smoke(password)
    subprocess.run(["/usr/local/bin/oppsai", "uninstall", "--yes"], check=True, timeout=60)
    require(not os.path.lexists("/usr/local/bin/oppsai"), "Uninstall left the managed CLI in place")
    require(config.read_bytes() == original_config, "Uninstall changed the existing configuration")
    require(Path("/var/lib/oppsai/oppsai.db").is_file(), "Uninstall removed the credentials database")
    require(Path("/srv/oppsai/projects/smoke.txt").read_bytes() == b"fixture", "Uninstall removed project data")
    print("Verified signed installation, login, host data, file and project management, PTY, HTTP monitoring, verified recovery, static rollback, SQLite backup, reinstall and data-preserving uninstall.")


if __name__ == "__main__":
    main()
