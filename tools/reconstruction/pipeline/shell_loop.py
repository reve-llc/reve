"""Stage 1 trials. Only a validated patch can move the current scene forward."""

from collections import Counter
from concurrent.futures import ThreadPoolExecutor

import numpy as np
from construction import parts
from geometry import save
from geometry_quality import physical_errors, regressions
from geometry_stages import inspect_pieces
from jsonschema import validate
from metrics import bbox, photo
from scene import digest
from shell_quality import inspect_shell
from shell_reviewer import SCHEMA, dispatch
from solid import Camera, triangles
from visual_review import fingerprint

LIMIT = 5


def inventory(view):
    if not view.get("discovery"):
        return {j["owner"]: j for j in inspect_pieces(view).values()}
    # A build from the photograph has no pre-labelled silhouettes or fit history.
    # Its synthetic IDs are never assigned the baseline's observations.
    objects = view["objects"]
    physics = physical_errors(objects)
    ids = Camera(view["pose"], (300, 400), photo(view["photo"]).shape).render(objects)
    jobs = {}
    for n, (key, geometry) in enumerate(objects.items(), 1):
        mask = ids == n
        x, y, w, h = bbox(mask)
        jobs[key] = {
            "geometry": geometry,
            "visible": [[x, y, x + w - 1, y + h - 1]] if w else [],
            "scores": None,
            "flags": physics.get(key, []),
            "mask": digest(np.packbits(mask).tobytes().hex()),
        }
    return jobs


def check_reply(reply, allowed):
    validate(
        {k: v for k, v in reply.items() if k not in ("reviewer", "seconds", "tokens")},
        SCHEMA,
    )
    if not reply["evidence"].strip() or not reply.get("reviewer", "").strip():
        raise ValueError("Missing visual evidence")
    changes = reply["changes"]
    if bool(changes) != (reply["decision"] == "fix"):
        raise ValueError("A repair must include edits and cannot approve itself")
    keys = {e["owner"] for e in changes}
    if len(keys) != len(changes) or not keys <= set(allowed):
        raise ValueError("Repeated or out of scope owner")
    for change in changes:
        values = change["transform"]
        if len(values) != 8 or not np.isfinite(values).all() or min(values[3:6]) <= 0:
            raise ValueError("Invalid transform")


def apply_changes(view, changes):
    objects = view["objects"].copy()
    for edit in changes:
        key = edit["owner"]
        old = objects[key]
        row = [old[0], *edit["transform"]]
        if row == old:
            raise ValueError(f"{key} unchanged")
        if (
            np.max(np.abs(np.subtract(row[1:4], old[1:4]))) > 1
            or np.max(np.abs(np.log2(np.divide(row[4:7], old[4:7])))) > 1
        ):
            raise ValueError(f"{key} moves over 1 m or changes dimension over 2×")
        objects[key] = row
    return view | {"objects": objects}


def floor_contacts(jobs):
    """Track flush wall bases on horizontal slabs, including unlabelled builds."""
    slabs, walls = {}, {}
    for key, job in jobs.items():
        kind, x, base, z, w, h, d, yaw, roll = job["geometry"]
        if kind not in ("panel", "box") or roll or yaw % 90:
            continue
        if yaw % 180:
            w, d = d, w
        if h < 0.2 and min(w, d) > 1:
            slabs[key] = (x, base + h, z, w, d)
        elif h > 1:
            walls[key] = (x, base, z, w, d)
    return {
        (wall, slab)
        for wall, (x, bottom, z, w, d) in walls.items()
        for slab, (u, top, v, width, depth) in slabs.items()
        if abs(bottom - top) < 1e-6
        and abs(x - u) < (w + width) / 2 - 1e-6
        and abs(z - v) < (d + depth) / 2 - 1e-6
    }


def check_geometry(before, after, baseline):
    def scores(jobs):
        return {k: j["scores"] for k, j in jobs.items() if j["scores"]}

    reasons = regressions(scores(before), scores(after))
    if before is not baseline:
        reasons.extend(regressions(scores(baseline), scores(after)))
    for key, job in after.items():
        reasons.extend(
            f"{key} {flag}" for flag in set(job["flags"]) - set(before[key]["flags"])
        )
        if before[key]["visible"] and not job["visible"]:
            reasons.append(f"{key} disappeared")
    for wall, slab in sorted(floor_contacts(before) - floor_contacts(after)):
        reasons.append(f"{wall} lost flush contact with {slab} at baseY + slab height")
    if reasons:
        raise ValueError(", ".join(dict.fromkeys(reasons)))


def affected(before, after, parents):
    """Recheck edited pieces, projected changes, supports and potential contacts."""
    changed = {k for k in before if before[k]["geometry"] != after[k]["geometry"]}
    dirty = changed | {k for k in before if before[k] != after[k]}
    for stage in (before, after):
        bounds = {}
        for k, j in stage.items():
            pts = triangles(tuple(j["geometry"])).reshape(-1, 3)
            bounds[k] = (pts.min(axis=0), pts.max(axis=0))
        for key in changed:
            lo, hi = bounds[key]
            for k, (a, b) in bounds.items():
                if np.all(a <= hi + 0.001) and np.all(lo <= b + 0.001):
                    dirty.add(k)
    for child, parent in parents.items():
        if child in changed or parent in changed:
            dirty.update([child, parent])
    return dirty & before.keys()


def unsafe(view):
    result = inspect_shell(view)
    if result["pixels"] or result["wallGaps"]:
        return f"{result['pixels']} exposed pixels, {len(result['wallGaps'])} wall gaps"


def render_revision(view, folder):
    from geometry_studio import prepare, render

    i = view["photo"]
    h, w = photo(i).shape[:2]
    kinds = {o[0] for o in view["objects"].values()}
    data = {
        "views": {str(i): view | {"height": h, "width": w}},
        "parts": {k: parts(k) for k in sorted(kinds)},
    }
    prepare(folder, {})
    render(data, folder, preview=True, cache=folder / "captures")
    path = folder / f"independent-{i}.webp"
    output = folder.parent / f"{digest(data)}.webp"
    path.replace(output)
    return output


def run_loop(
    view,
    images,
    directory,
    mode,
    *,
    reviewer=dispatch,
    capture=render_revision,
    workers=4,
):
    """One immutable image pair per wave. Never verify an edit against the old image."""
    if mode not in ("split", "whole") or view["phase"] != "shell" or view["round"] != 2:
        raise ValueError("Only a completed Stage 1 fit is eligible")
    split = mode == "split"
    directory.mkdir(parents=True, exist_ok=True)
    baseline = jobs = inventory(view)
    if not jobs or set(jobs) != set(view["objects"]):
        raise ValueError("Expected exactly the active shell inventory")
    source, current = images
    initial = digest([view, fingerprint(source), fingerprint(current), mode])
    attempts = Counter()
    reviewers = set()
    reviews = {}
    history = []
    rejections = {}
    unresolved = set()
    scene = None
    while True:
        pending = [k for k in jobs if k not in reviews] if split else []
        targets = pending or [None]

        def ask(key, view=view, jobs=jobs, current=current):
            return reviewer(
                view,
                jobs,
                key,
                rejections.get(key),
                [source, current],
                directory / "calls",
                len(history),
            )

        with ThreadPoolExecutor(max_workers=workers) as pool:
            replies = list(pool.map(ask, targets))
        changes = []
        wave = {"image": fingerprint(current), "reviews": []}
        for key, reply in zip(targets, replies, strict=True):
            check_reply(reply, [key] if key else jobs)
            if reply["reviewer"] in reviewers:
                raise ValueError("A fresh reviewer is required")
            reviewers.add(reply["reviewer"])
            wave["reviews"].append({"target": key, **reply})
            if reply["decision"] == "fix":
                owners = [row["owner"] for row in reply["changes"]]
                budgets = owners if key else [None, *owners]
                if all(attempts[k] < LIMIT for k in budgets):
                    attempts.update(budgets)
                    changes.extend(reply["changes"])
                    continue
                reply = reply | {
                    "decision": "blocked",
                    "evidence": "Correction limit reached. " + reply["evidence"],
                    "changes": [],
                }
            if key in unresolved and reply["decision"] == "pass":
                reply = reply | {
                    "decision": "blocked",
                    "evidence": "Rejected correction still unresolved. "
                    + rejections[key],
                }
            if key:
                reviews[key] = reply
            else:
                scene = reply
        history.append(wave)
        if changes:
            # All proposed edits share this exact snapshot. Validate independent
            # patches one at a time and scene-wide edits as one transaction.
            edits = (
                [(e["owner"], [e]) for e in changes] if pending else [(None, changes)]
            )
            original = jobs
            for owner, patch in edits:
                try:
                    candidate = apply_changes(view, patch)
                    updated = inventory(candidate)
                    check_geometry(jobs, updated, baseline)
                    if problem := unsafe(candidate):
                        raise ValueError(problem)
                except ValueError as error:
                    rejections[owner] = str(error)
                    unresolved.add(owner)
                    wave.setdefault("rejected", []).append([owner, str(error)])
                else:
                    view, jobs = candidate, updated
                    rejections.pop(owner, None)
                    unresolved.discard(owner)
                    wave.setdefault("edited", []).extend(e["owner"] for e in patch)
            if "edited" in wave:
                dirty = affected(original, jobs, view.get("parents", {}))
                wave["recheck"] = sorted(dirty) if split else []
                for k in dirty:
                    reviews.pop(k, None)
                # Keep previous rejection context for each object reviewer.
                unresolved.difference_update(wave["edited"])
                current = capture(view, directory / "preview")
                scene = None
            continue
        if not pending:
            break
    # An object can defer a shared defect to the scene reviewer. A scene pass
    # alone cannot clear a deferred object in the split workflow.
    clean = scene["decision"] == "pass" and all(
        r["decision"] == "pass" for r in reviews.values()
    )
    clean = clean and not any(j["flags"] for j in jobs.values()) and not unsafe(view)
    result = {
        "initial": initial,
        "mode": mode,
        "objects": view["objects"],
        "history": history,
        "scene": scene,
        "pieces": reviews,
        "verified": clean,
        "image": fingerprint(current),
    }
    save(directory / "result.json", result)
    return result, current
