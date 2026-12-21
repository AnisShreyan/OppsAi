#!/usr/bin/env python3
"""Exercise a fresh, disposable systemd host using a local signed package."""
import argparse
import base64
from contextlib import contextmanager
import errno
import hashlib
import http.client
import http.server
import grp
import json
import os
from pathlib import Path
import pty
import re
import secrets
import select
import shutil
import signal
import socket
import sqlite3
import stat
import subprocess
import termios
import threading
import time
import urllib.error
import urllib.request

ORIGIN = "http://127.0.0.1:8088"
USERNAME = "smoke-admin"
CLI = "/usr/local/bin/oppsai"
INSTALL_ROOT = Path("/usr/local/lib/oppsai")
CONFIG = Path("/etc/oppsai/config.json")
DATABASE = Path("/var/lib/oppsai/oppsai.db")
BOOT_ID = Path("/proc/sys/kernel/random/boot_id")
REBOOT_STATE = Path("/var/lib/oppsai-smoke")
UNITS = ("oppsai.service", "oppsai-agent.service")


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def install_interactive(installer, env, password):
    command = ["bash", "-o", "pipefail", "-c",
               'curl --disable --fail --silent --show-error -- "$1" | bash', "bootstrap", installer.as_uri()]
    interactive(command, env, password, username=USERNAME)


def interactive(command, env, password, username=None):
    prompts = [
        (b"Password (at least 12 bytes): ", password, True),
        (b"Confirm password: ", password, True),
    ]
    if username is not None:
        prompts.insert(0, (b"Username: ", username.encode(), False))
    child, terminal = pty.fork()
    if child == 0:
        os.execvpe(command[0], command, env)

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

    require(child_status is not None, "Interactive command timed out")
    require(os.waitstatus_to_exitcode(child_status) == 0, "Interactive command failed")
    require(not prompts, "Interactive command did not collect all inputs")
    require(password not in output, "Interactive command echoed the test password")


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



def recovery_smoke(auth, check, prepare_incident=False):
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
            "[Install]\nWantedBy=multi-user.target\n"
        )
        allowlist.write_bytes(original + name.encode() + b"\nalpha-acceptance-template@.service\n")
        subprocess.run(["systemctl", "daemon-reload"], check=True, timeout=10)
        subprocess.run(["systemctl", "restart", "oppsai-agent.service"], check=True, timeout=10)
        agent_socket = Path("/run/oppsai-agent/agent.sock")
        for _ in range(100):
            try:
                if stat.S_IMODE(agent_socket.stat().st_mode) == 0o660:
                    break
            except FileNotFoundError:
                pass
            time.sleep(0.05)
        else:
            raise RuntimeError("Agent socket did not become ready after restarting")
        _, data = request("/api/services", headers=auth)
        require(any(s["name"] == name and s["status"] == "inactive" and s["manageable"] and not s["enabled"]
                    for s in json.loads(data)), "Inactive allowlisted service was absent or incorrectly marked")
        subprocess.run(["systemctl", "start", name], check=False, timeout=10)

        if prepare_incident:
            subprocess.run(["systemctl", "is-failed", "--quiet", name], check=True, timeout=10)
            _, data = request(f"/api/services/{name}/recovery-incident", "POST", headers=check)
            incident = json.loads(data)
            require(incident["service"] == name, "Recovery preparation returned the wrong service")
        else:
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
        actions = f"/api/services/{name}/actions"
        request(actions, "POST", {"action": "enable"}, auth, expect=403)
        request(actions, "POST", {"action": "edit"}, check, expect=400)
        request("/api/services/oppsai.service/actions", "POST", {"action": "restart"}, check, expect=403)
        request(actions, "POST", {"action": "enable"}, check, expect=204)
        subprocess.run(["systemctl", "is-enabled", "--quiet", name], check=True, timeout=10)
        request(actions, "POST", {"action": "disable"}, check, expect=204)
        status = subprocess.run(["systemctl", "is-enabled", name], capture_output=True, text=True, timeout=10)
        require(status.stdout.strip() == "disabled", "Service was not disabled")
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
        request(actions, "POST", {"action": "stop"}, check, expect=204)
        request(actions, "POST", {"action": "start"}, check, expect=204)
        subprocess.run(["systemctl", "is-active", "--quiet", name], check=True, timeout=10)
        request(actions, "POST", {"action": "restart"}, check, expect=204)
        subprocess.run(["systemctl", "is-active", "--quiet", name], check=True, timeout=10)
    finally:
        subprocess.run(["systemctl", "disable", name], check=False, timeout=10, stderr=subprocess.DEVNULL)
        subprocess.run(["systemctl", "stop", name], check=False, timeout=10)
        subprocess.run(["systemctl", "reset-failed", name], check=False, timeout=10, stderr=subprocess.DEVNULL)
        unit.unlink(missing_ok=True)
        marker.unlink(missing_ok=True)
        allowlist.write_bytes(original)
        subprocess.run(["systemctl", "daemon-reload"], check=True, timeout=10)
        subprocess.run(["systemctl", "restart", "oppsai-agent.service"], check=True, timeout=10)



@contextmanager
def websocket(path, auth):
    nonce = base64.b64encode(os.urandom(16)).decode()
    with socket.create_connection(("127.0.0.1", 8088), timeout=5) as conn, conn.makefile("rb") as reader:
        handshake = (
            f"GET {path} HTTP/1.1\r\n"
            "Host: 127.0.0.1:8088\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n"
            f"Origin: {ORIGIN}\r\nCookie: {auth['Cookie']}\r\n"
            f"Sec-WebSocket-Version: 13\r\nSec-WebSocket-Key: {nonce}\r\n\r\n"
        )
        conn.sendall(handshake.encode())
        require(b" 101 " in reader.readline(4096), f"WebSocket did not upgrade for {path}")
        headers = {}
        for _ in range(50):
            line = reader.readline(4096)
            if line == b"\r\n":
                break
            key, value = line.rstrip().split(b":", 1)
            headers[key.lower()] = value.strip()
        expected = base64.b64encode(hashlib.sha1((nonce + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest())
        require(headers.get(b"sec-websocket-accept") == expected, "Invalid WebSocket handshake")
        yield conn, reader


def receive_frame(reader):
    frame = reader.read(2)
    require(len(frame) == 2, "WebSocket closed before producing output")
    kind, length = frame[0] & 15, frame[1] & 127
    if length in (126, 127):
        length = int.from_bytes(reader.read(2 if length == 126 else 8), "big")
    require(length <= 64 * 1024, "WebSocket frame too large")
    return kind, reader.read(length)


def overview_stream_smoke(auth):
    with websocket("/api/overview/ws", auth) as (_, reader):
        first_uptime = None
        for _ in range(8):
            kind, payload = receive_frame(reader)
            require(kind == 1, "Overview WebSocket did not send a JSON text frame")
            uptime = json.loads(payload)["uptimeSeconds"]
            if uptime is None:
                continue
            if first_uptime is None:
                first_uptime = uptime
            elif uptime > first_uptime:
                return
    raise RuntimeError("Overview WebSocket did not deliver a new host sample")


def terminal_smoke(auth):
    path = "acceptance-project"
    with websocket(f"/api/terminal/ws?path={path}", auth) as (conn, reader):
        for kind, payload in (
            (0x81, b'{"type":"resize","cols":100,"rows":30}'),
            (0x82, b"id -un; pwd; stty size; printf 'SHELL_PID=%s\\n' \"$$\"\n"),
        ):
            mask = os.urandom(4)
            conn.sendall(bytes((kind, 0x80 | len(payload))) + mask + bytes(b ^ mask[i % 4] for i, b in enumerate(payload)))
        output = b""
        for _ in range(40):
            kind, payload = receive_frame(reader)
            require(kind != 8, "Linux terminal closed before producing output")
            if kind == 2:
                output += payload
            shell = re.search(rb"SHELL_PID=(\d+)\r?\n", output)
            if shell and all(fragment in output for fragment in (
                b"oppsai-shell\r\n", f"/srv/oppsai/projects/{path}\r\n".encode(), b"30 100\r\n",
            )):
                break
        else:
            raise RuntimeError("Terminal did not report the dedicated account, project directory, and resized dimensions")
    pid = Path(f"/proc/{shell[1].decode()}")
    for _ in range(30):
        if not pid.exists():
            return
        time.sleep(0.1)
    raise RuntimeError("Terminal shell survived the WebSocket disconnect")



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


def deployment_smoke(auth, check, apply_repair=False):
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

        if apply_repair:
            _, applied = request(f"/api/projects/{project['id']}/build/apply", "POST", {"files": [
                {"path": "index.html", "action": "upsert", "content": updated_html.decode()},
            ]}, check)
            require(json.loads(applied)["deploymentQueued"], "Approved repair did not queue deployment")
            for _ in range(30):
                _, job = request(route + "/job", headers=auth)
                status = json.loads(job)["status"]
                if status == "ready":
                    break
                require(status != "failed", f"Repair deployment failed: {job}")
                time.sleep(1)
            else:
                raise RuntimeError("Repair deployment did not finish")
            _, result = request(route, headers=auth)
        else:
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

    request("/api/overview", expect=401)
    request("/api/services", expect=401)
    request("/api/files?path=.", expect=401)
    for _ in range(25):
        _, overview = request("/api/overview", headers=auth)
        sample = json.loads(overview)
        if all(sample.get(key) is not None for key in (
            "uptimeSeconds", "cpuPercent", "ramPercent", "diskPercent", "networkReceived", "networkSent", "runningServices",
        )):
            break
        time.sleep(1)
    else:
        raise RuntimeError(f"Overview metrics were not populated: {sample}")
    require(sample["hostname"] and sample["distribution"], "Overview did not report host information")
    overview_stream_smoke(auth)
    _, services = request("/api/services", headers=auth)
    services = json.loads(services)
    require(any(s["kind"] == "systemd" and s["name"] == "oppsai.service" and s["pid"] > 0 for s in services),
            "Installed systemd service or its PID was absent from discovery")
    require(any(s["kind"] == "process" and s["pid"] == os.getpid() and not s["manageable"] for s in services),
            "Current Linux process was absent from read-only discovery")
    if container := os.getenv("OPPSAI_EXPECT_DOCKER_CONTAINER"):
        require(any(s["kind"] == "docker" and s["name"] == container and s["status"] == "running"
                    and not s["manageable"] for s in services), "Running Docker container was absent from read-only discovery")
    request("/api/files/content?path=smoke.txt", "PUT", payload=b"fixture", headers=auth, expect=403)
    request("/api/files/content?path=smoke.txt", "PUT", payload=b"fixture", headers=check, expect=204)
    _, file_data = request("/api/files/content?path=smoke.txt", headers=auth)
    require(file_data == b"fixture", "Uploaded file was not returned")
    request("/api/files/content?path=../etc/passwd", headers=auth, expect=400)
    request("/api/files/content?path=.env", headers=auth, expect=400)
    for spec in (
        {"action": "mkdir", "path": "file-acceptance"},
        {"action": "create", "path": "file-acceptance/empty"},
        {"action": "copy", "path": "smoke.txt", "destination": "file-acceptance/copy"},
        {"action": "rename", "path": "file-acceptance/copy", "destination": "file-acceptance/renamed"},
        {"action": "move", "path": "file-acceptance/renamed", "destination": "file-acceptance-moved"},
        {"action": "chmod", "path": "file-acceptance-moved", "mode": "0640"},
        {"action": "delete", "path": "file-acceptance-moved"},
        {"action": "delete", "path": "file-acceptance/empty"},
        {"action": "delete", "path": "file-acceptance"},
    ):
        request("/api/files/operations", "POST", spec, check, expect=204)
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


def login(password, expect=200):
    headers, _ = request("/api/login", "POST", {"username": USERNAME, "password": password.decode()}, expect=expect)
    if expect == 200:
        return {"Cookie": headers["Set-Cookie"].split(";", 1)[0]}
    return None


def install_smoke(fixture, password):
    require(not os.path.lexists(INSTALL_ROOT), "Expected a fresh host without OppsAi")
    installer = fixture / "install.sh"
    if not installer.is_file():
        installer = fixture / "payload" / "install.sh"
    env = {**os.environ, "OPPSAI_RELEASE_DIR": str(fixture)}

    install_interactive(installer, env, password)
    socket_info = Path("/run/oppsai-agent/agent.sock").stat()
    require(
        stat.S_ISSOCK(socket_info.st_mode) and stat.S_IMODE(socket_info.st_mode) == 0o660
        and socket_info.st_uid == 0 and socket_info.st_gid == grp.getgrnam("oppsai").gr_gid,
        "Agent socket ownership or permissions differ from the protected contract",
    )

    for unit in UNITS:
        subprocess.run(["systemctl", "is-enabled", "--quiet", unit], check=True, timeout=10)
    original_config = CONFIG.read_bytes()
    subprocess.run(["bash", str(installer)], env=env, stdin=subprocess.DEVNULL, start_new_session=True, check=True, timeout=60)
    require(CONFIG.read_bytes() == original_config, "Reinstall changed the existing configuration")
    installed_script = INSTALL_ROOT / "current/install.sh"
    original_mode = stat.S_IMODE(installed_script.stat().st_mode)
    installed_script.chmod(original_mode | stat.S_IWGRP)
    try:
        result = subprocess.run([CLI, "update", "v0.1.0-alpha"], capture_output=True, text=True, timeout=20)
        require(result.returncode != 0 and "unsafe installed path" in result.stderr,
                "Root updater accepted a group-writable installer")
        result = subprocess.run(["bash", str(installer)], env=env, capture_output=True, text=True, timeout=20)
        require(result.returncode != 0 and "Unsafe write permissions" in result.stderr,
                "Bootstrap accepted a group-writable installed file")
    finally:
        installed_script.chmod(original_mode)
    same_version = subprocess.run(
        [CLI, "update", "v0.1.0-alpha"], stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=20,
    )
    require(same_version.returncode != 0 and "Choose a version newer" in same_version.stderr
            and "dpkg: warning" not in same_version.stderr, "Installer did not cleanly reject a same-version upgrade")
    backend_smoke(password)
    print("Verified piped signed installation, boot enablement, sign-in, file and project management, PTY, monitoring, recovery, static rollback, SQLite backup and reinstall.", flush=True)
    return original_config


def check_persisted_project(password):
    _, body = request("/api/projects", headers=login(password))
    require(any(project["path"] == "acceptance-project" for project in json.loads(body)), "Project data was lost")


def test_upgrade(fixture, password, original_config):
    installer = INSTALL_ROOT / "current/install.sh"
    env = {**os.environ, "OPPSAI_RELEASE_DIR": str(fixture / "upgrade")}
    subprocess.run([str(installer), "--update", "v0.1.0-alpha.1"], env=env, check=True, timeout=90)
    _, body = request("/healthz")
    require(json.loads(body)["version"] == "v0.1.0-alpha.1", "The expected upgrade version did not answer")
    require(CONFIG.read_bytes() == original_config, "Upgrade changed configuration")
    check_persisted_project(password)
    for version in ("v0.1.0-alpha", "v0.1.0-alpha.1"):
        result = subprocess.run([CLI, "update", version], capture_output=True, text=True, timeout=20)
        require(result.returncode != 0 and "Choose a version newer" in result.stderr, "Non-increasing version was accepted")
    snapshots = list(DATABASE.parent.glob("update-backup.v0.1.0-alpha.*/oppsai.db"))
    require(len(snapshots) == 1, "Upgrade did not save exactly one pre-update snapshot")
    with sqlite3.connect(f"file:{snapshots[0]}?mode=ro", uri=True) as backup:
        require(backup.execute("PRAGMA quick_check").fetchone() == ("ok",), "Upgrade snapshot did not verify")

    # Keep the candidate's failures in the rate limit window through recovery.
    drop_in_dir = Path("/run/systemd/system/oppsai.service.d")
    drop_in_dir.mkdir(exist_ok=True)
    drop_in = drop_in_dir / "90-oppsai-smoke-start-limit.conf"
    with drop_in.open("x") as file:
        file.write("[Unit]\nStartLimitIntervalSec=5min\nStartLimitBurst=3\n")
    try:
        subprocess.run(["systemctl", "daemon-reload"], check=True, timeout=20)
        subprocess.run(["systemctl", "reset-failed", UNITS[0]], check=True, timeout=20)
        env["OPPSAI_RELEASE_DIR"] = str(fixture / "broken")
        failed_upgrade_smoke(installer, env, password)
    finally:
        drop_in.unlink()
        subprocess.run(["systemctl", "daemon-reload"], check=True, timeout=20)


def failed_upgrade_smoke(installer, env, password):
    result = subprocess.run([str(installer), "--update", "v0.1.0-alpha.2"], env=env, capture_output=True, text=True, timeout=110)
    require(result.returncode != 0 and "previous executables are in place" in result.stderr, result.stderr)
    require((INSTALL_ROOT / "current").readlink() == Path("releases/v0.1.0-alpha.1"), "Rollback selected the wrong release")
    for unit in UNITS:
        require(subprocess.run(["systemctl", "is-active", "--quiet", unit]).returncode != 0, f"{unit} remained running")
    pending = INSTALL_ROOT / ".update-pending"
    require(pending.is_file(), "The failed update left no recovery record")
    permit = Path("/run/oppsai-update-activation")
    require(not os.path.lexists(permit), "Failed update left the activation permit behind")
    permit.touch(exist_ok=False)
    try:
        subprocess.run(["systemctl", "start", *UNITS], check=True, timeout=20)
        for unit in UNITS:
            require(subprocess.run(["systemctl", "is-active", "--quiet", unit]).returncode != 0,
                    f"systemd started {unit} with a pending recovery and a stale permit")
    finally:
        permit.unlink()
    snapshot = Path(pending.read_text().split("Pre-update snapshot: ", 1)[1].strip())
    with sqlite3.connect(f"file:{snapshot}?mode=ro", uri=True) as backup:
        require(backup.execute("PRAGMA quick_check").fetchone() == ("ok",), "Rollback snapshot did not verify")
    recovered = DATABASE.with_name(".smoke-recovered.db")
    subprocess.run(["runuser", "-u", "oppsai", "--", "cp", str(snapshot), str(recovered)], check=True, timeout=20)
    for suffix in ("-shm", "-wal"):
        DATABASE.with_name(DATABASE.name + suffix).unlink(missing_ok=True)
    recovered.replace(DATABASE)
    pending.unlink()
    subprocess.run(["systemctl", "start", *UNITS], check=True, timeout=20)
    wait_for_dashboard("v0.1.0-alpha.1")
    check_persisted_project(password)
    print("Verified signed upgrade, preserved config and projects, rejected equal/downgrade versions, failed activation, and recovery from a checked SQLite snapshot.", flush=True)


def wait_for_dashboard(version):
    deadline = time.monotonic() + 40
    while time.monotonic() < deadline:
        try:
            _, body = request("/healthz")
        except (TimeoutError, urllib.error.URLError):
            time.sleep(1)
            continue
        require(json.loads(body)["version"] == version, "An unexpected dashboard version answered")
        return
    raise RuntimeError("Dashboard failed to start")


def test_password_reset(password):
    old_session = login(password)
    replacement = secrets.token_urlsafe(32).encode()
    interactive(["runuser", "-u", "oppsai", "--", CLI, "password-reset"], os.environ, replacement)
    request("/api/session", headers=old_session, expect=401)
    login(password, expect=401)
    check_persisted_project(replacement)
    print("Verified interactive password recovery, old password rejection and session revocation.", flush=True)


def uninstall_smoke(original_config):
    subprocess.run([CLI, "uninstall", "--yes"], check=True, timeout=60)
    require(not os.path.lexists(CLI), "Uninstall left the managed CLI in place")
    for unit in UNITS:
        require(subprocess.run(["systemctl", "is-active", "--quiet", unit]).returncode != 0, f"Uninstall left {unit} running")
        for directory in ("/etc/systemd/system", "/etc/systemd/system/multi-user.target.wants"):
            require(not os.path.lexists(Path(directory) / unit), f"Uninstall left a unit link for {unit}")
    require(CONFIG.read_bytes() == original_config, "Uninstall changed the existing configuration")
    require(DATABASE.is_file(), "Uninstall removed the credentials database")
    require(Path("/srv/oppsai/projects/smoke.txt").read_bytes() == b"fixture", "Uninstall removed project data")
    print("Verified data-preserving uninstall.", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("fixture", type=Path)
    parser.add_argument("--phase", choices=("all", "before-reboot", "after-reboot"), default="all")
    args = parser.parse_args()
    require(os.getenv("OPPSAI_DISPOSABLE_TEST") == "1", "This test requires an explicitly disposable systemd host")
    require(os.geteuid() == 0 and Path("/run/systemd/system").is_dir(), "Run as root on a disposable systemd host")
    fixture = args.fixture.resolve(strict=True)
    if args.phase == "after-reboot":
        require(BOOT_ID.read_bytes() != (REBOOT_STATE / "boot").read_bytes(), "Guest did not reboot")
        password = (REBOOT_STATE / "password").read_bytes()
        original_config = (REBOOT_STATE / "config").read_bytes()
        wait_for_dashboard("v0.1.0-alpha")
        subprocess.run(["systemctl", "is-active", "--quiet", UNITS[1]], check=True, timeout=10)
        require(CONFIG.read_bytes() == original_config, "Reboot changed configuration")
        check_persisted_project(password)
        shutil.rmtree(REBOOT_STATE)
        print("Verified boot ID changed and systemd restarted both packaged services with existing data.", flush=True)
    else:
        password = secrets.token_urlsafe(32).encode()
        original_config = install_smoke(fixture, password)
    if args.phase == "before-reboot":
        REBOOT_STATE.mkdir(mode=0o700)
        (REBOOT_STATE / "boot").write_bytes(BOOT_ID.read_bytes())
        (REBOOT_STATE / "password").write_bytes(password)
        (REBOOT_STATE / "config").write_bytes(original_config)
        return
    if (fixture / "upgrade").is_dir():
        test_upgrade(fixture, password, original_config)
    test_password_reset(password)
    uninstall_smoke(original_config)


if __name__ == "__main__":
    main()
