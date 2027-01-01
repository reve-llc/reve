"""Compare two Stage 1 camera hypotheses without editing the survey or fitting objects."""

import argparse

import numpy as np
import yaml
from metrics import photo
from object_agent import ROOT, activate, observations
from perspective import intersect, project, rays, rotation
from scipy.optimize import least_squares
from scipy.spatial.transform import Rotation
from shell_quality import inspect_shell, render_shell
from survey_tolerance import PIXEL_ERROR, compare_intervals, end_measurement


def rafter_contact(row, normal, level):
    """Intersect the finite lower centreline of a pitched rafter with a wall."""
    if not row or row[0] != "beam":
        return None
    _, x, y, z, length, height, _, yaw, roll = row[:9]
    frame = Rotation.from_euler("YZ", [yaw, roll], degrees=True)
    a, b = frame.apply([[sign * length / 2, -height / 2, 0] for sign in (-1, 1)])
    span = (b - a) @ normal
    if abs(span) < 1e-9:
        return None
    start = a + [x, y + height / 2, z]
    t = (level - start @ normal) / span
    if not -1e-7 <= t <= 1 + 1e-7:
        return None
    return start + t * (b - a)


def measurement_bands(view, observation, line):
    """Return all survey bands constraining the same edge coordinate."""
    axis, level = observation["plane"]
    profile = observation.get("floor_profile")
    if not profile:
        return [(level, [line])]
    rows = [row for row in view["floor_edges"] if row[0] == profile["label"]]
    if axis != "y" or len(rows) != 1 or profile["foot"] >= level:
        raise ValueError(f"Invalid floor survey for {observation['label']}")
    _, _, _, top, foot, samples = rows[0][:6]
    upper = [[[x, y - top], [x, y + top]] for x, y, _ in samples]
    lower = [[[x, y - foot], [x, y + foot]] for x, _, y in samples]
    if line not in upper:
        upper.append(line)
    return [(level, upper), (profile["foot"], lower)]


def end_pixel_miss(view, shape, observation, line, value):
    """Reproject one proposed end onto every measured scanline, including the foot."""
    pose = view["pose"]
    axis = "xyz".index(observation["plane"][0])
    index = "xyz".index(observation["coordinate"])
    worst = 0.0
    for level, bands in measurement_bands(view, observation, line):
        # A ray varies linearly along the image segment. Solve for the
        # parameter at which it meets both the plane and the proposed end.
        dirs = rays(pose, shape, bands)
        offsets = (level - pose[axis]) * dirs[:, :, index] - (
            value - pose[index]
        ) * dirs[:, :, axis]
        delta = offsets[:, 1] - offsets[:, 0]
        if np.any(abs(delta) < 1e-12):
            return None
        t = -offsets[:, 0] / delta
        depth = dirs[:, 0, axis] + t * (dirs[:, 1, axis] - dirs[:, 0, axis])
        if np.any((level - pose[axis]) * depth <= 0):
            return None
        widths = np.linalg.norm(np.diff(bands, axis=1)[:, 0], axis=1)
        worst = max(worst, float(np.max(widths * np.maximum(-t, t - 1))))
    return worst


def sampling_overlap(views, observation):
    """Before refitting objects, require one coordinate within a pixel of every band."""
    axis = "xyz".index(observation["plane"][0])
    index = "xyz".index(observation["coordinate"])
    lo, hi = -np.inf, np.inf
    for i, line in observation["photos"].items():
        pose = views[i]["pose"]
        for level, bands in measurement_bands(views[i], observation, line):
            delta = np.diff(bands, axis=1)
            width = np.linalg.norm(delta, axis=2, keepdims=True)
            if np.any(width == 0):
                return False
            extended = bands + delta / width * np.array([[-1], [1]]) * PIXEL_ERROR
            dirs = rays(pose, photo(i).shape, extended)
            depth = dirs[:, :, axis]
            if np.any(abs(depth) < 1e-7) or np.any((level - pose[axis]) * depth <= 0):
                return False
            values = pose[index] + (level - pose[axis]) * dirs[:, :, index] / depth
            lo = max(lo, values.min(axis=1).max())
            hi = min(hi, values.max(axis=1).min())
    return bool(lo <= hi + 1e-7)


def sightline_ranges(views, measurements):
    """Compare independent camera rays, including edges hidden by shell infill."""
    results = {i: [] for i in views}
    visible_ids = {}
    for observation in measurements:
        label = observation["label"]
        plane, level = observation["plane"]
        coordinate = observation["coordinate"]
        photos = observation["photos"]
        rafters = observation.get("rafter", {})
        if "positive_end" in observation and "negative_end" in observation:
            raise ValueError(f"Conflicting end directions for {label}")
        sign = -1 if "negative_end" in observation else 1
        owners = observation.get("negative_end", observation.get("positive_end", {}))
        tolerance = observation.get("column_tolerance", 0)
        if rafters and (
            not np.isfinite(tolerance)
            or tolerance <= 0
            or rafters.keys() != photos.keys()
            or "positive_end" in observation
            or "negative_end" in observation
        ):
            raise ValueError(f"Invalid rafter survey for {label}")
        if (
            plane not in ("x", "y", "z")
            or coordinate not in ("x", "y", "z")
            or plane == coordinate
            or not np.isfinite(level)
            or len(photos) < 2
            or not photos.keys() <= views.keys()
        ):
            raise ValueError(f"Invalid survey planes for {label}")
        normal = np.eye(3)["xyz".index(plane)]
        ranges, ends, spans = {}, {}, {}
        index = "xyz".index(coordinate)
        for i, line in photos.items():
            pose = views[i]["pose"]
            shape = photo(i).shape
            h, w = shape[:2]
            if len(line) != 2 or not all(0 <= x < w and 0 <= y < h for x, y in line):
                raise ValueError(f"Invalid measurement in photo {i} for {label}")
            points = [
                intersect(pose[:3], ray, level * normal, normal)
                for ray in rays(pose, shape, line)
            ]
            if any(p is None for p in points):
                raise ValueError(f"Camera {i} cannot see survey plane for {label}")
            ranges[i] = sorted(float(p[index]) for p in points)
            if observation.get("floor_profile"):
                for elevation, bands in measurement_bands(views[i], observation, line):
                    dirs = rays(pose, shape, bands)
                    vertical = dirs[:, :, 1]
                    if np.any(abs(vertical) < 1e-7) or np.any(
                        (elevation - pose[1]) * vertical <= 0
                    ):
                        raise ValueError(f"Camera {i} cannot see {label}")
                    coords = (
                        pose[index]
                        + (elevation - pose[1]) * dirs[:, :, index] / vertical
                    )
                    lo, hi = ranges[i]
                    ranges[i] = [
                        max(lo, float(coords.min(axis=1).max())),
                        min(hi, float(coords.max(axis=1).min())),
                    ]
            if key := rafters.get(i):
                if coordinate != "y" or line[0][0] != line[1][0]:
                    raise ValueError(
                        f"Expected a vertical rafter measurement for {label}"
                    )
                point = rafter_contact(views[i]["objects"].get(key), normal, level)
                if point is None:
                    ends[i] = {"owner": key, "missing": True}
                    continue
                pixel = project(pose, shape, point)
                ends[i] = {
                    "owner": key,
                    "value": float(point[index]),
                    "pixel": pixel.round(2).tolist(),
                    "missing": False,
                    "offColumn": bool(abs(pixel[0] - line[0][0]) > tolerance),
                }
                # Camera-only surveys can be evaluated without a fitted scene.
                # In a shell the measured rafter must actually be the first hit
                # somewhere inside its native photo band.
                if views[i].get("phase") == "shell":
                    if i not in visible_ids:
                        visible_ids[i] = render_shell(views[i])[1]
                    x = line[0][0]
                    lo, hi = sorted(y for _, y in line)
                    left = max(0, int(np.ceil(x - tolerance)))
                    right = int(np.floor(x + tolerance)) + 1
                    band = visible_ids[i][
                        int(np.ceil(lo)) : int(np.floor(hi)) + 1, left:right
                    ]
                    number = list(views[i]["objects"]).index(key) + 1
                    if not np.any(band == number):
                        ends[i]["occluded"] = True
            elif key := owners.get(i):
                # Project the actual finite end onto this same scanline, even
                # when Stage 1 infill deliberately obscures it in the render.
                row = views[i]["objects"].get(key)
                if not row or row[0] not in ("panel", "box") or row[7] % 90 or row[8]:
                    ends[i] = {"owner": key, "missing": True}
                    continue
                extent = np.array(row[4:7])
                if row[7] % 180:
                    extent = extent[::-1]
                centre = np.array(row[1:4]) + [0, row[5] / 2, 0]
                spans[i] = extent[index]
                value = centre[index] + sign * extent[index] / 2
                a, b = points
                if abs(b[index] - a[index]) < 1e-9:
                    raise ValueError(
                        f"Measurement does not span {coordinate} for {label}"
                    )
                point = a + (b - a) * ((value - a[index]) / (b[index] - a[index]))
                ends[i] = {
                    "owner": key,
                    "value": float(value),
                    "pixel": project(pose, shape, point).round(2).tolist(),
                    "missing": bool(np.any(abs(point - centre) > extent / 2 + 1e-6)),
                }
        # A local pass cannot stand in for a cross-camera check. Test each
        # physical estimate in every view before allowing pixel rounding.
        misses = []
        for i, span in spans.items():
            if ends[i]["missing"]:
                continue
            value = ends[i]["value"]
            for j, line in photos.items():
                miss = end_pixel_miss(
                    views[j], photo(j).shape, observation, line, value
                )
                if miss is None:
                    continue
                misses.append(miss)
                if i == j:
                    ends[i]["measurement"] = end_measurement(
                        ranges[i], value, span, miss
                    )
        worst = max(misses) if len(misses) == len(photos) ** 2 else None
        conflict, error = compare_intervals(
            ranges, ends, list(spans.values()), worst_pixel_miss=worst
        )
        for i in ranges:
            results[i].append(
                {
                    "label": label,
                    "line": photos[i],
                    "coordinate": coordinate,
                    "plane": [plane, level],
                    "ranges": ranges,
                    "end": ends.get(i),
                    "conflict": conflict,
                    **({"error": error} if error else {}),
                }
            )
    return results


def survey_residuals(view, controls, *, shifted=False, corner_weight=2, sampling_px=0):
    """Compile native survey measurements for one camera or a joint solve."""
    shape = photo(view["photo"]).shape
    corners = [
        (*trace["xz"], u, y, tolerance / corner_weight)
        for trace in view["shared_traces"]
        if trace["kind"] == "corner"
        for u, y, tolerance in trace["samples"]
    ] + controls["verticals"]
    feet = controls["feet"]
    lines = controls["floor_lines"]
    points = [[x, y, z] for x, z, *_ in corners for y in (0, 3)]
    points.extend(row[:3] for row in feet)
    points.extend(point for a, b, *_ in lines for point in (a, b))
    if controls["offset_sigma_px"] <= 0 or any(
        row[-1] <= 0 for row in [*corners, *feet, *lines]
    ):
        raise ValueError("Expected positive survey uncertainties")

    def delta(a1, b1, a2, b2, a, b):
        if abs(a2 - a1) < 1e-8:
            raise ValueError(
                "Control line is parallel to its measurement row or column"
            )
        return b1 + (b2 - b1) * (a - a1) / (a2 - a1) - b

    def residual(pose):
        pixels = iter(project(pose, shape, points))
        errors = []
        for _, _, u, y, sigma in corners:
            (x1, y1), (x2, y2) = next(pixels), next(pixels)
            errors.append(delta(y1, x1, y2, x2, y, u) / (sigma + sampling_px))
        for *_, y, sigma in feet:
            errors.append((next(pixels)[1] - y) / (sigma + sampling_px))
        for _, _, u, y, sigma in lines:
            (x1, y1), (x2, y2) = next(pixels), next(pixels)
            errors.append(delta(x1, y1, x2, y2, u, y) / (sigma + sampling_px))
        if shifted:
            errors.extend(pose[7:] / controls["offset_sigma_px"])
        return errors

    return residual, points, len(corners) + len(feet) + len(lines)


def fit_survey(view, controls, *, shifted):
    """Fit verticals and floor contacts. Reserve beam profiles for verification."""
    residual, points, count = survey_residuals(view, controls, shifted=shifted)
    start = [*view["pose"][:7], *([0, 0] if shifted else [])]
    if count < len(start):
        raise ValueError("Too few independent controls")
    result = least_squares(residual, start, x_scale="jac")
    pose = result.x
    if (
        not result.success
        or not 0 < pose[5] < np.pi
        or np.any((np.asarray(points) - pose[:3]) @ rotation(pose)[:, 2] >= 0)
        or np.linalg.matrix_rank(result.jac[:count]) < len(start)
    ):
        raise ValueError("No constrained forward-facing camera fit")
    return pose.tolist()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("photo", type=int)
    args = parser.parse_args()
    spec = yaml.safe_load((ROOT / f"{args.photo:02}.yaml").read_text())
    if "camera_survey" not in spec:
        parser.error("Add camera_survey measurements to the photo YAML first")
    view = activate(observations(args.photo), {}, "shell")
    for shifted in (False, True):
        print("Off-centre" if shifted else "Centred")
        try:
            pose = fit_survey(view, spec["camera_survey"], shifted=shifted)
        except ValueError as error:
            print(error)
            continue
        survey = inspect_shell(view | {"pose": pose})
        target = pose[:3] + rotation(pose) @ [0, 0, -6]
        print(
            "camera:", np.round([*pose[:3], *target, np.degrees(pose[5])], 7).tolist()
        )
        print("camera_roll_deg:", round(float(np.degrees(pose[6])), 7))
        print("principal_offset_px:", np.round(pose[7:] or [0, 0], 7).tolist())
        print("Unexplained pixels", survey["pixels"])
        print("Camera conflicts", survey.get("cameraErrors", {}))
        print("Profile misses", [e["label"] for e in survey["profileErrors"]])


if __name__ == "__main__":
    main()
