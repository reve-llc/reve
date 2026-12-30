"""Separate a roof's full geometric discrepancy from what both renders expose."""

import cv2 as cv
import numpy as np
from perspective import project, rays, rotation
from roof_joints import frame
from shell_connectivity import EPS
from shell_quality import render_shell, roof_disagreements, roof_surface
from solid import triangles
from survey_tolerance import PIXEL_ERROR


def inside(polygon, xz):
    """Points in a convex XZ section of either winding, including its boundary."""
    if len(polygon) < 3:
        return np.zeros(len(xz), bool)
    delta = np.roll(polygon, -1, axis=0) - polygon
    normals = delta[:, ::-1] * [1, -1]
    distances = xz @ normals.T - (normals * polygon).sum(axis=1)
    return (distances <= EPS).all(axis=1) | (distances >= -EPS).all(axis=1)


class RoofFace:
    def __init__(self, view, key, camera, ids):
        self.photo = view["photo"]
        self.pose = view["pose"]
        self.ids = ids
        self.names = ["sky", *camera.objects]
        row = camera.objects[key]
        self.plan, self.elevation, thickness = roof_surface(row)
        centre, axes = frame(row)
        normal = axes[1]
        sign = 1 if (self.pose[:3] - centre) @ normal > 0 else -1
        self.side = "top" if sign * normal[1] > 0 else "underside"
        self.offset = thickness / 2 if self.side == "top" else -thickness / 2

        # Exclude the perimeter, hip cuts and other triangles of the same ID.
        mesh = triangles(tuple(row))
        d = (mesh - centre) @ normal - sign * row[5] / 2
        faces = np.flatnonzero((abs(d) < EPS).all(axis=1))
        self.outline = (
            cv.convexHull(mesh[faces].reshape(-1, 3)[:, ::2]).reshape(-1, 2)
            if len(faces)
            else []
        )
        self.face = np.isin(camera.hits, camera.ends[key] - len(mesh) + faces)
        # One native pixel at an occlusion boundary cannot establish a match.
        # Distance to the closest different face (or frame edge) in square
        # pixel neighbourhoods. Subtract the first pixel outside the face.
        self.radius = (
            cv.distanceTransform(np.pad(self.face.astype("uint8"), 1), cv.DIST_C, 3)[
                1:-1, 1:-1
            ].astype("int16")
            - 1
        )
        y, x = np.where(self.radius >= PIXEL_ERROR)
        direction = rays(self.pose, ids.shape, np.c_[x, y] + 0.5)
        depth = ((centre - self.pose[:3]) @ normal + sign * row[5] / 2) / (
            direction @ normal
        )
        points = (self.pose[:3] + direction * depth[:, None])[:, ::2]
        self.samples = points[(depth > 0) & inside(self.plan, points)]

    def project_face(self, xz):
        world = np.column_stack((xz[:, 0], self.elevation(xz) + self.offset, xz[:, 1]))
        forward = (world - self.pose[:3]) @ rotation(self.pose)[:, 2] < -0.001
        uv = project(self.pose, self.ids.shape, world)
        in_frame = ((uv >= 0) & (uv < self.ids.shape[::-1])).all(axis=1)
        return uv, forward, in_frame

    def clearance(self, xz):
        uv, forward, in_frame = self.project_face(xz)
        keep = forward & in_frame & inside(self.plan, xz) & inside(self.outline, xz)
        x, y = uv[keep].astype(int).T
        radius = np.full(len(xz), -1, dtype="int16")
        radius[keep] = self.radius[y, x]
        return radius

    def location(self, xz):
        uv, forward, in_frame = self.project_face(xz[None])
        record = {
            "photo": self.photo,
            "height": round(float(self.elevation(xz)), 4),
            "face": self.side,
        }
        if not forward[0]:
            status = "behind camera"
        elif not in_frame[0]:
            status = "outside frame"
        else:
            x, y = uv[0].astype(int)
            record["pixel"] = [int(x), int(y)]
            if not self.face[y, x]:
                status = "first hit " + self.names[self.ids[y, x]]
            elif (
                self.radius[y, x] < PIXEL_ERROR or not inside(self.outline, xz[None])[0]
            ):
                status = "at edge"
            else:
                status = "exposed"
        return record | {"status": status}


def comparison(key, a, b, peak, budget, overlap):
    def station(xz):
        return {
            "xz": xz.astype(float).round(4).tolist(),
            "gap": round(float(abs(a.elevation(xz) - b.elevation(xz))), 4),
            "views": [a.location(xz), b.location(xz)],
        }

    # Sample in both directions so the denser view cannot depend on pair order.
    points = np.concatenate([a.samples, b.samples])
    radius = np.minimum(a.clearance(points), b.clearance(points))
    keep = radius >= PIXEL_ERROR
    points, radius = points[keep], radius[keep]
    sample = interior = None
    if len(points):
        error = abs(a.elevation(points) - b.elevation(points))
        # Among equally clear pixels show the largest remaining difference.
        worst = error.argmax()
        sample = station(points[worst]) | {"radiusPx": int(radius[worst])}
        if radius.max() > radius[worst]:
            best = np.where(radius == radius.max(), error, -1).argmax()
            interior = station(points[best]) | {"radiusPx": int(radius[best])}
    return {
        "owner": key,
        "maximum": station(peak),
        "sample": sample,
        **({"interior": interior} if interior else {}),
        "allowance": round(float(budget), 5),
        "overlap": round(float(overlap), 5),
    }


def roof_comparisons(views):
    pairs = list(roof_disagreements(views))
    result = {i: [] for i in views}
    faces = {}
    for i, view in views.items():
        keys = {key for key, a, b, *_ in pairs if i in (a, b)}
        if keys:
            camera, ids, _ = render_shell(view)
            for key in keys:
                faces[i, key] = RoofFace(view, key, camera, ids)
    for key, i, j, peak, _, _, budget, overlap in pairs:
        row = comparison(key, faces[i, key], faces[j, key], peak, budget, overlap)
        result[i].append(row | {"peer": j})
        result[j].append(row | {"peer": i})
    return result
