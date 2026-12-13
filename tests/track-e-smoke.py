#!/usr/bin/python3
"""Track E service failure checks and a deterministic Codex protocol fixture."""

import getpass
import json
import os
from pathlib import Path
import secrets
import shutil
import sqlite3
import subprocess
import sys
import time
import urllib.error
import urllib.request


def protocol_fixture():
    def send(**message):
        print(json.dumps(message), flush=True)

    def event(method, **params):
        send(method=method, params=params)

    next_thread = 0
    next_turn = 0
    after_tool = None
    thread = ""
    turn = ""
    for line in sys.stdin:
        call = json.loads(line)
        method, ident, params = call.get("method"), call.get("id"), call.get("params") or {}
        if method == "initialize":
            send(id=ident, result={"userAgent": "track-e-test"})
        elif method == "account/login/start":
            assert params["type"] == "apiKey"
            send(id=ident, result={"type": "apiKey"})
        elif method == "account/read":
            send(id=ident, result={"account": {"type": "apiKey"}})
        elif method == "thread/start":
            assert params["approvalPolicy"] == "never" and params["ephemeral"]
            assert params["dynamicTools"][0]["name"] == "server_summary"
            next_thread += 1
            send(id=ident, result={"thread": {"id": f"thread-{next_thread}"}})
        elif method == "turn/start":
            assert params["permissions"] == "oppsai_diagnostics"
            next_turn += 1
            thread, turn = params["threadId"], f"turn-{next_turn}"
            event("turn/started", threadId=thread, turn={"id": turn, "status": "inProgress"})
            send(id=ident, result={"turn": {"id": turn}})
            prompt = params["input"][0]["text"]
            if "outputSchema" in params:
                unit = params["outputSchema"]["properties"]["unit"]["enum"][0]
                text = json.dumps({"unit": unit, "action": "restart", "diagnosis": "Fixture saw an exit failure."})
                event("item/completed", threadId=thread, turnId=turn, item={"type": "agentMessage", "text": text})
                event("turn/completed", threadId=thread, turn={"id": turn, "status": "completed"})
            elif prompt != "wait to be cancelled":
                send(id="deny-shell", method="item/commandExecution/requestApproval", params={})
                after_tool = prompt
        elif ident == "deny-shell":
            assert call["result"]["decision"] == "decline"
            send(id="metrics", method="item/tool/call",
                 params={"threadId": thread, "turnId": turn, "tool": "server_summary", "arguments": {}})
        elif ident == "metrics":
            assert call["result"]["success"]
            assert "CPU" in json.loads(call["result"]["contentItems"][0]["text"])
            event("item/agentMessage/delta", threadId=thread, turnId=turn, delta=after_tool)
            event("turn/completed", threadId=thread, turn={"id": turn, "status": "completed"})
        elif method == "turn/interrupt":
            assert params == {"threadId": thread, "turnId": turn}
            send(id=ident, result={})
            event("turn/completed", threadId=thread, turn={"id": turn, "status": "interrupted"})
        elif method == "thread/unsubscribe":
            send(id=ident, result={"status": "unsubscribed"})


if sys.argv[1:2] == ["app-server"]:
    protocol_fixture()
    sys.exit(0)


# Reuse the signed-install setup and authenticated HTTP helper.
import importlib.util

spec = importlib.util.spec_from_file_location("linux_smoke", Path(__file__).with_name("linux-smoke.py"))
linux = importlib.util.module_from_spec(spec)
spec.loader.exec_module(linux)

require = linux.require
request = linux.request
config_path = Path("/etc/oppsai/config.json")
allowlist = Path("/etc/oppsai/managed-units")
state = Path("/run/track-e-acceptance")
manual, auto, failed = ("track-e-manual.service", "track-e-auto.service", "track-e-failed.service")
units = (manual, auto, failed)
dummy_key = "sk-oppsai-deliberately-invalid-acceptance-test"


def systemctl(*args, check=True):
    return subprocess.run(["systemctl", *args], check=check, timeout=25)


def fetch(path, auth, method="GET", payload=None, expect=200):
    return json.loads(request("/api" + path, method, payload, auth, expect)[1])


def wait_for(check, timeout=60):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            answer = check()
        except urllib.error.URLError:
            answer = None
        if answer:
            return answer
        time.sleep(1)
    raise RuntimeError("Timed out waiting for the expected state")


def event_stream(auth, prompt, thread=None):
    payload = {"prompt": prompt}
    if thread:
        payload["threadId"] = thread
    req = urllib.request.Request(linux.ORIGIN + "/api/ai/turn", json.dumps(payload).encode(),
                                 {**auth, "Origin": linux.ORIGIN, "Content-Type": "application/json"})
    return urllib.request.build_opener(urllib.request.ProxyHandler({})).open(req, timeout=90)


def model_turn(auth, prompt, thread=None):
    with event_stream(auth, prompt, thread) as response:
        return [json.loads(line) for line in response]


def select_provider(cfg, binary):
    cfg["codexBinary"] = str(binary)
    config_path.write_text(json.dumps(cfg))
    systemctl("restart", "oppsai.service")
    wait_for(lambda: request("/healthz"))


def main():
    require(len(sys.argv) in (3, 4), "Usage: track-e-smoke.py FIXTURE REAL_CODEX [--live-key]")
    require(len(sys.argv) == 3 or sys.argv[3] == "--live-key", "Unknown argument")
    require(os.getenv("OPPSAI_DISPOSABLE_TEST") == "1" and os.geteuid() == 0
            and Path("/run/systemd/system").is_dir(), "Requires an explicitly disposable systemd host")
    require(not Path("/usr/local/lib/oppsai").exists(), "Expected a fresh host")
    fixture, codex = (Path(arg).resolve(strict=True) for arg in sys.argv[1:3])
    live_key = getpass.getpass("Test OpenAI API key: ") if len(sys.argv) == 4 else None
    password = secrets.token_urlsafe(32).encode()
    linux.install_interactive(fixture / "payload/install.sh", {**os.environ, "OPPSAI_RELEASE_DIR": str(fixture)}, password)
    original_cfg, original_allowlist = config_path.read_bytes(), allowlist.read_bytes()
    fixture_binary = Path("/usr/local/lib/track-e-app-server-fixture")
    real_binary = Path("/usr/local/lib/track-e-codex")
    try:
        shutil.copyfile(__file__, fixture_binary)
        fixture_binary.chmod(0o755)
        shutil.copyfile(codex, real_binary)
        real_binary.chmod(0o755)
        state.mkdir(mode=0o755)
        for unit in units:
            (Path("/etc/systemd/system") / unit).write_text(
                "[Unit]\nDescription=Track E disposable service fixture\n"
                "[Service]\nType=exec\nUser=nobody\n"
                f"ExecStart=/bin/sh -c 'test -e {state / unit} && exec /bin/sleep 180'\n"
            )
        allowlist.write_bytes(original_allowlist + ("\n".join(units) + "\n").encode())
        systemctl("daemon-reload")
        systemctl("restart", "oppsai-agent.service")
        cfg = json.loads(original_cfg)
        cfg["autoRestartUnits"] = [auto, failed]
        select_provider(cfg, real_binary)
        headers, body = request("/api/login", "POST", {"username": linux.USERNAME, "password": password.decode()})
        auth = {"Cookie": headers["Set-Cookie"].split(";", 1)[0], "X-CSRF-Token": json.loads(body)["csrf"]}
        request("/api/ai/status", expect=401)
        status = fetch("/ai/status", auth)
        require(status["available"] and not status["connected"] and not status["personalAccountAvailable"],
                "Unexpected initial Codex state")
        request("/api/ai/connect", "POST", {"apiKey": dummy_key}, auth, expect=204)
        status = fetch("/ai/status", auth)
        require(status["connected"] and not status["inferenceVerified"], "Credential load was reported as verified")
        invalid = model_turn(auth, "Reply READY.")
        require(invalid[-1]["type"] == "error" and "rejected the API key" in invalid[-1]["message"],
                f"The real App Server did not report upstream API-key rejection: {invalid[-1]}")
        require(not fetch("/ai/status", auth)["connected"], "Rejected key left the connection active")
        print("Real App Server initialized, loaded the test key, and disconnected after upstream HTTP 401.", flush=True)
        if live_key:
            request("/api/ai/connect", "POST", {"apiKey": live_key}, auth, expect=204)
            live = model_turn(auth, "Call server_summary once, then reply READY.")
            require(live[-1]["type"] == "done" and any(item["type"] == "tool" for item in live)
                    and any(item["type"] == "delta" for item in live), "Live inference or typed tool did not complete")
            require(fetch("/ai/status", auth)["inferenceVerified"], "Live inference did not verify the credential")
            request("/api/ai/disconnect", "POST", headers=auth, expect=204)
            print("Live API-key inference, streaming, and typed diagnostics completed.", flush=True)

        select_provider(cfg, fixture_binary)
        request("/api/ai/connect", "POST", {"apiKey": dummy_key}, auth, expect=204)
        events = model_turn(auth, "summary")
        require([item["type"] for item in events] == ["thread", "tool", "delta", "done"], "Incorrect streamed events")
        thread = events[0]["threadId"]
        with event_stream(auth, "wait to be cancelled", thread) as reply:
            require(json.loads(reply.readline())["threadId"] == thread, "Thread was not retained")
            time.sleep(0.25)
            request("/api/ai/cancel", "POST", headers=auth, expect=204)
            require(json.loads(reply.readline())["message"] == "Assistant turn cancelled.", "Turn was not interrupted")
        require(model_turn(auth, "after cancellation", thread)[-1]["type"] == "done", "Cancelled thread could not continue")
        print("Fixture verified streaming, session reuse, tool dispatch, shell denial, cancellation and subsequent turns.", flush=True)

        for unit in units:
            systemctl("start", unit, check=False)
            wait_for(lambda: systemctl("is-failed", "--quiet", unit, check=False).returncode == 0, timeout=10)
        (state / auto).touch()
        incident = wait_for(lambda: next((item for item in fetch("/incidents", auth)
                                          if item.get("service") == manual and item["status"] == "active"), None))
        path = f"/incidents/{incident['id']}/recovery"
        plan = fetch(path, auth, "POST", {"diagnose": True})
        require(plan["service"] == manual and plan["action"] == "restart"
                and plan["diagnosis"] == "Fixture saw an exit failure.", "Structured plan did not retain binding")
        systemctl("is-failed", "--quiet", manual)
        (state / manual).touch()
        approval = f"{path}/{plan['id']}/approve"
        result = fetch(approval, auth, "POST", {"confirmed": True})
        require(result["status"] == "verified" and result["service"] == manual, "Manual restart was not verified")
        fetch(approval, auth, "POST", {"confirmed": True}, expect=409)

        def outcomes():
            auto_outcomes = [row for row in fetch("/audit", auth) if row["action"] == "recovery.auto_restart"]
            return auto_outcomes if len(auto_outcomes) >= 4 else None
        rows = wait_for(outcomes)
        for unit, wanted in [(auto, ("verified",)), (failed, ("unverified", "restart_unconfirmed"))]:
            outcomes_for_unit = [row["outcome"] for row in rows if row["target"].endswith(" " + unit)]
            require(len(outcomes_for_unit) == 2 and outcomes_for_unit[0] in wanted
                    and outcomes_for_unit[1] == "policy_approved", "Unexpected automatic recovery outcome")
        wait_for(lambda: any(item["id"] == incident["id"] and item["status"] == "resolved"
                             for item in fetch("/incidents", auth)))
        systemctl("restart", "oppsai.service")
        wait_for(lambda: request("/healthz"))
        time.sleep(32)
        items = [i for i in fetch("/incidents", auth) if i.get("service") == failed and i["status"] == "active"]
        require(len(items) == 1 and items[0]["lastSeen"] != items[0]["firstSeen"], "Service failure was not deduplicated")
        with sqlite3.connect("file:/var/lib/oppsai/oppsai.db?mode=ro", uri=True) as db:
            attempts = dict(db.execute("SELECT unit, COUNT(*) FROM auto_restart_attempts GROUP BY unit"))
        require(attempts == {auto: 1, failed: 1} and len(wait_for(outcomes)) == 4,
                "A restart was repeated after the daemon restarted")
        print("Verified manual and automatic recovery, failed verification, incident deduplication and durable replay limits.", flush=True)
    finally:
        systemctl("stop", *units, check=False)
        for unit in units:
            (Path("/etc/systemd/system") / unit).unlink(missing_ok=True)
        shutil.rmtree(state, ignore_errors=True)
        config_path.write_bytes(original_cfg)
        allowlist.write_bytes(original_allowlist)
        fixture_binary.unlink(missing_ok=True)
        real_binary.unlink(missing_ok=True)
        systemctl("daemon-reload")
        subprocess.run(["/usr/local/bin/oppsai", "uninstall", "--yes"], check=True, timeout=60)


if __name__ == "__main__":
    main()
