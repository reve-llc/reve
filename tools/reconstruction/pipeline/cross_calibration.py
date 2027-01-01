"""Check matching photograph points before asking agents to repair a shell."""

from collections import defaultdict
from pathlib import Path

import numpy as np
import yaml
from geometry import PROP, read, save
from metrics import photo, principal_point
from perspective import focal, project, rays, rotation
from scene import digest
from scipy.optimize import least_squares, linprog
from shell_quality import (
    camera_errors,
    inspect_shell,
    near_corners,
    shared_member_conflicts,
    shared_roof_conflicts,
    shared_wall_conflicts,
    trace_projection,
)
from survey_camera import (
    measurement_bands,
    sampling_overlap,
    sightline_ranges,
    survey_residuals,
)
from survey_tolerance import PIXEL_ERROR

RETRY_AFTER = 3


def anchor_plane(link):
    """Optional plane from the independent survey, never from fitted objects."""
    if "plane" not in link:
        return None
    plane = link["plane"]
    if (
        not isinstance(plane, list)
        or len(plane) != 2
        or plane[0] not in ("x", "y", "z")
        or type(plane[1]) not in (int, float)
        or not np.isfinite(plane[1])
    ):
        raise ValueError(f"Invalid survey plane for {link['label']}")
    return "xyz".index(plane[0]), plane[1]


def read_links(views):
    links = yaml.safe_load((PROP / "architecture/camera-links.yaml").read_text())
    seen = set()
    for link in links:
        anchor_plane(link)
        marks = link["photos"]
        if (
            not link["group"]
            or link["label"] in seen
            or len(marks) < 2
            or not marks.keys() <= views.keys()
        ):
            raise ValueError(f"Invalid camera link {link['label']}")
        seen.add(link["label"])
        for i, (x, y, t) in marks.items():
            h, w = photo(i).shape[:2]
            if not (0 <= x < w and 0 <= y < h and 0 < t < min(w, h)):
                raise ValueError(f"Invalid photo {i} measurement for {link['label']}")
    return links


def triangulate(poses, marks, shapes, plane=None):
    """Test a common point against all pixel boxes, without using model depth."""
    normals, rhs, planes, limits = [], [], [], []
    for i, (x, y, t) in marks.items():
        p = poses[i]
        d = rays(p, shapes[i], [[x, y]])[0]
        normal = np.eye(3) - np.outer(d, d) / (d @ d)
        normals.append(normal)
        rhs.append(normal @ p[:3])
        # Linear half spaces through the lens. Keep only points in front.
        right, up, back = rotation(p).T
        cx, cy = principal_point(p, shapes[i])
        f = focal(p, shapes[i][0])
        for direction, offset in [(right, x - cx), (-up, y - cy)]:
            for sign in (-1, 1):
                n = sign * (f * direction + offset * back) + t * back
                planes.append(n)
                limits.append(n @ p[:3])
        planes.append(back)
        limits.append(back @ p[:3] - 0.001)
    if np.linalg.matrix_rank(sum(normals)) < 3:
        return None, False
    # Work in the plane's two free coordinates. Snapping a free-space
    # triangulation onto the wall afterwards can miss a feasible point.
    origin = np.zeros(3)
    basis = np.eye(3)
    if plane is not None:
        axis, level = plane
        origin[axis] = level
        basis = np.delete(basis, axis, axis=1)
    normal = sum(normals)
    seed = np.linalg.solve(
        basis.T @ normal @ basis, basis.T @ (sum(rhs) - normal @ origin)
    )

    def world(coords):
        return origin + basis @ coords

    def residual(coords):
        xyz = world(coords)
        return np.concatenate(
            [
                (project(poses[i], shapes[i], xyz) - [x, y]) / t
                for i, (x, y, t) in marks.items()
            ]
        )

    if any((world(seed) - poses[i][:3]) @ rotation(poses[i])[:, 2] >= 0 for i in marks):
        seed = None
    point = (
        world(least_squares(residual, seed, max_nfev=30).x)
        if seed is not None
        else None
    )
    if point is not None and np.all(
        np.asarray(planes) @ point <= np.asarray(limits) + 1e-7
    ):
        return point, True
    # A least-squares miss need not mean the intersection is empty.
    feasible = linprog(
        np.zeros(basis.shape[1]),
        A_ub=planes @ basis,
        b_ub=limits - planes @ origin,
        bounds=(None, None),
    )
    if feasible.success:
        return world(feasible.x), True
    if point is not None and any(
        (point - poses[i][:3]) @ rotation(poses[i])[:, 2] >= 0 for i in marks
    ):
        point = None
    return point, False


def check_links(views, links):
    poses = {i: v["pose"] for i, v in views.items()}
    shapes = {i: photo(i).shape for i in poses}
    checks = {i: [] for i in poses}
    for link in links:
        marks = link["photos"]
        plane = anchor_plane(link)
        point, ok = triangulate(poses, marks, shapes, plane)
        marginal = False
        if not ok:
            # Allow one native pixel at a measured boundary, never a
            # behind-camera or degenerate solution.
            wider = {i: [x, y, t + PIXEL_ERROR] for i, (x, y, t) in marks.items()}
            relaxed, marginal = triangulate(poses, wider, shapes, plane)
            if marginal:
                point, ok = relaxed, True
        # An independently marked foot must continue the same vertical.
        # This is a check only. Do not use the foot to drive the line fit.
        mismatched = []
        if corner := link.get("corner"):
            for i, mark in marks.items():
                trace = next(
                    (
                        t
                        for t in views[i]["shared_traces"]
                        if t["label"] == corner and t["kind"] == "corner"
                    ),
                    None,
                )
                if trace is None or not link.get("check_only"):
                    raise ValueError(
                        f"Invalid corner witness for {corner} in photo {i}"
                    )
                samples = trace["samples"]
                extended = trace | {"samples": [*samples, mark]}
                if len({row[1] for row in samples}) < 2 or camera_errors(
                    views[i] | {"shared_traces": [extended], "objects": {}}
                ):
                    mismatched.append(i)
        for i, (x, y, t) in marks.items():
            uv = project(poses[i], shapes[i], point) if point is not None else None
            checks[i].append(
                {
                    "label": link["label"],
                    "group": link["group"],
                    "checkOnly": link.get("check_only", False),
                    "peers": sorted(marks.keys() - {i}),
                    "sample": [x, y, t],
                    "projected": uv.round(2).tolist() if uv is not None else None,
                    "conflict": not ok or bool(mismatched),
                    **({"plane": link["plane"]} if plane is not None else {}),
                    **({"cornerMismatch": mismatched} if mismatched else {}),
                    **({"withinPixel": True} if marginal and not mismatched else {}),
                }
            )
    for i, view in views.items():
        checks[i].extend(vertical_checks(view, shapes[i]))
    return checks


def vertical_checks(view, shape):
    """Test the far side independently of the controls used to fit the pose."""
    h, w = shape[:2]
    for trace in view.get("camera_survey", {}).get("check_verticals", []):
        label, samples = trace["label"], trace["samples"]
        x, z = trace["xz"]
        if (
            not np.isfinite([x, z]).all()
            or len(samples) < 2
            or len({row[1] for row in samples}) != len(samples)
        ):
            raise ValueError(f"Invalid survey edge for {label}")
        for u, y, t in samples:
            if not (0 <= u < w and type(y) is int and 0 <= y < h and 0 < t < w):
                raise ValueError(f"Invalid survey sample for {label}")
            hit = trace_projection(view["pose"], shape, trace | {"kind": "corner"}, y)
            error = abs(hit[0] - u) if hit is not None else np.inf
            ok = error <= t + PIXEL_ERROR + 1e-7
            yield {
                "label": f"{label} · row {y}",
                "group": label,
                "checkOnly": True,
                "peers": [],
                "sample": [u, y, t],
                "xz": [x, z],
                "projected": [round(hit[0], 2), y] if hit is not None else None,
                "conflict": not ok,
                **({"withinPixel": True} if ok and error > t + 1e-7 else {}),
            }


def joint_controls(view):
    """Keep cross-view hypotheses out of the independent camera fit."""
    survey = view["camera_survey"]
    return survey | {
        "verticals": survey["verticals"] + survey.get("joint_verticals", [])
    }


def progress(previous, faults):
    """Count changed attempts per unresolved feature. A replay is not a retry."""
    pending = {}
    for name, (evidence, attempt) in faults.items():
        earlier = previous.get(name, {})
        key = digest(evidence)
        attempts = earlier.get("attempts", []) if earlier.get("key") == key else []
        token = digest(attempt)
        if token not in attempts and len(attempts) <= RETRY_AFTER:
            attempts = [*attempts, token]
        pending[name] = {"key": key, "attempts": attempts}
    return pending


def stalled(state):
    # The initial fit provides a baseline. Three corrections must follow it.
    return sorted(k for k, v in state.items() if len(v["attempts"]) > RETRY_AFTER)


def disagreements(views, ranges, conflicts):
    """Keep separate histories for different pairs and physical features."""
    faults = {}
    participants = {}

    def add(name, ids, members, controls):
        ids = sorted(ids)
        key = f"{name} · " + "/".join(f"{i:02}" for i in ids)
        participants[key] = ids
        faults[key] = (
            [controls, [views[i]["pose"] for i in ids]],
            [views[i]["objects"].get(members[i]) for i in ids],
        )

    for i, rows in ranges.items():
        for r in rows:
            ids = r["ranges"].keys()
            if not r["conflict"] or i != min(ids):
                continue
            group = {
                j: next(q for q in ranges[j] if q["label"] == r["label"]) for j in ids
            }
            if all(q.get("end") for q in group.values()):
                add(
                    r["label"],
                    ids,
                    {j: q["end"]["owner"] for j, q in group.items()},
                    [r["plane"], r["coordinate"], [q["line"] for q in group.values()]],
                )
    # Keep membership explicit. One roof can conflict with another camera
    # without conflicting with every other photograph of that same roof.
    for i in sorted(views):
        for j in sorted(views):
            if j <= i or not conflicts[i] or not conflicts[j]:
                continue
            pair = {i: views[i], j: views[j]}
            for issues in (
                shared_wall_conflicts(pair),
                shared_roof_conflicts(pair),
                shared_member_conflicts(pair),
            ):
                for key in issues[i]:
                    identity = views[i].get("shared_members", {}).get(key, key)
                    for peer in issues[j]:
                        if (
                            views[j].get("shared_members", {}).get(peer, peer)
                            == identity
                        ):
                            add(identity, [i, j], {i: key, j: peer}, None)
    return faults, participants


def propose(views, links, measurements, *, structure=None):
    """Joint bundle adjustment with optional surveyed structural profiles.

    Structural marks are independent image measurements. Only the separate
    validation pass may accept a pose, including the check-only controls.
    """
    ids = sorted(views)
    shapes = {i: photo(i).shape for i in ids}
    poses = {i: v["pose"] for i, v in views.items()}
    start = np.array([np.pad(poses[i], (0, 9 - len(poses[i]))) for i in ids])
    points = []
    fixed = []
    ties = defaultdict(list)
    for link in links:
        if link.get("check_only"):
            continue
        plane = anchor_plane(link)
        point, _ = triangulate(poses, link["photos"], shapes, plane)
        if point is None:
            continue
        for i, (x, y, t) in link["photos"].items():
            ties[i].append((len(points), x, y, t))
        if plane is not None:
            axis, _ = plane
            fixed.append(len(points) * 3 + axis)
        points.append(point)
    if not points:
        return None
    # A scanline constrains the position of an edge, not the depth of a
    # fixture. Give each observed edge one common coordinate across views.
    controls = {
        i: survey_residuals(v, joint_controls(v), corner_weight=1)[0]
        for i, v in views.items()
        if v.get("camera_survey")
    }
    edge_data = defaultdict(list)
    initial = []
    for row in measurements:
        axis, level = row["plane"]
        coord = row["coordinate"]
        values = []
        for i, line in row["photos"].items():
            if i not in poses:
                continue
            x, y = np.mean(line, axis=0)
            a, b = "xyz".index(axis), "xyz".index(coord)
            ray = rays(poses[i], shapes[i], [[x, y]])[0]
            origin = poses[i][:3]
            if abs(ray[a]) < 1e-8:
                return None
            values.append(origin[b] + (level - origin[a]) * ray[b] / ray[a])
            for elevation, bands in measurement_bands(views[i], row, line):
                edge_data[i].append((len(initial), a, b, elevation, bands))
        initial.append(np.mean(values))

    # Remove constrained parameters from the optimizer, including the
    # numerical Jacobian. The check and fit use the same world plane.
    template = np.ravel(points)
    free = np.delete(np.arange(template.size), fixed)
    split = start.size + len(free)
    profile = split + len(initial)

    def residual(params):
        cams = params[: start.size].reshape(start.shape)
        coords = template.copy()
        coords[free] = params[start.size : split]
        coords = coords.reshape(-1, 3)
        edges = params[split:profile]
        # Weak pose priors regularize directions that this set of images
        # cannot determine. They never enter the checks for acceptance.
        errors = list(
            ((cams - start) / [0.35, 0.12, 0.6, 0.07, 0.04, 0.07, 0.01, 50, 50]).ravel()
        )
        for i, p in zip(ids, cams, strict=True):
            shape = shapes[i]
            if i in controls:
                errors.extend(controls[i](p))
                if box := views[i]["camera_survey"].get("bounds"):
                    # Keeping the lens inside the bounds alone allows an
                    # oblique near plane to cut through a foreground wall.
                    low, high = np.asarray(box).T
                    corners = near_corners(p, shape)
                    over = np.maximum(low - corners.min(0), corners.max(0) - high)
                    errors.extend(np.maximum(0, over + 0.001) / 0.001)
            if ties[i]:
                n, u, y, sigma = np.array(ties[i]).T
                world = coords[n.astype(int)]
                offsets = project(p, shape, world) - np.c_[u, y]
                errors.extend((offsets / sigma[:, None]).ravel())
            for n, a, b, level, bands in edge_data[i]:
                # Project the world line in homogeneous coordinates. Compare
                # its signed distances at both ends of the observed band.
                base = np.zeros(3)
                base[a], base[b] = level, edges[n]
                normal = np.cross(base - p[:3], np.eye(3)[3 - a - b])
                lo, hi = (rays(p, shape, bands) @ normal).T
                errors.extend((lo + hi) / np.maximum(abs(hi - lo), 1e-9))
        if structure is not None:
            poses = dict(zip(ids, cams, strict=True))
            errors.extend(structure.residual(poses, params[profile:]))
        return errors

    x = np.r_[start.ravel(), template[free], initial]
    if structure is not None:
        x = np.r_[x, np.mean(structure.bounds, axis=1)]
    bounds = np.tile([-np.inf, np.inf], (len(x), 1))
    if structure is not None:
        bounds[profile:] = structure.bounds
    for k, i in enumerate(ids):
        if box := views[i].get("camera_survey", {}).get("bounds"):
            # Keep a numerical margin inside the open survey bounds.
            bounds[k * 9 : k * 9 + 3] = np.asarray(box) + [1e-6, -1e-6]
        bounds[k * 9 + 5] = [0.01, np.pi - 0.01]

    # Average error can hide a badly misplaced edge. Increase the weight
    # near band edges to leave numerical clearance for the exact checks.
    def penalty(params, weight):
        errors = np.asarray(residual(params))
        excess = np.maximum(0, abs(errors[start.size :]) - 0.94)
        return np.r_[errors, excess * weight]

    for weight in (0, 6, 30):
        result = least_squares(
            penalty,
            np.clip(x, *bounds.T),
            args=(weight,),
            bounds=tuple(bounds.T),
            x_scale="jac",
            max_nfev=90,
        )
        x = result.x
    if not result.success or not np.isfinite(result.x).all():
        return None
    fitted = result.x[: start.size].reshape(start.shape)
    if any(not 0 < p[5] < np.pi for p in fitted):
        return None
    trial = {
        i: views[i] | {"pose": p.tolist()} for i, p in zip(ids, fitted, strict=True)
    }
    if structure is not None:
        return structure.rebuild(trial, x[profile:])
    return trial


def validate(views, links, measurements, *, cameras_only=False):
    """Check image agreement first. Only test the shell after refitting it."""
    checks = check_links(views, links)
    ranges = sightline_ranges(
        {
            i: {
                "pose": v["pose"],
                "objects": {},
                "floor_edges": v.get("floor_edges", []),
            }
            for i, v in views.items()
        }
        if cameras_only
        else views,
        measurements,
    )
    by_label = {row["label"]: row for row in measurements}
    sampled = {}
    rejected = {}
    for i, v in views.items():
        misses = [c["label"] for c in checks[i] if c["conflict"]]
        if controls := v.get("camera_survey"):
            residual, points, _ = survey_residuals(
                v, joint_controls(v), corner_weight=1, sampling_px=PIXEL_ERROR
            )
            p = v["pose"]
            if any(
                not lo < x < hi
                for x, (lo, hi) in zip(p[:3], controls.get("bounds", []))
            ):
                misses.append("Camera outside the surveyed room")
            if points and (
                np.any((np.asarray(points) - p[:3]) @ rotation(p)[:, 2] >= 0)
                or max(abs(x) for x in residual(p)) > 1 + 1e-7
            ):
                misses.append("Surveyed corner or floor contact")
        for r in ranges[i]:
            label = r["label"]
            if cameras_only:
                bands = list(r["ranges"].values())
                if max(x[0] for x in bands) <= min(x[1] for x in bands) + 1e-7:
                    continue
                if label not in sampled:
                    sampled[label] = sampling_overlap(views, by_label[label])
                if not sampled[label]:
                    misses.append(label)
            elif r["conflict"]:
                misses.append(label)
        misses.extend(camera_errors(v))
        if not cameras_only:
            coverage = inspect_shell(v)
            misses.extend(e["label"] for e in coverage["profileErrors"])
            if coverage["pixels"] or coverage["wallGaps"] or coverage.get("detached"):
                misses.append("Incomplete shell")
        if misses:
            rejected[i] = misses
    return checks, rejected, ranges


def return_to_survey(cache, view, labels):
    folder = cache / "calibration"
    folder.mkdir(parents=True, exist_ok=True)
    save(
        folder / f"return-{view['photo']}.json",
        {"pose": view["pose"], "labels": labels, "survey": survey_key(view)},
    )


def survey_key(view):
    return digest(
        [
            view["pose"],
            view.get("shared_traces"),
            view.get("camera_survey"),
            view.get("floor_edges"),
        ]
    )


def calibration_checkpoint(views, ranges, conflicts, measurements, cache):
    """Return to the camera survey after repeated structural disagreement."""
    links = read_links(views)
    checks = check_links(views, links)
    folder = cache / "calibration"
    folder.mkdir(parents=True, exist_ok=True)
    history = folder / "attempts.json"
    faults, participants = disagreements(views, ranges, conflicts)
    for name, ids in participants.items():
        controls, attempt = faults[name]
        relevant = [link for link in links if link["photos"].keys() & set(ids)]
        faults[name] = (
            [controls, [survey_key(views[i]) for i in ids], relevant],
            attempt,
        )
    state = progress(read(history) if history.exists() else {}, faults)
    save(history, state)
    reports = {}
    reopen = set()
    for i, v in views.items():
        failed = {c["group"] for c in checks[i] if c["conflict"]}
        repeat = [name for name in stalled(state) if i in participants[name]]
        request = folder / f"return-{i}.json"
        if request.exists():
            row = read(request)
            if row["survey"] == survey_key(v):
                # If the production shell already fits these measurements,
                # a failed experiment alone cannot invalidate it.
                active = {e["label"] for e in inspect_shell(v)["profileErrors"]}
                repeat.extend(sorted(active.intersection(row["labels"])))
        # Several observations of one oven are still only one fixture.
        # A single suspect match requires inspection, not a camera move.
        if len(failed) >= 2 or repeat or camera_errors(v):
            reopen.add(i)
        reports[i] = {
            "checks": checks[i],
            "stalled": repeat,
            "hold": bool(failed or repeat),
            "attempts": {
                name: len(row["attempts"]) - 1
                for name, row in state.items()
                if i in participants[name]
            },
        }
    if not reopen:
        return reports, None
    # Include every camera linked to the reopened ones. Leave other
    # independent rooms and their reviews alone.
    edges = [l["photos"].keys() for l in [*links, *measurements]]
    proposals = []
    while reopen:
        group = {min(reopen)}
        while True:
            before = len(group)
            for edge in edges:
                if group.intersection(edge):
                    group.update(edge)
            if len(group) == before:
                break
        reopen -= group
        result = solve_group(views, links, measurements, group, folder, checks, reports)
        if result:
            proposals.append(result)
    return reports, proposals or None


def solve_group(views, links, measurements, group, folder, checks, reports):
    subset = {i: views[i] for i in sorted(group)}
    links = [l for l in links if group.intersection(l["photos"])]
    measurements = [m for m in measurements if group.intersection(m["photos"])]
    key = digest(
        [
            links,
            measurements,
            {
                i: [
                    v["pose"],
                    v["shared_traces"],
                    v.get("camera_survey"),
                    v.get("floor_edges"),
                ]
                for i, v in subset.items()
            },
            [
                Path(__file__).with_name(module + ".py").read_text()
                for module in (
                    "cross_calibration",
                    "shell_quality",
                    "shell_connectivity",
                    "survey_camera",
                    "survey_tolerance",
                    "perspective",
                    "metrics",
                )
            ],
            {i: photo(i).shape for i in subset},
        ]
    )
    path = folder / f"{key}.json"
    # A correction to the shell may fix a failed refit. An identical
    # replay cannot. Keep the cheaper pose cache independent of the shell.
    shell_key = digest(
        [
            subset,
            [
                Path(__file__).with_name(m + ".py").read_text()
                for m in (
                    "geometry_first",
                    "geometry_stages",
                    "object_agent",
                    "shell_quality",
                    "shell_connectivity",
                    "geometry_quality",
                    "roof_joints",
                    "solid",
                )
            ],
        ]
    )
    previous = read(path) if path.exists() else {}
    if previous:
        poses = previous["candidate"]
        proposal = (
            {i: v | {"pose": poses[str(i)]} for i, v in subset.items()}
            if poses
            else None
        )
    else:
        try:
            proposal = propose(subset, links, measurements)
        except (ValueError, np.linalg.LinAlgError) as exc:
            print(f"Calibration failed for {sorted(group)} · {exc}")
            proposal = None
    trial_ranges = {i: [] for i in group}
    if proposal:
        try:
            after, issues, trial_ranges = validate(
                proposal, links, measurements, cameras_only=True
            )
        except ValueError as error:
            after, issues = {}, {i: [str(error)] for i in group}
    else:
        after, issues = (
            {},
            {i: ["Insufficient controls for joint calibration"] for i in group},
        )
    # Without independent withheld measurements there is no evidence for
    # changing a pose, even if the training residual has dropped to zero.
    for i in subset:
        if not any(c["checkOnly"] and c["peers"] for c in checks[i]):
            issues.setdefault(i, []).append("No independent camera check")
    # A disagreement in an object's dimensions cannot establish a pose
    # error. Test the hypothesis but require independent photo evidence.
    if not any(c["conflict"] for i in subset for c in checks[i]) and not any(
        camera_errors(v) for v in subset.values()
    ):
        for i in group:
            issues.setdefault(i, []).append(
                "Photographs do not support a camera change"
            )
    replay = (
        previous.get("status") == "rolled back"
        and previous.get("shellKey") == shell_key
    )
    if replay:
        issues = {int(i): labels for i, labels in previous["shellErrors"].items()}
    else:
        save(
            path,
            {
                "shellKey": shell_key,
                "source": {i: v["pose"] for i, v in subset.items()},
                "candidate": {i: v["pose"] for i, v in (proposal or {}).items()},
                "before": {i: checks[i] for i in subset},
                "after": after,
                "cameraErrors": issues,
                "status": "rejected" if issues else "refit required",
            },
        )
    for i in subset:
        reports[i].update(
            checkpoint=key,
            candidate=after.get(i, []),
            rejected=issues.get(i, []),
            accepted=False,
            jointRanges={r["label"]: r["ranges"] for r in trial_ranges[i]},
        )
    print(
        f"Cross-calibration {sorted(group)} · {'retained source cameras' if issues else 'refitting shell'} · {path}",
        flush=True,
    )
    return None if issues else proposal
