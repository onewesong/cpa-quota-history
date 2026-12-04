import json
import os
from pathlib import Path
import shutil
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time
from contextlib import closing
from urllib.error import HTTPError
from urllib.request import ProxyHandler, Request, build_opener


def wait_for(probe, message, seconds=20):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        try:
            if probe():
                return
        except OSError:
            pass
        time.sleep(0.2)
    raise RuntimeError(message)


def smoke(cpa, plugin, directory):
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        port = s.getsockname()[1]

    plugins = directory / "plugins"
    auth_dir = directory / "auth"
    plugins.mkdir()
    auth_dir.mkdir()
    library = {"linux": ".so", "darwin": ".dylib", "win32": ".dll"}[sys.platform]
    shutil.copyfile(plugin, plugins / ("cpa-quota-history" + library))
    db = directory / "history.sqlite3"
    cfg = directory / "cpa.yaml"
    key = "synthetic-smoke-only-do-not-use"
    cfg.write_text(f"""config-version: 8
server:
  host: "127.0.0.1"
  port: {port}
management:
  allow-remote: false
  secret-key: "{key}"
  disable-control-panel: true
oauth:
  auth-dir: {json.dumps(auth_dir.as_posix())}
plugins:
  enabled: true
  dir: {json.dumps(plugins.as_posix())}
  configs:
    cpa-quota-history:
      enabled: true
""", encoding="utf-8")

    base = f"http://127.0.0.1:{port}"
    resource = base + "/v0/resource/plugins/cpa-quota-history"
    api = base + "/v0/management/cpa-quota-history"
    opener = build_opener(ProxyHandler({}))

    def request(url, status=200, method="GET", authenticated=True):
        headers = {"Authorization": "Bearer " + key} if authenticated else {}
        req = Request(url, method=method, headers=headers)
        try:
            with opener.open(req, timeout=2) as response:
                assert response.status == status, (url, response.status, status)
                return response.read()
        except HTTPError as exc:
            if exc.code != status:
                raise
            return b""

    env = dict(os.environ, CPA_QUOTA_LOCAL_URL=base, CPA_QUOTA_MANAGEMENT_KEY=key,
               CPA_QUOTA_HISTORY_DB=str(db))
    env.pop("MANAGEMENT_PASSWORD", None)
    if sys.platform == "win32":
        # Make sure the released DLL loads without the build toolchain on PATH.
        system_root = Path(os.environ["SystemRoot"])
        env["PATH"] = os.pathsep.join([str(system_root / "System32"), str(system_root)])

    log = directory / "cpa.log"
    try:
        with log.open("wb") as output:
            server = subprocess.Popen(
                [str(cpa), "--local-model", "-config", str(cfg)],
                cwd=directory, env=env, stdout=output, stderr=subprocess.STDOUT,
            )
            try:
                def dashboard_ready():
                    if server.poll() is not None:
                        raise RuntimeError("CLIProxyAPI exited before loading the plugin")
                    return "CPA 额度历史".encode() in request(resource + "/dashboard", authenticated=False)

                wait_for(dashboard_ready, "CLIProxyAPI did not serve the plugin dashboard")
                request(api + "/status", 401, authenticated=False)
                request(api + "/refresh", 401, "POST", authenticated=False)
                request(resource + "/history", 404, authenticated=False)
                request(api + "/history?id=invalid&days=7", 400)
                status = json.loads(request(api + "/status"))
                assert status["accounts"] == [] and status["interval"] == 300
                target = json.loads(request(api + "/refresh", 202, "POST"))["target_run"]

                def collected():
                    status = json.loads(request(api + "/status"))
                    return status["completed_runs"] >= target and status["accounts"] == [] and not status.get("error")

                wait_for(collected, "the requested collection run did not finish")
                account_id = "abcdef012345abcdef012345"
                now = int(time.time())
                point = dict(key="weekly", label="常规额度 · 7 天", used=42, reset=now + 5000,
                             seconds=604800, at=now, allowed=True, reached=False)
                account = dict(id=account_id, auth_index="test-credential", provider="codex",
                               label="Codex · abcdef01", plan="pro", checked=now, success=now,
                               issue="", current=[point])
                with closing(sqlite3.connect(db)) as conn, conn:
                    conn.execute("insert into accounts values(?,?)", (account_id, json.dumps(account)))
                    conn.execute("insert into points values(?,?,?,?)", (account_id, "weekly", now, json.dumps(point)))
                history = json.loads(request(f"{api}/history?id={account_id}&days=7"))
                assert len(history) == 1 and history[0]["used"] == 42
                browser = os.environ.get("CPA_QUOTA_SMOKE_BROWSER")
                if browser:
                    subprocess.run(["node", browser, resource + "/dashboard", key], check=True)
            finally:
                if server.poll() is None:
                    server.terminate()
                try:
                    server.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    server.kill()
                    server.wait()
    except Exception:
        if log.exists():
            print(log.read_text(encoding="utf-8", errors="replace"), file=sys.stderr)
        raise
    print("PASS: native CPA loader, protected data and refresh, immediate collection, and quota history.")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: smoke.py /path/to/CPA /path/to/plugin")
    with tempfile.TemporaryDirectory() as directory:
        smoke(Path(sys.argv[1]).resolve(strict=True), Path(sys.argv[2]).resolve(strict=True), Path(directory))
