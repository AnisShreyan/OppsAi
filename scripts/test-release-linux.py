"""Run the signed release lifecycle on a fresh disposable Linux systemd VM."""

import argparse
import hashlib
import http.cookiejar
import json
import os
from pathlib import Path
import secrets
import shutil
import signal
import subprocess
import tempfile
import time
from urllib.request import build_opener, HTTPCookieProcessor, ProxyHandler, Request

INSTALLER = Path(__file__).resolve().parents[1] / "installer"
OPPS = Path("/usr/local/bin/opps")
UNIT = Path("/etc/systemd/system/opps-ai.service")
STATE = Path("/var/lib/opps-ai")
MANAGEMENT = Path("/var/lib/opps-ai-release")
URL = "http://127.0.0.1:8080"


def run(*args):
    return subprocess.check_output(args, text=True).strip()


def release(command, *args, rejection=None):
    result = subprocess.run([INSTALLER / f"{command}.sh", *args], text=True, capture_output=True)
    if rejection is None:
        assert result.returncode == 0, result.stdout + result.stderr
    else:
        assert result.returncode != 0 and rejection in result.stderr, result.stdout + result.stderr


def digest(path):
    checksum = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1 << 20), b""):
            checksum.update(chunk)
    return checksum.hexdigest()


def keypair(directory, name):
    private = directory / f"{name}-private.pem"
    public = directory / f"{name}-public.pem"
    run("openssl", "ecparam", "-name", "prime256v1", "-genkey", "-noout", "-out", private)
    run("openssl", "pkey", "-in", private, "-pubout", "-out", public)
    return private, public


def sign(bundle, key, artifact):
    manifest = bundle / "SHA256SUMS"
    manifest.write_text("".join(f"{digest(bundle / name)}  {name}\n" for name in (artifact, UNIT.name)))
    run("openssl", "dgst", "-sha256", "-sign", key, "-out", bundle / "SHA256SUMS.sig", manifest)


def bundle_from(source, target, artifact):
    target.mkdir()
    for name in (artifact, UNIT.name):
        shutil.copyfile(source / name, target / name)
    return target


def client():
    opener = build_opener(ProxyHandler({}), HTTPCookieProcessor(http.cookiejar.CookieJar()))

    def request(path, status=200, payload=None):
        data = json.dumps(payload).encode() if payload is not None else None
        headers = {"Origin": URL, "Content-Type": "application/json"}
        with opener.open(Request(URL + "/api/v1" + path, data, headers), timeout=5) as response:
            assert response.status == status
            return json.load(response) if status != 204 else None

    return request


def installed_release(artifact, bundle, uid=None):
    assert digest(OPPS) == digest(bundle / artifact)
    assert UNIT.read_bytes() == (bundle / UNIT.name).read_bytes()
    assert run("systemctl", "is-enabled", UNIT.name) == "enabled"
    pid = run("systemctl", "show", "-p", "MainPID", "--value", UNIT.name)
    assert pid.isdigit() and int(pid) > 1
    account_uid = int(run("id", "-u", "opps-ai"))
    assert account_uid != 0 and int(run("ps", "-o", "uid=", "-p", pid)) == account_uid
    assert STATE.stat().st_uid == account_uid and STATE.stat().st_mode & 0o777 == 0o700
    assert (STATE / "opps.sqlite3").stat().st_mode & 0o777 == 0o600
    assert client()("/ready") == {"status": "ready"}
    if uid is not None:
        assert account_uid == uid
    return account_uid


def test_lifecycle(first, second, directory):
    artifact = "opps-linux-" + run("dpkg", "--print-architecture")
    key, public = keypair(directory, "release")
    other_key, other_public = keypair(directory, "untrusted")
    old = bundle_from(first, directory / "old", artifact)
    new = bundle_from(second, directory / "new", artifact)
    assert digest(old / artifact) != digest(new / artifact), "Two distinct binaries are required."
    for bundle in (old, new):
        sign(bundle, key, artifact)

    release("install", old, other_public, rejection="signature verification failed")
    tampered = bundle_from(old, directory / "tampered", artifact)
    for name in ("SHA256SUMS", "SHA256SUMS.sig"):
        shutil.copyfile(old / name, tampered / name)
    with (tampered / UNIT.name).open("ab") as unit:
        unit.write(b"\n# tampered unit\n")
    release("install", tampered, public, rejection="checksum verification failed")
    assert not any(path.exists() for path in (OPPS, UNIT, STATE, MANAGEMENT))
    assert subprocess.run(["getent", "passwd", "opps-ai"], capture_output=True).returncode != 0

    release("install", old, public)
    uid = installed_release(artifact, old)
    assert (MANAGEMENT / "release-public.pem").stat().st_mode & 0o777 == 0o600
    release("install", old, public, rejection="existing installation")
    credentials = {"username": "release-verifier", "password": secrets.token_urlsafe(24)}
    token = run("runuser", "-u", "opps-ai", "--", "env", f"OPPS_DATA_DIR={STATE}", OPPS, "setup")
    request = client()
    request("/setup/administrator", 201, dict(credentials, token=token))
    request("/auth/login", payload=credentials)
    request("/setup/complete", 204, {})
    previous_version = request("/version")
    pid = run("systemctl", "show", "-p", "MainPID", "--value", UNIT.name)

    wrong = bundle_from(new, directory / "wrong-key", artifact)
    sign(wrong, other_key, artifact)
    release("update", wrong, rejection="signature verification failed")
    assert run("systemctl", "show", "-p", "MainPID", "--value", UNIT.name) == pid
    assert request("/version") == previous_version

    failed = bundle_from(new, directory / "failed", artifact)
    (failed / artifact).write_text('#!/bin/sh\nprintf candidate > "$OPPS_DATA_DIR"/candidate-started\nexec sleep 60\n')
    sign(failed, key, artifact)
    release("update", failed, rejection="Previous release and private state restored")
    installed_release(artifact, old, uid)
    assert not (STATE / "candidate-started").exists()
    assert request("/auth/session")["username"] == credentials["username"]

    with tempfile.TemporaryFile() as log:
        interrupted = subprocess.Popen([INSTALLER / "update.sh", failed], stdout=log, stderr=log)
        try:
            for _ in range(200):
                if (STATE / "candidate-started").is_file():
                    break
                assert interrupted.poll() is None, "Update exited before the interruption."
                time.sleep(0.05)
            else:
                raise AssertionError("The candidate did not start.")
            interrupted.send_signal(signal.SIGKILL)
            assert interrupted.wait(timeout=5) == -signal.SIGKILL
        finally:
            if interrupted.poll() is None:
                interrupted.terminate()
                interrupted.wait(timeout=30)
    assert (MANAGEMENT / "pending/snapshot-complete").is_file()
    run("flock", "-w", "5", "/run/opps-ai-release/lock", "true")
    release("update", "--recover")
    installed_release(artifact, old, uid)
    assert not (STATE / "candidate-started").exists()
    assert request("/auth/session")["username"] == credentials["username"]

    release("update", new)
    installed_release(artifact, new, uid)
    assert request("/version") != previous_version
    assert request("/auth/session")["setupComplete"]
    assert digest(MANAGEMENT / "previous/opps") == digest(old / artifact)
    release("update", "--rollback")
    installed_release(artifact, old, uid)
    assert request("/version") == previous_version
    assert request("/auth/session")["setupComplete"]

    release("update", new)
    release("uninstall")
    assert not OPPS.exists() and not UNIT.exists()
    assert not Path("/etc/systemd/system/multi-user.target.wants/opps-ai.service").is_symlink()
    assert subprocess.run(["systemctl", "is-active", "--quiet", UNIT.name]).returncode != 0
    assert (STATE / "opps.sqlite3").is_file() and (MANAGEMENT / "previous/state/opps.sqlite3").is_file()
    # Reinstall with a signed bundle from the original trust root.
    release("install", wrong, other_public, rejection="differs from the installed trust key")
    release("install", new, public)
    installed_release(artifact, new, uid)
    new_session = client()
    new_session("/auth/login", payload=credentials)
    assert new_session("/auth/session")["setupComplete"]
    release("uninstall")
    release("uninstall")
    print(f"Signed install, tamper checks, update, rollback, interrupted recovery, and removal/reinstall passed on {artifact}.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--disposable-vm", action="store_true", required=True)
    parser.add_argument("first", type=Path)
    parser.add_argument("second", type=Path)
    args = parser.parse_args()
    if os.geteuid() != 0 or Path("/proc/1/comm").read_text().strip() != "systemd":
        parser.error("Run as root inside a disposable systemd VM.")
    if any(path.exists() or path.is_symlink() for path in (OPPS, UNIT, STATE, MANAGEMENT)):
        parser.error("Use a fresh VM without an Opps AI installation or retained state.")
    with tempfile.TemporaryDirectory(prefix="opps-release-test-") as directory:
        test_lifecycle(args.first, args.second, Path(directory))


if __name__ == "__main__":
    main()
