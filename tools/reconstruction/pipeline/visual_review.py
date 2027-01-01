"""Bind visual inspection to the exact images, marks and geometry being assessed."""

import hashlib
import shutil
from pathlib import Path

from assembly_fit import bound_view
from geometry import read, save
from geometry_quality import failures, regressions
from scene import digest


def fingerprint(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def verdict(row):
    if not isinstance(row, dict) or row.get("decision") not in ("pass", "revise"):
        return "pending"
    if not all(
        isinstance(row.get(k), str) and row[k].strip() for k in ("reviewer", "evidence")
    ):
        return "pending"
    return row["decision"]


def unexpected_surfaces(view, lock):
    """Find interruptions along the floor that have no observation in this view."""
    import numpy as np
    from metrics import photo
    from reconcile import scene
    from solid import Camera

    key = str(view["photo"])
    if "cameras" not in lock:
        return []
    objects = scene(lock, view["photo"])
    camera = Camera(lock["cameras"][key], (300, 400), photo(view["photo"]).shape)
    ids = camera.render(objects)
    view = bound_view(view, lock)
    known = {k for m in view["marks"] for k in m["keys"] + m.get("include", [])}
    band = ids[-15:]
    counts = np.bincount(band.ravel(), minlength=len(objects) + 1)
    return [
        k
        for j, (k, row) in enumerate(objects.items(), 1)
        if counts[j] > 0.08 * band.size
        and k not in known
        and row[0] not in ("rug", "roof", "panel", "beam")
        and "floor" not in k.lower()
    ]


def review_jobs(marks):
    """The source observations covered by a visual review token."""
    return {
        m["agent"]: {
            field: m.get(field)
            for field in (
                "number",
                "name",
                "keys",
                "assembly",
                "component",
                "reflected_by",
                "include",
                "outline",
            )
        }
        for m in marks
    }


def review(data, folder, cache):
    lock = data["lock"]
    summary = {
        "status": "blocked",
        "flagged": 0,
        "pending": 0,
        "revise": 0,
        "regressed": 0,
        "foreground": 0,
        "physical": len(lock["physical"]),
    }
    for key, v in data["views"].items():
        marks = v["marks"]
        files = {
            f"{stage}-{key}.webp": fingerprint(folder / f"{stage}-{key}.webp")
            for stage in ("photo", "independent", "reconciled", "final")
        }
        jobs = review_jobs(marks)
        token = digest([files, lock["seal"], jobs])
        directory = cache / "reviews" / token
        directory.mkdir(parents=True, exist_ok=True)
        save(
            directory / "queue.json",
            {"token": token, "files": files, "photo": v["photo"], "jobs": jobs},
        )
        record = directory / "verdicts.json"
        answers = read(record) if record.exists() else {}
        if (
            not isinstance(answers, dict)
            or answers.get("token") != token
            or not isinstance(answers.get("jobs", {}), dict)
        ):
            answers = {}
        status = verdict(answers.get("scene"))
        v["review"] = {"token": token, "decision": status, "flagged": 0}
        unexpected = unexpected_surfaces(v, lock)
        v["review"]["unexpected"] = unexpected
        summary["foreground"] += len(unexpected)
        if status != "pending":
            v["review"]["evidence"] = answers["scene"]["evidence"]
        if status != "pass":
            summary[status] += 1

        def scores(stage, marks=marks):
            return {m["number"]: m[stage] for m in marks if m["original"]}

        issues = regressions(scores("independent"), scores("final"))
        issues = list(dict.fromkeys(issues + lock["regressions"].get(key, [])))
        v["review"]["regressions"] = issues
        summary["regressed"] += bool(issues or lock["regressions"].get(key))
        for m, shared in zip(marks, bound_view(v, lock)["marks"], strict=True):
            answer = answers.get("jobs", {}).get(m["agent"])
            result = verdict(answer)
            m["visual"] = result
            m.pop("evidence", None)
            if result != "pending":
                m["evidence"] = answer["evidence"]
            if result != "pass":
                summary[result] += 1
            flags = failures(m["final"]) if m.get("final") else []
            if m["original"]:
                for issue in issues:
                    number, _, reason = issue.partition(" ")
                    if number == str(m["number"]):
                        flags.append("Merge · " + reason)
            if m.get("unresolved"):
                flags.append(m["unresolved"])
            if result == "revise":
                flags.append("Visual correction requested")
            for k in shared["keys"]:
                flags.extend(lock["physical"].get(k, []))
            m["flags"] = flags
            if flags:
                summary["flagged"] += 1
                v["review"]["flagged"] += 1
    if not any(n for k, n in summary.items() if k != "status"):
        summary["status"] = "verified"
    data["quality"] = summary


def previous_attempt(data, folder, path):
    """Display an earlier retry only if every source image matches exactly."""
    import cv2 as cv
    from geometry_studio import GRID, compare
    from metrics import photo
    from object_agent import masks_for
    from reconcile import scene, verify
    from solid import Camera

    prior = Path(path)
    archived = read(prior / "comparison.json")
    lock = archived["lock"]
    verify(lock)
    for key in data["views"]:
        source = f"photo-{key}.webp"
        if fingerprint(prior / source) != fingerprint(folder / source):
            raise ValueError(f"Previous source differs for {key}")
    for key, view in data["views"].items():
        pose = lock["cameras"][key]
        camera = Camera(pose, GRID, photo(int(key)).shape, archived["parts"])
        masks = masks_for(bound_view(view, lock), scene(lock, int(key)), camera)
        image = cv.imread(str(prior / f"final-{key}.webp"))
        view["scores"]["previous"] = compare(
            view, pose, lock["offsets"].get(key, [0] * 3), image, masks, "previous"
        )
        shutil.copyfile(prior / f"final-{key}.webp", folder / f"previous-{key}.webp")
    data["previous"] = True
    save(folder / "comparison.json", data)
