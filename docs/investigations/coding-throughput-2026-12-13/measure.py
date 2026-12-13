"""Read the local GCode index and referenced records. Print aggregates only."""

import json
import math
import statistics
from collections import Counter, defaultdict
from datetime import datetime
from pathlib import Path


START = datetime.fromisoformat("2026-12-10T00:00:00+08:00")
END = datetime.fromisoformat("2026-12-13T00:00:00+08:00")


def selected(run):
    return START <= datetime.fromisoformat(run["startedAt"]) < END


def records():
    cfg = Path.home() / ".gcode"
    disk = json.loads((cfg / "engine.json").read_bytes())
    roots = json.loads((cfg / "location.json").read_bytes())["roots"]
    dirs = {root["id"]: Path(root["directory"]) for root in roots}
    state = disk["snapshot"]
    projects = {p["id"]: p["name"] for p in state["projects"]}
    wanted = defaultdict(set)
    for run in state["runs"]:
        if selected(run):
            wanted[run["sessionId"]].add(run["id"])
    for meta in state["sessions"]:
        sid = meta["id"]
        project = projects.get(meta.get("projectId"))
        if sid not in wanted or project not in ("GCode", "GCode-V2"):
            continue
        folder = dirs[meta["storageRootId"]] / "sessions" / sid
        record = json.loads((folder / (disk["records"][sid] + ".json")).read_bytes())
        requests = defaultdict(list)
        for request in record.get("modelRequests") or []:
            requests[request.get("turnId")].append(request)
        views = Counter()
        for message in record.get("messages") or []:
            for block in message.get("blocks") or []:
                tool = block.get("tool") or {}
                if tool.get("name") == "Bash" and tool.get("command", "").strip().startswith("gh run view "):
                    views[message.get("turnId")] += 1
        found = {r["id"] for r in record["runs"] if selected(r)}
        if found != wanted[sid]:
            raise ValueError("Index and record disagree. Repeat against one stable snapshot.")
        for run in record["runs"]:
            if run["id"] in found:
                yield dict(sid=sid, project=project, child=bool(meta.get("parentSessionId")),
                           run=run, requests=requests[run["id"]], views=views[run["id"]])


def summarize(rows):
    runs = [row["run"] for row in rows]
    calls = [call for row in rows for call in row["requests"]]
    usage = [q["usage"] for q in calls if q["usage"]["known"]]
    first = sorted(q["firstTokenLatency"] for q in calls if q["firstTokenObserved"])
    elapsed = sum(run["durationMs"] for run in runs) / 1000
    total = sum(q["requestDuration"] for q in calls) / 1e9
    return dict(
        sessions=len({row["sid"] for row in rows}), runs=len(rows),
        status=Counter(run["status"] for run in runs),
        disk_failures=sum("not enough space on the disk" in r.get("error", "") for r in runs),
        run_s=round(elapsed, 2), request_s=round(total, 2), calls=len(calls),
        ttft_count=len(first), ttft_s=round(sum(first) / 1e9, 2),
        ttft_median_s=round(statistics.median(first) / 1e9, 2) if first else None,
        ttft_p95_s=round(first[math.ceil(0.95 * len(first)) - 1] / 1e9, 2) if first else None,
        ttft_over_30s=sum(n > 30e9 for n in first),
        usage_count=len(usage), input=sum(u["input"] for u in usage),
        output=sum(u["output"] for u in usage), cache_count=sum(u["cacheKnown"] for u in usage),
        cached=sum(u["cached"] for u in usage if u["cacheKnown"]),
        gh_run_view=sum(row["views"] for row in rows),
    )


if __name__ == "__main__":
    rows = list(records())
    main = [r for r in rows if not r["child"]]
    gcode = [r for r in main if r["project"] == "GCode"]
    wait = Counter()
    for row in gcode:
        wait[row["sid"]] += sum(q["firstTokenLatency"] for q in row["requests"] if q["firstTokenObserved"])
    if not wait:
        raise SystemExit("No GCode main runs in this interval.")
    slow = wait.most_common(1)[0][0]
    others = [r for r in gcode if r["sid"] != slow]
    groups = {
        "all": rows, "main": main, "child": [r for r in rows if r["child"]],
        "GCode": [r for r in rows if r["project"] == "GCode"],
        "GCode-V2": [r for r in rows if r["project"] == "GCode-V2"],
        "GCode_main": gcode, "GCode_most_wait": [r for r in gcode if r["sid"] == slow],
        "GCode_other": others, "GCode_ci": [r for r in others if r["views"]],
        "GCode_other_without_ci": [r for r in others if not r["views"]],
        "largest_input": [max(main, key=lambda r: max(
            (q["usage"]["input"] for q in r["requests"] if q["usage"]["known"]), default=0
        ))],
    }
    print(json.dumps({name: summarize(subset) for name, subset in groups.items()}, indent=2))
