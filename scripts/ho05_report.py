"""HO05 offline audit. Arguments are the output and fresh phase evidence roots."""
import json
import math
import re
import sys
from collections import Counter, defaultdict
from pathlib import Path
from statistics import linear_regression, median

from hc03_report import rank, seconds, write
from ho01_report import check, parse
from ho04_report import MODES, audit, shutdown


def read(path):
    return json.loads(path.read_text(encoding="utf-8"))


def resources(trial, tables):
    rows = []
    for path in trial.glob("*.json"):
        if path.stem == "monitor":
            continue
        node = read(path)
        values = defaultdict(list)
        for p in node["Points"]:
            values[p["Name"]].append(p["Value"])
        cpu, = values["process_cpu_ns"]
        peak, = values["peak_working_set_bytes"]
        check(path, cpu >= 0 and peak > 0, "missing resource data")
        rows.append(dict(mode=trial.parent.name, trial=trial.name, role=node["Role"],
                         pid=node["PID"], cpu_ms=cpu/1e6, peak_mb=peak/2**20,
                         pool=node["Pool"]["MaxOpenConnections"], waits=node["Pool"]["WaitCount"]))
    tables["process"].extend(rows)


def stream(trial, tables, counts):
    case, number = trial.name.rsplit("-", 1)
    n = int(case.split("-")[2])
    rate = 50 if "stream50" in case else 20
    window = n//rate
    meta = read(trial/"verified.txt")
    due = seconds(meta["Due"])
    commits, identities, pids = {}, {}, set()
    locks = 0
    attempts = 0
    for role in ("w1", "w2"):
        node = read(trial/(role+".json"))
        pids.add(node["PID"])
        check(trial, node["Role"] == role and any(
            p["Name"] == "ready" and seconds(p["At"]) < due for p in node["Points"]), "late start")
        for b in node["Battles"] or []:
            attempts += 1
            event = b["Event"]
            identity = (b["World"], b["March"], b["Attacker"], b["Defender"], seconds(b["Due"])-due)
            check(trial, identities.setdefault(event, identity) == identity and
                  b["Source"] == "scan" and b["ClockValid"] and
                  b["Outcome"] in ("committed", "duplicate"), "attempt identity")
            stages = {s["Name"]: s["Elapsed"] for s in b["Stages"]}
            locks += stages["city_lock_1"] + stages["city_lock_2"]
            if b["Outcome"] == "committed":
                end = seconds(b["End"])-due
                check(trial, end >= identity[-1] and event not in commits, "commit")
                commits[event] = end
    arrivals = Counter(v[-1] for v in identities.values())
    check(trial, len(pids) == 2 and attempts == meta["Attempts"] == counts["march_attempt_scan"]
          and len(commits) == len(identities) == meta["Unique"] == n
          and len({v[2] for v in identities.values()}) == n and len({v[3] for v in identities.values()}) == 1
          and arrivals == {s: rate for s in range(window)}, "offered trajectory")
    ends = sorted(commits.values())
    completed = Counter(math.floor(v) for v in ends)
    waits = [end-identities[k][-1] for k, end in commits.items()]
    queue = []
    pending = 0
    key = dict(mode=trial.parent.name, case=case, round=int(number))
    for s in range(math.floor(ends[-1])+1):
        pending += arrivals[s]-completed[s]
        queue.append(pending)
        tables["timeline"].append(dict(**key, second=s+1, offered=arrivals[s],
                                       committed=completed[s], pending=pending))
    points = read(trial/"monitor.json")["Points"]
    questions, = [p["Value"] for p in points if p["Name"] == "questions"]
    check(trial, not pending and [p["Value"] for p in points if p["Name"] == "pending"][-1] == 0
          and abs(max(waits)*1000-meta["LastMS"]) < .01, "drain or tail")
    tables["stream"].append(dict(**key, rate=rate, window=window, unique=n, dup=attempts-n,
        questions=questions, lock_ms=locks/1e6, first=ends[0], last=ends[-1],
        longest=max(b-a for a,b in zip(ends, ends[1:])), p95=rank(waits), p99=rank(waits,99),
        worst=max(waits), peak=max(queue), remaining=queue[window-1],
        slope=linear_regression(range(window),queue[:window]).slope,
        drain=max(0,ends[-1]-window), after_last_due=ends[-1]-window+1))
    return identities


def paired(folder, case, rounds, tables, runs):
    for i in rounds:
        group = []
        trajectory = None
        for mode in MODES:
            trial = folder/mode/f"ho-{case}-{i}"
            resources(trial, tables)
            if not case.endswith("two"):
                group.append(audit(trial, case, mode, tables))
                continue
            meta = read(trial/"coord.txt")
            group.append(meta)
            counts = meta["counts"]
            check(trial, meta["mode"] == ("coord" if mode == "coord" else "local")
                  and counts["worker_start"] == 2 and not counts.get("redis_scan_fallback")
                  and not counts.get("redis_lease_lost")
                  and bool(counts.get("redis_scan_completed")) == (mode == "coord"), "coordination")
            if case.startswith("stream"):
                identity = stream(trial, tables, counts)
            else:
                attempts, timeline = [], []
                row = parse(trial, attempts, [], timeline, [], [])
                check(trial, row["attempts"] == counts["march_attempt_scan"]
                      and row["scan"] == row["arrivals"], "scanner accounting")
                identity = {(a["event"],a["march"],a["src"],a["dst"]) for a in attempts}
                row["locks_ms"] = sum(a["first_lock"]+a["second_lock"] for a in attempts)
                tables["matrix"].append(dict(mode=mode, **row))
                tables["burst"].extend(dict(mode=mode, **x) for x in timeline)
            check(trial, trajectory is None or trajectory == identity, "unpaired events")
            trajectory = identity
        run = group[0]["run"]
        check(case, len(run) == 40 and run not in runs and all(g["run"] == run for g in group)
              and not group[0]["cursor"] and group[1]["cursor"].get("completed")
              and group[1]["cursor"] == group[2]["cursor"], "Redis identity or rollback")
        runs.add(run)


def summarize(tables):
    # Keep unsuccessful first responses in the latency distribution.
    for mode in MODES:
        first = [r for r in tables.get("commands", []) if r["mode"] == mode
                 and r["phase"] == "first" and not r["trial"].endswith("-0")]
        if first:
            check(mode, len(first) == 20 and all(int(r["status"]) in (200,503) for r in first),
                  "first commands")
            durations = [r["duration_ms"] for r in first]
            tables["first"].append(dict(mode=mode, total=len(first),
                accepted=sum(int(r["status"]) == 200 for r in first), p95=rank(durations),
                worst=max(durations)))
    trials = defaultdict(list)
    for r in tables["process"]:
        case, number = r["trial"].rsplit("-", 1)
        if int(number):
            trials[r["batch"], case, int(number), r["mode"]].append(r)
    for (batch,case,i,mode), rows in trials.items():
        check(case, len({r["pid"] for r in rows}) == len(rows), "repeated process")
        tables["resource_totals"].append(dict(batch=batch, case=case, round=i, mode=mode,
            pool=sum(r["pool"] for r in rows), waits=sum(r["waits"] for r in rows),
            cpu_ms=sum(r["cpu_ms"] for r in rows), peak_sum_mib=sum(r["peak_mb"] for r in rows)))


def compare(tables):
    fields = {"matrix": ("scan_dup","questions","locks_ms","last","drain","build","train"),
              "mixed": ("LastMS","defender_p95","attacker_p95","unrelated_p95","build_ms","train_ms"),
              "legal": ("last","legal503","accepted"), "broker": ("train_ms","build_ms","LastMS"),
              "stream": ("dup","questions","lock_ms","remaining","drain","worst","slope")}
    for table, keys in fields.items():
        by_case = defaultdict(list)
        for row in tables.get(table, []):
            if row["round"]:
                by_case[row["case"]].append(row)
        for case, rows in by_case.items():
            for k in keys:
                a,b,c = [[r[k] for r in rows if r["mode"] == m] for m in MODES]
                bases = [(x+y)/2 for x,y in zip(a,c,strict=True)]
                changes = [100*(v/z-1) for v,z in zip(b,bases,strict=True) if z]
                tables["pairs"].append(dict(case=case, metric=k, n=len(b), local=median(a),
                    coord=median(b), back=median(c), change_pct=median(changes) if len(changes)==len(b) else None,
                    delta=median([v-z for v,z in zip(b,bases)]), lower=sum(v<z for v,z in zip(b,bases)),
                    max_coord=max(b), min_control=min(a+c), max_control=max(a+c)))


def main(out, *phases):
    tables = defaultdict(list)
    runs = set()
    seen = set()
    for root in map(Path, phases):
        offsets = {k: len(v) for k,v in tables.items()}
        phase = root.name.split("-")[0]
        check(root, phase not in seen, "multiple batches for same phase")
        seen.add(phase)
        if phase == "ho05short":
            for name in ("stream", "stream50"):
                paired(root/"short", name+"-100-false-two", range(4), tables, runs)
        elif phase.startswith("ho05long"):
            name, n = {"ho05long20": ("stream",1200), "ho05long50": ("stream50",3000)}[phase]
            log = (root/"long.log").read_text(encoding="utf-8-sig")
            sent, accepted, elapsed = re.search(r"staged=(\d+) accepted=(\d+) seconds=([.\d]+)",log).groups()
            check(root, int(sent)==int(accepted)==n and float(elapsed)>0, "generator")
            tables["generator"].append(dict(phase=phase, sent=sent, accepted=accepted,
                seconds=elapsed, issued_s=int(sent)/float(elapsed), accepted_s=int(accepted)/float(elapsed)))
            paired(root/"long", f"{name}-{n}-false-two", range(4), tables, runs)
        elif phase == "ho05guard":
            paired(root/"guard", "high-50-guard100", range(6), tables, runs)
        elif phase == "ho05matrix":
            for case in ("low-100-true-two","high-100-true-two","spread-129-true-two",
                         "high-50-guard100","legal-100-legal2"):
                paired(root/"matrix", case, range(6), tables, runs)
        elif phase == "ho05broker":
            for i in range(6):
                for mode in MODES:
                    trial = root/"shutdown"/mode/f"broker-swap-pulsar-{i}"
                    resources(trial,tables)
                    tables["broker"].append(dict(mode=mode, **shutdown(trial)))
            check(root, "--- PASS: TestHO04Rollback" in (root/"rollback.log").read_text(), "rollback")
        else:
            raise ValueError(phase)
        for k,rows in tables.items():
            for r in rows[offsets.get(k,0):]:
                r["batch"] = root.name
    summarize(tables)
    compare(tables)
    dest = Path(out)
    dest.mkdir(parents=True, exist_ok=True)
    for name, rows in tables.items():
        write(dest/(name+".csv"), rows)
        print(name,len(rows))


if __name__ == "__main__":
    main(*sys.argv[1:])
