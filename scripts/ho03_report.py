"""Audit HO03. Usage: py -B scripts/ho03_report.py OUT RUN/matrix [REPEAT/matrix ...]."""
import json
import sys
from collections import defaultdict
from pathlib import Path
from statistics import median

from hc03_report import rank, write
from ho01_report import check, parse

HOT = "low-100-false-api"
CASES = (HOT, "low-100-true-api", "spread-100-false-api", "high-100-false-api",
         "legal-100-legal2", "legal-100-retry2", "legal-1-alone", "legal-0-idle")
DELAYS = {"off": 0, "short": 5000, "long": 20000, "back": 0}


def audit(trial, mode, batch, tables):
    streams = [[] for _ in range(5)]
    row = parse(trial, *streams, allow_yield=bool(DELAYS[mode]))
    ends = [a["end"] for a in streams[0] if a["outcome"] == "committed"]
    for req in streams[3]:
        req["remaining"] = sum(end > req["start"]+req["elapsed"] for end in ends)
        check(trial, req["lock_checks"] <= 65 and
              (req["status"] != 503 or req["lock_checks"] == 65), "catchup budget")
    for command in streams[1]:
        command["remaining"] = sum(end > command["end_ms"] for end in ends)
    for name, records in zip(("attempts", "commands", "seconds", "requests", "edges"), streams):
        tables[name].extend(dict(batch=batch, mode=mode, **r) for r in records)
    row.update(batch=batch, mode=mode, reads=0, done=0, wait_ms=0,
               lock_ms=sum(a["first_lock"]+a["second_lock"] for a in streams[0]))
    accepted = []
    for path in trial.glob("*.json"):
        node = json.loads(path.read_text())
        if path.stem.startswith("w"):
            check(trial, node["TrackPages"] and node["Pool"]["MaxOpenConnections"] == 12,
                  "missing real worker")
        pts = defaultdict(list)
        for p in node["Points"]:
            pts[p["Name"]].append(p["Value"])
            if p["Name"].startswith("accepted/"):
                accepted.append(p["Value"]/1e6)
                tables["accepted"].append(dict(batch=batch, trial=trial.name, mode=mode,
                                               actor=p["Name"].split("/")[1], elapsed_ms=accepted[-1]))
            check(trial, not p["Name"].startswith("redis_lease_"), "unexpected lease")
        # Only the defender can encounter two consecutive primary arrivals
        # in these fixtures. Its retry runs after drain, with a fresh context.
        delays, waits = pts["yield_delay_us"], pts["yield_wait"]
        done = len(pts["yield_done"])
        d = DELAYS[mode]
        duplicates = sum(b["Outcome"] == "duplicate" for b in node["Battles"] or [])
        check(trial, len(delays) == len(waits) == done+len(pts["yield_active"])
              and len(delays) <= min(4, duplicates) and sum(delays) <= 80000,
              "yield accounting")
        if delays:
            check(trial, d and path.stem.startswith("api") and row["arrivals"] == 100
                  and all(.8*d <= v <= 1.2*d for v in delays), "delay outside experiment")
            tables["waits"].append(dict(batch=batch, trial=trial.name, mode=mode, role=path.stem,
                                        planned_us=sum(delays), elapsed_ms=sum(waits)/1e6,
                                        reads=len(delays), completed=done, overshoot=sum(waits)>80000000))
        row["reads"] += len(delays)
        row["done"] += done
        row["wait_ms"] += sum(waits)/1e6
    row["final_max"] = max(accepted, default=None)
    if row["accepted"] is not None:
        check(trial, len(accepted) == row["accepted"], "missing acceptance")
    return row


def summarize(case, groups, tables):
    base = groups["off"]
    for mode, rows in groups.items():
        s = dict(case=case, mode=mode, rounds=len(rows))
        for k in ("api_dup", "scan_dup", "api", "attempts", "dependency", "last", "drain",
                  "build", "train", "questions", "lock_ms"):
            values = [r[k] for r in rows]
            s[k] = median(values) if None not in values else None
        for k in ("reads", "done", "wait_ms", "legal503", "backlog", "accepted"):
            s[k] = sum(r[k] or 0 for r in rows)
        first = [r for r in tables["commands"] if r["mode"] == mode and r["phase"] == "first"
                 and r["trial"].rsplit("-", 1)[0] == "ho-"+case and not r["trial"].endswith("-0")]
        s["p95"] = rank([r["duration_ms"] for r in first])
        s["final_p95"] = rank([r["elapsed_ms"] for r in tables["accepted"] if r["mode"] == mode
                               and r["trial"].rsplit("-", 1)[0] == "ho-"+case
                               and not r["trial"].endswith("-0")])
        for k in ("duplicate_city_lock_1_total", "duplicate_city_lock_2_total"):
            s[k] = median(r[k] for r in rows)
        check(case, s["legal503"] == sum(r["status"] == "503" for r in first), "503 mismatch")
        if first:
            for actor in ("source", "defender", "training", "march"):
                a = [r for r in first if r["actor"] == actor]
                tables["legal"].append(dict(case=case, mode=mode, actor=actor, n=len(a),
                                            p95=rank([r["duration_ms"] for r in a]),
                                            backlog=sum(r["status"] == "503" for r in a),
                                            sql=median(r["statements"] for r in a)))
        reductions = [100*(1-b["api_dup"]/a["api_dup"]) if a["api_dup"] else 0
                      for a, b in zip(base, rows)]
        s.update(wins=sum(x > 0 for x in reductions), reduction=median(reductions),
                 worst=min(reductions))
        for k in ("lock_ms", "questions"):
            s[k+"_clear"] = max(r[k] for r in rows) < min(r[k] for r in base+groups["back"])
        tables["summary"].append(s)


def main(out, *roots):
    tables = defaultdict(list)
    check(out, roots and len(set(Path(r).resolve() for r in roots)) == len(roots), "invalid batches")
    for root in roots:
        seen = {trial.name[3:].rsplit("-", 1)[0] for trial in Path(root).glob("*/ho-*")}
        check(root, seen and seen.issubset(CASES), "unknown or empty batch")
    for case in CASES:
        groups = defaultdict(list)
        for batch, root in enumerate(roots):
            if batch and not any(Path(root).glob(f"*/ho-{case}-*")):
                continue
            for i in range(6):
                for mode in DELAYS:
                    path = Path(root)/mode/f"ho-{case}-{i}"
                    row = audit(path, mode, batch, tables)
                    tables["trials"].append(row)
                    if i:
                        groups[mode].append(row)
        summarize(case, groups, tables)
    for mode in ("short", "long"):
        results = {(r["case"], r["mode"]): r for r in tables["summary"]}
        hot = results[HOT, mode]
        for case, key in ((HOT, "api_dup"), (HOT, "last"), (HOT, "questions"), (HOT, "lock_ms"),
                          ("low-100-true-api", "build"), ("low-100-true-api", "train"),
                          ("spread-100-false-api", "drain"), ("high-100-false-api", "last"),
                          ("legal-100-legal2", "p95"), ("legal-100-retry2", "p95")):
            base, candidate, back = (results[case, m][key] for m in ("off", mode, "back"))
            tables["checks"].append(dict(mode=mode, case=case, metric=key, base=base,
                                         candidate=candidate, back=back,
                                         change_pct=100*(candidate/base-1) if base else None,
                                         drift_pct=100*(back/base-1) if base else None))
        print(mode, "paired median reduction", round(hot["reduction"], 2),
              "wins", hot["wins"], "/", hot["rounds"],
              "clear cost reduction", hot["questions_clear"] or hot["lock_ms_clear"])
    dest = Path(out)
    dest.mkdir(parents=True, exist_ok=True)
    for name, rows in tables.items():
        if rows:
            write(dest/(name+".csv"), rows)
    print(len(tables["trials"]), "verified rounds")


if __name__ == "__main__":
    main(*sys.argv[1:])
