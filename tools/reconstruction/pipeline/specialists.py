"""Optional local specialist adapter. Never take an executable from a review file."""

import json
import subprocess
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import cv2
from geometry import PROP, WORK, read, save
from metrics import bbox, photo, polygon

roles = {
    "calibration": "camera-calibrator",
    "architecture": "architect",
    "placement": "furniture-specialist",
    "geometry": "furniture-specialist",
    "materials": "material-specialist",
    "lighting": "lighting-specialist",
    "validation": "visual-reviewer",
    "evidence": "photo-analyst",
}


def jobs(stage, keys, ids, reg, config, scene):
    evidence = read(PROP / "annotations/evidence.json")
    root = WORK / "crops"
    root.mkdir(exist_ok=True)
    groups = {}
    for k in keys:
        obj = k.rsplit(".", 1)[0]
        groups.setdefault(obj, []).append(k)
    if stage in ("evidence", "validation"):
        for i in ids:
            groups[f"camera.{i:02}"] = []
    for obj, params in groups.items():
        crops = {}
        render_crops = {}
        if obj.startswith("camera."):
            values = scene["poses"][int(obj.split(".")[1]) - 1]
        elif obj.startswith("materials."):
            values = scene["materials"][obj.split(".")[1]]
        elif obj == "lighting":
            values = scene["lighting"]
        else:
            values = scene["objects"].get(obj, {})
        for i in ids:
            points = config["targets"].get("regions", {}).get(str(i)) or evidence[
                str(i)
            ][2].get(obj)
            if obj.startswith("camera.") and obj != f"camera.{i:02}":
                continue
            if obj.startswith("materials."):
                m = obj.split(".")[1]
                points = points or next(
                    (
                        p
                        for k, p in evidence[str(i)][2].items()
                        if m in reg[k]["materials"]
                    ),
                    None,
                )
            if not points and obj in (f"camera.{i:02}", "lighting"):
                points = [0, 0, 400, 300]
            if not points:
                continue
            im = photo(i)
            x, y, w, h = bbox(polygon(im.shape, points))
            path = root / f"{i}-{obj}.png"
            cv2.imwrite(str(path), im[y : y + h, x : x + w])
            crops[i] = str(path.resolve())
            model = root / f"{i}-{obj}-model.png"
            folder = "after" if stage == "validation" else "before"
            render = cv2.imread(f"dist/{folder}/{i}.png")
            cv2.imwrite(str(model), render[y : y + h, x : x + w])
            render_crops[i] = str(model.resolve())
        if crops:
            yield dict(
                role=roles[stage],
                stage=stage,
                object=obj,
                record=reg.get(obj),
                crops=crops,
                reference_renders=render_crops,
                values=values,
                instructions=Path("agents", roles[stage] + ".toml").read_text(),
                parameters=params,
                flags=[f for f in config.get("flags", []) if f["object"] == obj],
            )


def dispatch(command, requests, run, path, cap, reserve):
    """Precharge before dispatch. Interrupted work retains its entire reservation."""
    if reserve < 1:
        raise ValueError("Positive token reservation required")

    def invoke(job):
        p = subprocess.run(
            [command],
            input=json.dumps(dict(job, maximum_tokens=reserve)),
            capture_output=True,
            text=True,
            check=True,
            timeout=600,
        )
        answer = json.loads(p.stdout)
        if type(answer["tokens"]) != int or not 0 <= answer["tokens"] <= reserve:
            raise ValueError("Adapter exceeded reservation")
        if not answer["changes"].keys() <= set(job["parameters"]):
            raise ValueError("Out of scope")
        return answer

    # Limit concurrency, not coverage. Drain all waves, reusing unused
    # reservations before deciding whether another owner fits the budget.
    ledger = run.setdefault("agents", {})
    requests = iter(requests)
    waiting = None
    with ThreadPoolExecutor(max_workers=4) as pool:
        while True:
            pending = []
            while len(pending) < 4:
                job = waiting if waiting is not None else next(requests, None)
                waiting = None
                if job is None:
                    break
                key = job["stage"] + "/" + job["object"]
                if key in ledger:
                    continue
                if cap is not None and run["tokens"] + reserve > cap:
                    waiting = job
                    break
                run["tokens"] += reserve
                ledger[key] = {"status": "reserved", "tokens": reserve}
                pending.append((key, job))
            if not pending:
                return
            save(path, run)
            failures = []
            futures = [(key, pool.submit(invoke, job)) for key, job in pending]
            for key, future in futures:
                try:
                    answer = future.result()
                except Exception as exc:
                    ledger[key]["status"] = "failed"
                    failures.append(exc)
                else:
                    run["tokens"] -= reserve - answer["tokens"]
                    ledger[key] = dict(answer, status="returned")
                save(path, run)
            if failures:
                raise failures[0]
