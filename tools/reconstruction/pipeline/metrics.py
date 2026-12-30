"""Measurements in native image coordinates, with polygons on a 400 × 300 grid."""

from functools import lru_cache

import cv2 as cv
import numpy as np
from geometry import OUT, PROP, read
from scipy.optimize import least_squares
from scipy.spatial.transform import Rotation

evidence = read(PROP / "annotations/evidence.json")
landmarks = read(PROP / "annotations/landmarks.json")
priority = read(PROP / "annotations/priority.json")
cv.setNumThreads(1)


@lru_cache(None)
def photo(i):
    return cv.imread(str(OUT / f"photos/1018-{i:02}.webp"))


def principal_point(pose, shape):
    """Optical centre in native pixels. Offsets are positive right and down."""
    h, w = shape[:2]
    dx, dy = pose[7:] if len(pose) > 7 else (0, 0)
    return w / 2 + dx, h / 2 + dy


def optics(i, p):
    x, y, z, yaw, pitch, v, roll = p[:7]
    h, w = photo(i).shape[:2]
    f = h / 2 / np.tan(v / 2)
    return dict(
        position=[x, y, z],
        height=y,
        yaw=yaw,
        pitch=pitch,
        roll=roll,
        horizontal=2 * np.arctan(w / 2 / f),
        vertical=v,
        equivalent_mm=43.267 * f / np.hypot(w, h),
        distortion={"k1": 0, "status": "unknown, rectilinear prior"},
        confidence="medium" if i in [4, 7, 8, 10] else "low",
        width=w,
        imageHeight=h,
    )


def residual(i, p, raw=False):
    h, w = photo(i).shape[:2]
    f = h / 2 / np.tan(p[5] / 2)
    cx, cy = principal_point(p, (h, w))
    R = Rotation.from_euler("YXZ", [-p[3], p[4], p[6]]).as_matrix().T
    data = landmarks[str(i)]
    values = []
    for name, xyz, uv, err in data["points"]:
        x, y, z = R @ (np.array(xyz) - p[:3])
        delta = np.array([cx + x * f / max(0.03, -z), cy - y * f / max(0.03, -z)]) - uv
        values.extend(delta if raw else delta / err)
    if not raw:
        for a, b, axis, *scale in data["lines"]:
            x, y, z = R[:, 0 if axis == "x" else 2]
            dx, dy = np.subtract(b, a)
            u, v = x * f - z * (cx - a[0]), -y * f - z * (cy - a[1])
            values.append(
                (dx * v - dy * u)
                / max(0.001, np.hypot(dx, dy) * np.hypot(u, v))
                / (scale or [0.033])[0]
            )
    return values


def calibrate(poses, ids):
    # Shared architectural points are fixed by the mesh, with a weak common lens prior.
    def error(q):
        out = []
        for i, p in zip(ids, q.reshape(-1, 7)):
            out.extend(residual(i, p))
            out.extend(
                (p - poses[i - 1]) / [0.17, 0.055, 0.23, 0.09, 0.05, 0.075, 0.012]
            )
            out.append((optics(i, p)["equivalent_mm"] - 19) / 5)
        return out

    start = np.array([poses[i - 1] for i in ids])
    result = least_squares(error, start.ravel(), loss="soft_l1", max_nfev=18)
    return dict(zip(ids, result.x.reshape(-1, 7).tolist()))


def polygon(shape, points):
    mask = np.zeros(shape[:2], "uint8")
    if not points:
        return mask.astype(bool)
    if len(points) == 4:
        x, y, u, v = points
        points = [x, y, u, y, u, v, x, v]
    xy = np.array(points).reshape(-1, 2) * [shape[1] / 400, shape[0] / 300]
    cv.fillPoly(mask, [xy.round().astype("i")], 1)
    return mask.astype(bool)


def bbox(m):
    x, y, w, h = cv.boundingRect(m.astype("uint8"))
    return [x, y, w, h]


def angle(m):
    v = cv.moments(m.astype("uint8"))
    return np.arctan2(2 * v["mu11"], v["mu20"] - v["mu02"]) / 2


def iou(a, b):
    return np.sum(a & b) / max(1, np.sum(a | b))


def appearance(a, b):
    def channels(im):
        gray = cv.cvtColor(im, cv.COLOR_BGR2GRAY).astype("f") / 255
        avg = cv.GaussianBlur(gray, (9, 9), 1.5)
        var = np.maximum(0, cv.GaussianBlur(gray * gray, (9, 9), 1.5) - avg * avg)
        edge = cv.Canny(im, 60, 135)
        return gray, avg, var, edge

    g, u, s, e = channels(a)
    h, v, t, f = channels(b)
    cov = cv.GaussianBlur(g * h, (9, 9), 1.5) - u * v
    structure = (2 * cov + 0.0009) / (s + t + 0.0009)
    ssim = structure * (2 * u * v + 0.0001) / (u * u + v * v + 0.0001)
    kernel = np.ones((5, 5), "uint8")
    edge = ((e & cv.dilate(f, kernel)).sum() + (f & cv.dilate(e, kernel)).sum()) / max(
        1.0, float(e.sum() + f.sum())
    )
    return dict(
        ssim=float(ssim.mean()),
        structural=float(structure.mean()),
        edge=float(edge),
        texture=float(1 - np.abs(np.sqrt(s) - np.sqrt(t)).mean() * 2),
        color=float(cv.absdiff(a, b).mean() / 255),
        luminance=float(np.abs(g - h).mean()),
        shadow=float(iou(g < 0.27, h < 0.27)),
    )


def family(reg, key):
    return [
        v["number"]
        for k, v in reg.items()
        if k == key or k.startswith(key + ".") or key == "villa"
    ]


def measurements(ref, pred, original, image):
    x, y, w, h = bbox(ref)
    X, Y, W, H = bbox(pred)
    common = ref & pred
    # Sample the same interior pixels whenever possible. Avoid shaded
    # background and anti-aliased edges of narrow metalwork.
    interior = cv.erode(common.astype("uint8"), np.ones((3, 3), "uint8")).astype(bool)
    sample = interior if interior.sum() >= 24 else common
    rgb = lambda im: np.median(im[sample], axis=0)[::-1].tolist()
    reference = rgb(original) if sample.sum() >= 12 else None
    rendered = rgb(image) if reference else None
    return dict(
        reference_box=[x, y, w, h],
        render_box=[X, Y, W, H],
        width_error=abs(np.log(W / w)) if W else None,
        height_error=abs(np.log(H / h)) if H else None,
        reference_rgb=reference,
        render_rgb=rendered,
        finish_error=float(np.abs(np.subtract(reference, rendered)).mean() / 255)
        if reference
        else None,
    )


def object_score(m):
    if m["position"] is None:
        return 0.0
    # Orientation from second moments is unstable for near-square objects.
    w, h = m["reference_box"][2:]
    angle_weight = min(1, 3 * abs(w - h) / (w + h))
    return float(
        0.35 * m["iou"]
        + 0.12 * np.exp(-6 * m["position"])
        + 0.12 * np.exp(-m["width_error"])
        + 0.12 * np.exp(-m["height_error"])
        + 0.09 * (1 - angle_weight * np.sin(m["orientation"]))
        + 0.14
        * (1 - (m["finish_error"] if m["finish_error"] is not None else m["color"]))
        + 0.06 * m["texture"]
    )


def marked_errors(original, image, marks):
    # Every drawn part contributes, including new details with no mesh ID.
    # A fixed photo-space mask penalizes wrong placement as well as colour.
    delta = cv.absdiff(original, image)
    result = {}
    for name, outline in marks.items():
        area = polygon(original.shape, outline)
        result[name] = float(np.mean(cv.mean(delta, area.astype("uint8"))[:3]) / 255)
    return result


def compare(reg, i, pose, image, mask, region=None, marks=None):
    title, issue, objects, reflection = evidence[str(i)]
    h, w = mask.shape
    original = cv.resize(photo(i), (w, h), interpolation=cv.INTER_AREA)
    image = cv.resize(image, (w, h), interpolation=cv.INTER_AREA)

    def crop(im, box):
        x, y, a, b = box
        return im[y : y + b, x : x + a]

    rect = bbox(polygon(mask.shape, region)) if region else [0, 0, w, h]
    full = appearance(crop(original, rect), crop(image, rect))
    r = residual(i, pose, True)
    full["landmark_px"] = (
        float(np.sqrt(np.mean(np.sum(np.array(r).reshape(-1, 2) ** 2, axis=1))))
        if r
        else None
    )
    full["line_error"] = float(np.mean(np.abs(residual(i, pose)[len(r) :])))
    full["reflection"] = (
        appearance(
            *[
                crop(im, bbox(polygon(mask.shape, reflection)))
                for im in (original, image)
            ]
        )["edge"]
        if reflection
        else None
    )
    details = {}
    covered = set()
    for name, points in objects.items():
        nums = family(reg, name)
        covered.update(nums)
        ref = polygon(mask.shape, points)
        pred = np.isin(mask, nums)
        x, y, a, b = bbox(ref)
        X, Y, A, B = bbox(pred)
        delta = angle(ref) - angle(pred)
        details[name] = dict(
            iou=float(iou(ref, pred)),
            **measurements(ref, pred, original, image),
            position=float(
                np.hypot(x + a / 2 - X - A / 2, y + b / 2 - Y - B / 2) / np.hypot(w, h)
            )
            if A
            else None,
            size=float(abs(np.log(max(1, pred.sum()) / ref.sum()))),
            orientation=float(abs(np.arcsin(np.sin(delta)))) if A else None,
            **appearance(original[y : y + b, x : x + a], image[y : y + b, x : x + a]),
        )
        details[name]["score"] = object_score(details[name])
    scores = [v["score"] for k, v in details.items() if k in priority]
    full["detail"] = float(np.mean(scores)) if scores else full["ssim"]
    full["worst_detail"] = min(scores, default=full["ssim"])
    full["missing"] = [k for k, v in details.items() if v["position"] is None]
    counts = np.bincount(mask.ravel(), minlength=len(reg) + 1)
    full["unexpected"] = [
        k
        for k, v in reg.items()
        if v["number"] not in covered and counts[v["number"]] > mask.size * 0.015
    ]
    full["silhouette_iou"] = float(np.mean([v["iou"] for v in details.values()]))
    full["objects"] = details
    if marks:
        full["part_errors"] = marked_errors(original, image, marks)
    return full


def quality(m):
    base = (
        0.27 * m["detail"]
        + 0.08 * m["worst_detail"]
        + 0.65
        * (
            0.22 * m["structural"]
            + 0.23 * m["ssim"]
            + 0.21 * m["silhouette_iou"]
            + 0.12 * m["edge"]
            + 0.12 * (1 - m["color"])
            + 0.06 * m["texture"]
            + 0.04 * m["shadow"]
            - 0.00025 * (m["landmark_px"] or 0)
            - 0.003 * m["line_error"]
        )
    )
    errors = list(m.get("part_errors", {}).values())
    if not errors:
        return base
    return (
        0.8 * base + 0.15 * (1 - sum(errors) / len(errors)) + 0.05 * (1 - max(errors))
    )
