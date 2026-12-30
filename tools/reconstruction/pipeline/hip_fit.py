"""Fit the office hip, wall heads and rafter bearings as one Stage 1 trial."""

from copy import deepcopy
from math import atan, atan2, degrees, hypot

import numpy as np
from metrics import photo
from perspective import project
from roof_joints import beam_end, frame, underside_plane
from scipy.optimize import least_squares

HIP = "p07.officehip"
TIMBER = "p07.hipbeam"
WEST = "main.roof1"
RIDGE = "roof.ridge"


def timber(a, b, height, depth):
    """Build a rectangular member from two points on its underside."""
    a, b = np.asarray(a), np.asarray(b)
    x, y, z = b - a
    if height <= 0 or hypot(x, z) < 1e-6 or y <= 0:
        raise ValueError("Inverted or collapsed timber")
    row = [
        "beam",
        0,
        0,
        0,
        float(np.linalg.norm(b - a)),
        float(height),
        depth,
        -degrees(atan2(z, x)),
        degrees(atan2(y, hypot(x, z))),
    ]
    _, axes = frame(row)
    row[1:4] = ((a + b) / 2 + (axes[1] - [0, 1, 0]) * height / 2).tolist()
    return row


def lower_edge(view, member, marks):
    """Projected lower silhouette at the sampled columns, before occlusion."""
    ends = np.array([beam_end(member, sign, underside=True) for sign in (-1, 1)])
    across = frame(member)[1][2] * member[6] / 2
    faces = project(
        view["pose"], photo(view["photo"]).shape, [ends - across, ends + across]
    )
    if np.any(np.abs(faces[:, 1, 0] - faces[:, 0, 0]) < 1e-8):
        raise ValueError("Vertical beam projection has no lower edge by column")
    cols, rows = np.asarray(marks).T
    return (
        np.maximum.reduce(
            [v + (cols + 0.5 - u) * (t - v) / (s - u) for (u, v), (s, t) in faces]
        )
        - rows
        - 1
    )


def height(row, x, z):
    a, b, c, d = underside_plane(row)
    return -(a * x + c * z + d) / b


def hip_stock(profile, level, rise):
    """Stock spans the surveyed walls. Cut at the actual neighbouring plane."""
    low, high = profile["extent_z"]
    z = (low + high) / 2
    thickness = profile["thickness"]
    return [
        "roof",
        profile["centre_x"],
        level + (z - profile["rear_z"]) * rise + thickness * (hypot(1, rise) - 1) / 2,
        z,
        (high - low) * hypot(1, rise),
        thickness,
        profile["span_x"],
        -90,
        degrees(atan(rise)),
    ]


class Intersection:
    """Straight hip between a west slope rising in X and a rear slope rising in Z."""

    def __init__(self, objects):
        west, hip = objects[WEST], objects[HIP]
        if west[7] or hip[7] != -90 or min(west[8], hip[8]) <= 0:
            raise ValueError("Expected perpendicular upward slopes")
        self.w = height(west, 0, 0)
        self.h = height(hip, 0, 0)
        self.m = height(west, 1, 0) - self.w
        self.rise = height(hip, 0, 1) - self.h

    def west(self, x):
        return self.w + self.m * x

    def rear(self, z):
        return self.h + self.rise * z

    def z(self, x):
        return (self.west(x) - self.h) / self.rise

    def x(self, z):
        return (self.rear(z) - self.w) / self.m

    def diagonal(self, start, end, depth, width):
        drop = depth * hypot(1, self.m / hypot(1, self.m / self.rise))
        a, b = ([x, self.west(x) - drop, self.z(x)] for x in (start, end))
        return timber(a, b, depth, width)

    def rafter(self, x, y, z, u, width):
        run = self.z(u) - z
        if run <= 0:
            raise ValueError("Hip falls behind rafter foot")
        drop = self.rear(z) - y
        depth = drop / hypot(1, self.rise * run / hypot(u - x, run))
        return timber([x, y, z], [u, self.west(u) - drop, self.z(u)], depth, width)


def span(obj, start, end):
    if end <= start:
        raise ValueError("Collapsed wall span")
    obj[3:5] = [(start + end) / 2, end - start]


def wall_heads(view, seam, profile):
    """Carry both gable rakes through the slab and keep the doorway rake fixed."""
    o = view["objects"]
    dining = view["photo"] == 4
    rear = profile["rear_z"]
    level = seam.rear(rear) + profile["embed"]
    west, base, cap, taper = profile["walls"][view["photo"]]
    head = o["terrace.header"]
    high = head[2] + head[5]
    turn = rear + (high - level) / seam.rise
    for key in profile["rear_panels"][view["photo"]]:
        o[key][5] = level - o[key][2]
    span(o[west], rear, turn)
    span(o[taper], rear, turn)
    o[taper][2], o[taper][5] = level, high - level
    span(head, turn, head[3] + head[4] / 2)
    if dining:
        rake = o["entry.upper"]
        peak = rake[2] + rake[5]
        end = rear + (peak - level) / seam.rise
        crown = "p04.officeCrown"
        row = o.setdefault(crown, o[base][:9])
        span(row, end, rake[3] - rake[4] / 2)
        row[2], row[5] = rake[2], peak - rake[2]
    else:
        wall = o["shell.terraceWest"]
        span(wall, turn, wall[3] + wall[4] / 2)
        rake = o["p07.upperWest"]
        gradient = rake[5] / rake[4]
        front = rake[3] + rake[4] / 2
        end = rear + (rake[2] + gradient * (front - rear) - level) / (
            seam.rise + gradient
        )
        peak = level + (end - rear) * seam.rise
        span(rake, end, front)
        span(o["p07.upperBase"], end, front)
        rake[5] = peak - rake[2]
    front = o["entry.partition"]
    span(front, end, front[3] + front[4] / 2)
    span(o[base], rear, end)
    span(o[cap], rear, end)
    o[base][5] = level - o[base][2]
    o[cap][2], o[cap][5] = level, peak - level
    for run in view["wall_runs"]:
        axis, plane = run[:2]
        if axis == "z" and plane == rear:
            run[5] = level
        if axis == "x" and plane in (o[west][1], o[base][1]):
            joint = turn if plane == o[west][1] else end
            if run[6:] == ["gable"]:
                run[2], run[3], run[5] = rear, joint, level
            else:
                run[2] = joint


def observations(view, key, profile):
    columns = profile["edges"][view["photo"]][key]
    targets = {(x, y) for x, t, ys in view["beam_edges"] for y in ys}
    if not all(tuple(mark) in targets for mark in columns):
        raise ValueError(f"Recheck the photographed edge of {key}")
    return columns


def edge_issues(photo_id, measured, profile):
    """Edges must belong to the same timber even where a diagonal crosses it."""
    hits = {(x, y): key for x, y, _, key in measured}
    for key, marks in profile["edges"][photo_id].items():
        for x, y in marks:
            owner = hits.get((x, y))
            if owner != key:
                yield f"Office edge ({x}, {y}) expected {key}, saw {owner}"


def fit_diagonal(view, seam, profile):
    o = view["objects"]
    start, end = profile["beam_ends"]
    depth, width = o[TIMBER][5:7]

    def make(d):
        return seam.diagonal(start, end, d, width)

    if view["photo"] == 7:
        marks = observations(view, TIMBER, profile)
        fit = least_squares(
            lambda a: lower_edge(view, make(a[0]), marks), [depth], bounds=(0.01, 1.0)
        )
        if not fit.success:
            raise ValueError("Diagonal beam fit did not converge")
        depth = float(fit.x[0])
    else:
        depth = profile["dining_depth"]
    o[TIMBER] = make(depth)
    ridge = o[RIDGE]
    top = ridge[2] + ridge[5]
    bottom = beam_end(o[TIMBER], 1, underside=True)[1]
    ridge[2] = min(
        ridge[2],
        bottom - profile["bearing"],
        top - profile["ridge_depth"][view["photo"]],
    )
    ridge[5] = top - ridge[2]


def fit_rear(view, seam, key, profile):
    """Keep wall feet. Refit the two long exposed diagonals from their own traces."""
    g = view["objects"][key]
    x, y, skew = profile["feet"][view["photo"]][key]
    z = profile["foot_z"]
    # A single foot measurement checks the fit but cannot determine the
    # direction. Hall uses the right-edge traces in its photo survey.
    if len(profile["edges"][view["photo"]].get(key, [])) >= 3:
        marks = observations(view, key, profile)

        def cost(a):
            member = seam.rafter(a[0], a[2], z, a[1], g[6])
            return np.r_[
                lower_edge(view, member, marks), (a - [x, x, y]) / [0.08, 0.22, 0.08]
            ]

        wall = view["objects"]["p04.officereturn"]
        face = wall[1] - wall[6] / 2
        fit = least_squares(
            cost,
            [x, x, y],
            bounds=(
                [x - 0.26, x - 0.5, 2.35],
                [face - 0.036, face - 0.03, seam.rear(z) - 0.05],
            ),
        )
        if not fit.success:
            raise ValueError(f"Rafter fit did not converge for {key}")
        x, u, y = fit.x
    else:
        denom = 1 - skew * seam.m / seam.rise
        if abs(denom) < 1e-8:
            raise ValueError("Rafter parallel to hip")
        u = x + skew * (seam.z(x) - z) / denom
    return seam.rafter(x, y, z, u, g[6])


def refit(view, rows, profile):
    """Derive all dependent members before trimming or validating any of them."""
    trial = deepcopy(view)
    o = trial["objects"]
    o.update({k: list(row) for k, row in rows.items() if k in o})
    seam = Intersection(o)
    wall_heads(trial, seam, profile)
    fit_diagonal(trial, seam, profile)
    for pair in trial["rafter_bearings"]:
        key = pair[0]
        if key in profile["feet"][view["photo"]]:
            o[key] = fit_rear(trial, seam, key, profile)
        elif key.startswith(("p07.westrafter", "p04.west")) and key != "p04.westFront":
            g = o[key]
            a = beam_end(g, -1, underside=True)
            a[2] = profile["stations"].get(key, a[2])
            x = min(o[RIDGE][1], seam.x(a[2]))
            y = seam.west(x) - g[5] * hypot(1, seam.m)
            a[1] = seam.west(a[0]) - g[5] * hypot(1, seam.m)
            o[key] = timber(a, [x, y, a[2]], g[5], g[6])
            pair[1] = TIMBER if x < o[RIDGE][1] else RIDGE
    return trial


def alternatives(views, profile):
    """Search nearby pitches only when the independent estimates still disagree."""
    local = [Intersection(v["objects"]) for v in views.values()]
    bottom = float(np.mean([s.rear(profile["rear_z"]) for s in local]))
    pitch = float(np.mean([s.rise for s in local]))
    # If the views already agree, preserve the plane exactly on replay.
    if all(
        abs(s.rise - pitch) < 1e-8 and abs(s.rear(profile["rear_z"]) - bottom) < 1e-8
        for s in local
    ):
        yield next(iter(views.values()))["objects"][HIP][:9]
        return
    bottom, pitch = round(bottom, 2), round(pitch, 2)
    # Lowering the eave and increasing pitch together keeps the middle
    # of a two metre run fixed while changing the exposed rafter tips.
    for delta in (0, 0.015, -0.015):
        yield hip_stock(profile, round(bottom - 2 * delta, 3), round(pitch + delta, 3))
