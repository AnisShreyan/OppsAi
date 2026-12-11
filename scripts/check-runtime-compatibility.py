"""Exercise the shared runtime v1 fixtures against an Opps AI executable."""

import argparse
import base64
from contextlib import closing, contextmanager
from hashlib import sha256
from http.client import HTTPConnection
from http.cookies import SimpleCookie
import json
import os
from pathlib import Path
import socket
import sqlite3
import stat
import subprocess
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
FIXTURES = ROOT / "contracts/fixtures/runtime-v1"
ENVIRONMENT = {key: value for key, value in os.environ.items() if not key.startswith("OPPS_")}


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8"))


def check_config(binary, directory):
    schema = read_json(ROOT / "contracts/config.schema.json")
    cases = read_json(FIXTURES / "config.json")
    assert cases[0]["directory"] == schema["properties"]["OPPS_DATA_DIR"]["default"]
    for index, case in enumerate(cases):
        cwd = directory / str(index)
        cwd.mkdir()
        overrides = case["environment"]
        assert overrides.keys() <= schema["properties"].keys(), case["name"]
        result = subprocess.run(
            [binary, "setup"], cwd=cwd, env=ENVIRONMENT | overrides,
            capture_output=True, text=True, timeout=20,
        )
        if "invalidSetting" in case:
            assert result.returncode != 0 and case["invalidSetting"] in result.stderr, case["name"]
            assert not result.stdout.strip() and not (cwd / ".data").exists(), case["name"]
        else:
            assert result.returncode == 0, f"{case['name']}: {result.stderr.strip()}"
            assert len(result.stdout.strip()) >= 26, case["name"]
            database = cwd / case["directory"] / "opps.sqlite3"
            assert database.is_file() and not stat.S_IMODE(database.stat().st_mode) & 0o077, case["name"]
    print(f"Configuration: {len(cases)} fixtures passed.", flush=True)


def request(address, method, path, headers=None, body=None):
    with closing(HTTPConnection(address, timeout=10)) as connection:
        connection.request(method, path, body=body, headers=headers or {})
        response = connection.getresponse()
        return response.status, response.headers, response.read()


@contextmanager
def running(binary, directory):
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        port = probe.getsockname()[1]
    address = f"127.0.0.1:{port}"
    environment = ENVIRONMENT | {"OPPS_ADDR": address, "OPPS_DATA_DIR": str(directory)}
    with tempfile.TemporaryFile(mode="w+t") as log, subprocess.Popen(
        [binary, "serve"], cwd=directory, env=environment, stdout=log, stderr=log,
    ) as process:
        try:
            deadline = time.monotonic() + 20
            while True:
                if process.poll() is not None or time.monotonic() >= deadline:
                    log.seek(0)
                    raise AssertionError(f"Fixture server did not start:\n{log.read()}")
                try:
                    status, _, _ = request(address, "GET", "/api/v1/ready")
                    if status == 200:
                        break
                except OSError:
                    pass
                time.sleep(0.05)
            yield address, environment
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=15)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()


def substitute(value, variables):
    if isinstance(value, str) and value.startswith("$"):
        return variables[value[1:]]
    if isinstance(value, list):
        return [substitute(item, variables) for item in value]
    if isinstance(value, dict):
        return {key: substitute(item, variables) for key, item in value.items()}
    return value


def check_http(address, cases, variables, cookie_spec, routes):
    for case in cases:
        name = case["name"]
        method = case.get("method", "GET")
        path = case["path"]
        expected_status = case["status"]
        if path != "/":
            assert str(expected_status) in routes[path.split("?")[0]][method.lower()]["responses"], name
        headers = {}
        if method == "POST":
            headers["Origin"] = case.get("origin", f"http://{address}")
        if "host" in case:
            headers["Host"] = case["host"]
        if "session" in case:
            headers["Cookie"] = cookie_spec["name"] + "=" + substitute(case["session"], variables)
        body = None
        if "body" in case:
            headers["Content-Type"] = "application/json"
            body = json.dumps(substitute(case["body"], variables)).encode()

        status, response_headers, data = request(address, method, path, headers, body)
        assert status == expected_status, f"{name}: expected {expected_status}, received {status}"
        request_id = response_headers["X-Request-ID"]
        assert request_id and response_headers["Cache-Control"] == "no-store", name
        if "error" in case or "expect" in case:
            assert response_headers.get_content_type() == "application/json", name
            payload = json.loads(data)
            if "error" in case:
                error = payload["error"]
                assert error["code"] == case["error"] and error["requestId"] == request_id and error["message"], name
            for key, expected in substitute(case.get("expect", {}), variables).items():
                actual = payload[key]
                if key == "permissions":
                    actual, expected = sorted(actual), sorted(expected)
                assert actual == expected, f"{name}: unexpected {key}"
        if "contains" in case:
            assert case["contains"].encode() in data, name
        if status == 204:
            assert not data, name
        if "captureSession" in case or case.get("clearsSession"):
            cookies = SimpleCookie()
            for header in response_headers.get_all("Set-Cookie", []):
                cookies.load(header)
            cookie = cookies[cookie_spec["name"]]
            assert cookie["path"] == cookie_spec["path"] and cookie["httponly"] and not cookie["domain"], name
            assert cookie["samesite"].lower() == cookie_spec["sameSite"] and not cookie["secure"], name
            if "captureSession" in case:
                assert len(cookie.value) >= 26 and int(cookie["max-age"]) == cookie_spec["maxAgeSeconds"], name
                variables[case["captureSession"]] = cookie.value
            else:
                assert not cookie.value and cookie["max-age"] == "0", name


def migration_versions(db):
    return [version for version, in db.execute(
        "SELECT version_id FROM goose_db_version WHERE is_applied = 1 ORDER BY id"
    )]


def assert_schema(db, version):
    assert migration_versions(db) == list(range(version + 1)), "migration ledger differs from the fixture"
    assert db.execute("PRAGMA integrity_check").fetchall() == [("ok",)]
    assert not db.execute("PRAGMA foreign_key_check").fetchall()


def seed_legacy(path, fixture):
    # Rebuild the historical schema from shared SQL and use the portable ledger.
    with closing(sqlite3.connect(path)) as db, db:
        db.execute("PRAGMA foreign_keys = ON")
        db.execute("""CREATE TABLE goose_db_version (
            id INTEGER PRIMARY KEY AUTOINCREMENT, version_id INTEGER NOT NULL,
            is_applied INTEGER NOT NULL, tstamp TIMESTAMP DEFAULT (datetime('now'))
        )""")
        db.execute("INSERT INTO goose_db_version (version_id, is_applied) VALUES (0, 1)")
        for migration in sorted((ROOT / "database/migrations").glob("*.sql")):
            version = int(migration.name.split("_")[0])
            if version <= fixture["legacyVersion"]:
                up, _ = migration.read_text().split("-- +goose Down", 1)
                db.executescript(up)
                db.execute("INSERT INTO goose_db_version (version_id, is_applied) VALUES (?, 1)", (version,))
        db.execute(
            "INSERT INTO administrators (id, username, password_hash) VALUES (1, ?, ?)",
            (fixture["username"], fixture["passwordHash"]),
        )
        for session in fixture["sessions"]:
            digest = bytes.fromhex(session["sha256"])
            assert digest == sha256(session["token"].encode()).digest(), session["variable"]
            db.execute("INSERT INTO sessions VALUES (?, 1, unixepoch() + ?)", (digest, session["expiresInSeconds"]))
        db.execute("INSERT INTO auth_audit_events VALUES (?, ?, ?, ?, ?)", fixture["audit"])
        assert_schema(db, fixture["legacyVersion"])


def check_fresh_store(db, fixture, digest, lifetime):
    assert_schema(db, fixture["targetVersion"])
    identity = db.execute("SELECT username, password_hash, role, setup_complete, discovery_sources FROM administrators").fetchone()
    username, password_hash, role, setup, discovery = identity
    assert (username, role, setup, json.loads(discovery)) == (fixture["username"], "administrator", 1, ["processes"])
    prefix, algorithm, version, parameters, salt, derived = password_hash.split("$")
    assert (prefix, algorithm, version, parameters) == ("", "argon2id", "v=19", "m=19456,t=2,p=1")
    for value, length in ((salt, 16), (derived, 32)):
        assert "=" not in value and len(base64.b64decode(value + "=" * (-len(value) % 4), validate=True)) == length
    session = db.execute("SELECT typeof(digest), expires_at FROM sessions WHERE digest = ?", (digest,)).fetchone()
    assert session is not None, "issued session cookie does not match a SHA-256 row"
    assert session[0] == "blob" and lifetime - 30 <= session[1] - time.time() <= lifetime
    assert not db.execute("SELECT 1 FROM setup_token").fetchall()
    actions = db.execute("SELECT action, outcome, reason FROM auth_audit_events ORDER BY id").fetchall()
    assert actions == [tuple(row) for row in fixture["bootstrapAudit"]]


def check_storage(binary, directory, http, fixture, routes):
    cookie = http["cookie"]
    variables = {key: fixture[key] for key in ("username", "password")}
    variables["version"] = subprocess.check_output([binary, "version"], env=ENVIRONMENT, text=True, timeout=10).strip()
    assert variables["version"]
    for session in fixture["sessions"]:
        variables[session["variable"]] = session["token"]

    fresh, restored, legacy = (directory / name for name in ("fresh", "restored", "legacy"))
    for workspace in (fresh, restored, legacy):
        workspace.mkdir(mode=0o700)
    with running(binary, fresh) as (address, environment):
        variables["setupToken"] = subprocess.check_output(
            [binary, "setup"], env=environment, text=True, timeout=20
        ).strip()
        with closing(sqlite3.connect(fresh / "opps.sqlite3")) as source:
            digest, expires_at = source.execute("SELECT digest, expires_at FROM setup_token").fetchone()
            assert digest == sha256(variables["setupToken"].encode()).digest()
            lifetime = fixture["setupTokenLifetimeSeconds"]
            assert lifetime - 30 <= expires_at - time.time() <= lifetime
            check_http(address, http["bootstrap"], variables, cookie, routes)
            digest = sha256(variables["freshSession"].encode()).digest()
            check_fresh_store(source, fixture, digest, cookie["maxAgeSeconds"])
            with closing(sqlite3.connect(restored / "opps.sqlite3")) as backup:
                source.backup(backup)
                assert_schema(backup, fixture["targetVersion"])

    with running(binary, restored) as (address, _):
        check_http(address, http["restored"], variables, cookie, routes)
    with closing(sqlite3.connect(fresh / "opps.sqlite3")) as source:
        assert source.execute("SELECT 1 FROM sessions WHERE digest = ?", (digest,)).fetchone()
    print("Fresh SQLite state and isolated backup restore: passed.", flush=True)

    legacy_db = legacy / "opps.sqlite3"
    seed_legacy(legacy_db, fixture)
    with running(binary, legacy) as (address, _):
        check_http(address, http["legacy"], variables, cookie, routes)
    with closing(sqlite3.connect(legacy_db)) as db, db:
        assert_schema(db, fixture["targetVersion"])
        assert db.execute("SELECT * FROM auth_audit_events WHERE id = 1").fetchone() == tuple(fixture["audit"])
        assert db.execute("SELECT password_hash FROM administrators").fetchone() == (fixture["passwordHash"],)
        db.execute("UPDATE administrators SET role = 'viewer'")
    with running(binary, legacy) as (address, _):
        check_http(address, http["viewer"], variables | {"address": address}, cookie, routes)
    print("Legacy ledger upgrade, password and session vectors, and viewer permissions: passed.", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path, help="Absolute or relative path to an Opps AI executable")
    args = parser.parse_args()
    binary = args.binary.resolve()
    if not binary.is_file() or not os.access(binary, os.X_OK):
        parser.error("Provide a built executable.")
    os.umask(0o077)
    http = read_json(FIXTURES / "http.json")
    fixture = read_json(FIXTURES / "sqlite.json")
    routes = read_json(ROOT / "contracts/openapi.yaml")["paths"]
    with tempfile.TemporaryDirectory(prefix="opps-runtime-compat-") as directory:
        workspace = Path(directory)
        config_dir = workspace / "config"
        config_dir.mkdir()
        check_config(binary, config_dir)
        check_storage(binary, workspace, http, fixture, routes)


if __name__ == "__main__":
    main()
