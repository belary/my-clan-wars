"""HO01 offline audit. Usage: py scripts/ho01_report.py OUT MATRIX LEGAL."""
import json
import statistics
import sys
from collections import Counter, defaultdict
from pathlib import Path

from hc03_report import rank, seconds, write


def cases():
    for layout in ("low", "high", "spread"):
        for mode in ("scan", "two", "oneapi", "api", "early", "late"):
            yield f"ho-{layout}-100-false-{mode}"
    yield "ho-low-100-false-bare"
    for layout in ("low", "spread"):
        for n in (63, 64, 65, 100, 129):
            if layout == "spread" or n != 129:
                yield f"ho-{layout}-{n}-true-two"
    for mode in ("api", "bare"):
        yield "ho-low-1-false-"+mode
    for n, modes in [(0, ("idle", "idlebare")), (1, ("alone",)),
                     (100, ("legal1", "legal2", "retry1", "retry2"))]:
        for mode in modes:
            yield f"ho-legal-{n}-{mode}"


def check(trial, condition, reason):
    if not condition:
        raise ValueError(f"{trial}: {reason}")


def parse(trial, attempts, commands, timeline, requests, edges, *, allow_yield=False):
    case, number = trial.name.rsplit("-", 1)
    parts = case.split("-")
    mode, count = parts[-1], int(parts[2])
    legal = parts[1] == "legal"
    bare = mode in ("bare", "idlebare")
    if legal or not bare:
        meta = json.loads((trial/("legal.txt" if legal else "verified.txt")).read_text())
        check(trial, meta["Unique"] == count, "wrong reference size")
        due = seconds(meta["Due"])
    else:
        due = seconds((trial/"bare.txt").read_text())

    def ms(raw):
        return 1000*(seconds(raw)-due)

    nodes = {p.stem: json.loads(p.read_text()) for p in trial.glob("*.json")}
    roles = {"monitor", "w1", "w2"}
    if mode == "alone":
        roles = {"monitor"}
    if mode == "scan":
        roles.remove("w2")
    if mode not in ("two", "scan"):
        roles.add("api1")
    if mode in ("early", "late", "bare", "api", "legal2", "retry2"):
        roles.add("api2")
    check(trial, nodes.keys() == roles, "missing or unexpected child")
    check(trial, len({node["PID"] for node in nodes.values()}) == len(nodes),
          "repeated PID within a trial")
    by_event = defaultdict(list)
    points = defaultdict(list)
    outcomes = Counter()
    locks = defaultdict(list)
    waits = 0
    for role, node in nodes.items():
        check(trial, node["Role"] == role and node["PID"] > 0, "bad role")
        waits += node["Pool"]["WaitCount"]
        if role != "monitor":
            check(trial, any(p["Name"] == "ready" and ms(p["At"]) < 0
                             for p in node["Points"]), "late start")
        if not legal and role.startswith("api"):
            metrics = defaultdict(list)
            for p in node["Points"]:
                metrics[p["Name"]].append(p)
            check(trial, len(metrics["command"]) == len(metrics["probe_start"]) == 1,
                  "missing probe timing")
            response = metrics["command"][0]
            observed = node["Battles"] or []
            # In this fixture every arrival is a direct head (no dependency).
            # mutate and processScopedHead each call timedLock once per pass.
            probes = len(metrics["march_probe_catchup"])
            idle = len(metrics["head_idle_catchup"])
            visits = len(metrics["lock_queries"]) - probes - idle
            if not bare:
                skipped = len(metrics["yield_done"]) if allow_yield else 0
                check(trial, probes == len(observed) and visits == probes+idle+1+skipped,
                      "unexpected head traversal")
            requests.append(dict(trial=trial.name, role=role, start=ms(metrics["probe_start"][0]["At"]),
                                 elapsed=response["Value"]/1e6, status=503 if metrics["backlog"] else 409,
                                 lock_checks=None if bare else visits,
                                 probes=None if bare else probes, idle=None if bare else idle,
                                 committed=None if bare else sum(b["Outcome"]=="committed" for b in observed),
                                 last_event=observed[-1]["Event"] if observed else None))
        for p in node["Points"]:
            points[p["Name"]].append((ms(p["At"]), p["Value"]))
        for i, b in enumerate(node["Battles"] or [], 1):
            source, result = b["Source"], b["Outcome"]
            check(trial, source == ("scan" if role.startswith("w") else "catchup")
                  and (result in ("committed", "duplicate") or (legal and result == "dependency")) and b["ClockValid"]
                  and ms(b["Due"]) == 0, "unexpected transaction")
            by_event[b["World"], b["Event"]].append(b)
            outcomes[source, result] += 1
            stages = {s["Name"]: s["Elapsed"]/1e6 for s in b["Stages"]}
            for k in ("city_lock_1", "city_lock_2"):
                locks[result, k].append(stages[k])
            attempts.append(dict(trial=trial.name, role=role, seq=i, source=source,
                                 outcome=result, world=b["World"], event=b["Event"],
                                 march=b["March"], src=b["Attacker"], dst=b["Defender"],
                                 start=ms(b["Start"]), end=ms(b["End"]), probe=b["Probe"]/1e6,
                                 first_lock=stages["city_lock_1"], second_lock=stages["city_lock_2"]))
    check(trial, len(by_event) == (0 if bare else count), "missing events")
    if not bare and not legal:
        check(trial, outcomes.total() == meta["Attempts"], "incomplete attempt stream")
    ends, overlap = [], 0
    for group in by_event.values():
        winners = [b for b in group if b["Outcome"] == "committed"]
        check(trial, len(winners) == 1 and len({(b["March"], b["Attacker"], b["Defender"])
              for b in group}) == 1, "unmatched attempt")
        end = ms(winners[0]["End"])
        ends.append(end)
        overlap += sum(ms(b["Start"]) < end for b in group if b["Outcome"] == "duplicate")
    ends.sort()
    if ends and not legal:
        check(trial, abs(ends[-1]-meta["LastMS"]) < 0.01, "clock mismatch")
    # A sampled city can be contested by several transactions. Keep all
    # overlapping candidate events rather than assigning a guessed blocker.
    cities = defaultdict(list)
    for (_, event), group in by_event.items():
        for b in group:
            for city in (b["Attacker"], b["Defender"]):
                cities[str(city)].append((ms(b["Start"]), ms(b["End"]), event))
    for key, samples in points.items():
        if not key.startswith("edge/"):
            continue
        _, requester, blocker, table, record = key.split("/", 4)
        for when, _ in samples:
            candidates = {event for lo, hi, event in cities.get(record, [])
                          if table == "city" and lo <= when <= hi}
            edges.append(dict(trial=trial.name, at=when, requester=requester, blocker=blocker,
                              table=table, record=record, candidates=" ".join(map(str, sorted(candidates)))))
    pending = points["pending"]
    check(trial, pending and pending[-1][1] == 0 and len(points["questions"]) == 1,
          "missing monitor or drain")
    probes = len(points["backlog"])+len(points["expected_reject"])
    check(trial, probes == (0 if legal else len(roles & {"api1", "api2"})), "probe count")
    http = {}
    for name, events in list(points.items()):
        if name.startswith("http/"):
            _, kind, phase, status, code = name.split("/")
            check(trial, len(events) == 1, "duplicate HTTP phase")
            expected = {"200": "", "409": "request_id_conflict", "503": "queue_backlog"}
            check(trial, (phase == "check" and status == "404") or
                  (phase != "check" and expected.get(status) == code), "HTTP status/code mismatch")
            http[kind, phase] = int(status)
            sql=points[f"sql/{kind}/{phase}"]
            check(trial, len(sql)==1 and sql[0][1]>0, "missing request SQL")
            commands.append(dict(statements=sql[0][1], trial=trial.name, actor=kind, phase=phase, status=status,
                                 code=code, end_ms=events[0][0], duration_ms=events[0][1]/1e6))
    if legal:
        accepted = 0
        for kind in ("defender", "source", "training", "march"):
            first = http[kind, "first"]
            check(trial, first in (200, 503), "illegal HTTP result")
            if first == 200 or http.get((kind, "retry")) == 200:
                if kind in ("training", "march"):
                    check(trial, http[kind, "result"] == 200, "missing receipt")
                accepted += 1
                check(trial, http[kind, "replay"] == 200 and http[kind, "conflict"] == 409
                      and len(points["accepted/"+kind]) == 1, "incomplete recovery")
        if mode.startswith("retry") or count < 100:
            check(trial, accepted == 4, "unresolved commands")
        check(trial, accepted == meta["Accepted"], "HTTP/DB mismatch")
    for second in range(1, int(pending[-1][0]/1000)+2):
        if ends:
            timeline.append(dict(trial=trial.name, second=second,
                                 remaining=sum(v > second*1000 for v in ends)))
    for name in ("build_visible", "train_visible"):
        check(trial, len(points[name]) == int("true" in parts), "cold control")
    def visible(k):
        return points[k][0][0] if points[k] else None
    intervals = [b[0]-a[0] for a,b in zip(pending, pending[1:])]
    row = dict(case=case, round=int(number), arrivals=count, attempts=None if bare else outcomes.total(),
               scan=outcomes["scan","committed"], scan_dup=outcomes["scan","duplicate"],
               api=outcomes["catchup","committed"], api_dup=outcomes["catchup","duplicate"],
               dependency=outcomes["catchup","dependency"]+outcomes["scan","dependency"], overlap=overlap, probes=probes, backlog=len(points["backlog"]), pool_wait=waits,
               first=min(ends,default=None), last=rank(ends,100), longest=max([b-a for a,b in zip(ends,ends[1:])],default=None),
               gap65=ends[64]-ends[63] if count>=65 and ends else None,
               gap129=ends[128]-ends[127] if count>=129 else None,
               drain=pending[-1][0], build=visible("build_visible"), train=visible("train_visible"),
               samples=len(pending), hits=sum(v>0 for _,v in points["waits"]),
               edges=sum(len(v) for k,v in points.items() if k.startswith("edge/")),
               interval_max=max(intervals,default=None), questions=points["questions"][0][1],
               peak_bytes=max((v for _,v in points["peak_working_set_bytes"]),default=None),
               accepted=meta["Accepted"] if legal else None,
               legal503=sum(s==503 and p=="first" for (_,p),s in http.items()))
    for outcome in ("committed", "duplicate", "dependency"):
        for stage in ("city_lock_1", "city_lock_2"):
            values = locks[outcome,stage]
            prefix = outcome+"_"+stage
            row[prefix+"_total"] = sum(values)
            for q in (50,95,99):
                row[prefix+"_p"+str(q)] = rank(values,q)
    if bare:
        for key in row:
            if "_city_lock_" in key or key in ("scan", "scan_dup", "api", "api_dup", "dependency", "overlap"):
                row[key] = None
    return row


def main(out, matrix, legal):
    dest = Path(out)
    rows, attempts, commands, timeline, summaries = [], [], [], [], []
    requests, edges = [], []
    for case in cases():
        root = Path(legal if case.startswith("ho-legal-") else matrix)
        group = [parse(root/f"{case}-{i}", attempts, commands, timeline, requests, edges) for i in range(4)]
        rows.extend(group)
        formal = group[1:]
        summary = dict(case=case)
        for key in ("arrivals","attempts","scan","scan_dup","api","api_dup","dependency","overlap","backlog",
                    "legal503","accepted","pool_wait","hits","samples","edges"):
            values = [r[key] for r in formal]
            summary[key] = sum(values) if None not in values else None
        for key in ("last","drain","build","train","gap65","gap129","questions"):
            values = [r[key] for r in formal]
            if None in values:
                values = []
            summary[key] = statistics.median(values) if values else None
            summary[key+"_worst"] = max(values,default=None)
            summary[key+"_range"] = max(values)-min(values) if values else None
        summaries.append(summary)
    dest.mkdir(exist_ok=True,parents=True)
    for name, data in [("trials",rows),("cases",summaries),("attempts",attempts),
                       ("commands",commands),("seconds",timeline),("probes",requests),("edges",edges)]:
        write(dest/(name+".csv"),data)
    print(len(summaries),"cases",len(rows),"rounds",len(attempts),"observed attempts")


if __name__ == "__main__":
    main(*sys.argv[1:])
