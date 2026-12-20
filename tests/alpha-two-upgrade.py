"""Exercise the public packages on a disposable GitHub systemd runner."""
import os
from pathlib import Path
import runpy
import secrets
import sqlite3
import subprocess
import sys
import tarfile

if os.environ.get("OPPSAI_DISPOSABLE_TEST") != "1" or Path("/proc/1/comm").read_text().strip() != "systemd":
    sys.exit("Requires a disposable systemd runner")

smoke = runpy.run_path("tests/linux-smoke.py")
password = secrets.token_urlsafe(32).encode()
config = smoke["install_smoke"](Path(sys.argv[1]).resolve(), password)
subprocess.run(["bash", "scripts/update-alpha.sh", "downloads/oppsai_0.1.0-alpha.1_linux_test.tar.gz"], check=True, timeout=120)
cmd = ["bash", sys.argv[2], sys.argv[3]]
for _ in range(2):
    subprocess.run(cmd, check=True, timeout=120)
    smoke["wait_for_dashboard"]("v0.1.0-alpha.2")
    smoke["check_persisted_project"](password)
    assert smoke["CONFIG"].read_bytes() == config
    assert Path("/srv/oppsai/projects/smoke.txt").read_bytes() == b"fixture"
backups = list(Path("/var/backups").glob("oppsai-alpha.*"))
assert len(backups) == 2
backup = backups[0]
assert (backup / "config/config.json").read_bytes() == config
with tarfile.open(backup / "projects.tar.gz") as archive:
    assert archive.extractfile("./smoke.txt").read() == b"fixture"
snapshot, = smoke["DATABASE"].parent.glob("update-backup.v0.1.0-alpha.1.*/oppsai.db")
with sqlite3.connect(f"file:{snapshot}?mode=ro", uri=True) as db:
    assert db.execute("PRAGMA quick_check").fetchone() == ("ok",)
