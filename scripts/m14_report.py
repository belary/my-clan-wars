"""Run with the M14Mix evidence directory (parent of mix) and an output directory."""
import json
import sys
from collections import defaultdict
from pathlib import Path
from statistics import median

from hc03_report import rank, write


def trial(folder, mode, rate, number):
    def read(file):
        return json.loads((folder/file).read_text(encoding="utf-8"))
    meta = read("verified.txt")
    points = defaultdict(list)
    for item in read("read.json")["Points"]:
        points[item["Name"]].append(item["Value"]/1e6)
    private = mode == "private"
    city = [v for i in range(3) for v in points[f"read_{i}"]]
    moves, reports = points["marches"], points["reports"]
    denied = len(points["denied"])
    count = rate*3
    if (meta["Unique"] != 50 or len(points["read_schedule_lag"]) != count or
            len(city) != (count//2 if private else count) or
            any(len(x) != (count//4-1 if private else 0) for x in (moves,reports)) or
            len(points["http_error"]) != denied or denied != (2 if private else 0)):
        raise ValueError(f"incomplete trial {folder}")
    return dict(case=folder.name, round=number, reads=count, denied=denied,
                city=rank(city), marches=rank(moves), reports=rank(reports),
                success_p95=rank(city+moves+reports), worst=max(city+moves+reports),
                lag=rank(points["read_schedule_lag"]), miss=len(points["version_miss"]),
                refresh=len(points["version_refresh"]), last=meta["LastMS"])


def main(root, dest):
    rows = []
    for cache in ("db","guard"):
        for rate in (20,100):
            for mode in ("city","private"):
                case = f"m14-{cache}-{mode}-{rate}"
                group = [trial(Path(root)/"mix"/f"{case}-{n}",mode,rate,n) for n in range(4)]
                rows.extend(group)
                formal = group[1:]
                print(case, {k:round(median(r[k] for r in formal),3)
                             for k in ("city","marches","reports","success_p95","last","lag")
                             if formal[0][k] is not None},
                      {k:sum(r[k] for r in formal) for k in ("reads","miss","refresh","denied")},
                      "worst",max(r["worst"] for r in formal))
    Path(dest).mkdir(exist_ok=True,parents=True)
    write(Path(dest)/"m14.csv", rows)


if __name__ == "__main__":
    main(*sys.argv[1:])
