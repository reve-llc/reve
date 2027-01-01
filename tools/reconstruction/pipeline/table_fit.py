"""Fit the dining table against opposite views of its rim and floor contacts."""

import numpy as np
from perspective import project
from scipy.optimize import least_squares

# Native pixel observations. The first four indices are tabletop corners,
# the next four the corresponding inset feet. Chairs hide the omitted feet.
_LANDMARKS = {
    "4": (
        (960, 1198),
        [0, 1, 2, 3, 6, 7],
        [[317, 589], [484, 573], [342, 685], [592, 639], [355, 946], [581, 850]],
    ),
    "8": (
        (853, 1280),
        [0, 1, 3, 4, 5, 7],
        [[1052, 652], [880, 648], [802, 591], [1044, 834], [884, 834], [812, 725]],
    ),
}


def _corners(params, floor):
    x, z, width, depth, height, yaw = params
    angle = np.deg2rad(yaw)
    u = np.array([np.cos(angle), 0, -np.sin(angle)]) * width
    v = np.array([np.sin(angle), 0, np.cos(angle)]) * depth
    # Use the same leg setbacks as the table mesh.
    return [
        [x, y, z] + s * du * u + t * dv * v
        for y, du, dv in ((floor + height, 0.5, 0.5), (floor, 0.44, 0.455))
        for t in (-1, 1)
        for s in (-1, 1)
    ]


def table_candidates(objects, cameras):
    """Bracket the relative confidence of the more distant view for mask tests."""
    table = objects["dining.table"]
    floor = table[2]
    start = np.array([table[j] for j in (1, 3, 4, 6, 5, 7)])
    bounds = ([6.93, 3.9, 0.7, 1.41, 0.71, -8], [7.23, 4.45, 0.92, 1.94, 0.81, 8])

    def error(params, weight):
        corners = _corners(params, floor)
        residuals = []
        for key, (shape, indices, pixels) in _LANDMARKS.items():
            uv = project(cameras[key], shape, corners)
            residuals.append(
                (uv[indices] - pixels).ravel() * (weight if key == "8" else 1)
            )
        # Keep height and yaw near the survey when the opposite views disagree.
        residuals.append((params - start) * [0, 0, 55, 20, 190, 2])
        return np.concatenate(residuals)

    for weight in (0.86, 0.89, 0.92, 0.96):
        fit = least_squares(
            error,
            np.clip(start, *bounds),
            args=(weight,),
            bounds=bounds,
            loss="soft_l1",
            f_scale=12,
        )
        x, z, width, depth, height, yaw = fit.x.tolist()
        chair = objects["dining.south"].copy()
        # Centre the near chair between the legs while retaining its pull-out.
        chair[1] = x + (chair[3] - z) * np.tan(np.deg2rad(yaw))
        chair[5] = objects["dining.west"][5]
        chair[7] = 180 + yaw
        bowl = objects["dining.bowl"].copy()
        bowl[1:4] = [x, floor + height + objects["dining.runner"][5], z]
        bowl[5] = 0.11
        yield {
            "dining.table": [table[0], x, floor, z, width, height, depth, yaw, 0],
            "dining.south": chair,
            "dining.bowl": bowl,
        }
