"""Summarize only verified HC03 trials, excluding round zero from comparisons.

Usage: python scripts/hc03_report.py <output-directory> <phase-dir> [...]
A phase directory contains the individual <case>-<round> directories.
"""
import csv
import json
import math
import statistics
import sys
from collections import defaultdict
from datetime import datetime
from pathlib import Path


def seconds(raw):
    return datetime.fromisoformat(raw.replace("Z", "+00:00")).timestamp()


def rank(numbers, percentile=95):
    if numbers:
        return sorted(numbers)[math.ceil(len(numbers)*percentile/100)-1]
    return None


def write(path, rows):
    with path.open("w", newline="", encoding="utf-8") as out:
        writer = csv.DictWriter(out, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)


def parse(trial, *, dual_mix=False):
    case, number = trial.name.rsplit("-", 1)
    if dual_mix:
        if case not in ("ho-high-50-db100", "ho-high-50-guard100"):
            raise ValueError(f"unexpected mixed layout: {trial}")
        case = "mix-"+case
    summary = json.loads((trial/"verified.txt").read_text())
    data = [json.loads(f.read_text()) for f in trial.glob("*.json")]
    due = seconds(summary["Due"])
    points = defaultdict(list)
    times = defaultdict(list)
    stages = defaultdict(list)
    battles = []
    for node in data:
        for p in node["Points"] or []:
            key = p["Name"]
            points[key].append(p["Value"])
            times[key].append(1000*(seconds(p["At"])-due))
        for b in node["Battles"] or []:
            for stage in b["Stages"]:
                stages[stage["Name"]].append(stage["Elapsed"]/1e6)
            if b["Outcome"] == "committed":
                battles.append(b)
    identities = {(b["World"], b["Event"]) for b in battles}
    if not len(battles) == len(identities) == summary["Unique"]:
        raise ValueError(f"commit count mismatch: {trial}")
    roles = {node["Role"] for node in data}
    expected = {"w1"}
    if case.startswith("multi-"):
        expected.update({"w2", "monitor"})
        if case.endswith("-api"):
            expected.update({"api1", "api2"})
            if len(points["expected_reject"]) + len(points["backlog"]) != 2:
                raise ValueError(f"incomplete API probes: {trial}")
    elif case.startswith("broker-"):
        expected = {"broker", "monitor"}
        same = "train" if "swap" in case else "build"
        for kind in ("build", "train"):
            shard = "training_shard" if kind == "train" else "build_shard"
            if (len(points[shard]) != 1 or len(points["target_shard"]) != 1 or
                    (points[shard] == points["target_shard"]) != (same == kind) or
                    len(points[kind+"_visible"]) != 1):
                raise ValueError(f"invalid control: {trial}")
        if any(b["Source"] != "consumer" for b in battles) or len(points["ack"]) < len(battles)+2:
            raise ValueError(f"incomplete broker delivery: {trial}")
    elif case.startswith("mix-"):
        expected.update({"read", "monitor"})
        if dual_mix:
            expected.add("w2")
    elif case.startswith("sustained"):
        expected.add("monitor")
    if roles != expected or len({n["PID"] for n in data}) != len(expected):
        raise ValueError(f"missing or repeated process: {trial}")
    end = sorted(seconds(b["End"])-due for b in battles)
    src = [b["Source"] for b in battles]
    reads = [points[f"read_{i}"] for i in range(3)]
    shards = [v/1e6 for key, vals in points.items() if key.startswith("shard_wait_") for v in vals]
    def first(k):
        return min(times[k], default=None)
    def first_value(k):
        return next(iter(points[k]), None)
    def pct(k):
        return rank([v/1e6 for v in k])
    if case.startswith("mix-"):
        target = int(case.split("-")[-1].removeprefix("db").removeprefix("guard"))
        if any(len(seq) != target for seq in reads):
            raise ValueError(f"incomplete read sequence: {trial}")
        for i in range(3):
            rev = points[f"rev_{i}"]
            if len(rev) != target:
                raise ValueError(f"missing version: {trial}")
            # Only compare responses that did not overlap. A late reply to
            # an older request may legitimately arrive after a newer one.
            for j, duration in enumerate(reads[i]):
                start = times[f"read_{i}"][j] - duration/1e6
                prior = (v for v, at in zip(rev, times[f"rev_{i}"]) if at < start)
                if rev[j] < max(prior, default=0):
                    raise ValueError(f"nonoverlapping revision regression: {trial}")
    row = dict(case=case, round=int(number), **summary,
               first_end_ms=1000*min(end),
               fast_hits=sum(map(len,reads))-len(points["http_GET /api/v1/worlds/:world/cities/:city"]),
               unique_processes=len({node["PID"] for node in data if node["Role"]!="monitor"}),
               drain_ms=1000*max(end),
               max_gap_ms=1000*max([b-a for a, b in zip(end, end[1:])], default=0),
               scan=src.count("scan"), api=src.count("catchup"), consumer=src.count("consumer"),
               pages=len(points["scan_start"]), hits=sum(points["discovered"]),
               first_scan=first("scan_start"), first_receive=first("received"),
               first_pair=1000*(min(seconds(b["Start"]) for b in battles)-due),
               lock1_p95=rank(stages["city_lock_1"]), lock2_p95=rank(stages["city_lock_2"]),
               verify_p95=rank(stages["verify"]), derive_p95=rank(stages["derive"]),
               invalidate_p95=rank(stages["invalidate"]), commit_p95=rank(stages["commit"]),
               wait_samples=sum(n>0 for n in points["waits"]), peak_wait=max(points["waits"], default=None),
               pool_waits=sum(n["Pool"]["WaitCount"] for n in data),
               pool_wait_ms=sum(n["Pool"]["WaitDuration"] for n in data)/1e6,
               queue_depth=first_value("queue_depth"),
               peak_working_set_bytes=first_value("peak_working_set_bytes"),
               publish_failed=len(points["publish_failed"]),
               publish_failed_after_ack=sum(t > max(times["ack"]) for t in times["publish_failed"])
               if times["ack"] else 0,
               invalid_wake=len(points["invalid_wake"]),
               received=len(points["received"]), redelivered=len(points["redelivered"]),
               full=len(points["queue_full"]), nack=len(points["nack"]), ack=len(points["ack"]),
               shard_p95=rank(shards), shard_max=max(shards,default=None),
               target_shard=first_value("target_shard"), build_shard=first_value("build_shard"),
               train_shard=first_value("training_shard"), build_ms=first("build_visible"),
               train_ms=first("train_visible"), reads=sum(map(len,reads)),
               defender_p95=pct(reads[0]), attacker_p95=pct(reads[1]), unrelated_p95=pct(reads[2]),
               lag_p95=pct(points["read_schedule_lag"]),
               rebuilt=len(points["city_rebuilt"]), invalidated=len(points["city_invalidated"]),
               command_reject=len(points["expected_reject"]), backlog=len(points["backlog"]))
    # Derive queue depth at the end of each second from the immutable arrival
    # and commit timestamps. Monitor queries include future events and are
    # deliberately not used as an estimate of overdue work.
    series = []
    for i in range(math.floor(max(end))+1):
        cutoff = due+i+1
        late = [seconds(b["Due"]) for b in battles if seconds(b["Due"]) < cutoff <= seconds(b["End"])]
        series.append(dict(case=case, round=int(number), second=i,
                           due=sum(cutoff-1 <= seconds(b["Due"]) < cutoff for b in battles),
                           committed=sum(i <= e < i+1 for e in end), pending=len(late),
                           oldest_s=cutoff-min(late) if late else 0))
    return row, series


def main(out, *phases):
    out = Path(out)
    out.mkdir(parents=True, exist_ok=True)
    rows, series = [], []
    grouped = defaultdict(list)
    for phase in phases:
        for directory in sorted(Path(phase).iterdir()):
            if not directory.is_dir():
                continue
            row, timeline = parse(directory)
            rows.append(row)
            series.extend(timeline)
            grouped[row["case"]].append(row)
    summaries = []
    for name, trials in grouped.items():
        if sorted(r["round"] for r in trials) != [0, 1, 2, 3]:
            raise ValueError(f"missing or repeated trial: {name}")
        formal = [r for r in trials if r["round"]]
        values = [r["LastMS"] for r in formal]
        summaries.append(dict(case=name, median_last=statistics.median(values),
                              worst_last=max(values), spread=max(values)-min(values),
                              worst_drain=max(r["drain_ms"] for r in formal)))
    if not summaries:
        raise ValueError("no verified trials")
    write(out/"trials.csv", rows)
    write(out/"seconds.csv", series)
    write(out/"cases.csv", summaries)
    print(len(summaries), "cases,", len(rows), "trials")


if __name__ == "__main__":
    main(*sys.argv[1:])
