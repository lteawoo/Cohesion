"""Overwrite, dropped connection, and process recovery checks for the soak."""

import contextlib
import ftplib
import hashlib
import io
import select
import socket
import struct
import subprocess

from harness import CHANNELS, MIB, SPACE, checksum, record, require, wait_for

FTP_REPLIES = (ftplib.error_perm, ftplib.error_temp, ftplib.error_reply)
ORIGINALS = {channel: f"original:{channel}\n".encode() for channel in CHANNELS}


class Faults:
    def __init__(self, soak):
        self.soak = soak
        self.prefix = MIB
        with soak.payload.open("rb") as stream:
            self.chunk = stream.read(self.prefix)
        self.sessions = f"spaces/{soak.space_id}/files/upload-sessions"
        self.capacity = soak.args.quota_files * soak.args.bytes

    def run(self):
        for name, content in ORIGINALS.items():
            (self.soak.root / f"{name}.bin").write_bytes(content)
        self.soak.set_quota(sum(map(len, ORIGINALS.values())) + self.prefix // 2)
        self.denied_overwrites()
        self.soak.set_quota(self.capacity)
        self.interrupted_overwrites()
        self.crash_recovery()
        self.verify_full_capacity()

    def original(self, name):
        content = ORIGINALS[name]
        expected = len(content), hashlib.sha256(content).hexdigest()
        with (self.soak.root / f"{name}.bin").open("rb") as stream:
            require(checksum(stream) == expected, f"{name} original on disk changed")
        require(self.soak.download(name, self.path(name), f"{name}.bin") == expected, f"{name} remote original changed")
        return expected

    @staticmethod
    def path(name):
        return f"/{SPACE}/{name}.bin"

    def verify_failure(self, scenario, name, response, attempted_bytes, **labels):
        size, digest = self.original(name)
        record("fault-passed", scenario=scenario, channel=name, path=self.path(name),
               response=response, attemptedBytes=attempted_bytes, originalBytes=size, originalSha256=digest,
               **labels)
        self.soak.verify_clean(scenario=scenario, channel=name)

    def denied_overwrites(self):
        soak = self.soak
        for name in CHANNELS:
            attempted = self.prefix
            if name == "browser":
                status = soak.browser_command("quota")["status"]
                attempted = soak.args.bytes
            elif name == "ftp":
                with soak.ftp() as client:
                    try:
                        client.storbinary("STOR " + self.path(name), io.BytesIO(self.chunk), 32 * 1024)
                    except FTP_REPLIES as error:
                        status = int(str(error)[:3])
                    else:
                        raise RuntimeError("FTP accepted over-quota overwrite")
                require(status == 552, f"FTP returned unexpected quota status {status}")
            elif name == "sftp":
                result = subprocess.run(
                    soak.sftp_command("put", self.path(name)), input=self.chunk, capture_output=True,
                    timeout=15, env=soak.child_env,
                )
                require(result.returncode != 0 and b"space quota exceeded" in result.stderr,
                        "SFTP did not report a quota rejection")
                status = "SSH_FX_FAILURE: space quota exceeded"
            else:
                with contextlib.closing(soak.http_request("PUT", "/dav" + self.path(name), self.chunk, self.prefix)) as conn:
                    with conn.getresponse() as response:
                        status = response.status
                        response.read()
                require(status == 507, f"WebDAV returned unexpected quota status {status}")
            self.verify_failure("quota-overwrite", name, status, attempted)

    def await_protocol_payloads(self, count):
        wait_for(lambda: sum(size >= self.prefix for size in self.soak.stage_sizes()["protocolStageBytes"]) >= count,
                 f"{count} protocol stages holding {self.prefix} bytes")

    def ftp_data(self, client):
        client.voidcmd("TYPE I")
        return client.transfercmd("STOR " + self.path("ftp"))

    def sftp_send(self, operation):
        soak = self.soak
        return subprocess.Popen(
            soak.sftp_command(operation, self.path("sftp")), stdin=subprocess.PIPE, stdout=subprocess.PIPE,
            stderr=subprocess.PIPE, env=soak.child_env,
        )

    def dav_partial(self):
        return self.soak.http_request("PUT", "/dav" + self.path("webdav"), self.chunk, 2 * self.prefix)

    def interrupted_overwrites(self):
        with self.soak.ftp() as client:
            with self.ftp_data(client) as data:
                data.sendall(self.chunk)
                self.await_protocol_payloads(1)
                data.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))
            try:
                client.voidresp()
            except FTP_REPLIES as error:
                ftp_status = int(str(error)[:3])
            else:
                raise RuntimeError("FTP accepted reset data connection")
        self.verify_failure("connection-interruption", "ftp", ftp_status, self.prefix)

        with self.sftp_send("disconnect") as client:
            stdout, _ = client.communicate(self.chunk, timeout=15)
            require(client.returncode == 0 and b"staged bytes acknowledged" in stdout,
                    "SFTP did not acknowledge stage writes before disconnect")
        self.verify_failure("connection-interruption", "sftp", "SSH transport closed before file close", self.prefix)

        with contextlib.closing(self.dav_partial()) as conn:
            self.await_protocol_payloads(1)
            conn.sock.shutdown(socket.SHUT_WR)
            with conn.getresponse() as response:
                response.read()
                dav_status = response.status
        require(dav_status >= 400, f"WebDAV accepted truncated request body {dav_status}")
        self.verify_failure("connection-interruption", "webdav", dav_status, self.prefix)

    def hold_sftp(self, stack):
        client = stack.enter_context(self.sftp_send("hold"))
        stack.callback(client.kill)
        client.stdin.write(self.chunk)
        client.stdin.close()
        readable, _, _ = select.select([client.stdout], [], [], 15)
        require(readable and b"staged bytes acknowledged" in client.stdout.readline(),
                "SFTP stage write did not reach the server")

    def crash_recovery(self):
        soak = self.soak
        transfer = soak.browser_command("interrupt")
        require(transfer["offset"] == 4 * MIB, "browser did not acknowledge the first chunk")
        session = f"{self.sessions}?id={transfer['id']}"
        with contextlib.ExitStack() as stack:
            client = stack.enter_context(soak.ftp())
            data = stack.enter_context(self.ftp_data(client))
            data.sendall(self.chunk)
            self.hold_sftp(stack)
            stack.enter_context(contextlib.closing(self.dav_partial()))
            self.await_protocol_payloads(3)
            stages = soak.stage_sizes()
            residue = soak.residue()
            require(residue == {"upload_quota_reservations": 1, "upload_staging_files": 4,
                                "active_browser_sessions": 1, "stage_paths": 4},
                    f"expected four live stages before shutdown, observed {residue}")
            record("kill-with-stages", **stages, **residue)
            soak.stop(force=True)

        soak.start()
        residue = soak.residue()
        require(residue == {"upload_quota_reservations": 1, "upload_staging_files": 1,
                            "active_browser_sessions": 1, "stage_paths": 1},
                f"restart did not retain just the resumable browser transfer: {residue}")
        recovered = soak.api(soak.web, "GET", session)
        require(recovered["status"] == "active" and recovered["offset"] == 4 * MIB,
                "browser session offset did not survive restart")
        record("recovered-stages", offset=recovered["offset"], **soak.stage_sizes(), **residue)
        soak.api(soak.web, "DELETE", session, status=204)
        for name in CHANNELS:
            status = "resumable stage recovered and canceled" if name == "browser" else "stage recovered and removed"
            attempted = 4 * MIB if name == "browser" else self.prefix
            self.verify_failure("process-restart", name, status, attempted)

    def verify_full_capacity(self):
        soak = self.soak
        for name in CHANNELS:
            (soak.root / f"{name}.bin").unlink()
        soak.verify_capacity(scenario="after-recovery")
