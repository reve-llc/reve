"""Estimate a camera correction from the fitted objects' visible boxes."""

import numpy as np
from scipy.optimize import least_squares
from scipy.spatial.transform import Rotation

from metrics import photo, priority, residual


def target_fit(i, p, m, reg):
    # Back-project each measured centre and unclipped pair of corners
    # at its assembly's approximate depth. These are pose proposals only.
    # The coordinator checks them against actual silhouettes and colours.
    h, w = photo(i).shape[:2]
    s = 360 / max(h, w)
    w, h = round(w * s), round(h * s)
    center = np.array([w, h]) / 2

    def camera(p):
        return Rotation.from_euler(
            "YXZ", [-p[3], p[4], p[6]]
        ).as_matrix(), h / 2 / np.tan(p[5] / 2)

    R, f = camera(p)
    world = []
    target = []
    weight = []

    def point(box, a, b):
        return box[:2] + np.array([a, b]) * box[2:]

    for k, v in m["objects"].items():
        if k not in priority or v["position"] is None:
            continue
        d = -(np.subtract(reg[k]["center"], p[:3]) @ R)[2]
        if d < 0.2:
            continue
        for a, b in ((0.5, 0.5), (0, 0), (1, 1)):
            px = point(v["render_box"], a, b)
            ref = point(v["reference_box"], a, b)
            if ((px < 2) | (px > center * 2 - 2)).any() and a != 0.5:
                continue
            world.append(R @ np.r_[(px - center) * [1, -1] / f, -1] * d + p[:3])
            target.append(ref)
            weight.append(1 if a == 0.5 else 0.55)
    if not target:
        return p

    def cost(q):
        mat, f = camera(q)
        pts = (world - q[:3]) @ mat
        pred = center + pts[:, :2] * [f, -f] / np.maximum(0.1, -pts[:, 2:])
        return np.r_[
            ((pred - target) * np.array(weight)[:, None] / 5).ravel(),
            (q - p) / [0.24, 0.05, 0.28, 0.08, 0.04, 0.076, 0.008],
            np.array(residual(i, q)) * 0.22,
        ]

    return least_squares(cost, p, loss="soft_l1", max_nfev=24).x
