"""Seal only fixed E1 summaries. Raw fixtures, tokens and logs remain local."""
import hashlib
import json
from pathlib import Path
import re
import subprocess
import zipfile
from datetime import datetime, timezone


def read(path):
    data = path.read_bytes()
    if data.startswith((b"\xff\xfe", b"\xfe\xff")):
        return json.loads(data.decode("utf-16"))
    try:
        return json.loads(data.decode("utf-8-sig"))
    except UnicodeDecodeError:
        return json.loads(data.decode("cp936"))


def sha(data):
    return hashlib.sha256(data).hexdigest()


def main():
    repo = Path(__file__).resolve().parent.parent
    root = repo / ".local/d6-vm"
    campaign = read(root / "e1-campaign.json")
    if campaign["state"] not in ("stopped_targets_not_met", "stopped_fixture_tool_bound", "stopped_by_user", "failed"):
        raise ValueError("Campaign still active; do not seal unfinished results")
    if not campaign["stages"]:
        raise ValueError("No fully audited tier; preserve failure evidence separately")
    directory = Path(campaign["stages"][-1]["directory"]).resolve()
    if not directory.is_relative_to(root.resolve()):
        raise ValueError("Archive outside owned evidence root")
    stamp = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%S%fZ")
    output = directory / ("e1-sanitized-" + stamp + ".zip")
    objects = {"campaign.json": campaign}
    cutoff=Path(campaign.get("current",directory))
    if (cutoff/"cutoff.json").exists():
        objects["user-cutoff.json"]=read(cutoff/"cutoff.json")
        for path in cutoff.glob('cutoff*.json*'):
            index_path=path.relative_to(root).as_posix()
            # Keep cutoff inventory hashes without copying private receipts.
            objects.setdefault("cutoff-evidence-index.json",[]).append(dict(path=index_path,sha256=sha(path.read_bytes())))
    index = []
    entry = (root / "entry/logs/access.jsonl").read_text(encoding="utf-8-sig").splitlines()
    for number, stage in enumerate(campaign["stages"], 1):
        folder = Path(stage["directory"]).resolve()
        if not folder.is_relative_to(root.resolve()):
            raise ValueError("Stage outside owned evidence root")
        analysis = read(folder / "analysis.json")
        if analysis["entry_missing_attempts"]:
            raise ValueError("Some attempts have no entry evidence; resolve before sealing")
        objects[f"tier-{number}-analysis.json"] = analysis
        objects[f"tier-{number}-original-result.json"] = read(folder / "result.json")
        objects[f"tier-{number}-recorded-audit.json"] = read(folder / stage["audit"])
        if (folder / "driver-build.json").exists():
            objects[f"tier-{number}-driver-build.json"] = read(folder / "driver-build.json")
        # Capture an immutable per-run view of the still-active shared access log.
        filtered = [line for line in entry if analysis["run"] in line]
        if len(filtered) != analysis["entry_access_matches"]:
            raise ValueError("Entry snapshot count differs from audited analysis")
        snapshot = folder / ("entry-access-snapshot-" + stamp + ".jsonl")
        snapshot.write_text("\n".join(filtered) + "\n", encoding="utf-8")
        for path in folder.iterdir():
            if path.is_file() and path.suffix in (".json", ".jsonl", ".log", ".exe") and not path.name.startswith("e1-sanitized-"):
                index.append(dict(path=path.relative_to(root).as_posix(), sha256=sha(path.read_bytes())))
    failed = Path(campaign["firstFailedFixture"])
    if not failed.resolve().is_relative_to(root.resolve()):
        raise ValueError("Initial failed fixture outside evidence root")
    objects["initial-preparation-failure.json"] = dict(directory=failed.name, state=read(failed / "dataset-private.json")["State"], worlds=read(failed / "dataset-private.json")["Worlds"], preserved=True)
    for path in failed.rglob("*.json"):
        index.append(dict(path=path.relative_to(root).as_posix(), sha256=sha(path.read_bytes())))
    verification = directory / "verification.json"
    if not verification.exists():
        raise ValueError("Final checks receipt missing")
    objects["verification.json"] = read(verification)
    sources = {}
    names = subprocess.check_output(["git", "diff", "--name-only"], cwd=repo, text=True).splitlines()
    names += subprocess.check_output(["git", "ls-files", "--others", "--exclude-standard"], cwd=repo, text=True).splitlines()
    for name in sorted(set(names)):
        sources[name] = sha((repo / name).read_bytes())
    objects["source-index.json"] = dict(head=subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=repo, text=True).strip(), archival_worktree_hashes=sources, note="These hashes describe archival worktree, not identical measured driver inputs. Each retained driver binary has its own hash; first driver audit failure and later corrections are preserved.")
    objects["raw-evidence-index.json"] = index
    payloads = {name:(json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode() for name,value in objects.items()}
    secrets = set()

    def collect(value, key=""):
        if isinstance(value,dict):
            for k,v in value.items():
                collect(v,k)
        elif isinstance(value,list):
            for v in value:
                collect(v,key)
        elif isinstance(value,str) and len(value)>=16 and re.search(r"token|password|secret|dsn",key,re.I):
            secrets.add(value.encode())

    secret_paths = list(root.glob("*.json")) + [root/"fixture/fixture.json", root/"fault-fixture/fixture.json"]
    for path in secret_paths:
        collect(read(path))
    for path in (root/"entry/control.key",root/"fault.key"):
        if path.exists() and len(path.read_bytes().strip())>=16:
            secrets.add(path.read_bytes().strip())
    data=b"\n".join(payloads.values())
    if any(value in data for value in secrets):
        raise ValueError("Actual private value found in archive whitelist")
    if re.search(rb"-----BEGIN .*PRIVATE KEY|Bearer\s+[A-Za-z0-9]|@tcp\(",data,re.I):
        raise ValueError("Private key/credential marker found")
    payloads["SHA256SUMS.txt"]="".join(f"{sha(value)}  {name}\n" for name,value in sorted(payloads.items())).encode()
    with zipfile.ZipFile(output,"x",compression=zipfile.ZIP_DEFLATED) as archive:
        for name,value in sorted(payloads.items()):
            if "/" in name or "\\" in name:
                raise ValueError("Archive member path is not a fixed basename")
            archive.writestr(name,value)
    with zipfile.ZipFile(output) as archive:
        if set(archive.namelist())!=set(payloads) or archive.testzip() is not None:
            raise ValueError("Archive readback/whitelist failed")
        for name,value in payloads.items():
            if archive.read(name)!=value:
                raise ValueError("Archive member changed")
    receipt=dict(archive=output.name,sha256=sha(output.read_bytes()),members=sorted(payloads),rawEvidenceFilesHashed=len(index),exactPrivateValuesChecked=len(secrets),whitelistSecretScanAndReadback="passed",cleanup=False,productionCapacityClaim=False)
    output.with_suffix(".zip.receipt.json").write_text(json.dumps(receipt,indent=2)+"\n",encoding="utf-8")
    print(json.dumps(dict(path=str(output),**receipt),ensure_ascii=False))


if __name__ == "__main__":
    main()
