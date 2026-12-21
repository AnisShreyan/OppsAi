"""Exercise the public packages on a disposable GitHub systemd runner."""
import os
import platform
import json
from pathlib import Path
import runpy
import secrets
import sqlite3
import subprocess
import sys
import tarfile
import time

if os.environ.get("OPPSAI_DISPOSABLE_TEST") != "1" or Path("/proc/1/comm").read_text().strip() != "systemd":
    sys.exit("Requires a disposable systemd runner")

smoke = runpy.run_path("tests/linux-smoke.py")
password = secrets.token_urlsafe(32).encode()
config = smoke["install_smoke"](Path(sys.argv[1]).resolve(), password)
subprocess.run(["bash", "scripts/update-alpha.sh", "downloads/oppsai_0.1.0-alpha.1_linux_test.tar.gz"], check=True, timeout=120)
subprocess.run(["bash", sys.argv[4], sys.argv[5]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[6], sys.argv[7]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[8], sys.argv[9]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[10], sys.argv[11]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[12], sys.argv[13]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[14], sys.argv[15]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[16], sys.argv[17]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[18], sys.argv[19]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[20], sys.argv[21]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[22], sys.argv[23]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[24], sys.argv[25]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[26], sys.argv[27]], check=True, timeout=120)
subprocess.run(["bash", sys.argv[28], sys.argv[29]], check=True, timeout=120)
previous = "v0.1.0-alpha.14"
if platform.machine() == "aarch64":
    # Exercise the source-build release directory naming used by the VPS.
    previous = "git-abcdef1-20261221000000"
    base = smoke["INSTALL_ROOT"]
    (base / "releases/v0.1.0-alpha.14").rename(base / "releases" / previous)
    (base / "current").unlink()
    (base / "current").symlink_to("releases/" + previous)
cmd = ["bash", sys.argv[2], sys.argv[3]]
for _ in range(2):
    subprocess.run(cmd, check=True, timeout=120)
    smoke["wait_for_dashboard"]("v0.1.0-alpha.15")
    smoke["check_persisted_project"](password)
    assert smoke["CONFIG"].read_bytes() == config
    assert Path("/srv/oppsai/projects/smoke.txt").read_bytes() == b"fixture"
backups = list(Path("/var/backups").glob("oppsai-alpha.*"))
assert len(backups) == 15
backup = backups[0]
assert (backup / "config/config.json").read_bytes() == config
with tarfile.open(backup / "projects.tar.gz") as archive:
    assert archive.extractfile("./smoke.txt").read() == b"fixture"
snapshot, = smoke["DATABASE"].parent.glob(f"update-backup.{previous}.*/oppsai.db")
with sqlite3.connect(f"file:{snapshot}?mode=ro", uri=True) as db:
    assert db.execute("PRAGMA quick_check").fetchone() == ("ok",)

auth = smoke["login"](password)
_, session = smoke["request"]("/api/session", headers=auth)
check = {**auth, "X-CSRF-Token": json.loads(session)["csrf"], "Origin": "http://127.0.0.1:8088"}
smoke["recovery_smoke"](auth, check, prepare_incident=True)

# Reuse a dashboard TLS hostname, with a disposable local certificate trusted
# only on this runner. No DNS record or public certificate is necessary.
subprocess.run(["apt-get", "update", "-qq"], check=True)
subprocess.run(["apt-get", "install", "-y", "nginx"], check=True)
cert = "/usr/local/share/ca-certificates/oppsai-test.crt"
key = "/etc/nginx/oppsai-test.key"
domain = "panel.example.test"
subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                "-keyout", key, "-out", cert, "-days", "1",
                "-subj", "/CN=" + domain, "-addext", "subjectAltName=DNS:" + domain], check=True)
subprocess.run(["update-ca-certificates"], check=True)
auth = smoke["login"](password)
cfg_path = smoke["CONFIG"]
cfg = json.loads(cfg_path.read_text())
cfg["origin"] = "https://" + domain
cfg_path.write_text(json.dumps(cfg))
site = Path("/etc/nginx/conf.d/oppsai.conf")
site.write_text(f"""server {{
    listen 443 ssl;
    server_name {domain};
    ssl_certificate {cert};
    ssl_certificate_key {key};
    location / {{
        proxy_pass http://127.0.0.1:8088;
    }}
}}
""")
subprocess.run(["systemctl", "restart", "oppsai.service", "nginx"], check=True)
subprocess.run(["bash", "scripts/enable-shared-project-hosting.sh"], check=True, timeout=120)
cfg = json.loads(cfg_path.read_text())
assert cfg["staticOrigin"] == cfg["origin"] and cfg["sharedProjectOrigin"]
assert "location ^~ /p/" in site.read_text()
headers = subprocess.check_output(["curl", "-sS", "--resolve", f"{domain}:443:127.0.0.1",
                                  "-D", "-", "-o", "/dev/null", f"https://{domain}/p/missing/"], text=True)
assert "sandbox allow-scripts allow-forms" in headers
assert "allow-same-origin" not in headers

with sqlite3.connect(str(smoke["DATABASE"])) as db:
    project_id, = db.execute("SELECT id FROM projects WHERE path='static-acceptance'").fetchone()
public_url = f"https://{domain}/p/{project_id}/"
curl = ["curl", "-fsS", "--resolve", f"{domain}:443:127.0.0.1"]
body = subprocess.check_output(curl + [public_url])
assert body == b"<!doctype html><title>First deployment</title>"
status = json.loads(subprocess.check_output(curl + ["-H", f"Cookie: {auth['Cookie']}",
    f"https://{domain}/api/projects/{project_id}/deployment"]))
assert status["url"] == public_url

# Break the existing source, then exercise the same approved-file endpoint used
# by Fix with AI. The replacement is deterministic so CI needs no AI account.
https_origin = f"https://{domain}"
csrf = json.loads(subprocess.check_output(curl + ["-H", f"Cookie: {auth['Cookie']}",
    f"{https_origin}/api/session"]))["csrf"]
def https_request(path, method, payload):
    return subprocess.check_output(curl + [
        "-X", method, "-H", f"Cookie: {auth['Cookie']}", "-H", f"Origin: {https_origin}",
        "-H", f"X-CSRF-Token: {csrf}", "-H", "Content-Type: application/json",
        "--data-binary", payload, https_origin + path,
    ])

route = f"/api/projects/{project_id}"
https_request("/api/files/content?path=static-acceptance/index.html", "PUT", "")
failed = subprocess.run(curl + [
    "-X", "POST", "-H", f"Cookie: {auth['Cookie']}", "-H", f"Origin: {https_origin}",
    "-H", f"X-CSRF-Token: {csrf}", "-H", "Content-Type: application/json",
    "--data-binary", '{"action":"deploy"}', "-o", "/dev/null", "-w", "%{http_code}",
    f"{https_origin}{route}/deployment",
], check=False, capture_output=True, text=True)
assert failed.stdout == "422", failed
repaired = "<!doctype html><title>Repaired deployment</title>"
applied = json.loads(https_request(route + "/build/apply", "POST", json.dumps({
    "files": [{"path": "index.html", "action": "upsert", "content": repaired}],
})))
assert applied["applied"] == 1 and applied["deploymentQueued"], applied
for _ in range(30):
    body = subprocess.check_output(curl + [public_url])
    if body == repaired.encode():
        break
    time.sleep(1)
else:
    raise AssertionError("Approved repair did not reach the public deployment")
