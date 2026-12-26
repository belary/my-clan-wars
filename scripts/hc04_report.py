"""Compare three independent HC03 Broker evidence directories in 8/32/8 order."""
import sys
from pathlib import Path
from statistics import median

from hc03_report import parse, write


def compare(out, baseline, candidate, rollback):
    rows, comparisons = [], []
    instances = set()
    cases = ("broker-pulsar", "broker-swap-pulsar")
    for phase, depth, directory in (("baseline", 8, baseline), ("candidate", 32, candidate),
                                    ("rollback", 8, rollback)):
        root = Path(directory)
        uuid, port, _, version, host = (root/"instance.txt").read_text().strip().split("\t")
        if uuid in instances or (port, version, host) != ("23491", "8.4.7", "127.0.0.1"):
            raise ValueError(f"unexpected or reused MySQL instance: {root}")
        instances.add(uuid)
        expected = {f"{case}-{i}" for case in cases for i in range(4)}
        if {p.name for p in (root/"broker").iterdir() if p.is_dir()} != expected:
            raise ValueError(f"incomplete or unexpected trials: {root}")
        for case in cases:
            formal = []
            for i in range(4):
                trial = root/"broker"/f"{case}-{i}"
                row, _ = parse(trial)
                if (row["queue_depth"] != depth or not row["peak_working_set_bytes"]
                        or row["consumer"] != 20 or row["ack"] != 22
                        or row["received"] != 22 or row["nack"] != row["full"]
                        or row["invalid_wake"] or row["publish_failed"] != row["publish_failed_after_ack"]
                        or row["shard_p95"] is None or row["pages"] < 1 or row["first_scan"] >= 0):
                    raise ValueError(f"unexpected configuration or delivery: {trial}")
                rows.append(dict(phase=phase, instance=uuid, **row))
                if i:
                    formal.append(row)
            times = [r["drain_ms"] for r in formal]
            keys = ("drain_ms", "max_gap_ms", "build_ms", "train_ms", "shard_p95",
                    "shard_max", "full", "nack", "redelivered", "pool_waits", "pool_wait_ms")
            comparisons.append(dict(phase=phase, case=case, depth=depth,
                                    spread_ms=max(times)-min(times), worst_ms=max(times),
                                    peak_mib=max(r["peak_working_set_bytes"] for r in formal)/2**20,
                                    publish_failures_after_ack=sum(r["publish_failed_after_ack"] for r in formal),
                                    **{k: median(r[k] for r in formal) for k in keys}))
    out = Path(out)
    out.mkdir(parents=True, exist_ok=True)
    write(out/"trials.csv", rows)
    write(out/"comparison.csv", comparisons)
    print(len(comparisons), "groups,", len(rows), "trials")


if __name__ == "__main__":
    compare(*sys.argv[1:])
