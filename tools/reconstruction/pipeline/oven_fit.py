"""Triangulate a single appliance from the two opposing kitchen views."""

import numpy as np
from geometry import PROP, read
from metrics import photo
from perspective import rays


def _corners(i, name):
    marks = read(PROP / f"annotations/photos/{i:02}.json")["parts"]
    outline = next(mark["outline"] for mark in marks if mark["name"] == name)
    # Top left, top right and lower right remain visible in both photographs.
    return np.array(outline[:6]).reshape(3, 2) * photo(i).shape[:2][::-1] / [400, 300]


def _triangulate(a, b):
    points = []
    first = rays(a, photo(4).shape, _corners(4, "Built-in oven"))
    second = rays(b, photo(8).shape, _corners(8, "Oven face"))
    for u, v in zip(first, second, strict=True):
        # Camera estimates seldom give perfectly intersecting rays.
        t, s = np.linalg.lstsq(
            np.column_stack((u, -v)), np.subtract(b[:3], a[:3]), rcond=None
        )[0]
        if min(t, s) <= 0:
            return None
        points.append((a[:3] + t * u + b[:3] + s * v) / 2)
    return np.array(points)


def oven_candidates(objects, cameras):
    """Yield coherent side-wall assemblies for full-scene visibility trials."""
    corners = _triangulate(cameras["4"], cameras["8"])
    if corners is None:
        return
    left, right, bottom = corners
    x, top, z = ((left + right) / 2).tolist()
    if not 0.4 <= right[2] - left[2] <= 0.95 or not 0.4 <= top - bottom[1] <= 0.95:
        return

    wall = objects["kitchen.east"]
    counter = objects["kitchen.counter"]
    back = wall[1] - wall[6] / 2
    end = counter[3] - counter[6] / 2
    floor = counter[2]
    worktop = floor + counter[5]
    # The horizontal trim constrains depth less precisely than width. Keep
    # separate hypotheses within the uncertainty of the projected corners.
    for dx, dz, width in [
        (0, 0, 0.62),
        (-0.03, 0, 0.63),
        (-0.01, 0.02, 0.65),
        (0.03, 0, 0.64),
        (-0.05, -0.02, 0.61),
    ]:
        face = x + dx
        front = face + 0.04
        middle = z + dz
        start = middle + width / 2
        if not 0.60 <= back - front <= 1.30 or end - start < 0.65:
            continue
        base = float(bottom[1]) - 0.06  # allowance for lower trim and sill
        height = top + 0.59 - floor
        rows = {}

        def unit(key, x0, x1, y, z0, z1, h, rows=rows):
            kind = objects["kitchen." + key][0]
            rows["kitchen." + key] = [
                kind,
                (x0 + x1) / 2,
                y,
                (z0 + z1) / 2,
                z1 - z0,
                h,
                x1 - x0,
                -90,
                0,
            ]

        # Cabinet depth includes the unobserved gap to the east wall.
        near = middle - width / 2
        unit("oven", front, back, floor, near, start, height)
        unit("ovenface", face, front, base, near + 0.006, start - 0.006, top - base)
        unit("tall", front + 0.15, back, floor, near - 0.34, near, height)
        unit("return", front, back, floor, start, end, worktop - floor)
        unit("siderack", front + 0.21, back, worktop + 0.65, start, end, 0.05)
        unit(
            "sidemixer",
            front + 0.15,
            front + 0.43,
            worktop,
            start + 0.005,
            start + 0.285,
            0.28,
        )
        yield rows
