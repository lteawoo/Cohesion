"""Opt-in browser and protocol transfer soak on a disposable Cohesion instance."""

import base64
import concurrent.futures
import contextlib
import datetime
import ftplib
import hashlib
import http.client
import http.cookiejar
import json
import os
import platform
import re
import secrets
import select
import shutil
import socket
import sqlite3
import subprocess
import threading
import time
import urllib.request
from pathlib import Path

HERE = Path(__file__).resolve().parent
HOST = "127.0.0.1"
SPACE = "TransferSoak"
CHANNELS = ("browser", "ftp", "sftp", "webdav")
MIB = 1 << 20
GIB = 1 << 30
TIMEOUT = 180
TABLES = ("upload_quota_reservations", "upload_staging_files")
START = time.monotonic()
LOG_LOCK = threading.Lock()


def record(event, **values):
    with LOG_LOCK:
        print(json.dumps({
            "time": datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="milliseconds"),
            "elapsedSeconds": round(time.monotonic() - START, 3),
            "event": event,
            **values,
        }), flush=True)


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def wait_for(check, label, timeout=20):
    end = time.monotonic() + timeout
    while time.monotonic() < end:
        if check():
            return
        time.sleep(0.1)
    raise RuntimeError(f"timed out waiting for {label}")


def listen_ports():
    with socket.socket() as http, socket.socket() as ftp, socket.socket() as sftp:
        for server in (http, ftp, sftp):
            server.bind((HOST, 0))
        return tuple(server.getsockname()[1] for server in (http, ftp, sftp))


def checksum(stream):
    digest = hashlib.sha256()
    size = 0
    while chunk := stream.read(MIB):
        digest.update(chunk)
        size += len(chunk)
    return size, digest.hexdigest()


class ActiveFTP(ftplib.FTP):
    def makeport(self):
        # Both the server and the client data socket stay on loopback.
        listener = socket.create_server((HOST, 0), backlog=1)
        try:
            self.sendport(HOST, listener.getsockname()[1])
            listener.settimeout(self.timeout)
            return listener
        except BaseException:
            listener.close()
            raise


class PacedFile:
    def __init__(self, stream, rate):
        self.stream = stream
        self.rate = rate
        self.started = time.monotonic()
        self.sent = 0

    def read(self, length):
        data = self.stream.read(length)
        self.sent += len(data)
        if self.rate:
            time.sleep(max(0, self.started + self.sent / self.rate - time.monotonic()))
        return data


class Soak:
    def __init__(self, args, state, output):
        self.args = args
        self.state = state
        self.output = output
        self.root = state / "space"
        self.payload = state / "browser.bin"
        self.uploads = state / "data/transfers/uploads"
        self.http_port, self.ftp_port, self.sftp_port = listen_ports()
        self.base = f"http://{HOST}:{self.http_port}"
        self.admin_password = secrets.token_urlsafe(24)
        self.password = secrets.token_urlsafe(24)
        self.child_env = {**os.environ, "TRANSFER_SOAK_PASSWORD": self.password}
        self.public_api = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        self.process = None
        self.browser = None
        self.stop_sampling = threading.Event()
        self.round_number = 0

    def start(self):
        config = self.state / "config"
        config.mkdir(exist_ok=True)
        (config / "config.prod.yaml").write_text(
            f'server:\n  port: "{self.http_port}"\n  webdav_enabled: true\n'
            f"  ftp_enabled: true\n  ftp_port: {self.ftp_port}\n"
            f"  sftp_enabled: true\n  sftp_port: {self.sftp_port}\n"
            "audit_log_retention_days: 0\ndatabase:\n  url: data/cohesion.db\n"
        )
        environment = {key: value for key, value in os.environ.items() if not key.startswith("COHESION_")}
        environment.update(
            COHESION_STATE_ROOT=str(self.state),
            COHESION_RUNTIME_ROOT=str(self.state),
            COHESION_ADMIN_USER="soak-admin",
            COHESION_ADMIN_PASSWORD=self.admin_password,
            COHESION_SFTP_HOST_KEY_FILE=str(self.state / "hostkey"),
        )
        with (self.output / "server.log").open("a") as log:
            self.process = subprocess.Popen(
                [self.args.binary], cwd=self.state, env=environment, stdout=log, stderr=subprocess.STDOUT
            )

        def healthy():
            require(self.process.poll() is None, "server exited before health check")
            try:
                return self.api(None, "GET", "health") == {"status": "ok"}
            except OSError:
                return False

        wait_for(healthy, "health")
        self.check_listeners()
        record("server-started", version=self.api(None, "GET", "system/version"), host=platform.platform())

    def check_listeners(self):
        proc = subprocess.run(
            ["lsof", "-nP", "-a", "-p", str(self.process.pid), "-iTCP", "-sTCP:LISTEN", "-Fn"],
            check=True, capture_output=True, text=True, timeout=10,
        )
        bound = {line[1:] for line in proc.stdout.splitlines() if line.startswith("n")}
        expected = {f"{HOST}:{port}" for port in (self.http_port, self.ftp_port, self.sftp_port)}
        require(bound == expected, f"expected loopback-only server listeners, observed {sorted(bound)}")

    def stop(self, force=False):
        if self.process and self.process.poll() is None:
            if force:
                self.process.kill()
            else:
                self.process.terminate()
            try:
                self.process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.process.kill()
                self.process.wait()

    def api(self, opener, method, route, body=None, status=200):
        request = urllib.request.Request(
            f"{self.base}/api/{route}", method=method,
            data=json.dumps(body).encode() if body is not None else None,
            headers={"Content-Type": "application/json"},
        )
        with (opener or self.public_api).open(request, timeout=10) as response:
            require(response.status == status, f"{method} {route.split('?', 1)[0]} returned {response.status}")
            data = response.read()
            return json.loads(data) if data else None

    def login(self, username, password):
        opener = urllib.request.build_opener(
            urllib.request.ProxyHandler({}),
            urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
        )
        self.api(opener, "POST", "auth/login", {"username": username, "password": password})
        return opener

    def setup(self):
        self.root.mkdir()
        require(shutil.disk_usage(self.state).free > 6 * self.args.bytes, "insufficient fixture disk space")
        digest = hashlib.sha256()
        with self.payload.open("wb") as stream:
            for offset in range(0, self.args.bytes, MIB):
                block = os.urandom(min(MIB, self.args.bytes - offset))
                stream.write(block)
                digest.update(block)
        self.expected = self.args.bytes, digest.hexdigest()
        self.admin = self.login("soak-admin", self.admin_password)
        user = self.api(self.admin, "POST", "accounts", {
            "username": "soak-writer", "nickname": "Soak Writer", "password": self.password, "role": "user",
        }, 201)
        space = self.api(self.admin, "POST", "spaces", {
            "space_name": SPACE, "space_path": str(self.root), "quota_bytes": self.args.quota_files * self.args.bytes,
        }, 201)
        self.space_id = space["id"]
        self.api(self.admin, "PUT", f"accounts/{user['id']}/permissions", {
            "permissions": [{"spaceId": self.space_id, "permission": "write"}],
        }, 204)
        self.web = self.login("soak-writer", self.password)
        self.web_refreshed = time.monotonic()
        record("fixture", bytes=self.expected[0], sha256=self.expected[1], quotaBytes=self.args.quota_files * self.args.bytes)

    def browser_start(self):
        with (self.output / "browser.log").open("a") as log:
            self.browser = subprocess.Popen(
                ["node", HERE / "browser.cjs", self.base, self.payload, SPACE,
                 str(self.args.bytes), str(self.args.browser_delay_ms)],
                env=self.child_env, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=log,
            )
        require(self.browser_response() == {"ready": True}, "browser readiness failed")

    def browser_response(self):
        readable, _, _ = select.select([self.browser.stdout], [], [], TIMEOUT)
        require(readable, "browser worker timed out")
        line = self.browser.stdout.readline()
        require(line, "browser worker exited; see browser.log")
        return json.loads(line)

    def browser_command(self, command):
        self.browser.stdin.write(command.encode() + b"\n")
        self.browser.stdin.flush()
        return self.browser_response()

    def browser_stop(self):
        if self.browser and self.browser.poll() is None:
            try:
                self.browser.stdin.write(b"stop\n")
                self.browser.stdin.flush()
                self.browser.wait(timeout=10)
            except BrokenPipeError:
                self.browser.wait(timeout=10)
            except subprocess.TimeoutExpired:
                self.browser.kill()
                self.browser.wait()

    def http_request(self, method, path, stream=None, length=None):
        connection = http.client.HTTPConnection(HOST, self.http_port, timeout=TIMEOUT)
        auth = base64.b64encode(f"soak-writer:{self.password}".encode()).decode()
        headers = {"Authorization": f"Basic {auth}"}
        if length is not None:
            headers["Content-Length"] = str(length)
        try:
            connection.request(method, path, body=stream, headers=headers)
        except BaseException:
            connection.close()
            raise
        return connection

    def sftp_command(self, operation, path, rate=0):
        return [self.args.sftp, f"{HOST}:{self.sftp_port}", self.state / "hostkey", operation, path, str(rate)]

    @contextlib.contextmanager
    def ftp(self):
        with ActiveFTP(timeout=TIMEOUT) as client:
            client.connect(HOST, self.ftp_port)
            client.login("soak-writer", self.password)
            client.set_pasv(False)
            yield client

    def round_trip(self, name):
        filename = name + ".bin"
        path = f"/{SPACE}/{filename}"
        with self.payload.open("rb") as payload:
            if name == "browser":
                require(self.browser_command("upload") == {"uploaded": self.args.bytes}, "browser upload was not committed")
            elif name == "ftp":
                with self.ftp() as client:
                    client.storbinary("STOR " + path, PacedFile(payload, self.args.rate), MIB)
            elif name == "sftp":
                result = subprocess.run(
                    self.sftp_command("put", path, self.args.rate), stdin=payload, env=self.child_env,
                    timeout=TIMEOUT, capture_output=True, text=True,
                )
                require(result.returncode == 0, result.stderr.strip())
            elif name == "webdav":
                connection = self.http_request("PUT", "/dav" + path, PacedFile(payload, self.args.rate), self.args.bytes)
                try:
                    with connection.getresponse() as response:
                        response.read()
                        require(response.status in (201, 204), f"WebDAV PUT returned {response.status}")
                finally:
                    connection.close()
        uploaded = time.monotonic()
        with (self.root / filename).open("rb") as stored:
            disk = checksum(stored)
        require(disk == self.expected, f"{name} stored byte count or SHA-256 mismatch: {disk}")
        remote = self.download(name, path, filename)
        require(remote == self.expected, f"{name} downloaded byte count or SHA-256 mismatch: {remote}")
        return uploaded, remote

    def download(self, name, path, filename):
        if name == "browser":
            if time.monotonic() - self.web_refreshed > 300:
                self.api(self.web, "POST", "auth/refresh")
                self.web_refreshed = time.monotonic()
            with self.web.open(f"{self.base}/api/spaces/{self.space_id}/files/download?path={filename}", timeout=TIMEOUT) as response:
                return checksum(response)
        if name == "webdav":
            connection = self.http_request("GET", "/dav" + path)
            try:
                with connection.getresponse() as response:
                    require(response.status == 200, f"WebDAV GET returned {response.status}")
                    return checksum(response)
            finally:
                connection.close()
        if name == "sftp":
            with subprocess.Popen(self.sftp_command("get", path), stdout=subprocess.PIPE, env=self.child_env) as client:
                result = checksum(client.stdout)
                require(client.wait(timeout=TIMEOUT) == 0, "SFTP download failed")
                return result
        digest = hashlib.sha256()
        size = 0

        def absorb(data):
            nonlocal size
            size += len(data)
            digest.update(data)

        with self.ftp() as client:
            client.retrbinary("RETR " + path, absorb, MIB)
        return size, digest.hexdigest()

    def stage_paths(self):
        return [*self.root.rglob(".cohesion-upload-*"), *self.uploads.glob(".cohesion-upload-*")]

    def stage_sizes(self):
        sizes = {"browserStageBytes": [], "protocolStageBytes": []}
        for path in self.stage_paths():
            key = "browserStageBytes" if path.parent == self.uploads else "protocolStageBytes"
            payload = path if key == "browserStageBytes" else path / "payload"
            try:
                sizes[key].append(payload.stat().st_size)
            except FileNotFoundError:
                continue
        return {key: sorted(values) for key, values in sizes.items()}

    def residue(self):
        database = self.state / "data/cohesion.db"
        with contextlib.closing(sqlite3.connect(f"{database.as_uri()}?mode=ro", uri=True, timeout=10)) as db:
            counts = {table: db.execute(f"SELECT count(*) FROM {table}").fetchone()[0] for table in TABLES}
            counts["active_browser_sessions"] = db.execute(
                "SELECT count(*) FROM upload_sessions"
            ).fetchone()[0]
        counts["stage_paths"] = len(self.stage_paths())
        return counts

    def verify_clean(self, **labels):
        try:
            wait_for(lambda: not any(self.residue().values()), "reservation and staging cleanup")
        except RuntimeError:
            record("cleanup-failed", **labels, **self.residue())
            raise
        record("cleanup", **labels, **self.residue())

    def set_quota(self, quota):
        result = self.api(self.admin, "PATCH", f"spaces/{self.space_id}/quota", {"quotaBytes": quota})
        require(result["quotaBytes"] == quota, f"space quota was not set to {quota}")

    def verify_capacity(self, **labels):
        # Reapply the limit to refresh cached usage after removing the fixtures on disk.
        self.admin = self.login("soak-admin", self.admin_password)
        capacity = self.args.quota_files * self.args.bytes
        self.set_quota(capacity)
        sessions = f"spaces/{self.space_id}/files/upload-sessions"
        reservation = self.api(self.web, "POST", sessions, {
            "path": "", "filename": "check-full-capacity.bin", "size": capacity,
        })
        require(reservation["status"] == "active", "could not reserve the full quota after cleanup")
        self.api(self.web, "DELETE", f"{sessions}?id={reservation['id']}", status=204)
        self.verify_clean(**labels, final=True)
        record("full-capacity-verified", **labels, bytes=capacity)

    def sample(self, phase, **labels):
        pid = str(self.process.pid)
        rss = subprocess.check_output(["ps", "-o", "rss=", "-p", pid], text=True, timeout=10)
        files = subprocess.check_output(["lsof", "-nP", "-a", "-p", pid, "-Ff"], text=True, timeout=10)
        fd_count = sum(bool(re.fullmatch(r"f\d+", line)) for line in files.splitlines())
        record("sample", phase=phase, rssKiB=int(rss), descriptors=fd_count, **self.stage_sizes(), **labels)

    def periodic(self):
        while not self.stop_sampling.wait(self.args.sample_seconds):
            try:
                self.sample("periodic", round=self.round_number)
            except (ValueError, subprocess.SubprocessError) as error:
                record("sampling-failed", error=type(error).__name__)

    def run_round(self, pool, number):
        gate = threading.Barrier(len(CHANNELS))

        def transfer(name):
            gate.wait(timeout=10)
            start = time.monotonic()
            record("transfer-start", round=number, channel=name, path=f"/{SPACE}/{name}.bin",
                   plannedBytes=self.args.bytes)
            try:
                uploaded, (downloaded_bytes, digest) = self.round_trip(name)
            except Exception as error:
                record("transfer-failed", round=number, channel=name, path=f"/{SPACE}/{name}.bin",
                       plannedBytes=self.args.bytes, error=f"{type(error).__name__}: {error}")
                raise
            end = time.monotonic()
            record("transfer-passed", round=number, channel=name, path=f"/{SPACE}/{name}.bin",
                   uploadBytes=self.args.bytes, downloadBytes=downloaded_bytes, sha256=digest,
                   uploadSeconds=round(uploaded-start, 3), totalSeconds=round(end-start, 3))
            return start, uploaded

        jobs = [pool.submit(transfer, channel) for channel in CHANNELS]
        concurrent.futures.wait(jobs)
        timings = [job.result() for job in jobs]
        overlap = min(uploaded for _, uploaded in timings) - max(start for start, _ in timings)
        require(overlap > 0, f"no four-channel overlap in round {number}")
        record("round-passed", round=number, commonUploadWindowSeconds=round(overlap, 3))
        for channel in CHANNELS:
            (self.root / (channel + ".bin")).unlink()
        self.verify_clean(round=number)
        self.sample("idle", round=number)

    def run_rounds(self):
        self.verify_clean(round=0)
        self.sample("idle", round=0)
        sampler = threading.Thread(target=self.periodic)
        sampler.start()
        start = time.monotonic()
        number = 0
        record("soak-start", requestedSeconds=self.args.seconds, sampleSeconds=self.args.sample_seconds,
               rateBytesPerSecond=self.args.rate, browserDelayMs=self.args.browser_delay_ms)
        try:
            with concurrent.futures.ThreadPoolExecutor(max_workers=len(CHANNELS)) as pool:
                while time.monotonic() - start < self.args.seconds:
                    number += 1
                    self.round_number = number
                    self.run_round(pool, number)
        finally:
            self.stop_sampling.set()
            sampler.join()
        duration = time.monotonic() - start
        self.verify_capacity(round=number, scenario="end-of-soak")
        record("soak-passed", rounds=number, durationSeconds=round(duration, 3))
