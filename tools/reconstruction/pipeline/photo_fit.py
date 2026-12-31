"""Fit measured landmarks in a copy of an independent scene, in metres."""

from copy import deepcopy

import numpy as np
import yaml
from geometry import PROP
from geometry_quality import physical_errors
from metrics import polygon
from object_agent import GRID, masks_for, measure, moved
from perspective import project
from roof_joints import frame
from scipy.optimize import least_squares
from solid import Camera


def candidates(view, group):
    objects = view["objects"]
    key = group["root"]
    axes = group["axes"]
    members = group.get("repeat", [key])
    targets = group["anchors"]
    bounds = {"x": 0.75, "z": 0.75, "yaw": 25, "spacing": 0.14, "height": 0.18}
    if "y" in axes:
        # Only slide a mounted shelf along the face of its surveyed support.
        wall = objects[group["mounted"]]
        shelf = objects[key]
        gap = wall[3] - wall[6] / 2 - shelf[3] - shelf[6] / 2
        if abs(gap) > 0.015 or wall[7] % 180 or shelf[7] % 180:
            raise ValueError("Shelf would leave its support")
        bounds["y"] = min(
            0.24, shelf[2] - wall[2], wall[2] + wall[5] - shelf[2] - shelf[5]
        )
    limits = np.array([bounds[a] for a in axes])
    spacing = (objects[members[0]][1] - objects[members[-1]][1]) / max(
        1, len(members) - 1
    )

    def adjust(params):
        changes = dict(zip(axes, params, strict=True))
        out = objects
        for idx, owner in enumerate(members):
            row = objects[owner].copy()
            row[1] = (
                objects[key][1]
                + changes.get("x", 0)
                + (len(members) // 2 - idx) * (spacing + changes.get("spacing", 0))
            )
            row[2] += changes.get("y", 0)
            row[3] = objects[key][3] + changes.get("z", 0)
            row[5] += changes.get("height", 0)
            row[7] += changes.get("yaw", 0)
            out = moved(out, view["parents"], owner, row)
        return out

    def errors(rows):
        delta = []
        for k, points in targets.items():
            row = rows[k]
            center, rotation = frame(row)
            for local, uv in points:
                world = center + (np.array(local) * row[4:7]) @ rotation
                delta.extend(
                    project(view["pose"], (view["height"], view["width"]), world) - uv
                )
        return np.array(delta)

    def residual(params):
        return np.r_[errors(adjust(params)), params / limits * 5]

    def rms(rows):
        return round(float(np.mean(errors(rows).reshape(-1, 2) ** 2) * 2) ** 0.5, 2)

    fit = least_squares(
        residual,
        np.zeros(len(axes)),
        bounds=(-limits, limits),
        loss="soft_l1",
        f_scale=6,
    )
    for scale in (1, 0.9, 0.75, 0.5, 0.25):
        trial = adjust(fit.x * scale)
        yield trial, rms(objects), rms(trial)


def targets(view, groups):
    # A trace of the rear wall also spans the explicitly annotated shelf plants.
    # Score the visible wall on the same pixels in both snapshots.
    masks = {
        m["number"]: polygon(GRID, m["outline"]) for m in view["marks"] if m["outline"]
    }
    for group in groups.values():
        if "mounted" not in group:
            continue
        root = group["root"]
        for support in view["marks"]:
            if support.get("id") != group["mounted"] or not support["outline"]:
                continue
            for piece in view["marks"]:
                key = piece.get("id")
                if piece["outline"] and (
                    key == root or view["parents"].get(key) == root
                ):
                    masks[support["number"]] &= ~masks[piece["number"]]
    return masks


def evaluate(view, objects, masks):
    camera = Camera(view["pose"], GRID, (view["height"], view["width"]))
    return {
        m["number"]: measure(masks[m["number"]], hit)
        for m, hit in zip(view["marks"], masks_for(view, objects, camera), strict=True)
        if m["outline"]
    }


def fit_assemblies(source):
    view = deepcopy(source)
    photo = view["photo"]
    config = yaml.safe_load((PROP / "architecture/photo-fit.yaml").read_text())
    records = []
    editable = {
        m["id"]
        for m in view["marks"]
        if m.get("id") and m["phase"] in ("furniture", "details")
    }
    fixed = {
        m["id"]
        for m in view["marks"]
        if m.get("id") and m["phase"] in ("shell", "openings")
    }
    groups = config[photo]
    masks = targets(view, groups)
    scores = evaluate(view, view["objects"], masks)
    baseline = scores
    for label, group in groups.items():
        issues = physical_errors(view["objects"])
        record = {"assembly": label, "attempts": []}
        records.append(record)
        for objects, start, end in candidates(view, group):
            changes = {k: r for k, r in objects.items() if r != view["objects"][k]}
            if fixed.intersection(changes) or changes.keys() - editable:
                raise ValueError("Trial would move structural geometry")
            errors = {
                k: flags
                for k, flags in physical_errors(objects).items()
                if set(flags) - set(issues.get(k, []))
            }
            entry = {"before": start, "after": end, "errors": errors}
            record["attempts"].append(entry)
            if errors or end >= start:
                continue
            result = evaluate(view, objects, masks)
            observed = {
                m["number"]
                for m in view["marks"]
                if m.get("id") in changes and m["outline"]
            }
            lost = [
                n
                for n, r in baseline.items()
                if (r["iou"] and not result[n]["iou"])
                or (not r["missing"] and result[n]["missing"])
                or r["iou"] - result[n]["iou"] > 0.025
            ]
            improvement = sum(result[n]["iou"] - scores[n]["iou"] for n in observed)
            entry.update(lost=lost, gain=round(improvement, 4))
            if lost or improvement <= 0:
                continue
            record["accepted"] = changes
            view["objects"], scores = objects, result
            break
    return view, records
