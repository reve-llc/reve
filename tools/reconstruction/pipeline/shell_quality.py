"""Stage 1 must close the building even where the photo looks through glass."""

from itertools import pairwise

import cv2 as cv
import numpy as np
from metrics import photo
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


def wall_profile(camera, view):
    """Check photographed wall faces using first-hit normals, independent of object IDs."""
    probes = view.get("wall_profiles", [])
    if not probes:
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
    issues = []
    expected = {"x": 0, "z": 2, "overhead": 3, "floor": 4}
    if len({row[0] for row in probes}) != len(probes):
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
        return []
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
                seen.add(column[candidates[0]])
            else:
                issues.append(
                    {
                        "label": f"Beam edge at ({x}, {y})",
                        "expected": "one distinct beam end",
                        "observed": candidates.tolist(),
                        "pixels": 1,
                    }
                )
    return issues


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
    return {
        "pixels": int(missing.sum()),
        "skyPixels": int(np.count_nonzero(ids == 0) - missing.sum()),
        "total": int(ids.size),
        "walls": len(view.get("wall_runs", [])),
        "regions": stats[1:].tolist(),
        "profileErrors": wall_profile(camera, view) + beam_profile(ids, view),
        "wallGaps": wall_gaps(view["objects"], view.get("wall_runs", [])),
    }
