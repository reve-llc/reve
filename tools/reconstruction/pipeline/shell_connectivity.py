"""Physical contacts between the convex solids used in the structural shell."""

from collections import deque
from functools import lru_cache

import numpy as np
from roof_joints import (
    clip,
    clipped_solid,
    cuts,
    eave_span,
    frame,
    full_depth_joint,
    hip_plane,
    matching_miter,
    miter_plane,
    seated_face,
    section,
    topside_plane,
    underside_plane,
    wall_bearing,
    wall_plane,
)
from scipy.spatial.transform import Rotation

# Metres. Source dimensions are rounded to six or seven decimal places.
EPS = 1e-5


@lru_cache(maxsize=4096)
def solid(row):
    """Vertices, face normals and edge directions in the renderer's YZ frame."""
    if row[0] in ("panel", "roof", "beam") and len(row) > 9:
        return clipped_solid(row)[:3]
    kind, x, base, z, w, h, depth, yaw, roll = row
    axes = Rotation.from_euler("YZ", [yaw, roll], degrees=True).as_matrix().T
    corners = [(-1, -1), (1, -1), (-1, 1)]
    normals = edges = axes
    if kind == "gable":
        # The missing upper +X corner makes the rake a separating face.
        normals = np.vstack([axes, h * axes[0] + w * axes[1]])
        edges = np.vstack([axes, w * axes[0] - h * axes[1]])
    elif kind in ("beam", "box", "panel", "roof"):
        corners.append((1, 1))
    else:
        raise ValueError(f"Unknown shell solid {kind}")
    local = np.array([(u, v, t) for u, v in corners for t in (-1, 1)]) * [
        w / 2,
        h / 2,
        depth / 2,
    ]
    vertices = local @ axes + [x, base + h / 2, z]
    return vertices, normals, edges


def separating_axes(a, na, ea, b, nb, eb):
    """Signed intervals on all separating axes of two convex solids."""
    cross = np.cross(ea[:, None, :], eb).reshape(-1, 3)
    axes = np.vstack([na, nb, cross])
    sizes = np.linalg.norm(axes, axis=1)
    axes = axes[sizes > 1e-10] / sizes[sizes > 1e-10, None]
    u, v = axes @ a.T, axes @ b.T
    gaps = np.maximum(u.min(1) - v.max(1), v.min(1) - u.max(1))
    return axes, gaps


@lru_cache(maxsize=32768)
def contact(first, second):
    """Return whether solids share area or volume and a lower bound on their gap."""
    a, na, ea = solid(first)
    b, nb, eb = solid(second)
    axes, gaps = separating_axes(a, na, ea, b, nb, eb)
    gap = float(gaps.max())
    if gap > EPS:
        return False, gap
    if gap < -EPS:
        return True, 0.0
    # A line or a single corner provides no bearing area. Flush contact
    # needs a common face normal and only one tight axis, up to sign.
    tight = axes[gaps >= -EPS]
    normal = tight[0]
    if np.any(np.linalg.norm(np.cross(tight, normal), axis=1) > 1e-7):
        return False, 0.0
    for normals in (na, nb):
        unit = normals / np.linalg.norm(normals, axis=1)[:, None]
        if not np.any(np.linalg.norm(np.cross(unit, normal), axis=1) < 1e-7):
            return False, 0.0
    return True, 0.0


def trim_roofs(objects, hips, stops=(), seats=(), miters=(), beam_stops=()):
    """Generate cuts from the current planes and verify finite face contacts."""
    result = objects.copy()
    joined = set()
    eaves = {}

    def add_cut(key, plane, kind="roof"):
        if key not in objects or objects[key][0] != kind:
            raise ValueError(f"Missing {kind} {key}")
        if result[key] is objects[key]:
            result[key] = list(objects[key][:9])
        result[key].extend(plane)

    def add_joint(key, plane):
        # Two coplanar neighbours can meet the same long sheet. Keep one
        # cutting face but verify each finite contact below.
        if result[key] is not objects[key] and np.any(
            np.all(abs(cuts(result[key]) - plane) < 1e-8, axis=1)
        ):
            return
        add_cut(key, plane.tolist())

    for a, b, *mode in hips:
        if (
            a == b
            or a not in objects
            or b not in objects
            or mode not in ([], ["valley"], ["eave"])
            or frozenset((a, b)) in joined
        ):
            raise ValueError(f"Invalid roof hip {a}, {b}")
        joined.add(frozenset((a, b)))
        plane = hip_plane(objects[a], objects[b])
        if mode:
            plane = -plane
        add_joint(a, plane)
        add_joint(b, -plane)
        if mode == ["eave"]:
            eaves.setdefault(b, []).append(objects[a])
    # The strip can run obliquely to the panels. Square off its ends
    # in the panels' frame so it finishes flush even below the roof.
    for strip, panels in eaves.items():
        axis, intervals = eave_span(panels)
        add_joint(strip, np.r_[-axis, min(lo for lo, _ in intervals)])
        add_joint(strip, np.r_[axis, -max(hi for _, hi in intervals)])
    for roof, wall, axis, side, *face in stops:
        if wall not in objects:
            raise ValueError(f"Missing wall {wall}")
        add_cut(roof, wall_plane(objects[wall][:9], axis, side, *face))
    for member, roof, *side in seats:
        if (
            roof not in result
            or member not in result
            or result[member][0] not in ("panel", "beam")
            or side not in ([], ["top"])
            or (side and (result[member][0] != "beam" or result[roof][0] != "roof"))
        ):
            raise ValueError(f"Invalid roof seat {member}, {roof}")
        plane = topside_plane(result[roof]) if side else underside_plane(result[roof])
        add_cut(member, plane.tolist(), result[member][0])
    used = set()
    for a, b in miters:
        if a == b or any(
            k in used or k not in objects or objects[k][0] != "beam" for k in (a, b)
        ):
            raise ValueError(f"Invalid beam miter {a}, {b}")
        used.update([a, b])
        plane = miter_plane(objects[a], objects[b])
        add_cut(a, plane.tolist(), "beam")
        add_cut(b, (-plane).tolist(), "beam")
        if (
            not matching_miter(result[a], [result[b]])
            or not contact(tuple(result[a]), tuple(result[b]))[0]
        ):
            raise ValueError(f"No common beam face at {a}, {b}")
    for member, wall, axis, side in beam_stops:
        if wall not in result or member not in result:
            raise ValueError(f"Missing beam stop at {member}, {wall}")
        plane = wall_plane(result[wall][:9], axis, side)
        along = frame(result[member])[1][0]
        # Discard previous revision cuts before checking the other end.
        add_cut(member, plane, "beam")
        if abs(along @ plane[:3]) < EPS or any(
            abs(p[1]) < EPS and (p[:3] @ along) * (along @ plane[:3]) > 0
            for p in cuts(result[member])[:-1]
        ):
            raise ValueError(f"Invalid beam stop at {member}, {wall}")
        if not wall_bearing(result[member], np.asarray(plane), result[wall]):
            raise ValueError(f"Incomplete wall bearing at {member}, {wall}")
    for member, roof, *side in seats:
        if not seated_face(result[member], result[roof], above=bool(side)):
            raise ValueError(f"Incomplete roof seat at {member}, {roof}")
    for a, b, *_ in [*hips, *stops]:
        if not contact(tuple(result[a]), tuple(result[b]))[0]:
            raise ValueError(f"No common roof face at {a}, {b}")
    for a, b, *_ in hips:
        if not full_depth_joint(result[a], result[b]):
            raise ValueError(f"Incomplete roof joint at {a}, {b}")
    return result


def floor_contacts(objects):
    """Track flush wall and post bases on slabs regardless of naming or horizontal yaw."""
    slabs, walls = {}, {}
    for key, record in objects.items():
        kind, _, _, _, w, h, d, _, roll = record[:9]
        if roll:
            continue
        if kind == "beam" and h > max(w, d):
            walls[key] = tuple(record)
        elif kind not in ("panel", "box"):
            continue
        elif h < min(w, d):
            slabs[key] = tuple(record)
        elif h > min(w, d):
            walls[key] = tuple(record)
    return {
        (wall, slab)
        for wall, upright in walls.items()
        for slab, base in slabs.items()
        if abs(upright[2] - base[2] - base[5]) < 1e-6 and contact(upright, base)[0]
    }


@lru_cache(maxsize=4096)
def base_coverage(wall, slabs):
    """Subtract every flush slab footprint from the wall's bottom rectangle."""
    remaining = [list(section(wall, -wall[5] / 2))]
    for slab in slabs:
        centre, axes = frame(slab)
        outside = []
        for polygon in remaining:
            for axis in (0, 2):
                for sign in (-1, 1):
                    n = axes[axis] * sign
                    plane = np.r_[n, -n @ centre - slab[4 + axis] / 2 - EPS / 2]
                    # Retain only the area outside this slab. Disjoint fragments
                    # may still bear on another flush slab across a seam.
                    if len(part := clip(polygon, -plane)) >= 3:
                        outside.append(part)
                    polygon = clip(polygon, plane)
        remaining = outside
        if not remaining:
            return 1.0
    area = 0.0
    for fragment in remaining:
        # Fan triangulation in XZ avoids cancellation far from the origin.
        x, z = (np.asarray(fragment) - fragment[0])[:, [0, 2]].T
        area += abs(x[:-1] @ z[1:] - z[:-1] @ x[1:]) / 2
    return max(0.0, 1 - area / (wall[4] * wall[6]))


def floor_coverage(objects):
    """Fraction of each contacting wall or post base covered by flush slabs."""
    contacts = {}
    for wall, slab in sorted(floor_contacts(objects)):
        contacts.setdefault(wall, []).append(tuple(objects[slab]))
    return {
        wall: base_coverage(tuple(objects[wall]), tuple(slabs))
        for wall, slabs in contacts.items()
    }


def lost_support(before, after):
    """A remaining strip of contact can hide loss of a fully supported base."""
    current = floor_coverage(after)
    return {
        wall
        for wall, fraction in floor_coverage(before).items()
        if fraction == 1 and wall in after and current.get(wall, 0) < 1
    }


def connections(objects):
    """Return one shortest path to the main ground slab and any detached groups."""
    rows = {k: tuple(row) for k, row in objects.items()}
    links = {k: [] for k in rows}
    if not rows:
        return {}, []
    names = list(rows)
    indices = {name: i for i, name in enumerate(names)}
    verts = [solid(row)[0] for row in rows.values()]
    low = np.array([v.min(0) for v in verts])
    high = np.array([v.max(0) for v in verts])
    # AABB overlap is only a broad-phase filter. Rotated timbers can miss
    # each other and a triangular cap occupies only half of its box.
    gaps = (low[:, None, :] - high[None, :, :]).max(axis=2)
    bounds = np.maximum(gaps, gaps.T)
    for i, j in zip(*np.nonzero(np.triu(bounds <= EPS, 1)), strict=True):
        a, b = names[i], names[j]
        if contact(rows[a], rows[b])[0]:
            links[a].append(b)
            links[b].append(a)
    floors = [
        k
        for k, (kind, x, base, z, w, h, d, yaw, roll, *_) in rows.items()
        if kind in ("panel", "box")
        and not roll
        and h < min(w, d)
        and base <= EPS
        and base + h >= -EPS
    ]
    root = max(floors, key=lambda k: rows[k][4] * rows[k][6], default=None)
    paths = {root: [root]} if root else {}
    queue = deque(paths)
    while queue:
        k = queue.popleft()
        for peer in links[k]:
            if peer not in paths:
                paths[peer] = [peer, *paths[k]]
                queue.append(peer)
    groups = []
    remaining = set(rows) - paths.keys()
    while remaining:
        start = min(remaining)
        queue.append(start)
        remaining.remove(start)
        members = []
        while queue:
            k = queue.popleft()
            members.append(k)
            for peer in links[k]:
                if peer in remaining:
                    remaining.remove(peer)
                    queue.append(peer)
        group = {"members": sorted(members)}
        if paths:
            best = float("inf")
            for k in members:
                i = indices[k]
                for j in np.argsort(bounds[i]):
                    if bounds[i, j] >= best:
                        break
                    peer = names[j]
                    if peer not in paths:
                        continue
                    _, gap = contact(rows[k], rows[peer])
                    if gap < best:
                        best = gap
                        group.update(piece=k, nearest=peer, gap=round(gap, 7))
        groups.append(group)
    return paths, groups


def disconnected(objects):
    return {k for group in connections(objects)[1] for k in group["members"]}


def contact_flags(objects):
    errors = {}
    for group in connections(objects)[1]:
        if "nearest" not in group:
            reason = "No floor or ground slab at the survey datum"
        else:
            gap = group["gap"]
            distance = (
                f"separated by at least {gap * 1000:.2f} mm"
                if gap
                else "no bearing area"
            )
            reason = (
                f"No connection to ground through the shell. Check {group['piece']} "
                f"and {group['nearest']} ({distance}). Verify the actual support in the photos."
            )
        for key in group["members"]:
            errors[key] = [reason]
    return errors
