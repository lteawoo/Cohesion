#!/usr/bin/env python3
"""Build the production app with loopback listeners in a temporary Go overlay."""

import argparse
import json
import os
import subprocess
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
BIND_CHANGES = {
    "main.go": ('port := ":" + serverConfig.Port', 'port := "127.0.0.1:" + serverConfig.Port'),
    "internal/ftp/service.go": ('net.JoinHostPort("0.0.0.0",', 'net.JoinHostPort("127.0.0.1",'),
    "internal/sftp/service.go": ('"0.0.0.0:%d"', '"127.0.0.1:%d"'),
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="new directory for the test binaries and overlay")
    parser.add_argument("--source", type=Path, default=ROOT, help="Cohesion worktree to build")
    args = parser.parse_args()
    output = args.output.resolve()
    root = args.source.resolve(strict=True)
    backend = root / "apps/backend"
    output.mkdir(mode=0o700)
    subprocess.run(["pnpm", "--dir", "apps/frontend", "build"], cwd=root, check=True)
    subprocess.run(["node", "scripts/prepare-web-dist.js"], cwd=backend, check=True)
    replacements = {}
    for filename, (before, after) in BIND_CHANGES.items():
        original = backend / filename
        source = original.read_text()
        if source.count(before) != 1:
            raise RuntimeError(f"update the loopback overlay for {original}")
        replacement = output / filename.replace("/", "-")
        replacement.write_text(source.replace(before, after))
        replacements[str(original)] = str(replacement)
    overlay = output / "overlay.json"
    overlay.write_text(json.dumps({"Replace": replacements}))
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=root, text=True).strip()
    version = subprocess.check_output(["git", "describe", "--tags", "--always"], cwd=root, text=True).strip()
    changes = subprocess.check_output(["git", "status", "--porcelain", "--", "apps"], cwd=root, text=True)
    if changes:
        commit += "-dirty"
    env = {**os.environ, "CGO_ENABLED": "0"}
    subprocess.run(
        ["go", "build", "-overlay", overlay, "-tags", "production",
         "-ldflags", f"-X main.goEnv=production -X main.appVersion={version} -X main.appCommit={commit}",
         "-o", output / "cohesion", "."],
        cwd=backend, check=True, env=env,
    )
    subprocess.run(
        ["go", "build", "-o", output / "sftp", HERE / "sftp.go"],
        cwd=backend, check=True, env=env,
    )


if __name__ == "__main__":
    main()
