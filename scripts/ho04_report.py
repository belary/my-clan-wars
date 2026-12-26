"""Audit HO04. py -B scripts/ho04_report.py OUT MIX/matrix [STOP/shutdown]"""
import json
import sys
from collections import Counter, defaultdict
from pathlib import Path
from statistics import median

from hc03_report import parse, rank, write
from ho01_report import check, parse as legal_trial

MODES = ("local", "coord", "back")


def shutdown(trial):
    row, _ = parse(trial)
    claims = json.loads((trial/"claims.txt").read_text())
    node = json.loads((trial/"broker.json").read_text())
    counts = Counter(p["Name"] for p in node["Points"])
    check(trial, counts["publish_claim"] == sum(c["Attempts"] for c in claims)
          and counts["publish_receipt"] == sum(c["Published"] for c in claims)
          and not counts["redis_scan_fallback"]
          and bool(counts["redis_scan_completed"]) == (trial.parent.name == "coord"),
          "outbox counts or scan mode")
    row.pop("pages")
    row.pop("first_scan")
    row["shared_pages"] = counts["redis_scan_completed"]
    pending = [c for c in claims if c["Attempts"] and not c["Published"]]
    check(trial, len({c["ID"] for c in claims}) == len(claims) and
          sum(c["Kind"] == 3 and c["Status"] == 1 and c["Published"] for c in claims) == 20
          and all(c["Kind"] == 4 and c["Status"] == 0 for c in pending), "claim identity")
    check(trial, row["queue_depth"] == 8 and row["ack"] == row["received"] == 22 and
          row["nack"] == row["full"] and not row["invalid_wake"] and
          row["publish_failed"] == row["publish_failed_after_ack"] == len(pending),
          "unexpected shutdown")
    return dict(**row, claims=sum(c["Attempts"] for c in claims),
                open_ids=" ".join(str(c["ID"]) for c in pending))


def audit(trial, case, mode, tables):
    meta = json.loads((trial/"coord.txt").read_text())
    c = meta["counts"]
    check(trial, meta["mode"] == ("coord" if mode == "coord" else "local") and
          c["worker_start"] == 2 and not c.get("redis_scan_fallback") and
          bool(c.get("redis_scan_completed")) == (mode == "coord"), "scan mode")
    if case.startswith("legal"):
        streams = [[] for _ in range(5)]
        row = legal_trial(trial, *streams)
        for command in streams[1]:
            tables["commands"].append(dict(mode=mode, **command))
        tables["legal"].append(dict(mode=mode, **row))
    else:
        row, _ = parse(trial, dual_mix=True)
        check(trial, row["scan"] == 50 and row["Attempts"] == c["march_attempt_scan"]
              and row["build_ms"] and row["train_ms"] and row["reads"] == 300 and
              row["invalidated"] == (102 if "guard" in case else 0), "mixed accounting")
        row.pop("pages")
        row.pop("first_scan")
        row["nonempty_pages"] = c["page_size"]
        row["shared_pages"] = c.get("redis_scan_completed", 0)
        tables["mixed"].append(dict(mode=mode, **row))
    return meta


def main(out, mix, stop=None):
    tables = defaultdict(list)
    seen = set()
    for case in ("high-50-db100", "high-50-guard100", "legal-100-legal2", "legal-100-retry2"):
        for i in range(4):
            group = [audit(Path(mix)/m/f"ho-{case}-{i}", case, m, tables) for m in MODES]
            run = group[0]["run"]
            check(case, len(run) == 40 and run not in seen and all(g["run"] == run for g in group)
                  and not group[0]["cursor"] and group[1]["cursor"].get("completed")
                  and group[1]["cursor"] == group[2]["cursor"], "rollback or Redis identity")
            seen.add(run)
    for m in MODES:
        if stop:
            for i in range(4):
                row = shutdown(Path(stop)/m/f"broker-swap-pulsar-{i}")
                tables["shutdown"].append(dict(mode=m, **row))
        for case in ("legal2", "retry2"):
            first = [c for c in tables["commands"] if c["mode"] == m and case in c["trial"]
                     and not c["trial"].endswith("-0") and c["phase"] == "first"]
            check(case, len(first) == 12, "missing requests")
            tables["requests"].append(dict(case=case, mode=m, backlog=sum(c["status"] == "503" for c in first),
                                           p95=rank([c["duration_ms"] for c in first]),
                                           sql=median(c["statements"] for c in first)))
    dest = Path(out)
    dest.mkdir(parents=True, exist_ok=True)
    for name, rows in tables.items():
        write(dest/(name+".csv"), rows)
        print(name, len(rows))


if __name__ == "__main__":
    main(*sys.argv[1:])
