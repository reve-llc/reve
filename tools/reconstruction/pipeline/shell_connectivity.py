"""Physical contacts between the convex solids used in the structural shell."""

from collections import deque
from functools import lru_cache

import numpy as np
from scipy.spatial.transform import Rotation

# Metres. Source dimensions are rounded to six or seven decimal places.
EPS = 1e-5


@lru_cache(maxsize=4096)
def solid(row):
    """Vertices, face normals and edge directions in the renderer's YZ frame."""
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


@lru_cache(maxsize=32768)
def contact(first, second):
    """Return whether solids share area or volume and a lower bound on their gap."""
    a, na, ea = solid(first)
    b, nb, eb = solid(second)
    cross = np.cross(ea[:, None, :], eb).reshape(-1, 3)
    axes = np.vstack([na, nb, cross])
    sizes = np.linalg.norm(axes, axis=1)
    axes = axes[sizes > 1e-10] / sizes[sizes > 1e-10, None]
    u, v = axes @ a.T, axes @ b.T
    gaps = np.maximum(u.min(1) - v.max(1), v.min(1) - u.max(1))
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


def floor_contacts(objects):
    """Track flush wall and post bases on slabs regardless of naming or horizontal yaw."""
    slabs, walls = {}, {}
    for key, record in objects.items():
        kind, _, _, _, w, h, d, _, roll = record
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
        for k, (kind, x, base, z, w, h, d, yaw, roll) in rows.items()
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
