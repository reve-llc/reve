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


def rebuild(rows, key, group):
    # Preserve real joints when the base dimensions change. An attached panel
    # may change height or thickness while a hob keeps its own dimensions.
    if group.get("fronts"):
        _, x, y, z, w, h, d, *_ = rows[key]
        top = rows["kitchen.top"]
        top[1:4] = [x, y + h, z - 0.105]
        top[4] = w + 0.08
        top[6] = d + 0.27
        hob = rows["kitchen.hob"]
        hob[1:4] = [x + 0.025, y + h + top[5], z - 0.055]
        drawers = rows["kitchen.drawers"]
        drawers[1:7] = [x, y + 0.065, z + d / 2 + 0.01, w, h - 0.068, 0.02]
        inset = rows["kitchen.drawerfront"]
        inset[1:7] = [
            x - w / 3,
            y + h - drawers[5] / 3,
            z + d / 2 + 0.024,
            w * 0.325,
            drawers[5] * 0.313,
            0.008,
        ]
    if group.get("cabinet"):
        _, x, y, z, w, h, d, *_ = rows[key]
        oven = rows["kitchen.ovenface"]
        oven[2] = y + 0.50
        oven[5] = min(0.64, h - 0.50)
        tall = rows["kitchen.tall"]
        tall[3] = z - (w + tall[4]) / 2
        tall[5] = h * 0.95
        counter = rows["kitchen.return"]
        counter[3] = z + (w + counter[4]) / 2
        counter[5] = 0.762
        rack = rows["kitchen.siderack"]
        rack[3] = counter[3]
        rack[2] = y + h - 0.21
        mixer = rows["kitchen.sidemixer"]
        mixer[2:4] = [y + counter[5], z + w / 2 + 0.18]


def candidates(view, group):
    objects = view["objects"]
    key = group["root"]
    axes = group["axes"]
    members = group.get("repeat", [key])
    targets = group["anchors"]
    bounds = {
        "x": 0.75,
        "z": 0.75,
        "yaw": 25,
        "spacing": 0.14,
        "height": 0.18,
        "depth": 0.39,
        "width": 0.20,
    }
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
    if group.get("travel"):
        bounds.update(group["travel"])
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
            row[4] += changes.get("width", 0)
            row[6] += changes.get("depth", 0)
            row[7] += changes.get("yaw", 0)
            if "clearance" in group:
                wall = objects[group["clearance"]]
                if wall[7] % 180 != 90 or row[7] % 180:
                    raise ValueError("Only an axis-aligned side clearance is supported")
                row[1] = min(row[1], wall[1] - (wall[6] + row[4]) / 2)
            if "beam" in group:
                _, bx, by, bz, _, bh, _, _, tilt, *_ = objects[group["beam"]]
                if (
                    abs(row[1] - bx)
                    > objects[group["beam"]][4] * np.cos(np.deg2rad(tilt)) / 2
                ):
                    raise ValueError("Fan outside its supporting beam")
                angle = np.deg2rad(tilt)
                row[3] = bz
                row[2] = (
                    by
                    + bh / 2
                    + (row[1] - bx) * np.tan(angle)
                    - bh / (2 * np.cos(angle))
                    - row[5]
                )
            out = moved(out, view["parents"], owner, row)
            for k in group.get("companions", []):
                obj = objects[k].copy()
                obj[1] += changes.get("x", 0)
                obj[3] += changes.get("z", 0)
                out = moved(out, view["parents"], k, obj)
            # The dependency graph must own every part changed by a recipe.
            # Work on private rows even if a parent declaration is missing.
            if group.get("fronts") or group.get("cabinet"):
                assembly = {k: r for k, r in out.items() if r is not objects[k]}
                rebuild(assembly, owner, group)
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


def regressions(baseline, result):
    """Check every outline against the same starting frame."""
    return [
        n
        for n, r in baseline.items()
        if (r["iou"] and not result[n]["iou"])
        or (not r["missing"] and result[n]["missing"])
        or r["iou"] - result[n]["iou"] > 0.025
    ]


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
            lost = regressions(baseline, result)
            improvement = sum(result[n]["iou"] - scores[n]["iou"] for n in observed)
            entry.update(lost=lost, gain=round(improvement, 4))
            if lost or improvement <= 0:
                continue
            record["accepted"] = changes
            view["objects"], scores = objects, result
            break
    return view, records
