"""Fit a single set of kitchen and dining assemblies with one fixed camera."""

from copy import deepcopy

import numpy as np
import yaml
from geometry import PROP
from geometry_quality import physical_errors
from perspective import project
from photo_fit import evaluate, regressions, targets
from roof_joints import frame
from scipy.optimize import least_squares

FLOOR = 0.11
CHAIRS = ("dining.north", "dining.south", "dining.east", "dining.west")


def assembly(p):
    """Generate both faces of the same freestanding island and the entire oven run."""
    rows = {}

    def put(key, kind, x, y, z, w, h, d, yaw=0):
        rows[key] = [kind, x, y, z, w, h, d, yaw, 0]

    x, z, w, h, d = p["island"]
    body = w - 0.08
    put("kitchen.top", "panel", x, FLOOR + h - 0.045, z, w, 0.045, d)
    put("kitchen.hob", "hob", x, FLOOR + h, z + 0.1, 0.90, 0.06, 0.52)
    # Leave knee room under the stool side. The opposite face carries the drawers.
    front = z + d / 2 - 0.03
    put("kitchen.island", "box", x, FLOOR, z + 0.12, body, h - 0.045, d - 0.30)
    for suffix, sign in (("end", -1), ("left", 1)):
        put(
            "kitchen.island." + suffix,
            "panel",
            x + sign * (w - 0.04) / 2,
            FLOOR,
            z,
            0.04,
            h - 0.045,
            d,
        )
    put(
        "kitchen.drawers",
        "islandfront",
        x,
        FLOOR + 0.065,
        front + 0.01,
        body,
        h - 0.115,
        0.02,
    )
    put(
        "kitchen.drawerfront",
        "panel",
        x - body / 3,
        FLOOR + 0.065 + 2 * (h - 0.115) / 3,
        front + 0.024,
        body * 0.325,
        (h - 0.115) * 0.313,
        0.008,
    )

    x, z, w, h, d, spacing = p["stools"]
    for i in (1, 2, 3):
        put(f"kitchen.stool{i}", "meshstool", x + (i - 2) * spacing, FLOOR, z, w, h, d)
    x, z, w, h, d = p["table"]
    put("dining.table", "table", x, FLOOR, z, w, h, d)
    put("dining.runner", "panel", x, FLOOR + h, z, 0.32, 0.004, d - 0.03)
    put("dining.bowl", "petal", x, FLOOR + h + 0.004, z, 0.40, 0.12, 0.39)
    for key in CHAIRS:
        x, z, yaw = p[key]
        put(key, "meshchair", x, FLOOR, z, *p["chair"], yaw)

    x, z, y, h = p["fan"]
    put("kitchen.fan", "fan", x, y, z, 1.45, h, 1.45)
    x, z, w, h, y, oh = p["oven"]
    put("kitchen.oven", "box", x + 0.32, FLOOR, z, w, h, 0.64, -90)
    put("kitchen.ovenface", "oven", x - 0.02, y, z, w - 0.03, oh, 0.04, -90)
    put(
        "kitchen.tall",
        "box",
        x + 0.32,
        FLOOR,
        z - (w + 0.345) / 2,
        0.345,
        0.95 * h,
        0.64,
        -90,
    )
    # Terminate the return at the front of the back-wall counter.
    start = z + w / 2
    end = 7.345
    put(
        "kitchen.return",
        "drawers",
        x + 0.32,
        FLOOR,
        (start + end) / 2,
        end - start,
        0.92,
        0.64,
        -90,
    )
    put(
        "kitchen.siderack",
        "panel",
        x + 0.475,
        FLOOR + h - 0.21,
        (start + end) / 2,
        end - start,
        0.05,
        0.33,
        -90,
    )
    put(
        "kitchen.sidemixer",
        "mixer",
        x + 0.3,
        FLOOR + 0.92,
        start + 0.18,
        0.29,
        0.31,
        0.28,
        -90,
    )
    put("kitchen.espresso", "box", x + 0.296, 1.03, 6.60, 0.4278, 0.4708, 0.3813, 180)
    for n in (1, 2):
        put(
            f"kitchen.jar{n}",
            "cylinder",
            x + 0.44,
            FLOOR + h - 0.16,
            5.342 + n * 0.22,
            0.13,
            0.11 + 0.02 * n,
            0.13,
        )
    return rows


def measurements(view, objects, marks, pose=None):
    actual = []
    pixels = []
    labels = []
    for key, points in marks.items():
        if not points or key not in objects:
            continue
        row = objects[key]
        centre, axes = frame(row)
        for local, uv in points:
            actual.append(centre + np.array(local) * row[4:7] @ axes)
            pixels.append(uv)
            labels.append(key)
    if not actual:
        raise ValueError("No common visible landmarks for the camera check")
    projected = project(
        view["pose"] if pose is None else pose, (view["height"], view["width"]), actual
    )
    return labels, projected - pixels


def stats(view, objects, marks, pose=None):
    labels, errors = measurements(view, objects, marks, pose)
    miss = np.linalg.norm(errors, axis=1)
    return {
        "count": len(miss),
        "mean": float(miss.mean()),
        "max": float(miss.max()),
        "observations": [
            {"key": k, "error": float(e)} for k, e in zip(labels, miss, strict=True)
        ],
    }


def constraints(p):
    x, _, w, *_ = p["table"]
    depth = p["chair"][2]
    # The seat can slide under the table. Keep the chair back outside its edge.
    gaps = []
    for k, sign, axis in zip(CHAIRS, (-1, 1, 1, -1), (1, 1, 0, 0), strict=True):
        clearance = (p[k][axis] - p["table"][axis]) * sign - 0.5 * p["table"][
            2 + axis * 2
        ]
        gaps.extend([0.022 - 0.35 * depth - clearance, clearance - 0.21])
    ix, iz, iw, _, idp = p["island"]
    sx, sz, sw, _, sd, spacing = p["stools"]
    oven = p["oven"]
    gaps.extend(
        [
            6.09 + depth / 2 - p["dining.west"][0],
            sz + 0.5 * sd - (iz - idp * 0.5 + 0.27),
            ix + iw * 0.5 + 0.55 - oven[0],
            6.38 - x + 0.5 * w,
            x + w * 0.5 + 0.9 - ix + iw * 0.5,
            sw - spacing,
            abs(sx - ix) + spacing + sw / 2 - (iw - 0.08) / 2,
            oven[2] / 2 + oven[1] + 0.34 - 7.345,
        ]
    )
    return np.maximum(gaps, 0)


def solve(views, config, marks):
    params = config["parameters"]
    old_pose = (views[4]["pose"] + [0, 0])[:9]
    seeds = np.hstack([old_pose] + [row[0] for row in params.values()])
    scale = np.hstack([config["camera_scale"]] + [row[1] for row in params.values()])
    cuts = np.cumsum([9] + [len(row[0]) for row in params.values()])[:-1]
    shell, uv = map(np.array, zip(*config["architecture"], strict=True))
    shape = views[4]["height"], views[4]["width"]

    def decode(delta):
        pose, *rows = np.split(seeds + delta * scale, cuts)
        return pose, dict(zip(params, rows, strict=True))

    def residual(delta):
        pose, p = decode(delta)
        geometry = assembly(p)
        _, a = measurements(views[4], geometry, marks[4], pose)
        _, b = measurements(views[8], geometry, marks[8])
        _, background = measurements(
            views[4], views[4]["objects"], config["background"], pose
        )
        # Keep camera 08 as the fixed frame. A pinhole crop in 04 may be off centre.
        return np.hstack(
            [
                delta * 3,
                a.ravel(),
                b.ravel(),
                1.45 * background.ravel(),
                1.05 * (project(pose, shape, shell) - uv).ravel(),
                constraints(p) * 1800,
                [
                    pose[6] * 950,
                    (pose[0] - old_pose[0]) * 70,
                    (pose[2] - old_pose[2]) * 20,
                    (p["oven"][0] - 12.29) * 25,
                    (p["fan"][2] + p["fan"][3] - 3.42) * 45,
                ],
            ]
        )

    fit = least_squares(
        residual,
        np.zeros_like(seeds),
        loss="soft_l1",
        f_scale=5,
        bounds=(-4.5, 4.5),
        max_nfev=100,
    )
    if not fit.success:
        raise RuntimeError(fit.message)
    pose, params = decode(fit.x)
    return pose.tolist(), assembly(params), float(max(constraints(params)))


def audit(old, v, groups):
    """Record every regression, including losses outside the fitted pieces."""
    masks = targets(old, groups)
    baseline = evaluate(old, old["objects"], masks)
    result = evaluate(v, v["objects"], masks)
    lost = regressions(baseline, result)
    losses = [
        {
            "number": n,
            "before": baseline[n]["iou"],
            "after": result[n]["iou"],
            "missing": result[n]["missing"],
        }
        for n in lost
    ]
    previous = physical_errors(old["objects"])
    flags = {
        k: r
        for k, r in physical_errors(v["objects"]).items()
        if set(r) - set(previous.get(k, []))
    }
    return {"physical": flags, "losses": losses}


def fit_pair(views, living):
    config = yaml.safe_load((PROP / "architecture/photo-bundle.yaml").read_text())
    local = yaml.safe_load((PROP / "architecture/photo-fit.yaml").read_text())
    marks = {
        i: {k: v for g in local[i].values() for k, v in g["anchors"].items()}
        | config["replace"][i]
        for i in (4, 8)
    }
    pair = {i: views[i] for i in (4, 8)}
    pose, shared, gap = solve(pair, config, marks)
    # No measurements from 10 enter the optimizer.
    test = {
        k: m
        for k, m in config["holdout"].items()
        if k in shared and all(k in v["objects"] for v in views.values())
    }
    holdout = {str(i): stats(living, v["objects"], test) for i, v in views.items()}
    holdout["joint"] = stats(living, shared, test)
    # Only project the fitted result into Living after the solve is complete.
    if 10 in views:
        if views[10]["pose"] != living["pose"]:
            raise ValueError("The Living test camera moved")
        marks[10] = test
    trial = deepcopy(views)
    trial[4]["pose"] = pose
    report = {
        "status": "diagnostic",
        "shared": shared,
        "holdout": holdout,
        "excluded": sorted(config["holdout"].keys() - test.keys()),
        "livingPose": living["pose"],
        "clearanceViolation": gap,
        "rooms": {},
    }
    for i, v in trial.items():
        old = views[i]
        fixed = {
            k
            for m in v["marks"]
            if m["phase"] in ("shell", "openings")
            for k in [m.get("id"), *m.get("keys", [])]
        }
        if fixed.intersection(shared):
            raise ValueError("Joint fit would move structural geometry")
        v["objects"].update(deepcopy(shared))
        # Keep the foreground cloth clear of the refitted camera in 04.
        if i == 4 and "dining.curtain.north" in v["objects"]:
            v["objects"]["dining.curtain.north"][1] += 0.11
        checked = {
            k: m for k, m in marks[i].items() if k in shared and k in old["objects"]
        }
        report["rooms"][str(i)] = {
            "before": stats(old, old["objects"], checked),
            "after": stats(v, shared, checked),
            "pose": v["pose"],
            **audit(old, v, local.get(i, {})),
        }
    return trial, report
