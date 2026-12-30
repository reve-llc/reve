"""Finite hip joints shared by numeric contact tests and the two renderers."""

from functools import lru_cache
from itertools import combinations

import numpy as np
from scipy.spatial.transform import Rotation

TOL = 1e-8


def frame(row):
    _, x, base, z, _, h, _, yaw, pitch = row[:9]
    axes = Rotation.from_euler("YZ", [yaw, pitch], degrees=True).as_matrix().T
    return np.array([x, base + h / 2, z]), axes


def depth_plane(row):
    """Signed distance from the centre plane, measured in slab thicknesses."""
    centre, axes = frame(row)
    up = axes[1]
    if row[0] != "roof" or up[1] <= TOL:
        raise ValueError("Hip requires two upward facing roof slopes")
    return np.r_[up, -up @ centre] / row[5]


def hip_plane(a, b):
    # Equal fractional depth joins both undersides (-1/2) and both top
    # faces (+1/2), even if the slopes and thicknesses are different.
    plane = depth_plane(b) - depth_plane(a)
    if np.linalg.norm(np.cross(frame(a)[1][1], frame(b)[1][1])) < TOL:
        raise ValueError("Parallel roof slopes cannot form a hip")
    return plane / np.linalg.norm(plane[:3])


def full_depth_joint(a, b):
    """Require a common segment at both the underside and the top of a joint."""
    plane = hip_plane(a, b)
    direction = np.cross(frame(a)[1][1], frame(b)[1][1])
    direction /= np.linalg.norm(direction)
    for level in (-0.5, 0.5):
        starts, ends = [], []
        for slab in (a, b):
            polygon = section(slab, level * slab[5])
            on_joint = np.abs(polygon @ plane[:3] + plane[3]) <= TOL
            points = polygon[on_joint] @ direction
            if len(points) < 2:
                return False
            starts.append(points.min())
            ends.append(points.max())
        if min(ends) - max(starts) <= TOL:
            return False
    return True


def eave_span(panels):
    """Measure a run along the depth axis of the adjoining roof panels."""
    axis = frame(panels[0])[1][2]
    intervals = []
    for panel in panels:
        centre, axes = frame(panel)
        if not np.allclose(axis, axes[2], rtol=0, atol=TOL):
            raise ValueError("Inconsistent panel direction at eave")
        mid = centre @ axis
        intervals.append((mid - panel[6] / 2, mid + panel[6] / 2))
    return axis, intervals


def eave_joint(panel, strip, axis, interval, tolerance):
    """The finished seam must reach both ends on both skins of the panel."""
    plane = hip_plane(panel, strip)
    if not np.any(np.all(abs(cuts(strip) - plane) < TOL, axis=1)) or not np.any(
        np.all(abs(cuts(panel) + plane) < TOL, axis=1)
    ):
        return False
    for side in (-0.5, 0.5):
        for slab in (panel, strip):
            face = section(slab, side * slab[5])
            shared = face[abs(face @ plane[:3] + plane[3]) <= tolerance]
            if len(shared) < 2:
                return False
            positions = shared @ axis
            lo, hi = positions.min(), positions.max()
            if lo > interval[0] + tolerance or hi < interval[1] - tolerance:
                return False
    return True


def wall_plane(wall, axis, side, face="inner"):
    """Stop a roof against a partition or carry it to the outside of a wall."""
    kind, x, _, z, w, _, d, yaw, roll = wall
    if (
        face not in ("inner", "outer")
        or kind != "panel"
        or yaw % 90
        or roll
        or axis not in ("x", "z")
        or side not in (-1, 1)
    ):
        raise ValueError("Invalid roof stop")
    if yaw % 180:
        w, d = d, w
    if face == "outer":
        w, d = -w, -d
    if axis == "x":
        return [side, 0, 0, w / 2 - side * x]
    return [0, 0, side, d / 2 - side * z]


def underside_plane(roof):
    """Keep material up to the inner face of a roof, with distances in metres."""
    if roof[0] == "beam":
        centre, axes = frame(roof)
        up = axes[1]
        if up[1] <= TOL:
            raise ValueError("Expected an upward facing beam")
        return np.r_[up, roof[5] / 2 - up @ centre]
    plane = depth_plane(roof)
    plane[3] += 0.5
    return plane * roof[5]


def topside_plane(roof):
    """Keep the material of a cap above the outer roof face."""
    plane = -depth_plane(roof)
    plane[3] += 0.5
    return plane * roof[5]


def cuts(row):
    return np.asarray(row[9:], dtype=float).reshape(-1, 4)


def miter_plane(a, b):
    """Bisect a turn in plan or join opposite rising rafters at a plumb ridge."""
    origins, frames = zip(frame(a), frame(b), strict=True)
    u, w = (axes[0, [0, 2]] for axes in frames)
    system = np.column_stack((u, -w))
    offset = origins[1] - origins[0]
    if abs(np.linalg.det(system)) < TOL:
        # Opposite rafters share a line in plan. Solve in elevation instead,
        # then use the full 3D check below to reject laterally offset runs.
        basis = [0 if abs(u[0]) > abs(u[1]) else 2, 1]
        system = np.column_stack((frames[0][0, basis], -frames[1][0, basis]))
        if abs(np.linalg.det(system)) < TOL:
            raise ValueError("Parallel beams cannot form a miter")
        distances = np.linalg.solve(system, offset[basis])
        if (
            any(
                d * axes[0, 1] <= TOL for d, axes in zip(distances, frames, strict=True)
            )
            or (u * distances[0]) @ (w * distances[1]) >= 0
        ):
            raise ValueError("Ridge requires two opposing rising rafters")
    else:
        distances = np.linalg.solve(system, offset[[0, 2]])
    tips = [
        c + d * axes[0] for c, d, axes in zip(origins, distances, frames, strict=True)
    ]
    if (
        np.linalg.norm(tips[0] - tips[1]) > 1e-6
        or abs(a[6] - b[6]) > 1e-6
        or abs(a[5] / np.linalg.norm(u) - b[5] / np.linalg.norm(w)) > 1e-6
    ):
        raise ValueError("Miter requires matching centres, widths and vertical depths")
    if min(abs(distances)) < TOL:
        raise ValueError("Invalid miter at beam centre")
    toward_a = np.sign(distances[0]) * u / np.linalg.norm(u)
    toward_b = np.sign(distances[1]) * w / np.linalg.norm(w)
    normal = toward_a - toward_b
    normal /= np.linalg.norm(normal)
    plane = np.array([normal[0], 0.0, normal[1], -normal @ tips[0][[0, 2]]])
    # All four corners of the stock end must project beyond the shared face.
    for row, axes, distance in zip((a, b), frames, distances, strict=True):
        along, up, across = abs(axes @ plane[:3])
        overrun = (row[4] / 2 - abs(distance)) * along
        if overrun <= (row[5] * up + row[6] * across) / 2 + TOL:
            raise ValueError("Incomplete beam miter")
    return plane


def wall_bearing(row, plane, wall):
    """All corners of a plumb cut must land on the finite, trimmed wall."""
    if wall[0] != "panel" or wall[7] % 90 or wall[8]:
        return False
    axis = "x" if wall[7] % 180 else "z"
    side = np.sign(plane[0 if axis == "x" else 2])
    if not side or not np.allclose(
        wall_plane(wall[:9], axis, side), plane, rtol=0, atol=TOL
    ):
        return False
    try:
        points = clipped_solid(tuple(row))[0]
    except ValueError:
        return False
    # A partial slice can touch the wall yet leave part of the original
    # square end exposed. The plumb cut must replace the full end.
    origin, basis = frame(row)
    side = np.sign(basis[0] @ plane[:3])
    if np.any((points - origin) @ basis[0] * side >= row[4] / 2 - TOL):
        return False
    face = points[abs(points @ plane[:3] + plane[3]) < TOL]
    centre, axes = frame(wall)
    return (
        len(face) >= 3
        and retained(wall, face)
        and bool(np.all(abs((face - centre) @ axes.T) <= np.array(wall[4:7]) / 2 + TOL))
    )


def matching_miter(row, beams):
    """A second plumb cut at a wall does not belong to the miter."""
    return any(
        miter_mate(row, plane, beams) for plane in cuts(row) if abs(plane[1]) < TOL
    )


def miter_mate(row, plane, beams):
    """Check the specific cut, independent of the other end and roof seats."""
    for other in beams:
        if other[0] != "beam" or not np.any(
            np.all(abs(cuts(other) + plane) <= TOL, axis=1)
        ):
            continue
        try:
            expected = miter_plane(row, other)
        except ValueError:
            continue
        if not np.allclose(expected, plane, atol=TOL, rtol=0):
            continue
        # Identical stock can be cut back to different heights. Compare
        # the finished centres on the seam, even when both seats are valid.
        a = np.sign(frame(row)[1][0] @ plane[:3])
        b = -np.sign(frame(other)[1][0] @ plane[:3])
        if np.linalg.norm(beam_end(row, a) - beam_end(other, b)) <= 1e-6:
            return True
    return False


def miter_cut(row, sign):
    """Return the vertical cut at a miter or wall, independent of roof seats."""
    if row[0] == "beam" and len(row) > 9:
        for plane in cuts(row):
            if abs(plane[1]) < TOL and sign * frame(row)[1][0] @ plane[:3] > TOL:
                return plane
    return None


def beam_end(row, sign, *, underside=False):
    """Centre of the finished end or midpoint of its lower edge."""
    centre, axes = frame(row)
    point = centre - axes[1] * row[5] / 2
    up = axes[1].copy()
    plane = miter_cut(row, sign)
    if plane is None:
        point += sign * axes[0] * row[4] / 2
    else:
        along = axes[0] / (axes[0] @ plane[:3])
        point -= along * (point @ plane[:3] + plane[3])
        up -= along * (up @ plane[:3])
    # Either end of this interval can be trimmed. A cap bears from
    # above, whereas a rafter terminates against the underside.
    low, high = 0.0, row[5]
    for cut in cuts(row):
        rate = up @ cut[:3]
        if rate > TOL:
            high = min(high, -(point @ cut[:3] + cut[3]) / rate)
        elif rate < -TOL:
            low = max(low, -(point @ cut[:3] + cut[3]) / rate)
    return point + up * (low if underside else (low + high) / 2)


def retained(row, points, tolerance=TOL):
    """Whether all queried world points remain after the finite cuts."""
    if len(row) == 9:
        return True
    planes = cuts(row)
    return bool(
        np.all(np.asarray(points) @ planes[:, :3].T + planes[:, 3] <= tolerance)
    )


def clip(points, plane):
    """Clip an ordered convex polygon to one retained half-space."""
    output = []
    for p, q in zip(points, points[1:] + points[:1], strict=True):
        a = plane[:3] @ p + plane[3]
        b = plane[:3] @ q + plane[3]
        if a <= TOL:
            output.append(p)
        if (a < -TOL and b > TOL) or (a > TOL and b < -TOL):
            output.append(p + a / (a - b) * (q - p))
    return output


def section(row, height=0.0):
    """Ordered plan polygon at a chosen local height inside the cut slab."""
    centre, axes = frame(row)
    points = [
        centre + height * axes[1] + u * row[4] * axes[0] / 2 + v * row[6] * axes[2] / 2
        for u, v in ((-1, -1), (1, -1), (1, 1), (-1, 1))
    ]
    for plane in cuts(row):
        points = clip(points, plane)
    if len(points) < 3:
        raise ValueError("Hip cut removes roof section")
    return np.array(points)


@lru_cache(maxsize=1024)
def clipped_solid(row):
    """Intersect half-spaces and triangulate the closed convex polyhedron."""
    centre, axes = frame(row)
    normals = np.vstack((axes, -axes))
    limits = normals @ centre + np.tile(row[4:7], 2) / 2
    planes = cuts(row)
    normals = np.vstack((normals, planes[:, :3]))
    limits = np.r_[limits, -planes[:, 3]]
    # Each corner lies at the intersection of at least three independent faces.
    indices = np.array(list(combinations(range(len(normals)), 3)))
    indices = indices[np.abs(np.linalg.det(normals[indices])) > 1e-10]
    points = np.linalg.solve(normals[indices], limits[indices, None])[:, :, 0]
    points = points[(points @ normals.T <= limits + TOL).all(axis=1)]
    _, ids = np.unique(points.round(9), axis=0, return_index=True)
    points = points[ids]
    if len(points) < 4 or np.linalg.matrix_rank(points - points[0], tol=TOL) < 3:
        raise ValueError("Hip cut removes roof")
    mesh, faces, edges = [], [], []
    for normal, limit in zip(normals, limits, strict=True):
        face = points[np.abs(points @ normal - limit) <= TOL]
        if len(face) < 3:
            continue
        relative = face - face.mean(0)
        u = relative[0]
        v = np.cross(normal, u)
        face = face[np.argsort(np.arctan2(relative @ v, relative @ u))]
        faces.append(normal)
        edges.extend(np.roll(face, -1, axis=0) - face)
        mesh.extend([face[0], face[j - 1], face[j]] for j in range(2, len(face)))
    if len(mesh) != 2 * len(points) - 4:
        raise ValueError("Open or degenerate roof cut")
    return points, np.array(faces), np.array(edges), np.array(mesh)


def seated_face(row, roof, tolerance=1e-6, *, above=False):
    """Verify one complete bearing face, including corners on a shared hip."""
    if roof[0] == "beam" and (row[0] != "panel" or frame(roof)[1][1, 1] <= TOL):
        return False
    if above and (row[0] != "beam" or roof[0] != "roof"):
        return False
    plane = topside_plane(roof) if above else underside_plane(roof)
    if not np.any(np.all(np.abs(cuts(row) - plane) < TOL, axis=1)):
        return False
    centre, axes = frame(row)
    # Keep the whole opposite face. Every corner on the trimmed side
    # must lie on a declared bearing plane.
    try:
        vertices = clipped_solid(tuple(row))[0]
    except ValueError:
        return False
    sign = -1 if above else 1
    opposite = sign * ((vertices - centre) @ axes[1]) <= -row[5] / 2 + tolerance
    # A vertical end cut can touch the underside. Only roof planes
    # can establish a seat or replace the untrimmed top of the stock.
    planes = cuts(row)
    planes = planes[sign * planes[:, 1] > TOL]
    distances = vertices @ planes[:, :3].T + planes[:, 3]
    if (
        opposite.sum() != 4
        or np.any(distances[opposite] >= -tolerance)
        or np.any(distances[~opposite].max(axis=1) < -tolerance)
    ):
        return False
    face = vertices[np.abs(vertices @ plane[:3] + plane[3]) < tolerance]
    centre, axes = frame(roof)
    return (
        len(face) >= 3
        and retained(roof, face, tolerance)
        and bool(
            np.all(
                np.abs((face - centre) @ axes.T) <= np.array(roof[4:7]) / 2 + tolerance
            )
        )
    )
