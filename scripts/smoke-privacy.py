"""Start a Privacy host without any sidecar or cache and check the offline core.

Obtain the expected digest from `embed-mihomo.go verify <os> <arch> <host>`.
The smoke test uses loopback only and does not configure subscriptions or TUN.
"""

import argparse
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlencode


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def request(port, method, path, *, headers=None, body=None):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=15)
    try:
        conn.request(method, path, body, headers or {})
        reply = conn.getresponse()
        return reply.status, reply.getheaders(), reply.read()
    finally:
        conn.close()


def wait_for_port(proc, log_path):
    deadline = time.monotonic() + 20
    while time.monotonic() < deadline:
        match = re.search(r"\(listening on 127\.0\.0\.1:(\d+)\)", log_path.read_text(encoding="utf-8", errors="replace"))
        if match:
            return int(match.group(1))
        if proc.poll() is not None:
            break
        time.sleep(0.1)
    raise RuntimeError("main process did not announce a loopback listener")


def check_server(proc, log_path, state, core_name, expected_sha):
    port = wait_for_port(proc, log_path)
    require(1 <= port <= 65535, "invalid actual port")
    origin = f"http://127.0.0.1:{port}"
    status, _, _ = request(port, "GET", "/api/version")
    require(status == 401, f"protected endpoint accepted a request without a session: {status}")
    status, headers, icon = request(port, "GET", "/mark.png")
    content_type = dict((k.lower(), v) for k, v in headers).get("content-type")
    require(status == 200 and content_type == "image/png" and icon.startswith(b"\x89PNG\r\n\x1a\n"), "missing package icon")

    status, headers, _ = request(port, "POST", "/login", headers={
        "Origin": origin, "Content-Type": "application/x-www-form-urlencoded",
    }, body=urlencode({"password": "smoke-test-password-only"}))
    cookies = [v.split(";", 1)[0] for k, v in headers if k.lower() == "set-cookie"]
    require(status == 303 and len(cookies) == 1, f"login failed: {status}")
    auth = {"Origin": origin, "Cookie": cookies[0]}

    status, _, body = request(port, "GET", "/api/version", headers=auth)
    expected_version = (Path(__file__).resolve().parents[1] / "PRIVACY_VERSION").read_text(encoding="utf-8").strip()
    info = json.loads(body)
    require(status == 200 and info.get("appName") == "Proxy Box Privacy" and info.get("version") == expected_version
            and info.get("privacyMode") is True and info.get("embeddedCore") is True, "package identity/version mismatch")
    status, _, body = request(port, "GET", "/api/snapshot", headers=auth)
    cfg = json.loads(body).get("appConfig", {})
    require(status == 200 and cfg.get("backgroundNetwork") == {"subscriptionRefresh": False, "geoDownload": False, "healthChecks": False},
            "fresh Privacy profile grants background network access")

    # The real startup path must use the embedded bytes, not a package file or
    # pre-existing profile. Restart once and verify the cached inode survives.
    require(not list(state.rglob(core_name)), "the isolated profile already contains a core")
    core = start_and_stop_core(port, auth, state, core_name, expected_sha)
    before = core.stat()
    reused = start_and_stop_core(port, auth, state, core_name, expected_sha)
    after = reused.stat()
    require(core == reused and os.path.samestat(before, after) and before.st_mtime_ns == after.st_mtime_ns
            and before.st_mode == after.st_mode, "starting again replaced the verified core or changed its metadata")


def start_and_stop_core(port, auth, state, core_name, expected_sha):
    try:
        status, _, body = request(port, "POST", "/api/core/start", headers=auth)
        info = json.loads(body)
        require(status == 200 and info.get("running") and info.get("pid", 0) > 0 and info.get("version")
                and not info.get("systemProxyActive"),
                 f"core did not start in isolated server mode: {status} {info}")
        configs = list(state.rglob("config.yaml"))
        require(len(configs) == 1, "expected one config in the disposable state directory")
        core = configs[0].with_name(core_name)
        require(list(state.rglob(core_name)) == [core] and core.is_file() and not core.is_symlink(),
                "expected a regular mihomo executable next to the generated core config")
        require(digest(core) == expected_sha, "extracted core does not match the official target SHA256")
        config = configs[0].read_text(encoding="utf-8")
        for setting in ("allow-lan: false", "log-level: silent", "geo-auto-update: false"):
            require(setting in config, f"missing generated privacy setting: {setting}")
        require("type: url-test" not in config, "found a built-in periodic URL probe")
        status, _, _ = request(port, "POST", "/api/diagnostics", headers={**auth, "Content-Type": "application/json"},
                               body=json.dumps({"channel": "daily"}))
        require(status == 403, "background diagnostics accepted without authorization")
        require(not list(state.rglob("mihomo.log")), "found a core log in the privacy profile")
    finally:
        stopped_status, _, _ = request(port, "POST", "/api/core/stop", headers=auth)
    status, _, body = request(port, "GET", "/api/core/status", headers=auth)
    require(stopped_status == 200 and status == 200 and not json.loads(body).get("running"), "core did not stop")
    return core


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("host", type=Path)
    parser.add_argument("expected_sha256")
    args = parser.parse_args()
    host = args.host.resolve(strict=True)
    expected_sha = args.expected_sha256.lower()
    require(host.is_file(), "host must be a regular package file")
    require(re.fullmatch(r"[0-9a-f]{64}", expected_sha), "expected the pinned core SHA256, not a core path")
    core_name = "mihomo.exe" if os.name == "nt" else "mihomo"
    core_dirs = {host.parent}
    if host.parent.name == "MacOS":
        core_dirs.add(host.parent.parent / "Resources")
    for directory in core_dirs:
        candidate = directory / core_name
        require(not candidate.exists() and not candidate.is_symlink(), f"found a packaged sidecar: {candidate}")

    # macOS limits sun_path to 104 bytes. The runner's per-user TMPDIR is
    # already long, and the privacy socket lives below the state directory,
    # so keep the disposable profile under the short /tmp path on macOS.
    temp_parent = "/tmp" if sys.platform == "darwin" else None
    with tempfile.TemporaryDirectory(prefix="proxybox-privacy-smoke-", dir=temp_parent) as temp:
        state = Path(temp)
        (state / "home").mkdir()
        (state / "tmp").mkdir()
        env = os.environ | {
            "HOME": str(state / "home"), "USERPROFILE": str(state / "home"),
            "LOCALAPPDATA": str(state / "local"), "APPDATA": str(state / "roaming"),
            "TMP": str(state / "tmp"), "TEMP": str(state / "tmp"), "TMPDIR": str(state / "tmp"),
            "XDG_CONFIG_HOME": str(state / "config"),
            "XDG_DATA_HOME": str(state / "data"), "XDG_CACHE_HOME": str(state / "cache"),
            "XDG_RUNTIME_DIR": str(state / "run"), "PROXYBOX_PRIVACY_HOME": str(state / "privacy"),
        }
        # Do not use the runner's proxy configuration or package mirror.
        env = {k: v for k, v in env.items() if k.lower() not in {"http_proxy", "https_proxy", "all_proxy", "proxybox_mirror"}}
        secret = state / "password"
        secret.write_text("smoke-test-password-only\n", encoding="utf-8")
        secret.chmod(0o600)
        log = state / "host-output"
        with log.open("wb") as output:
            proc = subprocess.Popen([str(host), "--server", "--password-file", str(secret)],
                                    cwd=state / "home", env=env, stdout=output, stderr=output)
            try:
                check_server(proc, log, state, core_name, expected_sha)
            except Exception as e:
                raise RuntimeError(f"{e}\nHost output:\n{log.read_text(encoding='utf-8', errors='replace')}") from e
            finally:
                if proc.poll() is None:
                    proc.terminate()
                try:
                    proc.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait(timeout=5)
    print(f"Privacy package smoke test passed: login, offline extraction and startup, shutdown, unchanged verified cache ({expected_sha})")


if __name__ == "__main__":
    main()
