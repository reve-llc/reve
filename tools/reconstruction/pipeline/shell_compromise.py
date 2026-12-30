"""Choose a common provisional landing depth without rewriting photo evidence."""

from pathlib import Path

import numpy as np
from geometry import read, save
from geometry_quality import physical_errors
from metrics import photo
from perspective import rays
from scene import digest
from scipy.optimize import minimize_scalar
from shell_connectivity import base_coverage, lost_support
from shell_quality import inspect_shell, roof_crossings


def resize_slab(view, owner, axis, sign, target):
    """Move just the disputed end. Preserve the other end and the support level."""
    row = list(view["objects"][owner])
    if row[0] != "box" or row[7] % 90 or row[8] or axis not in (0, 2):
        raise ValueError("Expected a horizontal rectangular landing")
    size = 4 + (2 - axis if row[7] % 180 else axis)
    opposite = row[1 + axis] - sign * row[size] / 2
    row[size] = sign * (target - opposite)
    if row[size] <= row[5]:
        raise ValueError("Landing would collapse")
    row[1 + axis] = (opposite + target) / 2
    return view | {"objects": view["objects"] | {owner: row}}


def projected_loss(views, measurement):
    """Maximum pixel miss over both edges, all columns and all cameras."""
    samples = []
    axis = "xyz".index(measurement["coordinate"])
    profile = measurement["floor_profile"]
    for i in measurement["photos"]:
        v = views[i]
        _, _, _, _, _, marks = next(
            row for row in v["floor_edges"] if row[0] == profile["label"]
        )
        x, top, bottom = np.array(marks).T
        p = v["pose"]
        shape = photo(i).shape
        origins = rays(p, shape, np.c_[x, np.zeros_like(x)])
        slopes = rays(p, shape, np.c_[x, np.ones_like(x)]) - origins
        for level, expected in (
            (measurement["plane"][1], top),
            (profile["foot"], bottom),
        ):
            samples.append((p, level - p[1], origins, slopes, expected))

    def loss(target):
        worst = 0.0
        for p, dy, a, b, expected in samples:
            dx = target - p[axis]
            denom = dx * b[:, 1] - dy * b[:, axis]
            if np.any(abs(denom) < 1e-10):
                return np.inf
            rows = (dy * a[:, axis] - dx * a[:, 1]) / denom
            worst = max(worst, float(max(abs(rows - expected))))
        return worst

    return loss


def evaluate(views, measurement, owners, target):
    """Score actual first hits. A mathematical solution may be hidden or detached."""
    axis = "xyz".index(measurement["coordinate"])
    sign = -1 if "negative_end" in measurement else 1
    profile = measurement["floor_profile"]
    errors, changes = {}, {}
    for i, owner in owners.items():
        v = views[i]
        trial = resize_slab(v, owner, axis, sign, target)
        objects = trial["objects"]
        slab = objects[owner]
        support = objects.get(profile["support"])
        if not support or abs(slab[2] - (support[2] + support[5])) > 1e-7:
            return None
        c = inspect_shell(trial)
        if (
            c["pixels"]
            or c["wallGaps"]
            or c.get("detached")
            or c.get("cameraErrors")
            or physical_errors(objects)
            or roof_crossings(objects)
            or base_coverage(tuple(slab), (tuple(support),)) != 1
            or lost_support(v["objects"], objects)
        ):
            return None
        allowed = {profile["label"], *profile.get("adjacent", {}).get(i, [])}
        if any(e["label"] not in allowed for e in c["profileErrors"]):
            return None
        changes[i] = objects[owner]
        if i not in measurement["photos"]:
            continue
        edge = next((e for e in c.get("floorEdges", []) if e["owner"] == owner), None)
        if not edge or any(None in s for s in edge["samples"]):
            return None
        errors[i] = max(
            max(abs(y - u), abs(z - b)) for _, y, z, u, b in edge["samples"]
        )
    return {
        "target": target,
        "errors": errors,
        "geometry": changes,
        "worst": max(errors.values()),
    }


def choose_landing(views, measurement, rows):
    owners = measurement.get("negative_end", measurement.get("positive_end"))
    if not owners or owners.keys() != measurement["photos"].keys():
        return None
    owners = owners | measurement["floor_profile"].get("hidden", {})
    values = sorted({row["end"]["value"] for row in rows})
    if len(values) != 2:
        return None
    loss = projected_loss(views, measurement)
    balanced = minimize_scalar(loss, bounds=values, method="bounded")
    if not balanced.success or not np.isfinite(balanced.fun):
        return None
    candidates = [*values, float(balanced.x)]
    if min(abs(candidates[-1] - v) for v in values) < 1e-6:
        return None
    trials = []
    for x in candidates:
        try:
            result = evaluate(views, measurement, owners, x)
        except ValueError:
            result = None
        if result:
            trials.append(result)
    if not trials:
        return None
    winner = min(trials, key=lambda t: (t["worst"], sum(t["errors"].values())))
    return winner | {
        "label": measurement["label"],
        "coordinate": measurement["coordinate"],
        "owners": owners,
        "attempts": [
            {
                "target": x,
                "worst": next((t["worst"] for t in trials if t["target"] == x), None),
            }
            for x in candidates
        ],
    }


def settle_disputes(views, ranges, measurements, reports, cache):
    """Freeze the best supported alternative after the joint camera trial fails."""
    for m in measurements:
        if not m.get("floor_profile"):
            continue
        ids = set(m["photos"]) | set(m["floor_profile"].get("hidden", {}))
        if not all(
            reports[i].get("accepted") is False and reports[i].get("candidate")
            for i in ids
        ):
            continue
        rows = [
            next(row for row in ranges[i] if row["label"] == m["label"])
            for i in m["photos"]
        ]
        if not all(
            row["conflict"] and row.get("end") and not row["end"]["missing"]
            for row in rows
        ):
            continue
        key = digest(
            [
                m,
                [views[i] for i in sorted(ids)],
                [reports[i]["checkpoint"] for i in sorted(ids)],
                Path(__file__).read_text(),
            ]
        )
        path = cache / "calibration" / f"compromise-{key}.json"
        if not path.exists():
            save(path, {"choice": choose_landing(views, m, rows)})
        choice = read(path)["choice"]
        if not choice:
            continue
        for i in ids:
            reports[i]["compromise"] = choice
        print(
            f"Provisional {m['label']} · {choice['target']:.3f} m · worst miss {choice['worst']} px · {path}",
            flush=True,
        )


def render_compromise(batch, reports, folder, dest):
    """Render the shared estimate separately from the exact independent fits."""
    import shutil

    from construction import parts
    from geometry_studio import prepare, render

    alternatives = {}
    for i, report in reports.items():
        if choice := report.get("compromise"):
            view = batch[str(i)]
            owner = choice["owners"][str(i)]
            alternatives[str(i)] = view | {
                "objects": view["objects"] | {owner: choice["geometry"][str(i)]}
            }
    if not alternatives:
        return
    out = folder / "compromise"
    prepare(out, {})
    kinds = {r[0] for v in alternatives.values() for r in v["objects"].values()}
    render(
        {"views": alternatives, "parts": {k: parts(k) for k in sorted(kinds)}},
        out,
        preview=True,
        cache=out / "captures",
    )
    for i in alternatives:
        shutil.copy(out / f"independent-{i}.webp", dest / f"compromise-{i}.webp")
