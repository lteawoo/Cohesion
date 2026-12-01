#!/usr/bin/env python3
"""Summarize a transfer soak JSON-lines log."""

import argparse
import collections
import json
import statistics
from pathlib import Path


def range_of(values):
    return {"min": min(values), "max": max(values)} if values else {}


def resources(events):
    idle = [event for event in events if event["phase"] == "idle" and event["round"] > 0]
    baseline = [event for event in events if event["phase"] == "idle" and event["round"] == 0]
    periodic = [event for event in events if event["phase"] == "periodic"]
    all_active = 0
    sampled_payloads = False
    for event in periodic:
        sampled_payloads |= "browserStageBytes" in event and "protocolStageBytes" in event
        browser = event.get("browserStageBytes", [])
        protocol = event.get("protocolStageBytes", [])
        if len(browser) == 1 and len(protocol) == 3 and min(browser + protocol) > 0:
            all_active += 1
    return {
        "baseline": [{key: event[key] for key in ("rssKiB", "descriptors")} for event in baseline],
        "rounds": len(idle),
        "periodicSamples": len(periodic),
        "periodicSamplesWithFourPayloads": all_active if sampled_payloads else None,
        "idleRssKiB": range_of([event["rssKiB"] for event in idle]),
        "idleDescriptors": range_of([event["descriptors"] for event in idle]),
        "firstFiveIdleRssMedianKiB": statistics.median([event["rssKiB"] for event in idle[:5]]) if idle else None,
        "lastFiveIdleRssMedianKiB": statistics.median([event["rssKiB"] for event in idle[-5:]]) if idle else None,
        "lastIdle": {key: idle[-1][key] for key in ("rssKiB", "descriptors")} if idle else None,
        "periodicRssKiB": range_of([event["rssKiB"] for event in periodic]),
        "periodicDescriptors": range_of([event["descriptors"] for event in periodic]),
    }


def summarize(events):
    groups = collections.defaultdict(list)
    for event in events:
        groups[event["event"]].append(event)
    transfers = {}
    for event in groups["transfer-start"]:
        transfers.setdefault(event["channel"], {"passed": 0, "failed": 0, "uploadBytes": 0, "downloadBytes": 0})
    for event in groups["transfer-passed"]:
        channel = transfers[event["channel"]]
        channel["passed"] += 1
        channel["uploadBytes"] += event["uploadBytes"]
        channel["downloadBytes"] += event["downloadBytes"]
    for event in groups["transfer-failed"]:
        transfers[event["channel"]]["failed"] += 1
    return {
        "start": groups["soak-start"][0]["time"] if groups["soak-start"] else None,
        "durationSeconds": groups["soak-passed"][-1]["durationSeconds"] if groups["soak-passed"] else None,
        "rounds": len(groups["round-passed"]),
        "uploadWindowSeconds": range_of([event["commonUploadWindowSeconds"] for event in groups["round-passed"]]),
        "transfers": transfers,
        "faultChecks": dict(collections.Counter(event["scenario"] for event in groups["fault-passed"])),
        "resourceSamples": resources(groups["sample"]),
        "samplingFailures": len(groups["sampling-failed"]),
        "cleanup": [event for event in groups["cleanup"] if event.get("final")],
        "fullCapacity": groups["full-capacity-verified"],
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("log", type=Path)
    args = parser.parse_args()
    with args.log.open() as stream:
        events = [json.loads(line) for line in stream]
    print(json.dumps(summarize(events), indent=2))


if __name__ == "__main__":
    main()
