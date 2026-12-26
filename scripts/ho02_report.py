"""Audit HO02 pairs. Run with py -B scripts/ho02_report.py OUT RUN/matrix."""
import json
import sys
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median

from hc03_report import rank, seconds, write
from ho01_report import check, parse

CASES = ("low-100-false-two", "high-100-false-two", "spread-100-false-two",
         "low-100-true-two", "spread-129-true-two", "legal-100-legal2")
MODES = ("local", "probe", "coord", "back")


def audit(trial, mode, tables):
    # Reuse HO01's checks on original events, timing and HTTP/DB agreement.
    streams = [[] for _ in range(5)]
    row = parse(trial, *streams)
    for name, records in zip(("attempts", "commands", "seconds", "requests", "edges"), streams):
        for record in records:
            tables[name].append(dict(mode=mode, **record))
    row["mode"] = mode
    meta = json.loads((trial/"scan.txt").read_text())
    check(trial, meta["mode"] == mode and len(meta["run"]) == 40, "mode or Redis identity")
    due = seconds(json.loads((trial/("legal.txt" if "legal" in trial.name else "verified.txt")).read_text())["Due"])
    counts = Counter()
    pages = []
    cycles = []
    stopped = 0
    for role in ("w1", "w2"):
        node = json.loads((trial/(role+".json")).read_text())
        check(trial, node["TrackPages"] and node["Pool"]["MaxOpenConnections"] == 12, "worker config")
        metrics = defaultdict(list)
        for p in node["Points"]:
            counts[p["Name"]] += 1
            metrics[p["Name"]].append(p)
        check(trial, len(metrics["worker_start"]) == 1 and
              len(metrics["redis_probe_ok"]) >= int(mode in ("probe", "coord")), "missing worker/probe")
        first, last, sizes = (metrics["page_"+key] for key in ("first", "last", "size"))
        check(trial, len(first) == len(last) == len(sizes), "partial page")
        for a, b, size in zip(first, last, sizes):
            check(trial, 0 < a["Value"] <= b["Value"] and 0 < size["Value"] <= 64, "invalid page")
            pages.append(dict(trial=trial.name, mode=mode, role=role, ms=1000*(seconds(a["At"])-due),
                              first=a["Value"], last=b["Value"], queues=size["Value"]))
        starts, ends = metrics["redis_scan_started"], metrics["redis_scan_completed"]
        if len(starts) != len(ends):
            # Shutdown can interrupt the next empty scan after the final
            # committed page. Never infer a successful cursor update from it.
            check(trial, len(starts) == len(ends)+1, "missing page start")
            at = 1000*(seconds(starts[-1]["At"])-due)
            check(trial, at >= row["drain"]+150
                  and not any(seconds(p["At"]) >= seconds(starts[-1]["At"]) for p in sizes),
                  "unfinished work at shutdown")
            stopped += 1
        for start, end in zip(metrics["redis_scan_started"], metrics["redis_scan_completed"]):
            cycles.append(dict(trial=trial.name, mode=mode, role=role,
                                         start=1000*(seconds(start["At"])-due),
                                         duration=1000*(seconds(end["At"])-seconds(start["At"]))))
    check(trial, pages and not any(counts[k] for k in (
        "redis_lease_lost", "redis_lease_unknown", "redis_scan_fallback", "redis_scan_degraded")),
        "unexpected degraded run")
    pages.sort(key=lambda p: p["ms"])
    tables["pages"].extend(pages)
    cmd = Counter(meta["commands"])
    completed = counts["redis_scan_completed"]
    if mode == "coord":
        check(trial, completed > 0 and completed == counts["redis_scan_precommit"] ==
              counts["redis_scan_started"]-stopped == cmd["hset"] and cmd["eval"] > 0, "incomplete shared page")
        check(trial, {"city","world","next_at"} <= meta["cursor"].keys(), "missing cursor")
        # Infer the next cursor from the scanner's full-page rule, then
        # cross-check the next discovery, completed writes and final hash.
        cycles.sort(key=lambda c: c["start"])
        cursor = dispatched = found = 0
        for c in cycles:
            def belongs(sample, key):
                return (c["role"] == sample["role"] and
                        c["start"] <= sample[key] <= c["start"]+c["duration"]+0.001)
            batch = [page for page in pages if belongs(page, "ms")]
            attempts = [a for a in streams[0] if belongs(a, "start")]
            check(trial, len(batch) <= 1 and (batch or not attempts), "invalid scan window")
            n = batch[0]["queues"] if batch else 0
            if n:
                check(trial, batch[0]["first"] > cursor, "did not advance full page")
            after = batch[0]["last"] if n == 64 else 0
            c.update(before=cursor, after=after, queues=n, attempts=len(attempts),
                     commits=sum(a["outcome"] == "committed" for a in attempts))
            cursor = after
            dispatched += len(attempts)
            found += len(batch)
        check(trial, found == len(pages) and int(meta["cursor"]["city"]) == cursor
              and dispatched == sum(a["source"]=="scan" for a in streams[0]), "cursor/dispatch mismatch")
        tables["cycles"].extend(cycles)
    else:
        check(trial, not completed and not cmd["eval"] and not cmd["set"], "unexpected lease")
    if mode in ("local", "back"):
        check(trial, not cmd["ping"], "Redis enabled in local control")
    row.update(stopped_empty=stopped, renewals=cmd["pexpire"], evals=cmd["eval"], pings=cmd["ping"],
               acquisitions=counts["redis_lease_acquired"], busy=counts["redis_lease_busy"],
               completed=completed, pages=len(pages), queues=sum(p["queues"] for p in pages),
               lock_ms=sum(v["first_lock"]+v["second_lock"] for v in streams[0]))
    return row, meta


def compare(case, rows):
    formal = {m:[r for r in rows if r["mode"] == m and r["round"]] for m in MODES}
    result = {"case":case}
    for key in ("scan_dup","last","drain","build","train","questions","lock_ms"):
        for mode, group in formal.items():
            values = [r[key] for r in group]
            result[key+"_"+mode] = None if None in values else median(values)
        base = result[key+"_local"]
        for variant in ("coord","back"):
            result[key+"_pct_"+variant] = (100*(result[key+"_"+variant]/base-1) if base else None)
    pairs = list(zip(formal["local"],formal["coord"]))
    result["wins"] = sum(a["scan_dup"] > b["scan_dup"] for a,b in pairs)
    result["paired_reduction"] = median(100*(a["scan_dup"]-b["scan_dup"])/a["scan_dup"]
                                         if a["scan_dup"] else 0 for a,b in pairs)
    for mode, group in formal.items():
        for key in ("legal503","evals","renewals","hits","samples","completed","pool_wait"):
            result[key+"_"+mode] = sum(r[key] for r in group)
    for key in ("questions", "lock_ms"):
        # Conservative baseline envelope over both local controls.
        result[key+"_clear"] = max(r[key] for r in formal["coord"]) < min(
            r[key] for r in formal["local"]+formal["back"])
    return result


def main(out, root):
    tables = defaultdict(list)
    runs = set()
    for case in CASES:
        rows = []
        for i in range(6):
            batch = []
            for mode in MODES:
                trial = Path(root)/mode/f"ho-{case}-{i}"
                row, meta = audit(trial, mode, tables)
                rows.append(row)
                batch.append(meta)
            run = batch[0]["run"]
            check(trial, run not in runs and all(b["run"] == run for b in batch), "unpaired Redis")
            check(trial, not batch[0]["cursor"] and not batch[1]["cursor"] and
                  batch[2]["cursor"] == batch[3]["cursor"], "cursor changed on rollback")
            runs.add(run)
        tables["trials"].extend(rows)
        tables["pairs"].append(compare(case, rows))
    for mode in MODES:
        first = [r for r in tables["commands"] if r["mode"] == mode and r["phase"] == "first"
                 and not r["trial"].endswith("-0")]
        check(mode, len(first)==20, "wrong legal sample size")
        tables["legal"].append(dict(mode=mode, requests=len(first), backlog=sum(r["status"]=="503" for r in first),
                                    p95=rank([r["duration_ms"] for r in first],95),
                                    worst=max(r["duration_ms"] for r in first)))
    legal = {r["mode"]:r for r in tables["legal"]}
    for mode in MODES:
        check(mode, legal[mode]["backlog"] == sum(
            r["legal503"] for r in tables["trials"] if r["mode"] == mode and r["round"]),
            "HTTP backlog count mismatch")
    for pair in tables["pairs"]:
        latency = ("last", "drain", "build", "train")
        drift = any(abs(pair[k+"_pct_back"] or 0) > 10 for k in latency)
        safe = all((pair[k+"_pct_coord"] or 0) <= 10 for k in latency)
        if pair["case"].startswith("legal"):
            drift |= abs(legal["back"]["p95"]/legal["local"]["p95"]-1) > .10
            safe &= (legal["coord"]["p95"] <= 1.1*legal["local"]["p95"] and
                     legal["coord"]["backlog"] <= legal["local"]["backlog"])
        reduced = pair["paired_reduction"] >= 30 and pair["wins"] >= 4
        cost = pair["lock_ms_clear"] or pair["questions_clear"]
        pair["screen"] = ("uncertain" if drift else
                          "pass" if safe and cost and reduced else "reject")
    dest = Path(out)
    dest.mkdir(parents=True, exist_ok=True)
    for name, records in tables.items():
        if records:
            write(dest/(name+".csv"),records)
    print(len(runs),"paired runs,",len(tables["trials"]),"verified rounds")


if __name__ == "__main__":
    main(*sys.argv[1:])
