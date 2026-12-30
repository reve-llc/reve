"""A photo owner keeps the observations and checks the final render independently."""

import base64
import hashlib
import json

import cv2 as cv
import numpy as np

from geometry import OUT, PROP, read
from metrics import angle, bbox, evidence, iou, polygon

ROOT = PROP / "annotations/photos"
FIELDS = ("size", "placement", "angle", "color", "material")
VERDICTS = {"adjust", "match", "uncertain", "missing"}


def paths(i):
    return OUT / f"photos/1018-{i:02}.webp", OUT / f"after/{i}.png"


def validate_polygon(p):
    if not isinstance(p, list) or len(p) < 4 or len(p) % 2:
        raise ValueError("Expected rectangle or polygon")
    if any(
        type(v) is not int or not 0 <= v <= (400, 300)[j % 2] for j, v in enumerate(p)
    ):
        raise ValueError("Outside 400 × 300 grid")
    if len(p) == 4:
        if p[0] >= p[2] or p[1] >= p[3]:
            raise ValueError("Empty or reversed rectangle")
    elif cv.contourArea(np.array(p, "i").reshape(-1, 2)) < 1:
        raise ValueError("Empty outline")


def validate(i, report, reg, final=True):
    if (
        not isinstance(report, dict)
        or report.get("photo") != i
        or not isinstance(report.get("parts"), list)
    ):
        raise ValueError(f"Wrong or incomplete photo {i}")
    names = set()
    objects = set()
    for j, p in enumerate(report["parts"], 1):
        try:
            if not isinstance(p, dict):
                raise ValueError("Invalid part")
            for k in ("name", "color", "material", *(["note"] if final else [])):
                if not isinstance(p.get(k), str) or not p[k].strip():
                    raise ValueError("Missing " + k)
            key = p["name"].strip().casefold()
            if key in names:
                raise ValueError("Duplicate part " + key)
            names.add(key)
            if p["object"] is not None and p["object"] not in reg:
                raise ValueError("Unknown object " + str(p["object"]))
            objects.add(p["object"])
            validate_polygon(p["outline"])
            if final:
                if p["render"] != []:
                    validate_polygon(p["render"])
                checks = p["checks"]
                if (
                    not isinstance(checks, list)
                    or len(checks) != len(FIELDS)
                    or not set(checks) <= VERDICTS
                ):
                    raise ValueError("Invalid five checks")
                if not p["render"] and set(checks) != {"missing"}:
                    raise ValueError("Missing render needs five missing checks")
                if p["render"] and "missing" in checks:
                    raise ValueError("Marked counterpart labelled missing")
        except (TypeError, KeyError, ValueError) as exc:
            raise ValueError(f"Photo {i} part {j} — {exc}") from exc
    missing = set(evidence[str(i)][2]) - objects
    if missing:
        raise ValueError(f"Photo {i} has unreviewed objects {sorted(missing)}")
    return report


def stamp(i, report, view=None):
    # Bind checks to the two images and the exact observation set. Do not
    # silently promote a review after the camera or the scene moves.
    photo, render = paths(i)
    if view is None:
        view = read(OUT / "survey.json")["after"][str(i)]
    # The capture key covers the renderer, geometry, scene parameters,
    # source and camera pose. Require identical per-pixel IDs as well.
    sample = cv.resize(cv.imread(str(render)), (24, 18), interpolation=cv.INTER_AREA)
    return dict(
        capture=view["hash"],
        ids=hashlib.sha256((OUT / f"after/{i}-ids.png").read_bytes()).hexdigest(),
        sample=base64.b64encode(sample.tobytes()).decode(),
        owner=f"photo-{i:02}",
        source=hashlib.sha256(photo.read_bytes()).hexdigest(),
        render=hashlib.sha256(render.read_bytes()).hexdigest(),
        marks=hashlib.sha256(
            json.dumps(report["parts"], sort_keys=True).encode()
        ).hexdigest(),
    )


def current(previous, expected):
    if previous == expected:
        return True
    if not previous or any(
        previous.get(k) != expected[k]
        for k in ("source", "marks", "owner", "capture", "ids")
    ):
        return False
    # A fresh WebGL context can round colour channels differently. Keep
    # the original review hash, allowing only negligible block differences.
    try:
        a, b = [
            np.frombuffer(base64.b64decode(p["sample"], validate=True), np.uint8)
            for p in (previous, expected)
        ]
    except (ValueError, KeyError, TypeError):
        return False
    if len(a) != len(b):
        return False
    diff = np.abs(a.astype(int) - b)
    return diff.max() <= 2 and diff.mean() <= 0.15


def records(ids, reg):
    result = {}
    for i in ids:
        path = ROOT / f"{i:02}.json"
        if path.exists():
            result[str(i)] = validate(i, read(path), reg)
    return result


def sign(ids, reg):
    reports = records(ids, reg)
    if len(reports) != len(ids):
        raise ValueError("Incomplete assignments")
    for i in ids:
        r = reports[str(i)]
        r["review"] = stamp(i, r)
        path = ROOT / f"{i:02}.json"
        tmp = path.with_suffix(".tmp")
        # Keep one observation per line for reviewable per-part changes.
        parts = ",\n".join(
            "    " + json.dumps(p, ensure_ascii=False, separators=(",", ":"))
            for p in r["parts"]
        )
        tmp.write_text(
            "{"
            + f'\n  "photo": {i},\n  "review": '
            + json.dumps(r["review"])
            + ',\n  "parts": [\n'
            + parts
            + "\n  ]\n}\n"
        )
        tmp.replace(path)


def measure(part, images):
    masks = [
        polygon(im.shape, part[field])
        for im, field in zip(images, ("outline", "render"))
    ]
    boxes = [bbox(mask) for mask in masks]
    colors = [
        np.median(im[mask], axis=0)[::-1].round().astype(int).tolist()
        if mask.any()
        else None
        for im, mask in zip(images, masks)
    ]
    result = dict(boxes=boxes, colors=colors, overlap=float(iou(*masks)))
    if all(colors):
        x, y, w, h = boxes[0]
        u, v, a, b = boxes[1]
        result.update(
            offset=[u - x + (a - w) / 2, v - y + (b - h) / 2],
            angle=float(
                np.degrees(abs(np.arcsin(np.sin(angle(masks[0]) - angle(masks[1])))))
            ),
        )
    return result


def observations(ids, reg, overrides=None, views=None):
    reports = records(ids, reg)
    reports.update(overrides or {})
    result = {}
    for i in ids:
        key = str(i)
        r = reports.get(key)
        status = "unassigned"
        parts = []
        if r:
            validate(i, r, reg)
            expected = stamp(i, r, views[key] if views else None)
            if current(r.get("review"), expected):
                status = "reviewed"
                images = [cv.imread(str(p)) for p in paths(i)]
                if images[0].shape != images[1].shape:
                    raise ValueError("Image dimensions disagree")
                parts = [dict(p, measure=measure(p, images)) for p in r["parts"]]
            elif r.get("review", {}).get("source") == expected["source"]:
                status = "recheck"
                parts = [
                    {
                        k: p[k]
                        for k in ("name", "object", "outline", "color", "material")
                    }
                    for p in r["parts"]
                ]
            else:
                status = "unverified"
        result[key] = dict(owner=f"photo-{i:02}", status=status, parts=parts)
    return result


def assignments(stage, ids, reg, drafts):
    from pathlib import Path

    instructions = Path("skills/photo-analyst/SKILL.md").read_text()
    for i in ids:
        source, render = paths(i)
        owner = f"photo-{i:02}"
        yield dict(
            stage=stage,
            object=owner,
            owner=owner,
            photo=i,
            role="photo-analyst",
            instructions=instructions,
            parameters=[],
            source=str(source.resolve()),
            render=str(render.resolve()) if stage == "check" else None,
            previous=drafts.get(str(i)),
            required=evidence[str(i)][2],
            registry=sorted(reg),
            output="Return JSON with tokens, empty changes and report. During mark supply photo and parts with name, object, outline, color, material. During check retain that inventory and add render, checks and note for every part. Do not edit files.",
        )


def collect(stage, ids, reg, run, path, command, cap, reserve, drafts, views=None):
    from specialists import dispatch

    dispatch(command, assignments(stage, ids, reg, drafts), run, path, cap, reserve)
    result = {}
    for i in ids:
        key = f"{stage}/photo-{i:02}"
        response = run["agents"].get(key)
        if not response or response["status"] != "returned":
            raise ValueError(
                f"Incomplete {key}. Check token budget and adapter ledger."
            )
        report = validate(i, response.get("report"), reg, final=stage == "check")
        if stage == "check":

            def inventory(r):
                return [(p["name"], p["object"], p["outline"]) for p in r["parts"]]

            if inventory(drafts[str(i)]) != inventory(report):
                raise ValueError(f"{key} changed original marks")
            report["review"] = stamp(i, report, views[str(i)])
        result[str(i)] = report
    return result
