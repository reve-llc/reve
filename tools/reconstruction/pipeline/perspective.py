"""Layout-frame camera and contact geometry. Metres, Y up, pinhole looking down -Z."""

import numpy as np
from metrics import landmarks, optics, photo, principal_point, residual
from roof_joints import section
from scipy.optimize import least_squares
from scipy.spatial.transform import Rotation


def initial(camera):
    x, y, z, u, v, w, fov = camera
    return [
        x,
        y,
        z,
        np.arctan2(u - x, z - w),
        np.arctan2(v - y, np.hypot(u - x, w - z)),
        np.deg2rad(fov),
        0,
    ]


def rotation(pose):
    return Rotation.from_euler("YXZ", [-pose[3], pose[4], pose[6]]).as_matrix()


def focal(pose, height):
    return height / (2 * np.tan(pose[5] / 2))


def project(pose, shape, world):
    h = shape[0]
    xyz = (np.asarray(world) - pose[:3]) @ rotation(pose)
    return principal_point(pose, shape) + xyz[..., :2] * [1, -1] * focal(
        pose, h
    ) / np.maximum(0.001, -xyz[..., 2:])


def rays(pose, shape, uv):
    h = shape[0]
    xy = (np.asarray(uv) - principal_point(pose, shape)) * [1, -1] / focal(pose, h)
    return np.concatenate([xy, -np.ones_like(xy[..., 0:1])], axis=-1) @ rotation(pose).T


def intersect(origin, direction, point, normal):
    cosine = np.dot(direction, normal)
    if abs(cosine) < 1e-7:
        return None
    t = np.dot(np.subtract(point, origin), normal) / cosine
    return np.asarray(origin) + t * direction if t > 0 else None


def fit_camera(i, start, anchors=(), *, shell=None):
    # Scale and roll priors regularize views with only two surveyed points.
    offset = start[7:]
    start = np.asarray(start[:7])

    def error(parameters):
        p = np.concatenate((parameters, offset))
        if shell is None:
            out = residual(i, p)
        else:
            # The original vanishing lines can be drawn on furniture too.
            # Restrict the empty-room fit to surveyed structural anchors.
            out = []
            for j in shell:
                _, xyz, uv, sigma = landmarks[str(i)]["points"][j]
                out.extend((project(p, photo(i).shape, xyz) - uv) / sigma)
        # In view 4 the pixel labelled "near" is the *far* left corner.
        # Keep the frozen evaluation landmarks immutable and correct only the fit.
        if i == 4 and shell is None:
            for j, (label, xyz, uv, sigma) in enumerate(landmarks["4"]["points"]):
                if label == "table near":
                    far = next(
                        x
                        for name, x, *_ in landmarks["4"]["points"]
                        if name == "table back"
                    )
                    corner = [xyz[0], xyz[1], far[2]]
                    out[2 * j : 2 * j + 2] = (
                        project(p, photo(i).shape, corner) - uv
                    ) / sigma
        out.extend((parameters - start) / [0.65, 0.22, 0.65, 0.28, 0.10, 0.21, 0.021])
        out.append((optics(i, p)["equivalent_mm"] - 19) / 6)
        for point, target, sigma in anchors:
            out.extend((project(p, photo(i).shape, point) - target) / sigma)
        return out

    limits = (-np.inf, np.inf)
    if shell is not None:
        radius = np.array([0.18, 0.13, 0.18, 0.09, 0.07, 0.12, 0.02])
        limits = (start - radius, start + radius)
    return least_squares(
        error, start, bounds=limits, loss="soft_l1", max_nfev=45
    ).x.tolist() + list(offset)


def widest_chord(points, levels, direction):
    """Longest parallel span of an ordered convex polygon."""
    spans = []
    for level in levels:
        edge = []
        for j, b in enumerate(levels - level):
            a = levels[j - 1] - level
            if abs(b) < 1e-9:
                edge.append(points[j])
            elif a * b < 0:
                edge.append(points[j - 1] + (points[j] - points[j - 1]) * a / (a - b))
        coords = edge @ direction
        spans.append((np.ptp(coords), edge[coords.argmin()], edge[coords.argmax()]))
    return max(spans, key=lambda item: item[0])[1:]


def survey(i, pose, plan, room, objects, evidence):
    _, x, z, w, d = next(r for r in plan["rooms"] if r[0] == room)
    factor = 0.10 if len(landmarks[str(i)]["points"]) >= 5 else 0.22

    def measure(label, value, a, b, source, unit="m"):
        margin = max(0.05, abs(value) * factor)
        return {
            "label": label,
            "value": round(value, 3),
            "unit": unit,
            "range": [round(value - margin, 2), round(value + margin, 2)],
            "confidence": "medium" if factor < 0.2 else "low",
            "source": source,
            "points": [a, b],
        }

    floor = next(
        (v for k, v in objects.items() if "floor" in k and v[4] > 1 and v[6] > 1), None
    )
    y = floor[2] + floor[5] if floor else 0
    rows = [
        measure("Floor width", w, [x, y, z], [x + w, y, z], room + " · plan estimate"),
        measure("Floor depth", d, [x, y, z], [x, y, z + d], room + " · plan estimate"),
    ]
    for key, row in objects.items():
        kind, cx, base, cz, width, height, depth, yaw, roll = row[:9]
        if not (
            kind in ("beam", "roof", "door", "window", "frame")
            or any(
                t in key.lower()
                for t in ["wall", "ceiling", "floor", "step", "partition", "threshold"]
            )
        ):
            continue
        mid = np.array([cx, base + height / 2, cz])
        axis = Rotation.from_euler("YZ", [yaw, roll], degrees=True).as_matrix()
        if kind == "roof" and len(row) > 9:
            # The centre of the original rectangle can lie outside a hip.
            # All dimensions and clearances must refer to the retained solid.
            underside = section(row, -height / 2)
            along, across = (underside @ axis)[:, [0, 2]].T
            slope = widest_chord(underside, across, axis[:, 0])
            ridge = widest_chord(underside, along, axis[:, 2])
            for label, (a, b) in ((" slope span", slope), (" ridge span", ridge)):
                # Measure parallel to the chosen local axis at the widest
                # section. A convex polygon's width varies linearly between
                # successive vertex levels in the transverse direction.
                rows.append(measure(key + label, np.linalg.norm(b - a), a, b, evidence))
            centre = underside.mean(0)
            rows.append(
                measure(
                    key + " thickness",
                    height,
                    centre,
                    centre + height * axis[:, 1],
                    evidence,
                )
            )
            rows.append(measure(key + " pitch", roll, *slope, evidence, "°"))
            for label, idx in (
                (" low clearance", underside[:, 1].argmin()),
                (" high clearance", underside[:, 1].argmax()),
            ):
                end = underside[idx]
                rows.append(
                    measure(key + label, end[1] - y, [end[0], y, end[2]], end, evidence)
                )
            continue
        length = max(width, depth)
        delta = axis[:, 0 if width >= depth else 2] * length / 2
        a, b = (mid - delta).tolist(), (mid + delta).tolist()
        rows.append(measure(key + " span", length, a, b, evidence))
        rows.append(
            measure(
                key + " height",
                height,
                [cx, base, cz],
                [cx, base + height, cz],
                evidence,
            )
        )
        if kind == "roof" or "ceiling" in key:
            # The slope runs along local X even when the ridge is longer.
            bottom = mid - axis[:, 1] * height / 2
            ends = sorted(
                [bottom + sign * axis[:, 0] * width / 2 for sign in (-1, 1)],
                key=lambda point: point[1],
            )
            rows.append(measure(key + " pitch", roll, *ends, evidence, "°"))
            for label, end in zip((" low clearance", " high clearance"), ends):
                rows.append(
                    measure(key + label, end[1] - y, [end[0], y, end[2]], end, evidence)
                )
    for row in rows:
        xyz = np.array(row.pop("points"))
        # Clip the reference segment at the camera near plane.
        depth = -((xyz - pose[:3]) @ rotation(pose))[:, 2]
        if max(depth) < 0.05:
            continue
        j = int(depth.argmin())
        if depth[j] < 0.05:
            xyz = xyz.astype(float)
            xyz[j] += (
                (xyz[1 - j] - xyz[j]) * (0.05 - depth[j]) / (depth[1 - j] - depth[j])
            )
        row["line"] = (
            (project(pose, photo(i).shape, xyz) / photo(i).shape[:2][::-1])
            .round(5)
            .tolist()
        )
    return rows
