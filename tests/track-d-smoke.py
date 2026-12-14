#!/usr/bin/env python3
"""Exercise Track D against a configured disposable Linux dashboard."""
import concurrent.futures
import http.client
import json
import os
from pathlib import Path
import secrets
import ssl
import subprocess
import sys
import time

ORIGIN = "http://127.0.0.1:8088"


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def request(path, method="GET", body=None, headers=None, expect=200):
    conn = http.client.HTTPConnection("127.0.0.1", 8088, timeout=310)
    try:
        head = {"Origin": ORIGIN, **(headers or {})}
        if body is not None:
            body = json.dumps(body)
            head["Content-Type"] = "application/json"
        conn.request(method, path, body, head)
        res = conn.getresponse()
        data = res.read()
        require(res.status == expect, f"{method} {path}: HTTP {res.status}, expected {expect}: {data[:512]}")
        return dict(res.getheaders()), json.loads(data) if data else None
    finally:
        conn.close()


def get_application(port, path="/"):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        conn.request("GET", path)
        response = conn.getresponse()
        return response.status, response.read().decode()
    finally:
        conn.close()


PYTHON = """from http.server import BaseHTTPRequestHandler, HTTPServer
import os
class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(os.environ.get('SAMPLE_TEXT', 'python').encode())
HTTPServer(('0.0.0.0', int(os.environ['PORT'])), Handler).serve_forever()
"""

NODE = """const http = require('node:http');
http.createServer((req, res) => res.end('node')).listen(process.env.PORT, '0.0.0.0');
"""

GO = """package main
import ("fmt"; "net/http"; "os")
func main() {
    http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "go") })
    if err := http.ListenAndServe(":"+os.Getenv("PORT"), nil); err != nil { panic(err) }
}
"""


def main():
    require(os.environ.get("OPPSAI_DISPOSABLE_TEST") == "1", "this suite needs a disposable test host")
    require(len(sys.argv) in (3, 5), "usage: track-d-smoke.py USER WORKSPACE [DOMAIN_SUFFIX ROOT_CA]")
    user, workspace = sys.argv[1:3]
    password = sys.stdin.readline().rstrip("\n")
    headers, session = request("/api/login", "POST", {"username": user, "password": password})
    auth = {"Cookie": headers["Set-Cookie"].split(";", 1)[0], "X-CSRF-Token": session["csrf"]}
    run = secrets.token_hex(4)

    def api(path, method="GET", body=None, status=200):
        return request("/api" + path, method, body, auth, status)[1]

    flags = api("/projects/capabilities")
    require(flags["workloads"] and flags["deploy"], "deployment capabilities unavailable")
    request("/api/projects/capabilities", expect=401)
    package = {"name": "oppsai-smoke", "version": "1.0.0", "scripts": {"start": "node index.js"}}
    samples = {
        "node": {"package.json": json.dumps(package), "package-lock.json": json.dumps({
            "name": package["name"], "version": package["version"], "lockfileVersion": 3,
            "packages": {"": {"name": package["name"], "version": package["version"]}}
        }), "index.js": NODE},
        "go": {"go.mod": "module smoke.test\n\ngo 1.24\n", "main.go": GO},
        "python": {"app.py": PYTHON},
        "docker": {"Dockerfile": "FROM docker.io/library/python:3.13-slim\nCOPY app.py /app.py\nCMD [\"python\", \"/app.py\"]\n",
                   "app.py": PYTHON.replace("'python'", "'docker'")},
        "static": {"index.html": "<h1>static</h1>", "docs/index.html": "<h1>docs</h1>"},
    }
    projects = {}
    for runtime, files in samples.items():
        folder = Path(workspace) / f"track-d-{runtime}-{run}"
        if runtime in {"node", "go"}:
            project = api("/projects", "POST", {"method": "empty", "name": folder.name, "path": folder.name}, 201)
        else:
            folder.mkdir(mode=0o755)
        for name, content in files.items():
            filename = folder / name
            filename.parent.mkdir(mode=0o755, exist_ok=True)
            filename.write_text(content)
            filename.chmod(0o644)
        if runtime not in {"node", "go"}:
            discovered = api("/projects/discover")
            require(any(p["path"] == folder.name and p["runtime"] == runtime for p in discovered), f"{runtime} not discovered")
            project = api("/projects", "POST", {"method": "import", "name": folder.name, "path": folder.name}, 201)
        root = "/projects/" + project["id"]
        projects[runtime] = root, folder
        if runtime != "static":
            require(api(root + "/configuration", "PUT", {"runtime": runtime, "port": 8080, "healthPath": "/"})["runtime"] == runtime,
                    "configuration was not saved")
        release = api(root + "/deployment", "POST", {"action": "deploy"})
        if runtime == "static":
            require(release["url"].endswith("/"), "static release URL missing")
            conn = http.client.HTTPConnection("127.0.0.1", 8089, timeout=5)
            conn.request("GET", "/p/" + project["id"] + "/", headers={"Host": "static.oppsai.test"})
            res = conn.getresponse()
            require(res.status == 200 and b"static" in res.read(), "static sample not served")
            conn.close()
        else:
            require(release["verified"] and release["running"], f"{runtime} release is unverified")
            require(get_application(release["port"]) == (200, runtime), f"{runtime} HTTP sample did not respond")
            require("Latest build" in api(root + "/deployment/logs")["logs"], f"{runtime} build logs unavailable")
        print(f"{runtime} sample verified", flush=True)

    docker, docker_folder = projects["docker"]
    token = "build-cancel-" + run
    (docker_folder / "Dockerfile").write_text(samples["docker"]["Dockerfile"] + f"RUN echo {token} && sleep 90\n")
    docker_release = api(docker + "/deployment")["active"]

    def build_running():
        return token in subprocess.check_output(["ps", "-eo", "args"], text=True)

    with concurrent.futures.ThreadPoolExecutor() as pool:
        build = pool.submit(api, docker + "/deployment", "POST", {"action": "deploy"}, 409)
        deadline = time.monotonic() + 25
        while not build_running() and time.monotonic() < deadline and not build.done():
            time.sleep(0.1)
        require(build_running(), "Dockerfile build command did not start")
        api(docker + "/deployment/cancel", "POST", status=202)
        build.result(timeout=20)
        deadline = time.monotonic() + 12
        while build_running() and time.monotonic() < deadline:
            time.sleep(0.2)
        require(not build_running(), "Dockerfile build survived cancellation")
    require(api(docker + "/deployment")["active"] == docker_release, "canceled Dockerfile build replaced the release")
    print("in-flight Dockerfile build cancellation verified", flush=True)

    python, folder = projects["python"]
    config = {"runtime": "python", "port": 8080, "healthPath": "/"}
    api(python + "/configuration", "PUT", {**config, "healthPath": "/../"}, 400)
    api(python + "/environment", "PATCH", {"set": {"PORT": "1111"}}, 400)
    require(api(python + "/environment", "PATCH", {"set": {"SAMPLE_TEXT": "second"}}) == {"names": ["SAMPLE_TEXT"]},
            "environment values should be write-only")
    first = api(python + "/deployment")
    second = api(python + "/deployment", "POST", {"action":"deploy"})
    require(second["previous"] == first["active"] and get_application(second["port"]) == (200, "second"), "updated release unavailable")

    (folder / "app.py").write_text("import time; time.sleep(90)\n")
    with concurrent.futures.ThreadPoolExecutor() as pool:
        build = pool.submit(api, python + "/deployment", "POST", {"action":"deploy"}, 409)
        time.sleep(2)
        api(python + "/deployment/cancel", "POST", status=202)
        build.result(timeout=20)
    require(api(python + "/deployment")["active"] == second["active"], "canceled candidate replaced active release")
    time.sleep(3)
    (folder / "app.py").write_text(PYTHON.replace("send_response(200)", "send_response(503)"))
    api(python + "/deployment", "POST", {"action":"deploy"}, 422)
    active = api(python + "/deployment")
    require(active["active"] == second["active"] and active["verified"], "failed candidate replaced healthy release")
    restored = api(python + "/deployment", "POST", {"action":"rollback"})
    require(restored["active"] == first["active"] and get_application(restored["port"]) == (200, "python"), "rollback did not restore old environment")
    require(not api(python + "/deployment", "POST", {"action":"stop"})["running"], "stop did not stop release")
    require(api(python + "/deployment", "POST", {"action":"start"})["verified"], "start did not verify release")
    require(api(python + "/deployment", "POST", {"action":"restart"})["verified"], "restart did not verify release")
    print("configuration, environment, cancellation, failed health, rollback and lifecycle verified", flush=True)

    repository = os.environ.get("OPPSAI_TEST_GIT_REPOSITORY")
    if repository:
        payload = {"method": "clone", "name": "Git sample", "path": "track-d-git-" + run, "repository": repository}
        require(api("/projects", "POST", payload, 201)["path"] == payload["path"], "Git project was not registered")
        api("/projects", "POST", payload, 409)
        print("public HTTPS Git clone and duplicate path handling verified", flush=True)

    if len(sys.argv) == 5:
        suffix, root_ca = sys.argv[3:]
        require(flags["domains"], "Caddy capability unavailable")
        static, _ = projects["static"]
        host = "workload." + suffix
        static_host = "static." + suffix
        api(python + "/domain", "PUT", {"host": "wrong.example.com"}, 400)
        api(python + "/domain", "PUT", {"host": "unresolved." + suffix}, 422)
        api(python + "/domain", "PUT", {"host": host})
        api(static + "/domain", "PUT", {"host": host}, 409)
        api(static + "/domain", "PUT", {"host": static_host})
        for root, hostname, body in [(python, host, "python"), (static, static_host, "<h1>static</h1>")]:
            deadline = time.monotonic() + 40
            while api(root + "/domain")["status"] != "verified":
                require(time.monotonic() < deadline, "trusted TLS route was not verified")
                time.sleep(1)
            conn = http.client.HTTPSConnection(hostname, context=ssl.create_default_context(cafile=root_ca), timeout=5)
            conn.request("GET", "/", headers={"X-Oppsai-Project": "forged"})
            res = conn.getresponse()
            require(res.status == 200 and res.read().decode() == body, "project HTTPS route mismatched")
            conn.close()
            api(root + "/domain", "DELETE", status=204)
            require(api(root + "/domain")["status"] == "unconfigured", "managed route survived removal")
        require(get_application(8890) == (200, "keep me"), "unrelated Caddy route changed")
        print("Caddy route ownership, DNS validation, trusted TLS and removal verified", flush=True)


if __name__ == "__main__":
    main()
