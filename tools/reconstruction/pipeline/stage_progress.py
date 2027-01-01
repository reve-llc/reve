"""Carry unresolved evidence forward without turning it into approval."""

import json

from geometry import read, save
from object_agent import temporary
from scene import digest
from shell_loop import LIMIT


def review_key(stage):
    # A change of camera, geometry, pixels, survey evidence or verdict reopens
    # the issue. Exclude display-only fields generated after the decision.
    # Match the persisted JSON representation, including numeric camera IDs.
    stage = json.loads(json.dumps(stage))
    return digest(
        {
            str(i): [
                v["token"],
                v["jobs"],
                v.get("scene"),
                v.get("survey"),
                v.get("reconciliationInput"),
            ]
            for i, v in stage.items()
        }
    )


def record_search(cache, stage, reports, combinations):
    """A fully reviewed, exhausted joint search is a terminal shell attempt."""
    dest = cache / "reconciliation" / "exhausted"
    path = dest / f"{review_key(stage)}.json"
    if not reports or not all(r.get("review") for r in reports.values()):
        return
    path.unlink(missing_ok=True)
    if len(combinations) < LIMIT or any(not c["rejected"] for c in combinations):
        return
    if len({digest(c["sources"]) for c in combinations}) < LIMIT:
        return
    dest.mkdir(exist_ok=True, parents=True)
    save(
        path,
        {
            "trials": len(combinations),
            "groups": {
                name: {"photos": r["photos"], "evidence": r["review"]["evidence"]}
                for name, r in reports.items()
            },
        },
    )


def protect(previous, candidate, *, completed=None):
    """Check against the input, never against seals supplied by a trial or cache."""
    if not previous:
        return
    for field in ("accepted", "deferred"):
        records = candidate.get(field, {}).copy()
        records.pop(completed, None)
        if previous.get(field, {}) != records:
            raise ValueError("A later fit changed a prior review")
    if any(previous.get(k) != candidate.get(k) for k in ("photo", "pose")):
        raise ValueError("A later fit changed the camera or prior review")
    active, archived = candidate["objects"], candidate.get("wall_sections", {})
    if set(active) != {m["id"] for m in candidate["marks"] if "id" in m}:
        raise ValueError("Invalid active inventory")
    for key in (
        "wall_runs",
        "floor_bearings",
        "cap_bearings",
        "eave_runs",
        "beam_joins",
        "wall_profiles",
        "camera_survey",
        "shared_members",
        "rafter_bearings",
        "roof_hips",
        "roof_seats",
        "roof_stops",
        "beam_stops",
        "beam_miters",
    ):
        if previous.get(key) != candidate.get(key):
            raise ValueError(f"Protected support changed: {key}")
    if active.keys() & archived.keys():
        raise ValueError("Ambiguous active and archived geometry")
    known = previous.get("wall_sections", {}) | previous["objects"]
    if set(archived) != {k for k in known if temporary(previous["photo"], k)}:
        raise ValueError("Changed archived wall inventory")
    marks = {m["number"]: m for m in candidate["marks"]}
    if len(marks) != len(candidate["marks"]):
        raise ValueError("Duplicate observation number")
    for m in previous["marks"]:
        if temporary(previous["photo"], m.get("id", "")):
            continue
        new = marks.get(m["number"], {})
        for field in ("id", "phase", "keys", "outline", "agent"):
            if m.get(field) != new.get(field):
                raise ValueError(f"Changed earlier observation {m['number']}")
        history = m.get("history", [])
        if history != new.get("history", [])[: len(history)]:
            raise ValueError(f"Changed earlier measurements {m['number']}")
    for key, geom in known.items():
        # Only the temporary infill leaves the render when openings take over.
        target = archived if temporary(previous["photo"], key) else active
        if target.get(key) != geom:
            raise ValueError(f"Protected geometry changed: {key}")
        if key in active and candidate["parents"].get(key) != previous["parents"].get(
            key
        ):
            raise ValueError(f"Protected support changed: {key}")


def issues(packet):
    rows = []
    for agent, job in packet["jobs"].items():
        reasons = [*job["flags"], *job.get("surveyIssues", [])]
        if job["decision"] != "pass":
            reasons.append(job.get("evidence") or "Review held for calibration")
        if reasons:
            rows.append({"agent": agent, "owner": job["owner"], "reasons": reasons})
    return rows


def exhausted_local(cache, packet):
    """Count distinct inspected fits, not restarts, timeouts or missing jobs."""
    jobs = packet["jobs"]
    if any(j["decision"] == "pending" for j in jobs.values()):
        return False
    failures = [r["agent"] for r in issues(packet)]
    if packet.get("scene") == "revise":
        failures.append("scene")
    if not failures:
        return False
    # Scope retries to one photograph and layer. Keep the last issue set so
    # fixing a piece resets its budget if a future fit breaks it again.
    folder = cache / "stages" / packet["phase"]
    path = folder / f"retries-{packet['photo']}.json"
    prior = read(path) if path.exists() else {}
    attempts = {}
    for key in failures:
        stamps = prior.get(key, [])
        if packet["token"] not in stamps:
            stamps.append(packet["token"])
        attempts[key] = stamps[-LIMIT:]
    save(path, attempts)
    return all(len(rows) >= LIMIT for rows in attempts.values())


def shell_reason(cache, search, i, packet):
    cov = packet["coverage"]
    camera = packet["survey"]["calibration"]
    if any(
        cov.get(k)
        for k in ("cameraErrors", "profileErrors", "pixels", "wallGaps", "detached")
    ):
        return None
    if not camera.get("hold"):
        if exhausted_local(cache, packet):
            return {
                "reason": f"{LIMIT} distinct reviewed fits still disagree",
                "evidence": [
                    packet.get("sceneEvidence") or "Local corrections exhausted"
                ],
            }
        return None
    groups = [
        g["evidence"] for g in search.get("groups", {}).values() if i in g["photos"]
    ]
    waiting = [j for j in packet["jobs"].values() if j["decision"] == "pending"]
    # A camera hold can prevent issuing a review. Only a measured conflict
    # with no local assignment may travel forward with a pending decision.
    if not groups or (
        waiting
        and (
            camera.get("localOnly")
            or not all(j["flags"] or j.get("surveyIssues") for j in waiting)
        )
    ):
        return None
    return {
        "reason": f"{search['trials']} joint fits rejected",
        "evidence": groups + camera.get("rejected", []),
    }


def finish_stage(phase, views, report, cache, dest):
    from geometry_stages import seal

    search = {}
    if phase == "shell":
        path = cache / "reconciliation/exhausted" / f"{review_key(report)}.json"
        if path.exists():
            search = read(path)
    pending = 0
    carried = {}
    for i, packet in report.items():
        view = views[i]
        unresolved = packet["blocked"]
        if phase == "shell":
            packet["infill"] = [k for k in view["objects"] if temporary(i, k)]
        if phase == "shell" and not unresolved:
            (cache / "stages" / phase / f"retries-{i}.json").unlink(missing_ok=True)
        if unresolved:
            record = packet.get("terminal")
            if phase == "shell":
                record = shell_reason(cache, search, i, packet)
            if record:
                entry = {
                    "phase": phase,
                    "photo": i,
                    "token": packet["token"],
                    "seal": seal(view, phase),
                    "pieces": issues(packet),
                    **record,
                }
                view.setdefault("deferred", {})[phase] = entry
                save(cache / "stages" / phase / packet["token"] / "issues.json", entry)
                print(
                    f"{phase} {i} · {unresolved} deferred · {record['reason']}",
                    flush=True,
                )
            else:
                pending += unresolved
        if view.get("deferred"):
            carried[i] = packet["deferred"] = view["deferred"]
    save(dest / "issues.json", carried)
    return {
        "stage": phase,
        "blocked": pending,
        "status": "blocked" if pending else "provisional" if carried else "verified",
        "folder": str(dest),
    }


def index_layers(dest, phase, report):
    """Show only layers from the current chain of checkpoints."""
    import shutil
    from pathlib import Path

    from object_agent import PHASES

    root = dest.parent
    path = root / "layers.json"
    prior = read(path) if path.exists() else {}
    layers = {}
    for name in PHASES:
        if name == phase:
            break
        if name in prior:
            layers[name] = prior[name]
    layers[phase] = {
        "pieces": sum(len(v["jobs"]) for v in report.values()),
        "issues": sum(
            len(v.get("deferred", {}).get(phase, {}).get("pieces", []))
            for v in report.values()
        ),
        "held": any(phase in v.get("deferred", {}) for v in report.values()),
        "pending": any(
            v["blocked"] and phase not in v.get("deferred", {}) for v in report.values()
        ),
    }
    save(path, layers)
    shutil.copy(Path("studio/geometry-first/layers.html"), root / "index.html")


def check_visibility(previous, candidate):
    """Allow partial occlusion. Reject loss of a previously observed surface."""
    from geometry_first import evaluate

    pose = previous["pose"]
    before = evaluate(previous, previous["objects"], pose)
    after = evaluate(candidate, candidate["objects"], pose)
    for n in before.keys() & after.keys():
        old, new = before[n], after[n]
        if (old["iou"] and not new["iou"]) or (not old["missing"] and new["missing"]):
            raise ValueError(f"Photo {previous['photo']} lost earlier observation {n}")


def publish_verified(data, draft, destination):
    """Keep the last studio until all layers, merge and final images pass."""
    import shutil
    from tempfile import TemporaryDirectory

    if (
        data["quality"]["status"] != "verified"
        or data.get("deferred")
        or data["lock"].get("physical")
        or data["lock"].get("regressions")
    ):
        return draft
    with TemporaryDirectory(dir=destination.parent) as temp:
        from pathlib import Path

        fresh, backup = Path(temp) / "verified", Path(temp) / "previous"
        shutil.copytree(draft, fresh)
        if destination.exists():
            destination.rename(backup)
        try:
            fresh.rename(destination)
        except OSError:
            if backup.exists():
                backup.rename(destination)
            raise
    return destination
