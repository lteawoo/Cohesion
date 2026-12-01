#!/usr/bin/env python3
"""Opt-in browser and protocol transfer soak on a disposable Cohesion instance."""

import argparse
import tempfile
from pathlib import Path

from faults import Faults
from harness import GIB, MIB, Soak


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", required=True, type=Path)
    parser.add_argument("--sftp", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--mode", choices=("all", "soak", "faults"), default="all")
    parser.add_argument("--seconds", type=int, default=1800)
    parser.add_argument("--bytes", type=int, default=GIB)
    parser.add_argument("--quota-files", type=int, default=8)
    parser.add_argument("--rate", type=int, default=40 * MIB)
    parser.add_argument("--browser-delay-ms", type=int, default=70)
    parser.add_argument("--sample-seconds", type=int, default=10)
    args = parser.parse_args()
    for name in ("binary", "sftp"):
        setattr(args, name, getattr(args, name).resolve(strict=True))
    if args.seconds < 1 or args.rate < 1 or args.sample_seconds < 1 or args.browser_delay_ms < 0:
        parser.error("duration, rate, and sample interval must be positive; browser delay must be nonnegative")
    if args.bytes <= 8 * MIB or args.quota_files < 4:
        parser.error("use a resumable file larger than 8 MiB and enough quota for four files")
    output = args.output.resolve()
    output.mkdir(mode=0o700, exist_ok=False)
    with tempfile.TemporaryDirectory(prefix="cohesion-soak-") as scratch:
        soak = Soak(args, Path(scratch).resolve(), output)
        try:
            soak.start()
            soak.setup()
            soak.browser_start()
            if args.mode != "faults":
                soak.run_rounds()
            if args.mode != "soak":
                Faults(soak).run()
        finally:
            try:
                soak.browser_stop()
            finally:
                soak.stop()


if __name__ == "__main__":
    main()
