"""Read-only E1 analysis; writes new summary evidence, never database state."""
import argparse
import collections
import datetime as dt
import hashlib
import json
import math
from pathlib import Path


def read(path):
    return json.loads(path.read_text(encoding="utf-8-sig"))


def lines(path):
    out = []
    for line in path.read_text(encoding="utf-8-sig").splitlines():
        if line.strip():
            out.append(json.loads(line))
    return out


def utc(value):
    return dt.datetime.fromisoformat(value.replace("Z", "+00:00"))


def quantile(values, p):
    values = sorted(values)
    return values[max(0, math.ceil(len(values) * p / 100) - 1)] if values else None


def distribution(values):
    return dict(samples=len(values), median=quantile(values, 50), p95=quantile(values, 95), maximum=max(values) if values else None)


def series(rows, seconds):
    started = [r for r in rows if r["Error"] != "driver_capacity"]
    success = [r for r in started if r["Status"] == 200 and not r["Error"]]
    return dict(planned=len(rows), started=len(started), successful=len(success),
                issued_rps=len(started) / seconds, successful_rps=len(success) / seconds,
                non_success=len(rows) - len(success), non_success_rate=(len(rows) - len(success)) / len(rows),
                status_counts=dict(collections.Counter(r["Status"] for r in rows)),
                error_categories=dict(collections.Counter(r["Error"] for r in rows if r["Error"])),
                response_error_codes=dict(collections.Counter(r.get("ResponseErrorCode", "not_recorded") for r in rows if r["Status"] not in (0,200))),
                rate_limited=sum(r["Status"] == 429 for r in rows),
                p50_ms=quantile([r["LatencyMS"] for r in started], 50),
                p95_ms=quantile([r["LatencyMS"] for r in started], 95),
                p99_ms=quantile([r["LatencyMS"] for r in started], 99),
                max_ms=max((r["LatencyMS"] for r in started), default=None),
                success_p95_ms=quantile([r["LatencyMS"] for r in success], 95),
                offered_p95_ms=quantile([r["OfferedLatencyMS"] for r in started], 95),
                dispatch_lag_p95_ms=quantile([r["DispatchLagMS"] for r in started], 95),
                dispatch_lag_max_ms=max((r["DispatchLagMS"] for r in started), default=None))


def analyze(directory):
    base = Path(__file__).resolve().parent.parent
    root = base / ".local/d6-vm"
    directory = Path(directory).resolve()
    if not directory.is_relative_to(root.resolve()):
        raise ValueError("E1 directory must be under owned local evidence root")
    dataset = read(directory / "dataset-private.json")
    rows = lines(directory / "attempts.jsonl")
    if len({r["Request"] for r in rows}) != len(rows):
        raise ValueError("Duplicate attempt identity")
    summary = dict(run=dataset["Run"], worlds=dataset["Worlds"], cities=sum(map(len, dataset["Actors"])),
                   offered_read_rate=dataset["ReadRate"], offered_build_rate=dataset["WriteRate"],
                   phases=[], state="measurement_complete", resources={}, limitations=[])
    for trial in (1, 2, 3):
        for phase, seconds in (("warmup", 120), ("steady", 600)):
            record = dict(trial=trial, phase=phase, seconds=seconds)
            for kind, rate in (("read", dataset["ReadRate"]), ("build", dataset["WriteRate"])):
                group = [r for r in rows if (r["Trial"], r["Phase"], r["Kind"]) == (trial, phase, kind)]
                if len(group) != seconds * rate:
                    raise ValueError("Incomplete repetition; do not label it a full E1 measurement")
                record[kind] = series(group, seconds)
            summary["phases"].append(record)
    for kind in ("read", "build"):
        summary["pooled_steady_" + kind] = series([r for r in rows if r["Phase"] == "steady" and r["Kind"] == kind], 1800)
    first, last = min(utc(r["Planned"]) for r in rows), max(utc(r["Finished"]) for r in rows)
    windows = []
    for trial in (1, 2, 3):
        group = [utc(r["Planned"]) for r in rows if r["Phase"] == "steady" and r["Trial"] == trial]
        windows.append((min(group), min(group) + dt.timedelta(seconds=600)))

    def steady(time):
        return any(start <= time < end for start, end in windows)

    host = lines(directory / "host-resources.jsonl")
    process_cpu = collections.defaultdict(list)
    raw_cpu = []
    logical = 16  # verified host snapshot; report percentages per one core too
    for before, after in zip(host, host[1:]):
        time = utc(after["utc"])
        seconds = (time - utc(before["utc"])).total_seconds()
        if not steady(time) or not 0 < seconds < 30:
            continue
        if before.get("cpuRaw") and after.get("cpuRaw"):
            elapsed = after["cpuRaw"]["Timestamp_Sys100NS"] - before["cpuRaw"]["Timestamp_Sys100NS"]
            idle = after["cpuRaw"]["PercentIdleTime"] - before["cpuRaw"]["PercentIdleTime"]
            if elapsed > 0 and 0 <= idle <= elapsed:
                raw_cpu.append(100 * (1 - idle / elapsed))
        previous = {p["pid"]: p for p in before.get("processes", [])}
        for process in after.get("processes", []):
            p = previous.get(process["pid"])
            if p and p.get("cpuSeconds") is not None and process.get("cpuSeconds") is not None:
                delta = process["cpuSeconds"] - p["cpuSeconds"]
                if delta >= 0:
                    process_cpu[(process["pid"], process["name"])].append(delta / seconds * 100)
    observed = [h for h in host if steady(utc(h["utc"]))]
    summary["resources"]["host"] = dict(samples=len(observed), logical_processors=logical,
        total_cpu_percent=distribution(raw_cpu), min_free_physical_bytes=min((h["freePhysicalBytes"] for h in observed if "freePhysicalBytes" in h), default=None),
        disk_queue=distribution([h["disk"]["CurrentDiskQueueLength"] for h in observed if h.get("disk")]),
        processes=[dict(pid=pid, name=name, percent_one_core=distribution(values), total_host_percent_p95=quantile(values,95)/logical) for (pid,name),values in process_cpu.items()])
    network_rates=collections.defaultdict(list)
    for before,after in zip(host,host[1:]):
        seconds=(utc(after["utc"])-utc(before["utc"])).total_seconds()
        if not steady(utc(after["utc"])) or not 0<seconds<30 or not before.get("network") or not after.get("network"):continue
        for key in ("ReceivedBytes","SentBytes"):
            delta=after["network"][key]-before["network"][key]
            if delta>=0:network_rates[key].append(delta/seconds)
    summary["resources"]["host"]["default_switch_bytes_per_second"] = {k:distribution(v) for k,v in network_rates.items()}

    mysql = [s for s in lines(directory / "mysql-samples.jsonl") if s.get("status")]
    rates = collections.defaultdict(list)
    for before, after in zip(mysql, mysql[1:]):
        seconds = (utc(after["utc"]) - utc(before["utc"])).total_seconds()
        if not steady(utc(after["utc"])) or not 0 < seconds < 30:
            continue
        for key in ("Queries", "Innodb_row_lock_time", "Innodb_row_lock_waits", "Innodb_buffer_pool_reads", "Innodb_buffer_pool_read_requests", "Innodb_os_log_written"):
            if key in before["status"] and key in after["status"]:
                rates[key].append((int(after["status"][key]) - int(before["status"][key])) / seconds)
    snapshots = [s for s in mysql if steady(utc(s["utc"]))]
    summary["resources"]["mysql"] = dict(samples=len(snapshots), counter_rates={k:distribution(v) for k,v in rates.items()},
        peak_connections=max((int(s["status"]["Threads_connected"]) for s in snapshots), default=None),
        peak_threads_running=max((int(s["status"]["Threads_running"]) for s in snapshots), default=None),
        peak_current_row_lock_waits=max((int(s["status"]["Innodb_row_lock_current_waits"]) for s in snapshots), default=None),
        peak_due_pending=max((s.get("owned_events",{}).get("due_pending",0) for s in snapshots), default=None),
        final_owned_event_snapshot=mysql[-1].get("owned_events") if mysql else None)
    completed_rates = []
    for before, after in zip(mysql, mysql[1:]):
        seconds = (utc(after["utc"]) - utc(before["utc"])).total_seconds()
        if steady(utc(after["utc"])) and 0 < seconds < 30 and before.get("owned_events") and after.get("owned_events"):
            completed_rates.append((after["owned_events"]["unique_completed"] - before["owned_events"]["unique_completed"]) / seconds)
    summary["resources"]["mysql"]["observed_unique_completion_rate"] = distribution(completed_rates)
    broker_path = directory / "broker-samples.jsonl"
    if broker_path.exists():
        broker = [b for b in lines(broker_path) if steady(utc(b["utc"])) and not b.get("error")]
        summary["resources"]["broker"] = dict(samples=len(broker), first_observed=broker[0]["utc"] if broker else None,
            backlog=distribution([b["backlog"] for b in broker]), delayed=distribution([b["delayed"] for b in broker if b.get("delayed") is not None]),
            unacked=distribution([b["unacked"] for b in broker]), consumers=sorted({b["consumers"] for b in broker}),
            redelivery_rate_per_second=distribution([b["redeliveryRatePerSecond"] for b in broker]))
    guest = lines(directory / "guest-resources.jsonl")
    summary["resources"]["guest"] = dict(samples=len(guest), failed_samples=sum(s["exitCode"] != 0 for s in guest), raw_proc_counters_retained=True)
    guest_cpu=[]
    previous_guest=None
    for sample in guest:
        cpu=next((line for line in sample.get("raw",[]) if line.startswith("cpu ")),None)
        if cpu is None:continue
        values=list(map(int,cpu.split()[1:]));total=sum(values[:8]);idle=values[3]+values[4]
        if previous_guest and steady(utc(sample["utc"])):
            delta=total-previous_guest[0];idle_delta=idle-previous_guest[1]
            if delta>0 and 0<=idle_delta<=delta:guest_cpu.append(100*(1-idle_delta/delta))
        previous_guest=(total,idle)
    summary["resources"]["guest"]["total_cpu_percent"] = distribution(guest_cpu)
    # Join actual entry access records; a cached controller status is insufficient.
    wanted = {r["Request"]:r for r in rows}
    routes = {}
    for line in (root / "entry/logs/access.jsonl").read_text(encoding="utf-8-sig").splitlines():
        if dataset["Run"] not in line:
            continue
        item = json.loads(line)
        if item.get("attempt") in wanted:
            if item["attempt"] in routes:
                raise ValueError("Unexpected duplicated access record / proxy retry")
            routes[item["attempt"]] = item
    by_route = collections.defaultdict(list)
    for request, item in routes.items():
        attempt = wanted[request]
        if attempt["Phase"] == "steady":
            by_route[(attempt["Trial"], attempt["Kind"], item["upstream"])].append(attempt)
    summary["upstreams"] = [dict(trial=t, kind=k, upstream=u, metrics=series(group,600)) for (t,k,u),group in sorted(by_route.items())]
    summary["entry_access_matches"] = len(routes)
    summary["attempts_started"] = sum(r["Error"] != "driver_capacity" for r in rows)
    summary["entry_missing_attempts"] = [r["Request"] for r in rows if r["Error"] != "driver_capacity" and r["Request"] not in routes]
    summary["wall_span_seconds"] = (last-first).total_seconds()
    summary["raw_result_state"] = read(directory / "result.json")["state"]
    summary["recorded_audits"] = [read(p) for p in sorted(directory.glob("recorded-audit-*.json"))]
    summary["limitations"] = ["same host shared by load generator, A, VM B, database, broker and entry", "no production capacity or independent physical-host claim", "initial resource samples omitted work child processes; corrected and retained", "formatted CPU counters reported zero; raw differences used", "query rates include Worker, monitoring and administrative queries; no per-request SQL attribution", "application pool waiting is not exposed by this runtime; no direct pool-wait measurement", "processed_at is not external commit visibility; mixed GETs can cause synchronous catchup"]
    path = directory / "analysis.json"
    path.write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(dict(output=str(path), pooled_read=summary["pooled_steady_read"], pooled_build=summary["pooled_steady_build"], raw_result_state=summary["raw_result_state"], entry_missing=len(summary["entry_missing_attempts"])), ensure_ascii=False))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("directory")
    analyze(parser.parse_args().directory)
