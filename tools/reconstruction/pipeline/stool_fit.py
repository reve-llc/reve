"""One floor-supported row fitted from visible back rails across the kitchen."""

import numpy as np
from perspective import project
from scipy.optimize import least_squares

# Native pixels sampled at the top centre of each back rail, in increasing
# world X order. Views 8 and 10 see the row from the opposite direction.
_RAILS = {
    "4": ((960, 1198), [[788, 506], [851, 502], [908, 500]]),
    "8": ((853, 1280), [[504, 541], [385, 537], [264, 533]]),
    "10": ((853, 1280), [[709, 485], [654, 481], [600, 480]]),
}
_ROW = np.arange(-1, 2)
_KEYS = ("kitchen.stool1", "kitchen.stool2", "kitchen.stool3")


def stool_candidates(objects, cameras):
    """Triangulate the row, then bracket rail depth and size for mask tests."""
    body = objects["kitchen.island"]
    top = objects["kitchen.top"]
    floor = objects["main.floor"]
    y = floor[2] + floor[5]

    def error(params):
        mid, pitch, z, h = params
        points = [[mid + j * pitch, y + h, z] for j in _ROW]
        return np.concatenate(
            [
                (project(cameras[key], shape, points) - uv).ravel()
                for key, (shape, uv) in _RAILS.items()
            ]
        )

    start = [top[1], top[4] * 0.30, top[3] - top[6] / 2 - 0.2, 1.03]
    mid, pitch, z, height = least_squares(error, start, loss="soft_l1", f_scale=7).x
    pitch = float(np.clip(pitch, 0.59, 0.66))
    height = float(np.clip(height, 1.01, 1.06))
    # Both independent masks and the floor contacts constrain the fit. Shorter
    # rail depths favour the visible feet in 8. Keep backs clear of the slab.
    for setback, skew, depth, dh, width, compression in [
        (0, 0.03, 0.55, -0.027, 0.51, 0),
        (0.12, 0.045, 0.40, -0.027, 0.50, 0.02),
        (-0.025, 0.01, 0.50, 0.038, 0.50, 0),
        (0.245, 0.08, 0.55, -0.027, 0.465, 0.025),
    ]:
        spacing = pitch - compression
        clearance = top[4] / 2 - spacing - width / 2 - 0.05
        if clearance < 0:
            continue
        centre = float(
            np.clip(mid - 0.025 - setback * 0.2, top[1] - clearance, top[1] + clearance)
        )
        rail_z = min(float(z) - setback, top[3] - top[6] / 2 - skew - 0.14)
        rows = {}
        for key, j in zip(_KEYS, (-1, 0, 1), strict=True):
            # In the unit construction the rear rail is at -0.45 depth.
            rows[key] = [
                objects[key][0],
                centre + j * spacing,
                y,
                rail_z + 0.45 * depth + j * skew,
                width,
                height + dh,
                depth,
                0,
                0,
            ]
        # The island has an open knee recess visible in photo 8. Keep the
        # drawer face fixed and set the back of the cabinet beyond the seats.
        front = body[3] + body[6] / 2
        back = max(body[3] - body[6] / 2, rail_z + skew + 0.95 * depth + 0.015)
        if front - back < 0.5:
            continue
        cabinet = body.copy()
        cabinet[3], cabinet[6] = (front + back) / 2, front - back
        rows["kitchen.island"] = cabinet
        yield rows
