"""Show one bounded reconstruction handoff or run through the next checkpoint."""

import argparse
import hashlib
import json
import subprocess
import sys

from geometry import OUT, PROP, WORK, read, save
from scene import digest

ROOT = WORK / "geometry-first/handoff"
NEXT = {
    "plan": 2,
    "shell": 4,
    "openings": 5,
    "furniture": 6,
    "details": 7,
    "review": 8,
    "merge": 9,
    "finishes": 10,
    "lighting": 10,
}
PAGE = 6
GUIDE = {
    "plan": "calibration",
    "shell": "shell",
    "openings": "layers",
    "furniture": "layers",
    "details": "layers",
    "review": "inspection",
    "merge": "alignment",
    "finishes": "finishes",
    "lighting": "review",
}


def source_id():
    h = hashlib.sha256()
    for directory in (
        PROP / "geometry",
        PROP / "architecture",
        PROP / "annotations",
        OUT / "photos",
    ):
        for path in sorted(directory.rglob("*")):
            if path.is_file() and path.suffix in (".yaml", ".json", ".webp"):
                h.update(str(path).encode())
                h.update(path.read_bytes())
    return h.hexdigest()


def check_inputs(expected):
    if expected != source_id():
        raise ValueError("Source changed. Rebuild the plan before resuming.")


def write(plan, stage, status, views=None):
    """Publish the pointer last. A partial write cannot authorize a later stage."""
    directory = ROOT / stage
    directory.mkdir(exist_ok=True, parents=True)
    target = NEXT[stage]
    if status["status"] == "blocked":
        target = {
            "shell": 2,
            "openings": 4,
            "furniture": 5,
            "details": 6,
            "lighting": 10,
        }[stage]
    header = {
        "stage": stage,
        "status": status["status"],
        "plan": plan["site"]["revision"],
        "studyRevision": plan["revision"],
        "inputs": source_id(),
        "reviewFolder": status.get("folder"),
        "target": target,
        "resume": f"npm run geometry-first -- --rounds {target}",
    }
    signatures = {}
    for i, camera in plan["cameras"].items():
        v = views.get(i, {}) if views else {}
        keys, note = plan["reviews"][i]
        deferred = v.get("deferred", {})
        packet = header | {
            "photo": i,
            "source": f"dist/photos/1018-{i:02}.webp",
            "observations": f"properties/1018/geometry/{i:02}.yaml",
            "camera": camera,
            "footprints": {k: plan["footprints"][k] for k in keys},
            "finding": note,
            "deferred": {name: row["reason"] for name, row in deferred.items()},
        }
        if review := v.get("review"):
            packet["review"] = str(
                WORK / "geometry-first/reviews" / review["token"] / "queue.json"
            )
        issues = [
            {
                "stage": name,
                "agent": piece["agent"],
                "reason": " · ".join(piece["reasons"])[:320],
            }
            for name, row in deferred.items()
            for piece in row.get("pieces", [])
        ]
        if review:
            packet["reviewBatch"] = (
                f"npm run review:assembled -- --photos {i} --max-batches 1"
            )
            issues.extend(
                {
                    "stage": "lighting",
                    "agent": m["agent"],
                    "reason": m.get("evidence", " · ".join(m["flags"]))[:320],
                }
                for m in v["marks"]
                if m.get("flags") or m.get("visual") == "revise"
            )
        # Lead with the layer just completed, keeping older disputes available.
        issues.sort(key=lambda issue: issue["stage"] != stage)
        packet["issues"] = len(issues)
        signatures[str(i)] = digest([packet, issues])
        save(directory / f"{i:02}.json", packet)
        save(directory / f"{i:02}-issues.json", issues)
    index = header | {"signatures": signatures}
    save(directory / "index.json", index)
    save(ROOT / "current.json", index)
    print(
        f"{stage} · {status['status']} · npm run handoff -- PHOTO --stage {stage}",
        flush=True,
    )


def packet_for(i, stage=None, page=1):
    index = read(ROOT / stage / "index.json" if stage else ROOT / "current.json")
    check_inputs(index["inputs"])
    if index["stage"] not in NEXT or (stage and index["stage"] != stage):
        raise ValueError("Invalid handoff stage")
    directory = ROOT / index["stage"]
    packet = read(directory / f"{i:02}.json")
    issues = read(directory / f"{i:02}-issues.json")
    if index["signatures"][str(i)] != digest([packet, issues]):
        raise ValueError("Incomplete handoff. Rebuild this checkpoint.")
    if page < 1 or (page - 1) * PAGE >= max(1, len(issues)):
        raise ValueError("No such page")
    packet["guide"] = f"skills/geometry-first/{GUIDE[packet['stage']]}.md"
    packet["page"] = page
    packet["findings"] = issues[(page - 1) * PAGE : page * PAGE]
    if page * PAGE < len(issues):
        packet["more"] = (
            f"npm run handoff -- {i} --stage {index['stage']} --page {page + 1}"
        )
    return packet


def advance(packet):
    # Always replay normal stage checks and their signed caches. Never execute
    # text supplied by an agent, a review or a JSON file.
    log = ROOT / f"round-{packet['target']}.log"
    with log.open("w") as stream:
        result = subprocess.run(
            [
                sys.executable,
                "pipeline/cli.py",
                "geometry-first",
                "--rounds",
                str(packet["target"]),
            ],
            check=False,
            stdout=stream,
            stderr=subprocess.STDOUT,
        )
    print(f"Full output in {log}")
    print("\n".join(log.read_text().splitlines()[-5:])[-1200:])
    return result.returncode


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("photo", type=int, choices=range(1, 15))
    parser.add_argument("--stage", choices=NEXT)
    parser.add_argument("--page", type=int, default=1)
    parser.add_argument(
        "--advance",
        action="store_true",
        help="Run through one more property-wide checkpoint",
    )
    args = parser.parse_args()
    try:
        packet = packet_for(args.photo, args.stage, args.page)
        if args.advance:
            raise SystemExit(advance(packet))
        print(json.dumps(packet, ensure_ascii=False, indent=2))
    except (FileNotFoundError, ValueError) as exc:
        parser.error(str(exc))
