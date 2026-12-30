"""Stage 1 must close the building even where the photo looks through glass."""

from collections import defaultdict
from itertools import combinations, pairwise

import cv2 as cv
import numpy as np
from metrics import photo
from perspective import intersect, rays
from solid import Camera, triangles


def holes(camera, empty, exterior):
    if not exterior or not empty.any():
        return empty
    # Sky must be above the horizon and reachable from the top of the frame
    # without crossing a surface. An enclosed window is never open sky.
    up = camera.directions[:, 1].reshape(camera.shape) > 0
    _, labels = cv.connectedComponents((empty & up).astype("uint8"), connectivity=4)
    sky = np.unique(labels[0])
    return empty & ~np.isin(labels, sky[sky != 0])


def wall_gaps(objects, runs):
    """Check wall sections even behind occluders. Split at every panel edge."""
    gaps = []
    for axis, plane, start, end, bottom, top in runs:
        if axis not in ("x", "z") or start >= end or bottom >= top:
            raise ValueError("Invalid wall section")
        rectangles = []
        for kind, x, y, z, w, h, d, yaw, roll in objects.values():
            if kind not in ("panel", "box") or roll or yaw % 90:
                continue
            if yaw % 180:
                w, d = d, w
            if axis == "x":
                x, z, w, d = z, x, d, w
            if abs(z - plane) > d / 2 + 1e-7 or x + w / 2 <= start or x - w / 2 >= end:
                continue
            rectangles.append((max(start, x - w / 2), min(end, x + w / 2), y, y + h))
        edges = sorted({start, end, *(u for r in rectangles for u in r[:2])})
        for a, b in pairwise(edges):
            if b - a < 1e-7:
                continue
            height = bottom
            for lo, hi in sorted(
                (lo, hi)
                for left, right, lo, hi in rectangles
                if left <= a and b <= right
            ):
                if lo > height + 1e-7:
                    break
                height = max(height, hi)
            if height < top - 1e-7:
                gaps.append([axis, plane, a, b, height])
    return gaps


def shared_wall_conflicts(views):
    """An axis-aligned panel must occupy overlapping wall planes across photos."""
    panels = defaultdict(list)
    conflicts = {i: {} for i in views}
    wall_ids = {
        key
        for view in views.values()
        for key, row in view["objects"].items()
        if row[0] in ("panel", "gable")
    }
    for i, view in views.items():
        for key, (kind, x, _, z, width, _, depth, yaw, roll) in view["objects"].items():
            if (
                key in wall_ids
                and kind in ("box", "panel", "gable")
                and not roll % 180
                and not yaw % 90
            ):
                # A quarter turn and exchanged dimensions describe the same wall.
                dx, dz = (depth, width) if yaw % 180 else (width, depth)
                panels[key].append((i, (x, z), (dx, dz)))
    for key, observations in panels.items():
        for a, b in combinations(sorted(observations), 2):
            axis = next(
                (
                    d
                    for d in (0, 1)
                    if abs(a[1][d] - b[1][d]) >= (a[2][d] + b[2][d]) / 2
                ),
                None,
            )
            if axis is None:
                if (a[2][0] - a[2][1]) * (b[2][0] - b[2][1]) >= 0:
                    continue
                reason = "has a different orientation from"
            else:
                reason = "conflicts with"
            for (i, pos, _), (j, other, _) in ((a, b), (b, a)):
                p = "xz"[axis] if axis is not None else None
                detail = f" at {p}={pos[axis]:g} m" if p else ""
                reference = f" at {p}={other[axis]:g} m" if p else ""
                conflicts[i].setdefault(key, []).append(
                    f"{key}{detail} {reason} photo {j:02}{reference}"
                )
    return conflicts


def wall_top_guides(view):
    """Intersect each photographed edge with its surveyed visible wall plane."""
    guides = []
    for label, axis, plane, tolerance, a, b in view.get("wall_tops", []):
        height, width = photo(view["photo"]).shape[:2]
        if not (
            axis in ("x", "z")
            and 0 <= a[0] < b[0] < width
            and all(0 < p[1] < height for p in (a, b))
            and np.isfinite(plane)
            and all(type(n) is int for n in (*a, *b, tolerance))
            and 0 <= tolerance < height
        ):
            raise ValueError(f"Invalid wall top {label}")
        normal = np.eye(3)["xyz".index(axis)]
        pose = view["pose"]
        world = []
        for ray in rays(pose, (height, width), [a, b]):
            xyz = intersect(pose[:3], ray, plane * normal, normal)
            if xyz is None:
                raise ValueError(f"Wall top {label} does not meet the visible plane")
            world.append(xyz.round(5).tolist())
        guides.append(
            {
                "label": label,
                "axis": axis,
                "line": [a, b],
                "tolerance": tolerance,
                "world": world,
            }
        )
    return guides


def wall_top_errors(camera, view, axes):
    """Test the visible roof-to-wall transition in every measured column."""
    errors = []
    keys = list(view["objects"])
    for guide in wall_top_guides(view):
        (x0, y0), (x1, y1) = guide["line"]
        cols = np.arange(x0, x1 + 1)
        rows = np.interp(cols, [x0, x1], [y0, y1])
        hits = camera.hits[:, cols]
        faces = np.where(hits < 0, -1, axes[hits])
        wall = "xyz".index(guide["axis"])
        # A sloping wall cap can be visible for a few pixels before the
        # upright face. Follow only that cap and only within the edge band.
        boundary = np.rint(rows)
        distance = np.abs(np.arange(1, len(faces))[:, None] - boundary)
        below = np.where(faces[1:] == wall, distance, np.inf)
        for _ in range(2 * guide["tolerance"]):
            below[:-1] = np.where(faces[1:-1] == 1, below[1:], below[:-1])
        distance = np.where(faces[:-1] == 3, np.maximum(distance, below), np.inf)
        nearest = distance.argmin(axis=0)
        misses = np.flatnonzero(distance.min(axis=0) > guide["tolerance"])
        if not misses.size:
            continue
        samples = []
        for i in np.unique([misses[0], misses[len(misses) // 2], misses[-1]]):
            edge = nearest[i] + 1 if np.isfinite(distance[:, i]).any() else None
            surface = hits[round(rows[i]), i]
            hit = (
                keys[np.searchsorted(list(camera.ends.values()), surface, side="right")]
                if surface >= 0
                else None
            )
            samples.append(
                {
                    "x": int(cols[i]),
                    "expectedY": round(rows[i], 1),
                    "renderY": int(edge) if edge else None,
                    "atTarget": hit,
                }
            )
        errors.append(
            {"label": guide["label"], "pixels": int(misses.size), "samples": samples}
        )
    return errors


def wall_profile(camera, view):
    """Check photographed wall faces using first-hit normals, independent of object IDs."""
    probes = view.get("wall_profiles", [])
    if not probes and not view.get("wall_tops"):
        return []
    # Camera.hits indexes triangles in object insertion order. Coplanar panel
    # seams are harmless. A post in front of a wall is not a substitute for it.
    surfaces = []
    for row in view["objects"].values():
        mesh = triangles(tuple(row))
        axes = np.full(len(mesh), 3 if row[0] in ("roof", "beam") else -1)
        if row[0] in ("panel", "box", "gable"):
            normals = np.cross(mesh[:, 1] - mesh[:, 0], mesh[:, 2] - mesh[:, 0])
            axes = np.abs(normals).argmax(axis=1)
            # A wall cap or the underside of a box is not a floor.
            _, _, base, _, w, h, d, _, roll = row
            if not roll and h < min(w, d):
                top = np.isclose(mesh[:, :, 1], base + h, atol=1e-6).all(axis=1)
                axes[top] = 4
        surfaces.append(axes)
    axes = np.concatenate(surfaces)
    height, width = camera.shape
    issues = wall_top_errors(camera, view, axes)
    expected = {"x": 0, "z": 2, "overhead": 3, "floor": 4}
    labels = [row[0] for row in [*probes, *view.get("wall_tops", [])]]
    if len(set(labels)) != len(labels):
        raise ValueError("Duplicate wall profile label")
    for label, y, left, right, axis in probes:
        if not (0 <= left <= right < width and 0 <= y < height and axis in expected):
            raise ValueError(f"Invalid wall profile {label}")
        hits = camera.hits[y, left : right + 1]
        wrong = np.flatnonzero((hits < 0) | (axes[hits] != expected[axis]))
        if wrong.size:
            issues.append(
                {
                    "label": label,
                    "y": y,
                    "expected": axis,
                    "pixels": int(wrong.size),
                    "first": int(left + wrong[0]),
                    "last": int(left + wrong[-1]),
                }
            )
    return issues


def beam_profile(ids, view):
    """Match distinct visible lower beam edges at measured photo columns."""
    probes = view.get("beam_edges", [])
    if not probes:
        return [], []
    measured = []
    keys = list(view["objects"])
    is_beam = np.array([False, *(r[0] == "beam" for r in view["objects"].values())])
    issues = []
    height, width = ids.shape
    for x, tolerance, rows in probes:
        if not (
            0 <= x < width
            and tolerance >= 0
            and rows
            and 0 <= rows[0] <= rows[-1] < height
            and all(b - a > 2 * tolerance for a, b in pairwise(rows))
        ):
            raise ValueError(f"Invalid beam profile at column {x}")
        column = ids[:, x]
        ends = np.flatnonzero(is_beam[column[:-1]] & (column[:-1] != column[1:]))
        seen = set()
        for y in rows:
            candidates = ends[np.abs(ends - y) <= tolerance]
            if len(candidates) == 1 and column[candidates[0]] not in seen:
                end = int(candidates[0])
                beam = int(column[end])
                measured.append([x, y, end, keys[beam - 1]])
                seen.add(beam)
            else:
                issues.append(
                    {
                        "label": f"Beam edge at ({x}, {y})",
                        "expected": "one distinct beam end",
                        "observed": candidates.tolist(),
                        "pixels": 1,
                    }
                )
    return issues, measured


def render_shell(view):
    shape = photo(view["photo"]).shape[:2]
    camera = Camera(view["pose"], shape, shape)
    ids = camera.render(view["objects"])
    empty = ids == 0
    missing = holes(camera, empty, view.get("exterior", False))
    return camera, ids, missing


def inspect_shell(view):
    camera, ids, missing = render_shell(view)
    _, _, stats, _ = cv.connectedComponentsWithStats(missing.astype("uint8"))
    beam_errors, measured = beam_profile(ids, view)
    return {
        "pixels": int(missing.sum()),
        "skyPixels": int(np.count_nonzero(ids == 0) - missing.sum()),
        "total": int(ids.size),
        "walls": len(view.get("wall_runs", [])),
        "regions": stats[1:].tolist(),
        "profileErrors": wall_profile(camera, view) + beam_errors,
        "measuredBeams": measured,
        "wallGaps": wall_gaps(view["objects"], view.get("wall_runs", [])),
    }
