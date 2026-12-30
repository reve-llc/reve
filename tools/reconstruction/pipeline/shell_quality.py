"""Stage 1 must close the building even where the photo looks through glass."""

from collections import defaultdict
from copy import copy
from itertools import combinations, pairwise

import cv2 as cv
import numpy as np
from metrics import photo, principal_point
from perspective import focal, intersect, project, rays, rotation
from roof_joints import (
    beam_end,
    clip,
    clipped_solid,
    cuts,
    eave_joint,
    eave_span,
    frame,
    miter_cut,
    retained,
    section,
)
from scipy.spatial.transform import Rotation
from shell_connectivity import (
    EPS,
    base_coverage,
    connections,
    contact,
    separating_axes,
    solid,
)
from solid import Camera, triangles
from survey_tolerance import PIXEL_ERROR, allowance, same_member


def holes(camera, empty, exterior):
    if not exterior or not empty.any():
        return empty
    # Sky must be above the horizon and reachable from the top of the frame
    # without crossing a surface. An enclosed window is never open sky.
    up = camera.directions[:, 1].reshape(camera.shape) > 0
    _, labels = cv.connectedComponents((empty & up).astype("uint8"), connectivity=4)
    sky = np.unique(labels[0])
    return empty & ~np.isin(labels, sky[sky != 0])


def gable_seated(objects, axis, plane, start, end, top):
    """The declared span must carry a full gable into the finite roof."""
    for kind, x, y, z, w, h, d, yaw, roll, *_ in objects.values():
        if kind != "gable" or roll or yaw % 180 != (90 if axis == "x" else 0):
            continue
        along, across = (z, x) if axis == "x" else (x, z)
        if (
            abs(across - plane) > d / 2 + 1e-7
            or abs(y - top) > 1e-7
            or abs(along - w / 2 - start) > 1e-7
            or abs(along + w / 2 - end) > 1e-7
        ):
            continue
        row = (kind, x, y, z, w, h, d, yaw, roll)
        if gable_roofs(row, objects):
            return True
    return False


def gable_rake(row):
    """Four corners of the sloping face, including inverted wedges."""
    centre, axes = frame(row)
    return np.array(
        [
            centre
            + side * (row[4] * axes[0] - row[5] * axes[1]) / 2
            + depth * row[6] * axes[2] / 2
            for side in (-1, 1)
            for depth in (-1, 1)
        ]
    )


def beam_seated(objects, axis, plane, start, end, bottom):
    """A tapered infill must sit flush across a sloping beam, including both edges."""
    for wedge in objects.values():
        kind, x, y, z, w, h, d, yaw, roll = wedge[:9]
        if (
            kind != "gable"
            or roll % 360 != 180
            or yaw % 180 != (90 if axis == "x" else 0)
        ):
            continue
        along, across = (z, x) if axis == "x" else (x, z)
        if (
            abs(across - plane) > d / 2 + EPS
            or abs(y + h - bottom) > EPS
            or abs(along - w / 2 - start) > EPS
            or abs(along + w / 2 - end) > EPS
        ):
            continue
        rake = gable_rake(wedge)
        top = rake.copy()
        top[:, 1] = bottom

        # Check full face coverage in each support's local coordinates.
        def covers(row, points, side):
            centre, axes = frame(row)
            u, v, t = ((points - centre) @ axes.T).T
            return (
                max(abs(u)) <= row[4] / 2 + EPS
                and max(abs(t)) <= row[6] / 2 + EPS
                and max(abs(v - side * row[5] / 2)) <= EPS
            )

        if any(r[0] == "beam" and covers(r, rake, 1) for r in objects.values()) and any(
            r[0] in ("panel", "box") and covers(r, top, -1) for r in objects.values()
        ):
            return True
    return False


def gable_roofs(row, objects):
    """Verify the full gable rake inside a slab or across a mitered hip."""
    if row[0] != "gable" or row[8]:
        return []
    # Both prisms are convex. Testing all four corners covers the entire rake.
    rake = gable_rake(row)

    def contains(record, points):
        _, rx, ry, rz, width, height, depth, azimuth, pitch = record[:9]
        frame = Rotation.from_euler("YZ", [azimuth, pitch], degrees=True)
        offsets = frame.inv().apply(np.asarray(points) - [rx, ry + height / 2, rz])
        return retained(record, points, 1e-7) and np.all(
            np.abs(offsets) <= np.array([width, height, depth]) / 2 + 1e-7
        )

    roofs = {k: r for k, r in objects.items() if r[0] == "roof"}
    whole = [k for k, r in roofs.items() if contains(r, rake)]
    if whole:
        return whole
    # Only complementary cuts can share a rake. Split exactly at the seam
    # and check both fragments, including their new vertices on the seam.
    polygon = list(rake[[0, 1, 3, 2]])
    for (a, first), (b, second) in combinations(roofs.items(), 2):
        for plane in cuts(first):
            if not any(
                np.allclose(other, -plane, rtol=0, atol=1e-9) for other in cuts(second)
            ):
                continue
            left, right = clip(polygon, plane), clip(polygon, -plane)
            if (
                len(left) >= 3
                and len(right) >= 3
                and contains(first, left)
                and contains(second, right)
            ):
                return [a, b]
    return []


def wall_gaps(objects, runs):
    """Check wall sections even behind occluders. Split at every panel edge."""
    gaps = []
    for axis, plane, start, end, bottom, top, *cap in runs:
        if (
            axis not in ("x", "z")
            or start >= end
            or bottom >= top
            or cap not in ([], ["gable"], ["beam"])
        ):
            raise ValueError("Invalid wall section")
        if cap == ["beam"] and not beam_seated(
            objects, axis, plane, start, end, bottom
        ):
            gaps.append([axis, plane, start, end, bottom, "beam"])
        if cap == ["gable"] and not gable_seated(objects, axis, plane, start, end, top):
            gaps.append([axis, plane, start, end, top, "gable"])
        rectangles = []
        for row in objects.values():
            kind, x, y, z, w, h, d, yaw, roll = row[:9]
            if kind not in ("panel", "box") or roll or yaw % 90:
                continue
            if yaw % 180:
                w, d = d, w
            if axis == "x":
                x, z, w, d = z, x, d, w
            if abs(z - plane) > d / 2 + 1e-7 or x + w / 2 <= start or x - w / 2 >= end:
                continue
            if (
                cap == ["gable"]
                and min(x + w / 2, end) - max(x - w / 2, start) > 1e-7
                and y + h > top + 1e-7
            ):
                gaps.append([axis, plane, start, end, y + h, "above gable base"])
            left, right = max(start, x - w / 2), min(end, x + w / 2)
            ceiling = y + h
            # Only the retained part of a trimmed panel fills the run.
            for nx, ny, nz, c in cuts(row):
                for u in (left, right):
                    px, pz = (plane, u) if axis == "x" else (u, plane)
                    ceiling = min(ceiling, -(nx * px + nz * pz + c) / ny)
            rectangles.append((left, right, y, ceiling))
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


def roof_surface(row):
    """Projected mid-plane and vertical extent of a finite, pitched slab."""
    _, x, base, z, _, h, _, yaw, roll = row[:9]
    frame = Rotation.from_euler("YZ", [yaw, roll], degrees=True)
    normal = frame.apply([0, 1, 0])
    if abs(normal[1]) < 1e-7:
        raise ValueError("Vertical roof plane")
    footprint = section(row)[:, [0, 2]]
    slope = -normal[[0, 2]] / normal[1]

    def elevation(xz):
        return base + h / 2 + (xz - [x, z]) @ slope

    return footprint.astype("f"), elevation, h / abs(normal[1])


def gable_piercings(objects):
    """Detect a gable peak passing through both faces of a finite roof slab."""
    peaks = {
        k: (r[2], gable_rake(r)[:2])
        for k, r in objects.items()
        if r[0] == "gable" and not r[8]
    }
    issues = {}
    for name, roof in objects.items():
        if roof[0] != "roof":
            continue
        centre, axes = frame(roof)
        _, elevation, thickness = roof_surface(roof)
        half = np.array([roof[4], roof[6]]) / 2
        for key, (base, corners) in peaks.items():
            for x, y, z in corners:
                mid = elevation(np.array([x, z]))
                bottom, top = mid - thickness / 2, mid + thickness / 2
                if bottom <= base or y <= top + EPS:
                    continue
                # A height projected beyond an eave or hip cut proves nothing.
                points = np.array([[x, top, z], [x, bottom, z]])
                local = (points - centre) @ axes.T
                if np.all(np.abs(local[:, [0, 2]]) < half - EPS) and retained(
                    roof, points, EPS
                ):
                    issues.setdefault(key, []).append(
                        f"{key} extends {(y - top) * 1000:.1f} mm above {name} "
                        f"at X={x:.3f}, Z={z:.3f} m"
                    )
                    break
    return issues


def roof_crossings(objects):
    """Find slabs that pass completely through each other inside a single view."""
    roofs = [
        (key, *roof_surface(row)) for key, row in objects.items() if row[0] == "roof"
    ]
    crossed = defaultdict(list)
    for (i, a, first, h), (j, b, second, k) in combinations(roofs, 2):
        area, polygon = cv.intersectConvexConvex(a, b)
        if area <= 0 or polygon is None:
            continue
        # A ridge can overlap locally. A through crossing reverses the
        # vertical order of two *disjoint* intervals within the footprint.
        xz = polygon.reshape(-1, 2)
        delta = first(xz) - second(xz)
        clearance = (h + k) / 2 + EPS
        if delta.min() < -clearance and delta.max() > clearance:
            crossed[i].append(j)
            crossed[j].append(i)
    return dict(crossed)


def miter_points(view):
    """The same named pair must turn at the same finished underside in 3D."""
    objects = view["objects"]
    result = {}
    for pair in view.get("beam_miters", []):
        key, other = sorted(pair)
        if key not in objects or other not in objects:
            continue
        row = objects[key]
        for sign in (-1, 1):
            plane = miter_cut(row, sign)
            if plane is not None and np.any(
                np.all(abs(cuts(objects[other]) + plane) < EPS, axis=1)
            ):
                result[key, other] = beam_end(row, sign, underside=True)
    return result


def miter_profiles(view):
    """Measure any step across the lower edge of each finished miter."""
    profiles = []
    for pair, point in miter_points(view).items():
        heights = []
        for key in pair:
            row = view["objects"][key]
            centre, axes = frame(row)
            vertices = clipped_solid(tuple(row))[0]
            bottom = vertices[abs((vertices - centre) @ axes[1] + row[5] / 2) < EPS]
            # Select the ends of the cut through this shared point. A beam
            # can have a separate plumb cut against a wall at the far end.
            for plane in cuts(row):
                if abs(plane[1]) > EPS or abs(plane[:3] @ point + plane[3]) > EPS:
                    continue
                ends = bottom[abs(bottom @ plane[:3] + plane[3]) < EPS]
                if len(ends) == 2:
                    axis = 2 if abs(plane[0]) > abs(plane[2]) else 0
                    heights.append(ends[ends[:, axis].argsort(), 1])
                break
        if len(heights) == 2:
            profiles.append(
                {
                    "members": list(pair),
                    "underside": point.round(4).tolist(),
                    "stepMm": round(float(max(abs(heights[0] - heights[1]))) * 1000, 2),
                }
            )
    return profiles


def same_finished_member(a, b):
    return same_member(a, b) and sorted(map(tuple, cuts(a))) == sorted(
        map(tuple, cuts(b))
    )


def shared_member_conflicts(views):
    """Compare finished cuts after assembly and the location of each shared bend."""
    conflicts = {i: {} for i in views}
    members = defaultdict(list)
    bends = defaultdict(list)
    for i, view in views.items():
        for key, identity in view.get("shared_members", {}).items():
            members[identity].append((i, key, view["objects"][key]))
        for pair, point in miter_points(view).items():
            bends[pair].append((i, point))
    for identity, rows in members.items():
        for (i, k, a), (j, h, b) in combinations(rows, 2):
            # The shared stock can acquire different cuts from a moved
            # local support. Cut order does not affect the finished solid.
            if same_finished_member(a, b):
                continue
            detail = ""
            if identity.startswith("survey/"):
                delta = abs(frame(a)[0] - frame(b)[0])
                detail = " · centre differences " + ", ".join(
                    f"{axis} {d * 100:.1f} cm"
                    for axis, d in zip("XYZ", delta, strict=True)
                )
            for source, key, ref in ((i, k, j), (j, h, i)):
                conflicts[source].setdefault(key, []).append(
                    f"{identity} has a different transform or cuts in photo {ref:02}{detail}"
                )
    for pair, points in bends.items():
        for (i, a), (j, b) in combinations(points, 2):
            gap = np.linalg.norm(a - b)
            if gap <= EPS:
                continue
            for source, ref in ((i, j), (j, i)):
                for key in pair:
                    conflicts[source].setdefault(key, []).append(
                        f"{key} underside at the bend differs by {gap * 1000:.1f} mm from photo {ref:02}"
                    )
    return conflicts


def roof_disagreements(views):
    """Find the worst separation on each pair of finite, overlapping slopes."""
    roofs = defaultdict(list)
    for i, view in views.items():
        for key, row in view["objects"].items():
            if row[0] == "roof":
                # Measure the retained slope on its mid-plane. The stock can
                # extend well beyond a mitre or be cut down at both ends.
                _, axes = frame(row)
                span = np.ptp(section(row) @ axes[0])
                roofs[key].append((i, *roof_surface(row), span))
    for key, observations in roofs.items():
        for (i, a, first, h, span_a), (j, b, second, k, span_b) in combinations(
            observations, 2
        ):
            area, polygon = cv.intersectConvexConvex(a, b)
            if area <= 0 or polygon is None:
                continue
            # The difference of two planes is affine. Its extrema on their
            # common footprint must occur at vertices of this polygon.
            xz = polygon.reshape(-1, 2)
            y1, y2 = first(xz), second(xz)
            distance = np.abs(y1 - y2)
            n = distance.argmax()
            # Compare across the sloping run. A long ridge cannot excuse
            # a large height discrepancy on a short slope.
            run = allowance(span_a, span_b)
            if distance[n] <= max((h + k) / 2, run) + 1e-6:
                continue
            yield key, i, j, xz[n], y1[n], y2[n], run, (h + k) / 2


def shared_roof_conflicts(views):
    """The same roof cannot occupy disjoint height intervals at a shared XZ."""
    conflicts = {i: {} for i in views}
    for key, i, j, (x, z), a, b, _, _ in roof_disagreements(views):
        for source, target, y, other in ((i, j, a, b), (j, i, b, a)):
            conflicts[source].setdefault(key, []).append(
                f"{key} at X={x:.2f}, Z={z:.2f} m has centre height {y:.2f} m "
                f"against {other:.2f} m in photo {target:02}"
            )
    return conflicts


def shared_wall_conflicts(views):
    """Compare axis-aligned walls and horizontal slabs across photos."""
    panels = defaultdict(list)
    conflicts = {i: {} for i in views}
    panel_ids = {
        key
        for view in views.values()
        for key, row in view["objects"].items()
        if row[0] in ("panel", "gable")
        or (row[0] == "box" and row[5] < min(row[4], row[6]))
    }
    for i, view in views.items():
        for key, row in view["objects"].items():
            kind, x, base, z, width, height, depth, yaw, roll = row[:9]
            if (
                key in panel_ids
                and kind in ("box", "panel", "gable")
                and not roll % 180
                and not yaw % 90
            ):
                # A quarter turn and exchanged dimensions describe the same wall.
                dx, dz = (depth, width) if yaw % 180 else (width, depth)
                # A cropped floor can be wider than deep in just one view.
                # Its normal stays vertical regardless of the cropped aspect.
                slab = kind != "gable" and height < min(dx, dz)
                panels[key].append((i, (x, z, base + height), (dx, dz), slab))
    for key, observations in panels.items():
        for a, b in combinations(sorted(observations), 2):
            axis = next(
                (
                    d
                    for d in (0, 1)
                    if abs(a[1][d] - b[1][d]) >= (a[2][d] + b[2][d]) / 2
                ),
                None,
            )
            # Only parallel faces can disagree by a small translation.
            if (
                axis is not None
                and not a[3]
                and not b[3]
                and (a[2][0] - a[2][1]) * (b[2][0] - b[2][1]) > 0
                and abs(a[1][axis] - b[1][axis])
                <= allowance(max(a[2]), max(b[2])) + 1e-9
            ):
                continue
            if axis is None and a[3] and b[3] and abs(a[1][2] - b[1][2]) > EPS:
                axis = 2  # Compare the finished surface, independent of slab thickness.
            if axis is None:
                if a[3] == b[3] and (
                    a[3] or (a[2][0] - a[2][1]) * (b[2][0] - b[2][1]) >= 0
                ):
                    continue
                reason = "has a different orientation from"
            else:
                reason = "conflicts with"
            for (i, pos, _, _), (j, other, _, _) in ((a, b), (b, a)):
                p = "xzy"[axis] if axis is not None else None
                detail = f" at {p}={pos[axis]:g} m" if p else ""
                reference = f" at {p}={other[axis]:g} m" if p else ""
                conflicts[i].setdefault(key, []).append(
                    f"{key}{detail} {reason} photo {j:02}{reference}"
                )
    return conflicts


def wall_top_guides(view):
    """Intersect each photographed edge with its surveyed visible wall plane."""
    guides = []
    for label, axis, plane, tolerance, a, b in view.get("wall_tops", []):
        height, width = photo(view["photo"]).shape[:2]
        if not (
            axis in ("x", "z")
            and 0 <= a[0] < b[0] < width
            and all(0 < p[1] < height for p in (a, b))
            and np.isfinite(plane)
            and all(type(n) is int for n in (*a, *b, tolerance))
            and 0 <= tolerance < height
        ):
            raise ValueError(f"Invalid wall top {label}")
        normal = np.eye(3)["xyz".index(axis)]
        pose = view["pose"]
        world = []
        for ray in rays(pose, (height, width), [a, b]):
            xyz = intersect(pose[:3], ray, plane * normal, normal)
            if xyz is None:
                raise ValueError(f"Wall top {label} does not meet the visible plane")
            world.append(xyz.round(5).tolist())
        guides.append(
            {
                "label": label,
                "axis": axis,
                "line": [a, b],
                "tolerance": tolerance,
                "world": world,
            }
        )
    return guides


def wall_top_errors(camera, view, axes):
    """Test the visible roof-to-wall transition in every measured column."""
    errors = []
    keys = list(view["objects"])
    for guide in wall_top_guides(view):
        (x0, y0), (x1, y1) = guide["line"]
        cols = np.arange(x0, x1 + 1)
        rows = np.interp(cols, [x0, x1], [y0, y1])
        hits = camera.hits[:, cols]
        faces = np.where(hits < 0, -1, axes[hits])
        wall = "xyz".index(guide["axis"])
        # A sloping wall cap can be visible for a few pixels before the
        # upright face. Follow only that cap and only within the edge band.
        boundary = np.rint(rows)
        distance = np.abs(np.arange(1, len(faces))[:, None] - boundary)
        below = np.where(faces[1:] == wall, distance, np.inf)
        for _ in range(2 * guide["tolerance"]):
            below[:-1] = np.where(faces[1:-1] == 1, below[1:], below[:-1])
        distance = np.where(faces[:-1] == 3, np.maximum(distance, below), np.inf)
        nearest = distance.argmin(axis=0)
        misses = np.flatnonzero(distance.min(axis=0) > guide["tolerance"])
        if not misses.size:
            continue
        samples = []
        for i in np.unique([misses[0], misses[len(misses) // 2], misses[-1]]):
            edge = nearest[i] + 1 if np.isfinite(distance[:, i]).any() else None
            surface = hits[round(rows[i]), i]
            hit = (
                keys[np.searchsorted(list(camera.ends.values()), surface, side="right")]
                if surface >= 0
                else None
            )
            samples.append(
                {
                    "x": int(cols[i]),
                    "expectedY": round(rows[i], 1),
                    "renderY": int(edge) if edge else None,
                    "atTarget": hit,
                }
            )
        errors.append(
            {"label": guide["label"], "pixels": int(misses.size), "samples": samples}
        )
    return errors


def floor_guides(view, profiles):
    """Minimum visible footprint from native pixel centres at a surveyed elevation."""
    guides = []
    for label, y, left, right, axis, *levels in profiles:
        if not levels:
            continue
        if (
            axis != "floor"
            or len(levels) not in (1, 3)
            or not np.isfinite(levels[0])
            or (
                len(levels) == 3
                and (
                    not all(isinstance(k, str) and k for k in levels[1:])
                    or levels[1] == levels[2]
                )
            )
        ):
            raise ValueError(f"Invalid floor elevation for {label}")
        pose = view["pose"]
        pixels = np.array([[left, y], [right, y]]) + 0.5
        endpoints = []
        for direction in rays(pose, photo(view["photo"]).shape, pixels):
            hit = intersect(pose[:3], direction, [0, levels[0], 0], [0, 1, 0])
            if hit is None or direction[1] >= 0:
                raise ValueError(f"Floor profile above horizon for {label}")
            endpoints.append(hit.round(5).tolist())
        guides.append({"label": label, "world": endpoints})
    return guides


def hidden_floor(camera, wall, slab, level):
    """Reveal the named slab under one infill, using the same native rays."""
    objects = camera.objects.copy()
    panel = objects.pop(wall, None)
    floor = objects.get(slab)
    if (
        not panel
        or panel[0] != "panel"
        or not floor
        or floor[0] not in ("box", "panel")
        or floor[8]
        or floor[5] >= min(floor[4], floor[6])
    ):
        return np.zeros(camera.shape, dtype=bool)
    probe = copy(camera)
    ids = probe.render(objects)
    mesh = triangles(tuple(floor))
    # Only accept the top, even at an edge where the side is visible.
    top = np.isclose(mesh[:, :, 1], floor[2] + floor[5], rtol=0, atol=1e-5).all(axis=1)
    indices = np.flatnonzero(top) + probe.ends[slab] - len(mesh)
    return (
        (ids == list(objects).index(slab) + 1)
        & np.isin(probe.hits, indices)
        & (abs(floor[2] + floor[5] - level) <= 1e-5)
    )


def wall_profile(camera, view, ids):
    """Check photographed wall faces using first-hit normals, independent of object IDs."""
    probes = view.get("wall_profiles", [])
    if not probes and not view.get("wall_tops"):
        return []
    # Camera.hits indexes triangles in object insertion order. Coplanar panel
    # seams are harmless. A post in front of a wall is not a substitute for it.
    surfaces = []
    elevations = []
    for row in view["objects"].values():
        mesh = triangles(tuple(row))
        axes = np.full(len(mesh), 3 if row[0] in ("roof", "beam") else -1)
        if row[0] in ("panel", "box", "gable"):
            normals = np.cross(mesh[:, 1] - mesh[:, 0], mesh[:, 2] - mesh[:, 0])
            axes = np.abs(normals).argmax(axis=1)
            # A wall cap or the underside of a box is not a floor.
            _, _, base, _, w, h, d, _, roll = row[:9]
            if not roll and h < min(w, d):
                top = np.isclose(mesh[:, :, 1], base + h, atol=1e-6).all(axis=1)
                axes[top] = 4
        surfaces.append(axes)
        elevations.append(mesh[:, 0, 1])
    axes = np.concatenate(surfaces)
    levels = np.concatenate(elevations)
    floor_guides(view, probes)
    height, width = camera.shape
    issues = wall_top_errors(camera, view, axes)
    expected = {"x": 0, "z": 2, "overhead": 3, "floor": 4}
    if view.get("exterior"):
        expected["sky"] = None
    labels = [row[0] for row in [*probes, *view.get("wall_tops", [])]]
    if len(set(labels)) != len(labels):
        raise ValueError("Duplicate wall profile label")
    revealed = {}
    for label, y, left, right, axis, *level in probes:
        if not (0 <= left <= right < width and 0 <= y < height and axis in expected):
            raise ValueError(f"Invalid wall profile {label}")
        hits = camera.hits[y, left : right + 1]
        if len(level) == 3:
            height_m, wall, slab = level
            key = (wall, slab, height_m)
            if key not in revealed:
                revealed[key] = hidden_floor(camera, wall, slab, height_m)
            mismatch = ~revealed[key][y, left : right + 1]
            if wall in camera.objects:
                mismatch |= (
                    ids[y, left : right + 1] != list(camera.objects).index(wall) + 1
                )
        elif axis == "sky":
            # The coverage gate separately rejects enclosed or below-horizon holes.
            mismatch = hits >= 0
        else:
            mismatch = (hits < 0) | (axes[hits] != expected[axis])
        if len(level) == 1:
            mismatch |= ~np.isclose(levels[hits], level[0], atol=1e-5, rtol=0)
        wrong = np.flatnonzero(mismatch)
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


def full_bearing(piece, supports):
    """Test the union of flush supports, including seams hidden by the piece."""
    return (
        all(r and r[0] in ("panel", "box") and not r[8] for r in [piece, *supports])
        and all(
            abs(piece[2] - s[2] - s[5]) <= EPS and contact(tuple(piece), tuple(s))[0]
            for s in supports
        )
        and base_coverage(tuple(piece), tuple(map(tuple, supports))) == 1
    )


def supported_wall(wall, slab):
    """A side connection to another wall cannot replace the specified bearing."""
    return (
        full_bearing(wall, [slab])
        and wall[5] > min(wall[4], wall[6])
        and 0 < slab[5] < min(slab[4], slab[6])
    )


def bearing_errors(view):
    objects = view["objects"]
    errors = []
    for field in ("floor_bearings", "cap_bearings"):
        for first, *rest in view.get(field, []):
            if not rest or len({first, *rest}) != 1 + len(rest):
                raise ValueError(f"Invalid {field} at {first}")
            if field == "cap_bearings":
                if not full_bearing(objects.get(first), [objects.get(k) for k in rest]):
                    errors.append(
                        {"label": f"Incomplete support under {first}", "pixels": 1}
                    )
                continue
            for wall in rest:
                if not supported_wall(objects.get(wall), objects.get(first)):
                    errors.append(
                        {"label": f"Incomplete base of {wall} on {first}", "pixels": 1}
                    )
    return errors


def facade_step(wall, upper, lower):
    """Verify that the lower deck abuts the entire exposed slab edge at this wall."""
    if (
        not supported_wall(wall, upper)
        or any(r[7] % 90 for r in (upper, lower, wall))
        or not upper[2] < lower[2] + lower[5] < upper[2] + upper[5]
    ):
        return False

    def bounds(row):
        centre = np.array([row[1], row[3]])
        size = np.array([row[4], row[6]])
        if row[7] % 180:
            size = size[::-1]
        return np.array([centre - size / 2, centre + size / 2])

    w, a, b = map(bounds, (wall, upper, lower))
    axis = int(np.argmin(w[1] - w[0]))
    along = 1 - axis
    return (
        b[0, along] <= w[0, along] + EPS
        and b[1, along] >= w[1, along] - EPS
        and any(
            abs(w[i, axis] - a[i, axis]) <= EPS
            and abs(b[1 - i, axis] - a[i, axis]) <= EPS
            for i in (0, 1)
        )
    )


def floor_edges(camera, view):
    """Check a raised floor's complete footprint and the visible top, face and foot."""
    errors, measured = [], []
    height, width = camera.shape
    objects = view["objects"]

    def faces(key):
        slab = objects[key]
        mesh = triangles(tuple(slab))
        # Use triangle identities, since the top and nosing share one object ID.
        top = np.isclose(mesh[:, :, 1], slab[2] + slab[5], rtol=0, atol=EPS).all(axis=1)
        vertical = np.ptp(mesh[:, :, 1], axis=1) > EPS
        start = camera.ends[key] - len(mesh)
        return start + np.flatnonzero(top), start + np.flatnonzero(vertical)

    for label, upper, lower, top_tol, foot_tol, points, *wall in view.get(
        "floor_edges", []
    ):
        if (
            upper == lower
            or len(wall) > 1
            or (
                wall
                and (
                    not isinstance(wall[0], str)
                    or not wall[0]
                    or wall[0] in (upper, lower)
                )
            )
            or len(points) < 2
            or len({p[0] for p in points}) != len(points)
            or any(type(t) is not int or t < 0 for t in (top_tol, foot_tol))
            or any(
                not (type(x) is int and 0 <= x < width and 0 < y < z < height)
                for x, y, z in points
            )
        ):
            raise ValueError(f"Invalid floor edge {label}")
        a, b = objects.get(upper), objects.get(lower)
        if not all(
            r and r[0] in ("panel", "box") and r[8] == 0 and 0 < r[5] < min(r[4], r[6])
            for r in (a, b)
        ) or not (
            facade_step(objects.get(wall[0]), a, b)
            if wall
            else abs(a[2] - b[2] - b[5]) <= EPS
            and base_coverage(tuple(a), (tuple(b),)) == 1
        ):
            errors.append(
                {
                    "label": label,
                    "pixels": len(points),
                    "expected": f"{wall[0]} on {upper} abutting {lower}"
                    if wall
                    else f"{upper} fully supported on {lower}",
                }
            )
            continue
        upper_top, face = faces(upper)
        if wall:
            # At the facade the visible sequence starts on the vertical wall.
            _, upper_top = faces(wall[0])
        lower_top, _ = faces(lower)
        samples, misses = [], []
        for x, top, foot in points:
            hits = camera.hits[:, x]
            sides = np.isin(hits, face)
            start = np.flatnonzero(np.isin(hits[:-1], upper_top) & sides[1:]) + 1
            end = np.flatnonzero(sides[:-1] & np.isin(hits[1:], lower_top)) + 1
            pair = [
                (int(y), int(z))
                for y in start
                for z in end
                if y < z and sides[y:z].all()
            ]
            y, z = pair[0] if len(pair) == 1 else (None, None)
            sample = [x, top, foot, y, z]
            samples.append(sample)
            if y is None or abs(y - top) > top_tol or abs(z - foot) > foot_tol:
                misses.append(sample)
        if misses:
            errors.append({"label": label, "pixels": len(misses), "samples": misses})
        measured.append(
            {
                "label": label,
                "owner": upper,
                "support": lower,
                "samples": samples,
                "topTolerance": top_tol,
                "footTolerance": foot_tol,
                **({"wall": wall[0]} if wall else {}),
            }
        )
    return errors, measured


def rafter_bears_on(rafter, support, high=False):
    """Check one underside endpoint in a finite support, including roof cuts."""
    if (
        rafter[0] != "beam"
        or support[0] not in ("beam", "panel", "box", "gable")
        or not rafter[8]
    ):
        return False
    _, axes = frame(rafter)
    sign = np.sign(axes[0, 1]) * (1 if high else -1)
    end = beam_end(rafter, sign, underside=True)
    origin, basis = frame(support)
    local = (end - origin) @ basis.T
    # A gable only occupies the triangle below its sloping edge.
    if support[0] == "gable":
        width, height = support[4:6]
        if local[0] * height + local[1] * width > EPS * np.hypot(width, height):
            return False
    return (
        retained(rafter, end, EPS)
        and retained(support, end, EPS)
        and np.all(np.abs(local) <= np.array(support[4:7]) / 2 + EPS)
    )


def rafter_ends(camera, view):
    """A roof seat alone can leave a rafter hanging short of its support."""
    objects = view["objects"]
    errors, measured = [], {}
    bearings = view.get("rafter_bearings", [])
    if not bearings:
        return errors, measured
    # Count each first-hit triangle once, then select only transverse end faces.
    counts = np.bincount(
        camera.hits[camera.hits >= 0], minlength=max(camera.ends.values(), default=0)
    )
    for key, upper, lower in bearings:
        if key in measured or len({key, upper, lower}) != 3:
            raise ValueError(f"Invalid rafter bearings for {key}")
        row = objects.get(key)
        measured[key] = {}
        if not row or row[0] != "beam" or not row[8]:
            errors.append({"label": f"{key} missing pitched rafter", "pixels": 1})
            continue
        centre, axes = frame(row)
        mesh = triangles(tuple(row))
        along = (mesh - centre) @ axes[0]
        stop = camera.ends[key]
        hits = counts[stop - len(mesh) : stop]
        for high, name in ((True, upper), (False, lower)):
            support = objects.get(name)
            bearing = bool(
                support
                and rafter_bears_on(row, support, high)
                and contact(tuple(row), tuple(support))[0]
            )
            sign = np.sign(axes[0, 1]) * (1 if high else -1)
            face = np.all(abs(along - sign * row[4] / 2) <= EPS, axis=1)
            plane = miter_cut(row, sign)
            if plane is not None:
                face |= np.all(abs(mesh @ plane[:3] + plane[3]) <= EPS, axis=1)
            exposed = int(hits[face].sum())
            side = "high" if high else "low"
            result = {"support": name, "bearing": bearing, "exposed": exposed}
            measured[key][side] = result
            if not bearing or exposed > PIXEL_ERROR:
                errors.append(
                    {"label": f"{key} {side} end", "pixels": max(exposed, 1), **result}
                )
    return errors, measured


def beam_joins(ids, view):
    """Require a direct visible transition within each photographed joint band."""
    keys = {k: n for n, k in enumerate(view["objects"], 1)}
    errors, measured = [], []
    for label, y, start, end, left, right, *mode in view.get("beam_joins", []):
        vertical = mode == ["inferred_seat"]
        if mode and not vertical and mode != ["inferred_contact"]:
            raise ValueError(f"Invalid beam joint mode for {label}")
        # A seat reads from the rafter down to the supporting timber.
        scan = ids.T if vertical else ids
        height, width = scan.shape
        if not 0 <= y < height or not 0 < start <= end < width or left == right:
            raise ValueError(f"Invalid beam joint {label}")
        transitions = (
            np.flatnonzero(
                (scan[y, start - 1 : end] == keys.get(left, -1))
                & (scan[y, start : end + 1] == keys.get(right, -1))
            )
            + start
        )
        # A projected overlap can hide a gap in depth. Apply this check only
        # to declared contacts. The pier, for example, only obscures the tie.
        objects = view["objects"]
        if mode and (
            left not in objects
            or right not in objects
            or not contact(tuple(objects[left]), tuple(objects[right]))[0]
            or (
                vertical
                and (
                    objects[right][0] != "beam"
                    or not rafter_bears_on(objects[left], objects[right])
                )
            )
        ):
            errors.append(
                {
                    "label": label,
                    "expected": [left, right],
                    "observed": "Missing rafter seat"
                    if vertical
                    else "Missing 3D contact",
                    "pixels": 1,
                }
            )
        elif len(transitions) != 1:
            errors.append(
                {
                    "label": label,
                    "expected": [left, right],
                    "observed": transitions.tolist(),
                    "pixels": 1,
                }
            )
        else:
            measured.append([label, y, start, end, left, right, int(transitions[0])])
    return errors, measured


def member_face(camera, key, axis, sign):
    """Only first hits on the named local face of the finished solid."""
    row = camera.objects[key]
    mesh = triangles(tuple(row))
    centre, axes = frame(row)
    distances = (mesh - centre) @ axes[axis]
    faces = np.flatnonzero(
        np.all(abs(distances - sign * row[4 + axis] / 2) < EPS, axis=1)
    )
    first = camera.ends[key] - len(mesh)
    return np.isin(camera.hits, first + faces)


def fascia_face(camera, key):
    return member_face(camera, key, 2, 1)


def face_edges(ids, view, camera=None):
    """Measure a visible transition and the uninterrupted run beyond it."""
    numbers = {key: i for i, key in enumerate(view["objects"], 1)}
    errors, measured = [], {}
    strips = {}
    for label, left, right, tolerance, points, *axis in view.get("face_edges", []):
        fascia = axis == ["fascia"]
        rafter = axis == ["rafter"]
        vertical = axis == ["y"] or fascia or rafter
        if rafter:
            if (
                camera is None
                or right is not None
                or left not in {k for k, _, _ in view.get("rafter_bearings", [])}
            ):
                raise ValueError(f"Invalid rafter trace {label}")
            # An end face, a different member or a silhouette cannot
            # substitute for the crease between side and underside.
            if left in numbers and view["objects"][left][0] == "beam":
                sides = member_face(camera, left, 2, 1) | member_face(
                    camera, left, 2, -1
                )
                underside = member_face(camera, left, 1, -1)
            else:
                sides = underside = np.zeros_like(ids, dtype=bool)
        if fascia:
            key = right or left
            if (
                camera is None
                or (left is None) == (right is None)
                or key not in {run[0] for run in view.get("eave_runs", [])}
            ):
                raise ValueError(f"Invalid fascia trace {label}")
            if key not in strips:
                strips[key] = (
                    fascia_face(camera, key)
                    if key in numbers
                    else np.zeros_like(ids, dtype=bool)
                )

        scan = ids.T if vertical else ids
        height, width = scan.shape
        # Source points always use image [x, y]. The measured coordinate
        # comes first in the packet, followed by the fixed row or column.
        if vertical:
            points = [(y, x) for x, y in points]
        if (
            (axis and not vertical)
            or label in measured
            or left == right
            or type(tolerance) is not int
            or tolerance < 0
            or len(points) < 2
            or len({y for x, y in points}) != len(points)
        ):
            raise ValueError(f"Invalid face edge {label}")
        samples = []
        for x, y in points:
            if (
                type(x) is not int
                or type(y) is not int
                or not (0 < x < width and 0 <= y < height)
            ):
                raise ValueError(f"Invalid face edge pixel for {label}")
            line = scan[y]
            if rafter:
                before, after = sides[:, y], underside[:, y]
            elif fascia:
                front = strips[key][:, y] & (line == numbers.get(key, -1))
                other = (line > 0) & ~front
                before, after = (other, front) if right else (front, other)
            else:
                after = line == numbers.get(right, -1)
                # A diagonal silhouette can cross several rafters and the roof.
                # Require a visible surface on the other side, never empty space.
                before = (
                    (line > 0) & ~after
                    if left is None
                    else line == numbers.get(left, -1)
                )
            edges = np.flatnonzero(before[:-1] & after[1:]) + 1
            if fascia and np.count_nonzero(~front[:-1] & front[1:]) != 1:
                edges = np.array([], dtype=int)
            hits = edges[abs(edges - x) <= tolerance]
            actual = last = None
            if len(hits) == 1:
                actual = int(hits[0])
                if fascia and left:
                    after &= line == line[actual]
                stop = np.flatnonzero(~after[actual:])
                last = actual + int(stop[0]) - 1 if len(stop) else width - 1
            else:
                errors.append(
                    {
                        "label": f"{label} at column {y}"
                        if vertical
                        else f"{label} at row {y}",
                        "pixels": 1,
                        "expected": x,
                        "observed": edges.tolist(),
                    }
                )
            samples.append([x, y, actual, last])
        measured[label] = {
            **({"axis": "y"} if vertical else {}),
            **({"edge": "rafter"} if rafter else {}),
            "owners": [k for k in (left, right) if k is not None],
            "tolerance": tolerance,
            "samples": samples,
        }
    return errors, measured


def beam_faces(ids, view):
    """Check the whole photographed band, even between measured edge points."""
    errors, measured = [], {}
    height, width = ids.shape
    beams = {
        k: i for i, (k, r) in enumerate(view["objects"].items(), 1) if r[0] == "beam"
    }
    for label, owners, columns in view.get("beam_faces", []):
        if (
            label in measured
            or not owners
            or len(set(owners)) != len(owners)
            or len(columns) < 2
            or any(len(c) != 3 or any(type(x) is not int for x in c) for c in columns)
        ):
            raise ValueError(f"Invalid beam face {label}")
        xs, top, base = np.array(columns).T
        if (
            xs[0] < 0
            or xs[-1] >= width
            or np.any(np.diff(xs) <= 0)
            or top.min() < 0
            or base.max() >= height
            or np.any(top > base)
        ):
            raise ValueError(f"Invalid beam face {label}")
        x = np.arange(xs[0], xs[-1] + 1)
        y = np.arange(top.min(), base.max() + 1)[:, None]
        inside = (y >= np.interp(x, xs, top)) & (y <= np.interp(x, xs, base))
        hits = ids[y, x]
        wrong = inside & ~np.isin(hits, [beams[k] for k in owners if k in beams])
        count = int(wrong.sum())
        measured[label] = {
            "owners": owners,
            "columns": columns,
            "pixels": int(inside.sum()),
            "wrong": count,
        }
        if count:
            iy, ix = np.argwhere(wrong)[0]
            owner = int(hits[iy, ix])
            errors.append(
                {
                    "label": label,
                    "pixels": count,
                    "first": [int(x[ix]), int(y[iy, 0])],
                    "expected": owners,
                    "observed": list(view["objects"])[owner - 1] if owner else "empty",
                }
            )
    return errors, measured


def beam_traces(ids, view):
    """Follow the exposed edge of one timber or the top of a wall."""
    numbers = {key: n for n, key in enumerate(view["objects"], 1)}
    errors, measured = [], {}
    for key, tolerance, points, *axis in view.get("beam_traces", []):
        horizontal = axis == ["x"]
        upper = axis == ["top"]
        scan = ids.T if horizontal else ids
        height, width = scan.shape
        if (
            key in measured
            or (axis and not horizontal and not upper)
            or type(tolerance) is not int
            or tolerance < 0
            or len(points) < 2
            or len({y if horizontal else x for x, y in points}) != len(points)
        ):
            raise ValueError(f"Invalid beam trace for {key}")
        kind = view["objects"][key][0] if key in numbers else None
        eligible = kind == "beam" or (upper and kind == "panel")
        owner = numbers[key] if eligible else -1
        samples = []
        for x, y in points:
            fixed, expected = (y, x) if horizontal else (x, y)
            if (
                type(x) is not int
                or type(y) is not int
                or not (
                    0 <= fixed < width
                    and int(upper) <= expected < height - 1 + int(upper)
                )
            ):
                raise ValueError(f"Invalid beam trace pixel for {key}")
            mask = scan[:, fixed] == owner
            ends = (
                np.flatnonzero(~mask[:-1] & mask[1:]) + 1
                if upper
                else np.flatnonzero(mask[:-1] & ~mask[1:])
            )
            hits = ends[np.abs(ends - expected) <= tolerance]
            actual = int(hits[0]) if len(hits) == 1 else None
            samples.append([fixed, expected, actual])
            if actual is None:
                errors.append(
                    {
                        "label": f"{key} edge at ({x}, {y})",
                        "expected": key,
                        "observed": ends.tolist(),
                        "pixels": 1,
                    }
                )
        measured[key] = {"tolerance": tolerance, "samples": samples}
        if horizontal:
            measured[key]["axis"] = "x"
        if upper:
            measured[key]["edge"] = "top"
    return errors, measured


def beam_profile(ids, view, bearings):
    """Match distinct visible lower beam edges at measured photo columns."""
    probes = view.get("beam_edges", [])
    if not probes:
        return [], []
    measured = []
    keys = list(view["objects"])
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
            distance = np.abs(ends - y)
            candidates = ends[distance <= tolerance]
            # A sampled edge may fall one row past the survey band. Only
            # consider a unique first hit with both physical ends verified.
            if not candidates.size:
                nearby = ends[distance == tolerance + PIXEL_ERROR]
                if nearby.size == 1:
                    owner = keys[column[nearby[0]] - 1]
                    pair = bearings.get(owner)
                    if pair and all(
                        end["bearing"] and end["exposed"] <= PIXEL_ERROR
                        for end in pair.values()
                    ):
                        candidates = nearby
            if len(candidates) == 1 and column[candidates[0]] not in seen:
                end = int(candidates[0])
                beam = int(column[end])
                measured.append([x, y, end, keys[beam - 1]])
                seen.add(beam)
            else:
                issues.append(
                    {
                        "label": f"Beam edge at ({x}, {y})",
                        "expected": "one distinct beam end",
                        "observed": candidates.tolist(),
                        "pixels": 1,
                    }
                )
    return issues, measured


# Match the depth along the optical axis used by studio/geometry-first/renderer.js.
NEAR = 0.025


def near_corners(pose, shape):
    """World corners of the renderer's near plane, including lens shift."""
    h, w = shape[:2]
    return pose[:3] + NEAR * rays(pose, shape, [[0, 0], [w, 0], [w, h], [0, h]])


def clipped_pieces(view):
    """Find solids intersecting the volume between the lens and near plane."""
    pose = view["pose"]
    corners = near_corners(pose, photo(view["photo"]).shape)
    pyramid = np.vstack([pose[:3], corners])
    lower, upper = pyramid.min(axis=0), pyramid.max(axis=0)
    sides = corners - pose[:3]
    normals = np.vstack(
        [rotation(pose)[:, 2], np.cross(sides, np.roll(sides, 1, axis=0))]
    )
    edges = np.vstack([sides, np.diff(corners[:3], axis=0)])
    blocked = []
    for key, row in view.get("objects", {}).items():
        if row[0] not in ("beam", "box", "panel", "roof", "gable"):
            continue
        vertices, faces, directions = solid(tuple(row))
        if np.any(vertices.max(axis=0) <= lower) or np.any(
            vertices.min(axis=0) >= upper
        ):
            continue
        _, gaps = separating_axes(pyramid, normals, edges, vertices, faces, directions)
        if gaps.max() < -EPS:
            blocked.append(key)
    return blocked


def camera_errors(view):
    """Check lens clearance and whether one upright edge meets every band."""
    issues = {}
    if "photo" in view and view.get("objects") and (blocked := clipped_pieces(view)):
        issues["Lens clearance"] = "Near plane cuts through " + ", ".join(blocked)
    traces = [t for t in view.get("shared_traces", []) if t["kind"] == "corner"]
    if not traces:
        return issues
    h, w = photo(view["photo"]).shape[:2]
    pose = view["pose"]
    f = focal(pose, h)
    cx, cy = principal_point(pose, (h, w))
    # Homogeneous vanishing point of world +Y relative to the optical centre.
    # Keeping vz avoids a division by zero for a level camera.
    vx, vy, vz = rotation(pose)[1] * [f, -f, -1]
    for trace in traces:
        name = trace["label"]
        samples = trace["samples"]
        if not samples or any(
            not (0 <= x < w and type(y) is int and 0 <= y < h and 0 <= tol < w)
            for x, y, tol in samples
        ):
            raise ValueError(f"Invalid sample in {name}")
        if len(samples) < 2:
            continue
        # Project each band onto the first measured row. Only a common
        # intersection admits one vertical edge through every band.
        ref = samples[0][1] - cy
        lower, upper = -np.inf, np.inf
        sampled_lo, sampled_hi = lower, upper
        for x, y, tol in samples:
            row = y - cy
            denom = vy - row * vz
            if denom * (vy - ref * vz) <= 0:
                issues[name] = (
                    "Measured edge reaches or crosses the vertical vanishing point"
                )
                break
            scale = (vy - ref * vz) / denom
            centre = (x - cx) * scale + vx * (ref - row) / denom
            sampled_lo = max(sampled_lo, centre - (tol + PIXEL_ERROR) * scale)
            sampled_hi = min(sampled_hi, centre + (tol + PIXEL_ERROR) * scale)
            if centre - tol * scale > lower:
                lower, low_row = centre - tol * scale, y
            if centre + tol * scale < upper:
                upper, high_row = centre + tol * scale, y
        else:
            if sampled_lo > sampled_hi + 1e-7:
                issues[name] = (
                    f"Rows {min(low_row, high_row)} and {max(low_row, high_row)} "
                    f"require incompatible verticals. The allowed bands miss by "
                    f"{lower - upper:.2f} px at row {samples[0][1]}."
                )
    return issues


def trace_projection(pose, shape, trace, y):
    """Intersect a 3D survey line with the plane of a photographed scanline."""
    x, z = trace["xz"]
    strip = trace["kind"] == "strip"
    start = np.array([x, trace.get("top", 0), z])
    direction = np.array([0, 0, 1] if strip else [0, 1, 0])
    left, right = rays(pose, shape, [[0, y], [shape[1], y]])
    point = intersect(start, direction, pose[:3], np.cross(left, right))
    if point is None or (strip and point[2] > trace["end_z"]):
        return None
    if (point - pose[:3]) @ rotation(pose)[:, 2] >= 0:
        return None
    return float(project(pose, shape, point)[0]), point[1]


def wall_ends(g, pose):
    """Vertical ends of the face nearest this camera, independent of yaw reversal."""
    kind, x, y, z, width, height, depth, yaw, roll = g[:9]
    if kind != "panel" or yaw % 90 or roll:
        return {}
    if yaw % 180:
        width, depth = depth, width
    along = 0 if width >= depth else 2
    normal = 2 - along
    centre = np.array([x, y, z], dtype=float)
    size = [width, height, depth]
    centre[normal] += np.sign(pose[normal] - centre[normal]) * size[normal] / 2
    ends = {}
    for sign in (-1, 1):
        foot = centre.copy()
        foot[along] += sign * size[along] / 2
        ends[along, sign] = np.array([foot, foot + [0, height, 0]])
    return ends


def projected_gap(pose, shape, a, b):
    """Compare the same two scanlines within both projected heights."""
    h, w = shape[:2]
    points = np.vstack([a, b])
    if np.any((points - pose[:3]) @ rotation(pose)[:, 2] >= 0):
        return None
    lines = project(pose, shape, points).reshape(2, 2, 2)
    start = max(0, lines[:, :, 1].min(axis=1).max())
    stop = min(h - 1, lines[:, :, 1].max(axis=1).min())
    if stop <= start:
        return None
    clipped = []
    for (x, y), (u, v) in lines:
        xs = x + (u - x) * (np.array([start, stop]) - y) / (v - y)
        if np.any((xs < 0) | (xs >= w)):
            return None
        clipped.append(np.column_stack([xs, [start, stop]]))
    delta = abs(clipped[0][:, 0].mean() - clipped[1][:, 0].mean())
    return float(delta), np.round(clipped, 1).tolist()


def compared_beam_ends(view, views, conflicts, shape):
    """Compare the lower midpoint of each end, allowing reversed stock."""
    pose = view["pose"]
    for key, identity in view.get("shared_members", {}).items():
        if key not in conflicts or not identity.startswith("survey/"):
            continue
        row = view["objects"][key]
        for ref, other in views.items():
            if (
                ref == view["photo"]
                or other.get("shared_members", {}).get(key) != identity
            ):
                continue
            peer = other["objects"][key]
            if same_finished_member(row, peer):
                continue
            sense = 1 if frame(row)[1][0] @ frame(peer)[1][0] >= 0 else -1
            for sign in (-1, 1):
                a = beam_end(row, sign, underside=True)
                b = beam_end(peer, sign * sense, underside=True)
                if np.linalg.norm(a - b) <= EPS:
                    continue
                pts = np.array([a, b])
                if np.any((pts - pose[:3]) @ rotation(pose)[:, 2] >= 0):
                    continue
                uv = project(pose, shape, pts)
                if np.any(uv < 0) or np.any(uv >= shape[1::-1]):
                    continue
                yield {
                    "key": key,
                    "photo": ref,
                    "beamEnd": a.round(3).tolist(),
                    "millimetres": round(float(np.linalg.norm(a - b)) * 1000, 1),
                    "pixels": round(float(np.linalg.norm(uv[0] - uv[1])), 1),
                    "lines": np.round(
                        uv[:, None, :] + np.array([[0, -5], [0, 5]]), 1
                    ).tolist(),
                }


def conflicting_edges(view, views, conflicts):
    """Project disputed ends into this view, including concealed edges."""
    pose = view["pose"]
    shape = photo(view["photo"]).shape
    guides = list(compared_beam_ends(view, views, conflicts, shape))
    for pair, point in miter_points(view).items():
        if not any(key in conflicts for key in pair):
            continue
        for ref, other in views.items():
            peer = miter_points(other).get(pair)
            if peer is None or np.linalg.norm(point - peer) <= EPS:
                continue
            pts = np.array([point, peer])
            if np.any((pts - pose[:3]) @ rotation(pose)[:, 2] >= 0):
                continue
            xy = project(pose, shape, pts)
            if np.any(xy < 0) or np.any(xy >= shape[1::-1]):
                continue
            guides.append(
                {
                    "key": pair[0],
                    "photo": ref,
                    "joint": True,
                    "millimetres": round(float(np.linalg.norm(point - peer) * 1000), 1),
                    "pixels": round(float(np.linalg.norm(xy[0] - xy[1])), 1),
                    "lines": np.round(
                        xy[:, None, :] + np.array([[-5, 0], [5, 0]]), 1
                    ).tolist(),
                }
            )
    for key in conflicts:
        own = wall_ends(view["objects"][key], pose)
        if not own:
            continue
        for ref, other in views.items():
            if key not in other["objects"] or other is view:
                continue
            peer = wall_ends(other["objects"][key], pose)
            candidates = []
            for side in sorted(own.keys() & peer.keys()):
                axis, _ = side
                a, b = own[side], peer[side]
                # A split inside the wall does not correspond to a common end.
                if (
                    abs(a[0, axis] - b[0, axis]) > 1e-6
                    or abs(a[0, 2 - axis] - b[0, 2 - axis]) < 1e-6
                ):
                    continue
                if gap := projected_gap(pose, shape, a, b):
                    candidates.append(gap)
            if candidates:
                delta, lines = max(candidates)
                guides.append(
                    {
                        "key": key,
                        "photo": ref,
                        "pixels": round(delta, 1),
                        "lines": lines,
                    }
                )
    return guides


def shared_profiles(ids, view):
    """Check a common 3D edge and the actual visible object at each photo sample."""
    issues, results = [], []
    height, width = ids.shape
    for trace in view.get("shared_traces", []):
        name = trace["label"]
        if trace["kind"] not in ("corner", "strip") or not trace["samples"]:
            raise ValueError(f"Invalid survey trace {name}")
        x, z = trace["xz"]
        strip = trace["kind"] == "strip"
        eligible = {}
        for n, (kind, cx, base, cz, w, h, d, yaw, roll, *_) in enumerate(
            view["objects"].values(), 1
        ):
            if kind not in ("panel", "box") or yaw % 90 or roll:
                continue
            if yaw % 180:
                w, d = d, w
            # The same physical line can be built from different panel splits.
            if strip:
                error = max(
                    abs(cx - x),
                    abs(base + h - trace["top"]),
                    abs(w - trace["width"]),
                    abs(cz - d / 2 - z),
                    abs(cz + d / 2 - trace["end_z"]),
                )
            else:
                error = max(abs(abs(cx - x) - w / 2), abs(abs(cz - z) - d / 2))
            if error < 1e-6:
                eligible[n] = (base, base + h)
        samples, misses = [], []
        for expected, y, tol in trace["samples"]:
            if not (
                0 <= expected < width
                and type(y) is int
                and 0 <= y < height
                and 0 <= tol < width
            ):
                raise ValueError(f"Invalid sample in {name}")
            u, level = trace_projection(view["pose"], ids.shape, trace, y) or (
                None,
                None,
            )
            seen = False
            if u is not None and 0 <= u < width:
                column = round(u)
                seen = any(
                    n in eligible
                    and eligible[n][0] - 1e-7 <= level <= eligible[n][1] + 1e-7
                    for n in ids[y, max(0, column - 1) : column + 1]
                )
            sample = [expected, y, tol, round(u, 2) if u is not None else None, seen]
            if not seen or abs(u - expected) > tol + PIXEL_ERROR + 1e-7:
                misses.append(sample)
            samples.append(sample)
        if misses:
            issues.append({"label": name, "pixels": len(misses), "samples": misses})
        results.append(trace | {"samples": samples})
    return issues, results


def render_shell(view):
    shape = photo(view["photo"]).shape[:2]
    camera = Camera(view["pose"], shape, shape)
    ids = camera.render(view["objects"])
    empty = ids == 0
    missing = holes(camera, empty, view.get("exterior", False))
    return camera, ids, missing


def significant_gaps(mask):
    """One native pixel is a sampling ambiguity. Keep cracks and repeated misses."""
    if np.count_nonzero(mask) <= PIXEL_ERROR:
        return np.zeros_like(mask)
    return mask


def hidden_gaps(camera, view):
    """Check indoor coverage from nearby heights without changing the survey."""
    if view.get("exterior"):
        return []
    # Keep the original native rays and first hits intact for profile checks.
    probe = copy(camera)
    probe.origins = camera.origins.copy()
    gaps = []
    for dy in (-0.12, 0.12):
        probe.origins[:, 1] = camera.origins[:, 1] + dy
        missing = significant_gaps(probe.render(view["objects"]) == 0)
        if missing.any():
            _, _, stats, _ = cv.connectedComponentsWithStats(missing.astype("uint8"))
            gaps.append(
                {
                    "offsetY": dy,
                    "pixels": int(missing.sum()),
                    "regions": stats[1:].tolist(),
                }
            )
    return gaps


def tapered_eave_errors(objects, strip, panels):
    """Check the entire finished joint, including the concealed underside."""
    eave = objects[strip]
    issues = []
    try:
        axis, intervals = eave_span([objects[k] for k in panels])
        # Both faces must span exactly the same end planes. A contact
        # somewhere along the joint does not prove this.
        for key, interval in zip(panels, intervals, strict=True):
            if not eave_joint(objects[key], eave, axis, interval, EPS):
                issues.append(
                    {
                        "pixels": 1,
                        "label": f"Incomplete eave contact {strip} with {key}",
                    }
                )
        for side in (-0.5, 0.5):
            ends = section(eave, side * eave[5]) @ axis
            end = ends.min()
            for start, stop in sorted(intervals):
                if abs(start - end) > EPS:
                    raise ValueError("Inconsistent panel spans")
                end = stop
            if abs(end - ends.max()) > EPS:
                raise ValueError("Unequal eave and panel spans")
    except ValueError:
        issues.append({"pixels": 1, "label": f"Incomplete run along {strip}"})
    return issues


def eave_errors(view):
    """Require the full low edge of each slab to meet the same fascia."""
    issues = []
    for strip, *panels in view.get("eave_runs", []):
        if not panels or len({strip, *panels}) != 1 + len(panels):
            raise ValueError(f"Invalid eave run {strip}")
        objects = view["objects"]
        eave = objects.get(strip)
        if not eave or eave[0] != "roof":
            issues.append({"pixels": 1, "label": f"Missing eave {strip}"})
            continue
        tapered = {
            a
            for a, b, *mode in view.get("roof_hips", [])
            if b == strip and mode == ["eave"]
        }
        if tapered:
            if tapered != set(panels) or any(
                key not in objects or objects[key][0] != "roof" for key in panels
            ):
                issues.append({"pixels": 1, "label": f"Incomplete run along {strip}"})
            else:
                issues.extend(tapered_eave_errors(objects, strip, panels))
            continue
        origin, axes = frame(eave)
        spans = []
        for key in panels:
            roof = objects.get(key)
            if not roof or roof[0] != "roof":
                issues.append({"pixels": 1, "label": f"Missing roof {key} at {strip}"})
                continue
            centre, basis = frame(roof)
            # Check both skins and both ends after trimming. Convexity
            # then guarantees contact over the entire rectangular face.
            points = (
                centre
                + np.array([[-1, y, z] for y in (-1, 1) for z in (-1, 1)])
                * roof[4:7]
                @ basis
                / 2
            )
            x, y, z = ((points - origin) @ axes.T).T
            if (
                not np.allclose(axes, basis, rtol=0, atol=EPS)
                or max(abs(x - eave[4] / 2)) > EPS
                or min(y) < -eave[5] / 2 - EPS
                or abs(max(y) - eave[5] / 2) > EPS
                or max(abs(z)) > eave[6] / 2 + EPS
                or not retained(eave, points, EPS)
                or not retained(roof, points, EPS)
            ):
                issues.append(
                    {
                        "pixels": 1,
                        "label": f"Incomplete eave contact {strip} with {key}",
                    }
                )
            spans.append((min(z), max(z)))
        end = -eave[6] / 2
        for start, stop in sorted(spans):
            if abs(start - end) > EPS:
                break
            end = stop
        if abs(end - eave[6] / 2) > EPS:
            issues.append({"pixels": 1, "label": f"Incomplete run along {strip}"})
    return issues


def inspect_shell(view):
    camera, ids, missing = render_shell(view)
    raw = int(missing.sum())
    missing = significant_gaps(missing)
    _, _, stats, _ = cv.connectedComponentsWithStats(missing.astype("uint8"))
    floor_errors, landings = floor_edges(camera, view)
    end_errors, bearings = rafter_ends(camera, view)
    beam_errors, measured = beam_profile(ids, view, bearings)
    join_errors, joins = beam_joins(ids, view)
    boundary_errors, boundaries = face_edges(ids, view, camera)
    face_errors, faces = beam_faces(ids, view)
    owner_errors, measured_edges = beam_traces(ids, view)
    trace_errors, traces = shared_profiles(ids, view)
    survey_errors = camera_errors(view)
    _, detached = connections(view["objects"])
    return {
        **({"cameraErrors": survey_errors} if survey_errors else {}),
        **({"detached": detached} if detached else {}),
        "pixels": int(missing.sum()),
        "skyPixels": int(np.count_nonzero(ids == 0) - raw),
        **({"isolatedPixels": raw} if raw and not missing.any() else {}),
        "total": int(ids.size),
        "walls": len(view.get("wall_runs", [])),
        "regions": stats[1:].tolist(),
        "profileErrors": wall_profile(camera, view, ids)
        + eave_errors(view)
        + bearing_errors(view)
        + beam_errors
        + boundary_errors
        + face_errors
        + owner_errors
        + floor_errors
        + end_errors
        + join_errors
        + trace_errors,
        **({"floorEdges": landings} if landings else {}),
        **({"rafterEnds": bearings} if bearings else {}),
        **({"beamJoins": joins} if joins else {}),
        **({"faceEdges": boundaries} if boundaries else {}),
        **({"beamFaces": faces} if faces else {}),
        **({"beamTraces": measured_edges} if measured_edges else {}),
        "sharedTraces": traces,
        "measuredBeams": measured,
        "wallGaps": wall_gaps(view["objects"], view.get("wall_runs", []))
        + hidden_gaps(camera, view),
    }
