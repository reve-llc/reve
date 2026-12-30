"""Stage 1 trials. Only a validated patch can move the current scene forward."""

from collections import Counter
from concurrent.futures import ThreadPoolExecutor

import numpy as np
from construction import parts
from cross_calibration import RETRY_AFTER
from geometry import save
from geometry_quality import physical_errors, rafter_fits
from jsonschema import validate
from metrics import bbox, photo, polygon
from object_agent import measure
from scene import digest
from shell_connectivity import disconnected, floor_contacts, lost_support, trim_roofs
from shell_quality import camera_errors, inspect_shell, render_shell, roof_crossings
from shell_reviewer import CHECKS, SCHEMA, dispatch, scene_schema
from solid import Camera, triangles
from visual_review import fingerprint

LIMIT = 5


def inventory(view):
    # The active inventory can diverge from the original marks. Keep marks for
    # diagnostic comparisons without binding a new object to a retired ID.
    marks = {m["id"]: m for m in view.get("marks", []) if m.get("id")}
    objects = view["objects"]
    physics = physical_errors(objects)
    for key, peers in roof_crossings(objects).items():
        physics.setdefault(key, []).extend(
            f"Roof passes through {peer}" for peer in peers
        )
    # Keep the per-piece flag stable during partial repairs. The changing
    # nearest gap is reported in the whole-shell coverage diagnostics.
    for key in disconnected(objects):
        physics.setdefault(key, []).append("No connection to the ground slab")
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


def check_reply(reply, allowed, *, scene=False, occlusions=None):
    validate(
        {k: v for k, v in reply.items() if k not in ("reviewer", "seconds", "tokens")},
        scene_schema(occlusions) if scene else SCHEMA,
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
        if old and row == old[:9]:
            raise ValueError(f"{key} unchanged")
        objects[key] = row
    if not objects:
        raise ValueError("Empty structural shell")
    parents = {
        k: v
        for k, v in view.get("parents", {}).items()
        if k in objects and v in objects
    }
    objects = trim_roofs(
        objects,
        view.get("roof_hips", []),
        view.get("roof_stops", []),
        view.get("roof_seats", []),
        view.get("beam_miters", []),
        view.get("beam_stops", []),
    )
    return view | {"objects": objects, "parents": parents}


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
        if (
            previous.get("visible")
            and not job["visible"]
            and previous["geometry"] != job["geometry"]
        ):
            reasons.append(f"{key} disappeared")
    for key in sorted(seated_beams(before) - seated_beams(after)):
        if key in after and after[key]["geometry"][0] == "beam":
            reasons.append(f"{key} detached from roof")
    old, new = (
        {k: job["geometry"] for k, job in jobs.items()} for jobs in (before, after)
    )
    old_contacts, new_contacts = floor_contacts(old), floor_contacts(new)
    for wall in sorted(lost_support(old, new)):
        reasons.append(f"{wall} lost full support at its base")
    for wall, slab in sorted(old_contacts - new_contacts):
        if wall in after and slab in after:
            reasons.append(
                f"{wall} lost flush contact with {slab} at baseY + slab height"
            )
    if reasons:
        raise ValueError(", ".join(dict.fromkeys(reasons)))


def newly_hidden(before, after, jobs, updated, tracked=()):
    """Identify foreground objects hiding an unchanged piece in this revision."""
    hidden = [
        key
        for key in jobs.keys() & updated.keys()
        if (jobs[key]["visible"] or key in tracked) and not updated[key]["visible"]
    ]
    if not hidden:
        return {}
    # Use the exact grid used to assign visibility, including thin timbers.
    camera = Camera(before["pose"], (300, 400), photo(before["photo"]).shape)
    old = camera.render(before["objects"])
    new = camera.render(after["objects"])
    names = list(after["objects"])
    result = {}
    for key in sorted(hidden):
        if key in tracked:
            # The old image no longer exposes this part. A later patch may
            # replace the occluder or move the hidden geometry entirely.
            mask = camera.render({key: after["objects"][key]}) != 0
        else:
            mask = old == list(before["objects"]).index(key) + 1
        foreground = np.unique(new[mask])
        if not foreground.size or 0 in foreground:
            raise ValueError(f"{key} disappeared without a covering surface")
        result[key] = [names[n - 1] for n in foreground]
    return result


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
    problems = []
    if result.get("detached"):
        problems.append(f"Disconnected structural groups {result['detached']}")
    if result["pixels"] or result["wallGaps"]:
        problems.append(
            f"{result['pixels']} exposed pixels in {result.get('regions', [])[:8]} "
            f"(x, y, width, height, area), wall gaps {result['wallGaps'][:8]} "
            "(axis, plane, start, end, first uncovered height). A gap with "
            "offsetY is visible from a camera shifted vertically by that many "
            "metres. Check the wall behind the photographed edge."
        )
    return "\n".join(problems) or None


def check_coverage(view, before, candidate, after):
    """Partial repairs may leave old holes. Never introduce a new one."""
    previous_detached = {k for g in before.get("detached", []) for k in g["members"]}
    if any(
        k not in previous_detached
        for g in after.get("detached", [])
        for k in g["members"]
    ):
        raise ValueError(coverage_faults(after))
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
    if errors := camera_errors(view):
        raise ValueError(f"Check camera and measurements before review: {errors}")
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
    occlusions = {}
    scene = None
    # An unchanged measurement after three different corrections is a
    # survey problem. Keep the five-attempt limit for ordinary edits.
    persistent = {}
    recalibrate = set()
    while True:
        pending = [k for k in jobs if k not in reviews] if split else []
        targets = pending or [None]

        def ask(key, view=view, jobs=jobs, current=current, coverage=coverage):
            return reviewer(
                view
                | {
                    "profile_errors": coverage["profileErrors"],
                    "measured_faces": coverage.get("faceEdges", {}),
                    "measured_beams": coverage.get("measuredBeams", []),
                    "measured_traces": coverage.get("beamTraces", {}),
                    "occlusions": occlusions.copy(),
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
            check_reply(
                reply, [key] if key else jobs, scene=key is None, occlusions=occlusions
            )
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
            if (
                not key
                and reply["decision"] == "pass"
                and any(not reply["occlusion_evidence"][k].strip() for k in occlusions)
            ):
                reply = reply | {
                    "decision": "blocked",
                    "evidence": "Missing justification for newly hidden pieces.",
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
            starting_errors = {e["label"] for e in coverage["profileErrors"]}
            # All proposed edits share this exact snapshot. Validate independent
            # patches one at a time and scene-wide edits as one transaction.
            edits = (
                [(e["owner"], [e]) for e in changes] if pending else [(None, changes)]
            )
            original = jobs
            previous_occlusions = occlusions.copy()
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
                    hidden = newly_hidden(view, candidate, jobs, updated, occlusions)
                except ValueError as error:
                    rejections[owner] = str(error)
                    unresolved.add(owner)
                    wave.setdefault("rejected", []).append([owner, str(error)])
                else:
                    transitions.add(transition)
                    occlusions.update(hidden)
                    for k in list(occlusions):
                        if k not in updated or updated[k]["visible"]:
                            del occlusions[k]
                    coverage = next_coverage
                    view, jobs = candidate, updated
                    rejections.pop(owner, None)
                    unresolved.discard(owner)
                    wave.setdefault("edited", []).extend(e["owner"] for e in patch)
            if "edited" in wave:
                dirty = affected(original, jobs, parents)
                dirty.update(
                    k
                    for k, covers in occlusions.items()
                    if previous_occlusions.get(k) != covers
                )
                wave["recheck"] = sorted(dirty) if split else []
                for k in dirty | (original.keys() - jobs.keys()):
                    reviews.pop(k, None)
                # Keep previous rejection context for each object reviewer.
                unresolved.difference_update(wave["edited"])
                current = capture(view, directory / "preview")
                scene = None
            current_errors = {e["label"] for e in coverage["profileErrors"]}
            persistent = {k: v for k, v in persistent.items() if k[0] in current_errors}
            for issue in current_errors & starting_errors:
                for change in changes:
                    owner = change["owner"]
                    seen = persistent.setdefault((issue, owner), set())
                    seen.add(digest(change))
                    if len(seen) >= RETRY_AFTER:
                        recalibrate.add(issue)
            if recalibrate:
                scene = {
                    "decision": "blocked",
                    "evidence": "Return to camera survey",
                    **dict.fromkeys(CHECKS, "Held for cross-calibration"),
                }
                break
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
        "calibrationReturn": sorted(recalibrate),
        "occlusions": occlusions,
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
