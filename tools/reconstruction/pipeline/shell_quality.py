"""Stage 1 must close the building even where the photo looks through glass."""

from itertools import pairwise

import cv2 as cv
import numpy as np
from metrics import photo
from solid import Camera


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


def inspect_shell(view):
    shape = photo(view["photo"]).shape[:2]
    camera = Camera(view["pose"], shape, shape)
    ids = camera.render(view["objects"])
    empty = ids == 0
    missing = holes(camera, empty, view.get("exterior", False))
    _, _, stats, _ = cv.connectedComponentsWithStats(missing.astype("uint8"))
    return {
        "pixels": int(missing.sum()),
        "skyPixels": int(empty.sum() - missing.sum()),
        "total": int(ids.size),
        "walls": len(view.get("wall_runs", [])),
        "regions": stats[1:].tolist(),
        "wallGaps": wall_gaps(view["objects"], view.get("wall_runs", [])),
    }
