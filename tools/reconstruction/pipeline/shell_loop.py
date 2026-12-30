"""Stage 1 trials. Only a validated patch can move the current scene forward."""

from collections import Counter
from concurrent.futures import ThreadPoolExecutor

import cv2 as cv
import numpy as np
from construction import parts
from geometry import save
from geometry_quality import physical_errors, rafter_fits
from jsonschema import validate
from metrics import bbox, photo, polygon
from object_agent import measure
from scene import digest
from shell_quality import inspect_shell, render_shell
from shell_reviewer import CHECKS, SCENE_SCHEMA, SCHEMA, dispatch
from solid import Camera, triangles
from visual_review import fingerprint

LIMIT = 5


def inventory(view):
    # The active inventory can diverge from the original marks. Keep marks for
    # diagnostic comparisons without binding a new object to a retired ID.
    marks = {m["id"]: m for m in view.get("marks", []) if m.get("id")}
    objects = view["objects"]
    physics = physical_errors(objects)
    ids = Camera(view["pose"], (300, 400), photo(view["photo"]).shape).render(objects)
    numbers = {k: n for n, k in enumerate(objects, 1)}
    jobs = {}
    for n, (key, geometry) in enumerate(objects.items(), 1):
        mask = ids == n
        x, y, w, h = bbox(mask)
        mark = marks.get(key)
        score = None
        if mark and mark.get("outline"):
            owners = [key, *mark.get("include", [])]
            projected = np.isin(ids, [numbers[k] for k in owners if k in numbers])
            score = measure(polygon(ids.shape, mark["outline"]), projected)
        jobs[key] = {
            "geometry": geometry,
            "visible": [[x, y, x + w - 1, y + h - 1]] if w else [],
            "scores": score,
            "flags": physics.get(key, []),
            "mask": digest(np.packbits(mask).tobytes().hex()),
        }
    return jobs


def check_reply(reply, allowed, *, scene=False):
    validate(
        {k: v for k, v in reply.items() if k not in ("reviewer", "seconds", "tokens")},
        SCENE_SCHEMA if scene else SCHEMA,
    )
    if scene and not all(reply[k].strip() for k in CHECKS):
        raise ValueError("Missing independent photo checks")
    if not reply["evidence"].strip() or not reply.get("reviewer", "").strip():
        raise ValueError("Missing visual evidence")
    changes = reply["changes"]
    if bool(changes) != (reply["decision"] == "fix"):
        raise ValueError("A repair must include edits and cannot approve itself")
    keys = {e["owner"] for e in changes}
    if len(keys) != len(changes) or any(not k.strip() for k in keys):
        raise ValueError("Repeated or out of scope owner")
    for change in changes:
        key = change["owner"]
        action = change["action"]
        if action == "add":
            if not scene or key in allowed or change["kind"] == "keep":
                raise ValueError("Only a scene reviewer may add a new structural piece")
        elif key not in allowed:
            raise ValueError("Unknown or out of scope owner")
        values = change["transform"]
        if action == "remove":
            if values or change["kind"] != "keep":
                raise ValueError("Removal cannot include replacement geometry")
            continue
        if len(values) != 8 or not np.isfinite(values).all() or min(values[3:6]) <= 0:
            raise ValueError("Invalid transform")


def apply_changes(view, changes):
    objects = view["objects"].copy()
    for edit in changes:
        key = edit["owner"]
        if edit["action"] == "remove":
            del objects[key]
            continue
        old = objects.get(key)
        kind = old[0] if edit["kind"] == "keep" else edit["kind"]
        row = [kind, *edit["transform"]]
        if row == old:
            raise ValueError(f"{key} unchanged")
        objects[key] = row
    if not objects:
        raise ValueError("Empty structural shell")
    parents = {
        k: v
        for k, v in view.get("parents", {}).items()
        if k in objects and v in objects
    }
    return view | {"objects": objects, "parents": parents}


def floor_contacts(jobs):
    """Track flush wall bases on horizontal slabs, including unlabelled builds."""
    slabs, walls = {}, {}
    for key, job in jobs.items():
        kind, x, base, z, w, h, d, yaw, roll = job["geometry"]
        if kind not in ("panel", "box") or roll:
            continue
        # World yaw rotates +X toward -Z. OpenCV measures from +X toward +Z.
        footprint = ((x, z), (w, d), -yaw)
        if h < min(w, d) and min(w, d) > 1:
            slabs[key] = (base + h, footprint)
        elif h > 1:
            walls[key] = (base, footprint)
    contacts = set()
    for wall, (bottom, wall_rect) in walls.items():
        for slab, (top, slab_rect) in slabs.items():
            if abs(bottom - top) < 1e-6:
                _, overlap = cv.rotatedRectangleIntersection(wall_rect, slab_rect)
                if overlap is not None and cv.contourArea(overlap) > 0:
                    contacts.add((wall, slab))
    return contacts


def seated_beams(jobs):
    """Use geometry for survey-built pieces, which have arbitrary names."""
    objects = {k: job["geometry"] for k, job in jobs.items()}
    roofs = [row for row in objects.values() if row[0] == "roof"]
    return {
        key
        for key, row in objects.items()
        if row[0] == "beam" and any(rafter_fits(row, roof) for roof in roofs)
    }


def check_geometry(before, after):
    # Photo outlines are hypotheses. A poor initial annotation must not
    # veto a photo-supported edit. Require a new image review instead.
    reasons = []
    for key, job in after.items():
        previous = before.get(key, {})
        reasons.extend(
            f"{key} {flag}"
            for flag in sorted(set(job["flags"]) - set(previous.get("flags", [])))
        )
        if previous.get("visible") and not job["visible"]:
            reasons.append(f"{key} disappeared")
    for key in sorted(seated_beams(before) - seated_beams(after)):
        if key in after and after[key]["geometry"][0] == "beam":
            reasons.append(f"{key} detached from roof")
    for wall, slab in sorted(floor_contacts(before) - floor_contacts(after)):
        if wall in after and slab in after:
            reasons.append(
                f"{wall} lost flush contact with {slab} at baseY + slab height"
            )
    if reasons:
        raise ValueError(", ".join(dict.fromkeys(reasons)))


def affected(before, after, parents):
    """Recheck edited pieces, projected changes, supports and potential contacts."""
    common = before.keys() & after.keys()
    changed = (before.keys() ^ after.keys()) | {
        k for k in common if before[k]["geometry"] != after[k]["geometry"]
    }
    dirty = changed | {k for k in common if before[k] != after[k]}
    for stage in (before, after):
        bounds = {}
        for k, j in stage.items():
            pts = triangles(tuple(j["geometry"])).reshape(-1, 3)
            bounds[k] = (pts.min(axis=0), pts.max(axis=0))
        for key in changed & bounds.keys():
            lo, hi = bounds[key]
            for k, (a, b) in bounds.items():
                if np.all(a <= hi + 0.001) and np.all(lo <= b + 0.001):
                    dirty.add(k)
    for child, parent in parents.items():
        if child in changed or parent in changed:
            dirty.update([child, parent])
    return dirty & after.keys()


def coverage_faults(result):
    if result["pixels"] or result["wallGaps"]:
        return (
            f"{result['pixels']} exposed pixels in {result.get('regions', [])[:8]} "
            f"(x, y, width, height, area), wall gaps {result['wallGaps'][:8]} "
            "(axis, plane, start, end, first uncovered height)"
        )


def check_coverage(view, before, candidate, after):
    """Partial repairs may leave old holes. Never introduce a new one."""
    if any(gap not in before["wallGaps"] for gap in after["wallGaps"]):
        raise ValueError(coverage_faults(after))
    if after["pixels"] and (
        after["pixels"] > before["pixels"]
        or np.any(render_shell(candidate)[2] & ~render_shell(view)[2])
    ):
        raise ValueError(coverage_faults(after))
    previous = {e["label"]: e["pixels"] for e in before["profileErrors"]}
    for issue in after["profileErrors"]:
        if issue["pixels"] > previous.get(issue["label"], 0):
            raise ValueError(f"Lost photographed surface or edge: {issue}")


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
    jobs = inventory(view)
    baseline = jobs
    if not jobs or set(jobs) != set(view["objects"]):
        raise ValueError("Expected exactly the active shell inventory")
    source, current = images
    initial = digest([view, fingerprint(source), fingerprint(current), mode])
    coverage = inspect_shell(view)
    attempts = Counter()
    reviewers = set()
    transitions = set()
    reviews = {}
    history = []
    rejections = {}
    unresolved = set()
    scene = None
    while True:
        pending = [k for k in jobs if k not in reviews] if split else []
        targets = pending or [None]

        def ask(key, view=view, jobs=jobs, current=current, coverage=coverage):
            return reviewer(
                view
                | {
                    "profile_errors": coverage["profileErrors"],
                    "coverage_faults": coverage_faults(coverage),
                },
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
            check_reply(reply, [key] if key else jobs, scene=key is None)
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
            parents = view.get("parents", {})
            for owner, patch in edits:
                try:
                    candidate = apply_changes(view, patch)
                    # Accept a rollback, but never repeat the same failed round trip
                    # with different IDs for identical geometry.
                    transition = digest(
                        [
                            sorted(state["objects"].values())
                            for state in (view, candidate)
                        ]
                    )
                    if transition in transitions:
                        raise ValueError(
                            "This edit already led back to the same geometry. Reconsider the photo evidence."
                        )
                    updated = inventory(candidate)
                    check_geometry(jobs, updated)
                    next_coverage = inspect_shell(candidate)
                    check_coverage(view, coverage, candidate, next_coverage)
                except ValueError as error:
                    rejections[owner] = str(error)
                    unresolved.add(owner)
                    wave.setdefault("rejected", []).append([owner, str(error)])
                else:
                    transitions.add(transition)
                    coverage = next_coverage
                    view, jobs = candidate, updated
                    rejections.pop(owner, None)
                    unresolved.discard(owner)
                    wave.setdefault("edited", []).extend(e["owner"] for e in patch)
            if "edited" in wave:
                dirty = affected(original, jobs, parents)
                wave["recheck"] = sorted(dirty) if split else []
                for k in dirty | (original.keys() - jobs.keys()):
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
    clean = (
        clean
        and not any(j["flags"] for j in jobs.values())
        and not coverage_faults(coverage)
        and not coverage["profileErrors"]
    )
    result = {
        "coverage": coverage,
        "initial": initial,
        "mode": mode,
        "objects": view["objects"],
        "history": history,
        "added": sorted(jobs.keys() - baseline.keys()),
        "removed": sorted(baseline.keys() - jobs.keys()),
        "annotations": {
            k: [baseline[k]["scores"]["iou"], job["scores"]["iou"]]
            for k, job in jobs.items()
            if k in baseline and job["scores"] and baseline[k]["scores"]
        },
        "scene": scene,
        "pieces": reviews,
        "verified": clean,
        "image": fingerprint(current),
    }
    save(directory / "result.json", result)
    return result, current
