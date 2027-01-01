"""Fit the two visible edges of a rectangular return. Reserve its far end."""

import numpy as np
from metrics import photo
from perspective import rays
from scipy.optimize import linprog
from shell_quality import trace_projection
from survey_tolerance import PIXEL_ERROR, allowance


def measurements(views, group):
    labels = group["corners"]
    anchors = {}
    samples = []
    for i, v in views.items():
        for trace in v["shared_traces"]:
            if trace["label"] in labels:
                side = labels.index(trace["label"])
                anchors[tuple(trace["xz"])] = side
                samples.extend((i, side, *row) for row in trace["samples"])
    for i, v in views.items():
        survey = v.get("camera_survey", {})
        for x, z, u, y, tolerance in survey.get("joint_verticals", []):
            if (x, z) in anchors:
                samples.append((i, anchors[x, z], u, y, tolerance))
        for check in survey.get("check_verticals", []):
            if check["label"] == group["check"]:
                samples.extend((i, 2, *row) for row in check["samples"])
    if {s[1] for s in samples} != {0, 1, 2}:
        raise ValueError("Missing wall corner or withheld edge")
    return samples


def footprint(objects):
    _, x, _, z, width, _, depth, yaw, roll = objects["p04.returnGable"][:9]
    if yaw or roll or depth <= 0 or width <= 0:
        raise ValueError("Expected an upright return along X")
    return [x - width / 2, z - depth / 2, depth, x + width / 2]


def fit(views, samples, skip=None):
    """Minimize the worst excess beyond the measured bands in native pixels.

    At a fixed row, each side of a pixel band is a half plane on the floor.
    Intersect these for both faces at once. Use the independently estimated
    thickness range, keep the far wall fixed and never fit its check points.
    """
    estimates = [footprint(v["objects"]) for v in views.values()]
    _, _, thickness, end = np.array(estimates).T
    if np.ptp(end) > 1e-6:
        raise ValueError("The supporting wall needs a separate fit")
    rows = []
    for i, side, x, y, t in samples:
        if i == skip or side == 2:
            continue
        p = views[i]["pose"]
        ray, right = rays(p, photo(i).shape, [[x, y], [x + 1, y]])[:, [0, 2]]
        slope = right - ray
        # Orient the normals so the central ray is inside both bounds.
        sign = np.sign(ray[0] * slope[1] - ray[1] * slope[0])
        if not sign:
            raise ValueError("Singular camera row")
        rows.append((side, np.array(p)[[0, 2]], ray, slope, sign, t))
    if {r[0] for r in rows} != {0, 1}:
        return None
    bounds = [(None, min(end)), (None, None), (min(thickness), max(thickness))]

    def feasible(extra):
        a, b = [], []
        for side, origin, ray, slope, sign, t in rows:
            for edge in (-1, 1):
                dx, dz = ray + edge * (t + extra) * slope
                n = -edge * sign * np.array([dz, -dx])
                a.append([*n, side * n[1]])
                b.append(n @ origin)
        return linprog([0, 0, 0], A_ub=a, b_ub=b, bounds=bounds).x

    lo, hi = 0.0, max(photo(i).shape[1] for i in views)
    result = feasible(lo)
    if result is None:
        result = feasible(hi)
        if result is None:
            return None
        while hi - lo > 1e-4:
            mid = (lo + hi) / 2
            candidate = feasible(mid)
            if candidate is None:
                lo = mid
            else:
                hi, result = mid, candidate
    return [*result.tolist(), float(end[0])]


def residuals(views, samples, shape):
    x, z, d, end = shape
    edges = [(x, z), (x, z + d), (end, z + d)]
    result = {}
    for i, side, u, y, t in samples:
        p = views[i]["pose"]
        uv = trace_projection(
            p, photo(i).shape, {"kind": "corner", "xz": edges[side]}, y
        )
        label = ("entrance", "island", "withheld")[side]
        errors = result.setdefault(i, {})
        if not uv:
            errors[label] = None
        elif errors.get(label, 0) is not None:
            errors[label] = max(errors.get(label, 0), round(abs(uv[0] - u) - t, 4))
    return result


def outside(views, samples, shape):
    """Allow one pixel or a 1% change along the measured dimension, never both."""
    x, z, d, end = shape
    failed = set()
    for i, side, u, y, t in samples:
        # The tip measures run length. The other two edges measure thickness
        # from the entrance face, including the withheld far end.
        a, b = [(x, z), (x, z + d), (end, z + d)][side]
        limit = allowance(end - x if side == 0 else d)

        def at(offset, a=a, b=b, side=side, i=i, y=y):
            point = [a + offset, b] if side == 0 else [a, b + offset]
            return trace_projection(
                views[i]["pose"], photo(i).shape, {"kind": "corner", "xz": point}, y
            )

        centre = at(0)
        if centre and abs(centre[0] - u) <= t + PIXEL_ERROR + 1e-7:
            continue
        lo, hi = at(-limit), at(limit)
        if (
            centre
            and lo
            and hi
            and min(lo[0], hi[0]) <= u + t
            and max(lo[0], hi[0]) >= u - t
        ):
            continue
        failed.add(i)
    return sorted(failed)


def assemble(stock, shape):
    """Move the entire return as a unit. Keep both ends attached to their neighbours."""
    x, z, d, end = shape
    centre = z + d / 2
    pier = stock["kitchen.pier"][6]
    if x + pier >= end or d <= 0:
        raise ValueError("Collapsed return")
    result = {}
    for key, row in stock.items():
        g = list(row[:9])
        g[3] = centre
        if key == "kitchen.pier":
            g[1], g[4] = x + pier / 2, d
        else:
            g[6] = d
            if key in ("view10.consolewall", "p04.returnGable"):
                start = x + pier if key == "view10.consolewall" else x
                g[1], g[4] = (start + end) / 2, end - start
            else:
                g[1] = x - g[4] / 2
        result[key] = g
    return result


def move_runs(view, stock):
    """Carry the measured wall span and pier section with the moved assembly."""
    x, z, d, end = footprint(stock)
    old, old_z, t, _ = footprint(view["objects"])
    runs = []
    for row in view["wall_runs"]:
        axis, plane, start, stop, *rest = row
        if (
            axis == "z"
            and abs(plane - old_z - t / 2) < 1e-6
            and abs(start - old) < 1e-6
        ):
            row = [
                "z",
                z + d / 2,
                x,
                end,
                rest[0],
                stock["p04.returnGable"][2],
                "gable",
            ]
        elif axis == "x" and abs(start - old_z) < 1e-6 and abs(stop - old_z - t) < 1e-6:
            row = ["x", stock["kitchen.pier"][1], z, z + d, *rest]
        runs.append(row)
    return runs


def move_bearings(view, rows):
    """Extend the landing and members that actually ended against the return.

    Preserve the opposite ends, the plane of the soffit and the beam pitch.
    Leave explicitly proposed members alone for the combined contact checks.
    """
    objects = view["objects"]
    _, previous, _, _ = footprint(objects)
    _, target, _, _ = footprint(rows)
    dz = target - previous
    if abs(dz) < 1e-8:
        return {}
    result = {}
    for key in ("entry.landing", "entry.soffit", "entry.beam"):
        if key in rows or key not in objects:
            continue
        g = list(objects[key][:9])
        if key == "entry.beam":
            if g[7] != 90:
                raise ValueError("Expected an entrance beam running along Z")
            pitch = np.deg2rad(g[8])
            if abs(g[3] + g[4] * np.cos(pitch) / 2 - previous) > 1e-5:
                continue
            g[4] += float(dz / np.cos(pitch))
            g[2] -= float(dz * np.tan(pitch) / 2)
        else:
            if g[7] or abs(g[3] + g[6] / 2 - previous) > 1e-5:
                continue
            g[6] += dz
        g[3] += dz / 2
        if min(g[4:7]) <= 0:
            raise ValueError(f"Invalid span at {key}")
        result[key] = g
    return result
