"""Run only on disposable GitHub-hosted machines, from apps/backend."""
import getpass
import hashlib
import http.cookiejar
import json
import os
from pathlib import Path
import re
import secrets
import socket
import sqlite3
import subprocess
import sys
import tempfile
import time
import urllib.request
from contextlib import contextmanager

WINDOWS = sys.platform == "win32"
LINUX = sys.platform == "linux"
MAC = sys.platform == "darwin"
SUDO = [] if WINDOWS else ["sudo", "-n"]
HERE = Path(__file__).resolve().parent


def run(*args):
    return subprocess.check_output(args, text=True, timeout=120).strip()


def wait_for(label, probe, seconds=60):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        try:
            value = probe()
            if value:
                return value
        except (OSError, subprocess.CalledProcessError):
            pass
        time.sleep(0.5)
    raise TimeoutError(label)


def service_pid():
    if WINDOWS:
        return int(run("pwsh", "-NoProfile", "-Command",
                       "(Get-CimInstance Win32_Service -Filter \"Name='Cohesion'\").ProcessId"))
    if LINUX:
        return int(run("systemctl", "show", "cohesion.service", "-p", "MainPID", "--value"))
    status = run(*SUDO, "launchctl", "print", "system/kr.taeu.cohesion")
    match = re.search(r"(?m)^\s*pid = (\d+)$", status)
    return int(match[1]) if match else 0


class Fixture:
    def __init__(self, root):
        self.root = root
        self.exe = root / ("cohesion.exe" if WINDOWS else "cohesion")
        self.state = root / "state"
        self.config = self.state / "config/config.prod.yaml"
        self.config.parent.mkdir(parents=True)
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        self.origin = f"http://127.0.0.1:{port}"
        config = Path("config/config.prod.yaml").read_text()
        self.config.write_text(config.replace('port: "3000"', f'port: "{port}"'))
        self.config_hash = digest(self.config)
        self.login = dict(username="fixture", password=secrets.token_hex(24))
        self.client = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                                   urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

    def api(self, endpoint, data=None, raw=False):
        request = urllib.request.Request(self.origin + "/api/" + endpoint,
                                         None if data is None else json.dumps(data).encode(),
                                         {"Content-Type": "application/json", "Origin": self.origin})
        with self.client.open(request, timeout=5) as response:
            if endpoint == "system/service/restart":
                assert response.status == 202
            body = response.read()
            return body if raw else json.loads(body)

    def service(self, *args):
        return json.loads(run(*SUDO, self.exe, "service", *args))

    def ready(self, previous=0):
        def probe():
            pid = service_pid()
            if pid and pid != previous and self.api("health")["status"] == "ok":
                return pid
        return wait_for("new healthy service process", probe)

    def seed(self, share):
        self.api("setup/admin", dict(self.login, nickname="Fixture"))
        self.api("auth/login", self.login)
        self.marker = secrets.token_bytes(65536)
        (share / "marker.bin").write_bytes(self.marker)
        space = self.api("spaces", dict(space_name="Recovery", space_path=str(share)))
        self.connection = f"library/connection?id={space['id']}"
        self.download = f"spaces/{space['id']}/files/download?path=marker.bin"
        self.verify()

    def verify(self):
        self.api("auth/login", self.login)
        assert self.api(self.download, raw=True) == self.marker, "share content changed"
        assert digest(self.config) == self.config_hash, "configuration changed"
        assert self.api("system/version")["version"] == "1.0.0"
        print("PASS existing account, version, configuration and shared bytes")


def digest(path):
    return hashlib.sha256(path.read_bytes()).digest()


@contextmanager
def restart_policy(probe_only=False):
    samples = HERE.parents[1] / "docs/polkit"
    policy = Path("/usr/share/polkit-1/actions/kr.taeu.cohesion.policy")
    rule = Path("/etc/polkit-1/rules.d") / ("49-cohesion-" + secrets.token_hex(8) + ".rules")
    assert not policy.exists() and not policy.is_symlink()
    template = (samples / "49-cohesion.rules").read_text()
    grants = template.replace('"REPLACE_WITH_SERVICE_USER"', json.dumps(getpass.getuser()))

    def set_rule(data):
        subprocess.run([*SUDO, "tee", rule], input=data, text=True,
                       stdout=subprocess.DEVNULL, check=True)

    try:
        run(*SUDO, "install", "-m", "0644", samples / policy.name, policy)
        # First grant the UI probe alone. systemd must still reject execution.
        if probe_only:
            set_rule("""polkit.addRule(function(action, subject) {
                if (subject.user === %s && action.id === "kr.taeu.cohesion.restart")
                    return polkit.Result.YES;
            });""" % json.dumps(getpass.getuser()))
        else:
            set_rule(grants)
        yield
    finally:
        run(*SUDO, "rm", "-f", rule, policy)


def linux_restart(f, pid):
    def capabilities():
        return f.api("system/service")["capabilities"]

    def rejected(status):
        try:
            f.api("system/service/restart", {})
        except urllib.error.HTTPError as error:
            assert error.code == status
        else:
            raise AssertionError("unexpected restart permission")
        assert service_pid() == pid
        print("PASS restart rejected", status, "PID unchanged")

    assert "restart" not in capabilities()
    rejected(409)
    with restart_policy(probe_only=True):
        wait_for("restart-only permission", lambda: capabilities() == ["restart"], 15)
        rejected(503)
    wait_for("probe revoked", lambda: "restart" not in capabilities(), 15)
    with restart_policy():
        wait_for("restart rule loaded", lambda: capabilities() == ["restart"], 15)
        f.api("system/service/restart", {})
        pid = f.ready(pid)
        print("PASS restart accepted 202", pid)
    wait_for("permission revoked", lambda: "restart" not in capabilities(), 15)
    rejected(409)
    f.verify()
    print("PASS systemd restart denied, allowed and revoked")


def check_volume(f, share):
    command = ["pwsh", "-NoProfile", "-File", HERE / "volume.ps1", f.root / "share.vhdx"]
    letter = share.drive[0]

    def refresh(offline):
        f.api(f.connection, {"retry": True})
        wait_for("volume offline=" + str(offline),
                 lambda: f.api("library/processing")["spaces"][0]["offline"] == offline)

    run(*command, "-Detach", letter)
    try:
        assert not share.exists()
        refresh(True)
    finally:
        run(*command, "-Restore", letter)
    refresh(False)
    f.verify()
    print("PASS NTFS drive removal and reconnection")


def rollback(f, pid):
    updater = f.root / "updater.exe"
    replacement = f.root / "replacement.exe"
    args = f.root / "args.json"
    args.write_text("[]")
    original = digest(f.exe)
    run("go", "build", "-o", updater, "./cmd/updater")
    build(replacement, "1.1.0")
    f.service("stop")
    status = f.root / "update-status.json"
    env = dict(os.environ, COHESION_SERVICE_MANAGER="scm", COHESION_STATE_ROOT=str(f.state),
               COHESION_SYSTEM_STATUS_PATH=str(status))
    # A healthy candidate with the wrong version must still roll back.
    with subprocess.Popen([updater, "--pid", str(pid), "--target", f.exe,
                           "--replacement", replacement, "--workdir", f.root, "--args-file", args,
                           "--health-url", f.origin + "/api/health", "--version-url",
                           f.origin + "/api/system/version", "--target-version", "1.2.0",
                           "--launch-mode", "background"], env=env) as update:
        wait_for("candidate started", lambda: f.api("system/version")["version"] == "1.1.0", 40)
        assert update.wait(timeout=120) == 1
    result = json.loads(status.read_text(encoding="utf-8"))["status"]
    assert result["state"] == "failed" and result["runtimeState"] == "healthy"
    assert digest(f.exe) == original
    f.ready(pid)
    f.verify()
    print("PASS SCM restore after version mismatch")


def build(exe, version):
    run("go", "build", "-ldflags", f"-X main.goEnv=production -X main.appVersion={version}",
        "-o", exe, ".")


@contextmanager
def shared_folder(root):
    if not WINDOWS:
        share = root / "share"
        share.mkdir()
        yield share
        return
    image = root / "share.vhdx"
    try:
        letter = run("pwsh", "-NoProfile", "-File", HERE / "volume.ps1", image)
        assert re.fullmatch("[A-Z]", letter)
        share = Path(letter + ":/CohesionFixture")
        share.mkdir()
        yield share
    finally:
        if image.exists():
            run("pwsh", "-NoProfile", "-File", HERE / "volume.ps1", image, "-Remove")


def exercise(f, share):
    build(f.exe, "1.0.0")
    assert f.service("status")["registration"] == "absent", "existing service"
    user = [] if WINDOWS else ["--user", getpass.getuser()]
    if MAC:
        print("macOS account groups", len(run("id", "-G").split()))
        original_mode = f.state.stat().st_mode & 0o777
        f.state.chmod(0o500)
        try:
            subprocess.run([*SUDO, f.exe, "service", "install", "--state-root", f.state, *user],
                           stderr=subprocess.PIPE, text=True, check=True, timeout=120)
        except subprocess.CalledProcessError as error:
            assert f"access to {f.state}: exit status 1" in error.stderr, error.stderr
            assert f.service("status")["registration"] == "absent"
        else:
            f.service("uninstall")
            raise AssertionError("read-only state was accepted")
        finally:
            f.state.chmod(original_mode)
        f.service("install", "--state-root", f.state, *user)
        try:
            assert f.service("status")["registration"] == "registered"
        finally:
            f.service("uninstall")
        print("PASS macOS service account access checks")
        # Exercise the full lifecycle separately with a non-login account.
        user = ["--user", "_www"]
        f.root.chmod(0o755)
    try:
        if MAC:
            run(*SUDO, "chown", "_www", f.state)
        service_lifecycle(f, share, user)
    finally:
        if MAC:
            run(*SUDO, "chown", "-R", getpass.getuser(), f.state)
    db = f.state / "data/cohesion.db"
    with sqlite3.connect(db.as_uri() + "?mode=ro", uri=True) as connection:
        assert connection.execute("PRAGMA integrity_check").fetchone() == ("ok",)
    connection.close()
    print("PASS uninstall and database integrity")


def service_lifecycle(f, share, user):
    f.service("install", "--state-root", f.state, *user)
    try:
        if WINDOWS:
            logs = f.root / "logs"
            logs.mkdir()
            for folder, access in [(f.root, "RX"), (logs, "M"), (f.state, "M"), (share.parent, "RX"), (share, "RX")]:
                run("icacls", folder, "/grant", f"NT SERVICE\\Cohesion:(OI)(CI)({access})")
        assert f.service("enable")["autoStart"] == "boot"
        f.service("start")
        pid = f.ready()
        assert f.service("status")["recovery"] == "on-failure"
        f.seed(share)
        if WINDOWS:
            check_volume(f, share)
        assert service_pid() == pid and pid > 1
        if WINDOWS:
            run("taskkill", "/F", "/PID", str(pid))
        else:
            run(*SUDO, "kill", "-KILL", str(pid))
        current = f.ready(pid)
        print("PASS automatic restart", pid, "->", current)
        f.verify()
        if LINUX:
            linux_restart(f, current)
        if WINDOWS:
            rollback(f, current)
        f.service("stop")
        assert f.service("disable")["autoStart"] == "disabled"
    finally:
        f.service("uninstall")
    assert f.service("status")["registration"] == "absent"


if __name__ == "__main__":
    if os.environ.get("RUNNER_ENVIRONMENT") != "github-hosted" or not __debug__:
        sys.exit("Requires a disposable GitHub-hosted runner and Python assertions")
    # SQLite opens parent directories too. SCM cannot traverse a desktop user's AppData.
    parent = os.environ["ProgramData"] if WINDOWS else ("/private/tmp" if MAC else None)
    with tempfile.TemporaryDirectory(prefix="cohesion-recovery-", dir=parent) as directory:
        root = Path(directory).resolve()
        with shared_folder(root) as share:
            exercise(Fixture(root), share)
