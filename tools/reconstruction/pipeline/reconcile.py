"""Register in the layout frame and evaluate joint hypotheses before locking."""

from collections import defaultdict

import numpy as np
from geometry_first import evaluate, refine, score
from metrics import polygon
from object_agent import GRID, moved
from scene import digest

LEAF = ("entry.door", "entry.pull", "entry.lock")


def translated(row, delta):
    moved_row = [row[0], *np.add(row[1:4], delta).tolist(), *row[4:]]
    # Cut planes use world coordinates and must travel with the solid.
    if row[0] in ("panel", "roof", "beam"):
        for j in range(9, len(row), 4):
            moved_row[j + 3] -= float(np.dot(row[j : j + 3], delta))
    return moved_row


def estimates(views):
    options = defaultdict(list)
    # Entrance is a schematic inset. Register its closed door with the hall.
    offset = np.subtract(
        views[4]["objects"]["entry.door"][1:4], views[9]["objects"]["entry.door"][1:4]
    )
    # Keep the detached laundry clear of the newly registered exterior apron.
    offsets = {"9": offset.tolist(), "5": [5, 0, 0]}
    for i, v in views.items():
        for mark in v["marks"]:
            if not mark.get("id"):
                continue
            k = mark["id"]
            if i == 7 and k in LEAF:
                continue
            record = v["objects"][k]
            if str(i) in offsets:
                record = translated(record, offsets[str(i)])
            area = polygon(GRID, mark["outline"]).sum()
            weight = (1 + np.sqrt(area)) * (0.1 + mark["history"][-1].get("iou", 0))
            options[k].append((weight, i, record))
    return options, offsets


def blend(rows):
    weights, _ids, records = zip(*sorted(rows, reverse=True))
    ref = records[0]
    if any(
        r[0] != ref[0]
        or len(r) > 9  # An averaged slab would invalidate its world-space cuts.
        or abs((r[7] - ref[7] + 180) % 360 - 180) > 35
        or np.linalg.norm(np.subtract(r[1:4], ref[1:4])) > 0.65
        for r in records
    ):
        return ref
    values = np.array([r[1:] for r in records], float)
    values[:, 6] = ref[7] + (values[:, 6] - ref[7] + 180) % 360 - 180
    return [ref[0], *np.average(values, axis=0, weights=weights).tolist()]


def supported_cap(options, objects):
    """Keep the gable from the observation that supplied its bearing wall."""
    wall, cap = "entry.benchwall", "entry.gable"
    caps = {i: row for _, i, row in options[cap]}
    for _, i, row in options[wall]:
        if row == objects[wall] and i in caps:
            return caps[i]
    return objects[cap]


def scene(lock, i):
    return lock["objects"] | (lock["open"] if i == 7 else {})


def reconcile(views):
    if set(views) != set(range(1, 15)) or any(v["round"] != 7 for v in views.values()):
        raise ValueError("All 14 independent reviews required")
    from geometry_stages import require_previous
    from merge_trials import compare_trials, losses

    for i, view in views.items():
        require_previous(view, "merge", i)

    reference = {
        i: {m["number"]: m["history"][-1] for m in v["marks"] if m["original"]}
        for i, v in views.items()
    }

    def regressions(checks):
        return losses(
            reference,
            {i: {j: rows[j] for j in reference[i]} for i, rows in checks.items()},
        )

    options, offsets = estimates(views)
    movable = {k: views[7]["objects"][k] for k in LEAF}
    versions = []
    for name, choose in [
        ("strongest observation", lambda rows: max(rows)[2]),
        ("weighted consensus", blend),
    ]:
        objects = {k: choose(rows) for k, rows in options.items()}
        objects["entry.gable"] = supported_cap(options, objects)
        # The independent return crosses camera 13. Restore the mapped doorway.
        objects["bedroom.rightReturn"] = [
            "panel",
            9.11,
            0.11,
            -6.92,
            2.78,
            3.24,
            0.08,
            0,
            0,
        ]
        # The courtyard tree lies beyond the roof, outside the bedroom footprint.
        objects["yard.tree"] = translated(objects["yard.tree"], [4.2, 0, -5.0])
        for k, rows in options.items():
            if len(rows) != 1:
                continue
            _, i, _record = rows[0]
            v = views[i]
            parent = v["parents"].get(k)
            if parent and len(options[parent]) > 1 and i != 9:
                objects[k] = moved(v["objects"], v["parents"], parent, objects[parent])[
                    k
                ]
        # Supports are constraints across views, including when a parent changed size.
        for child, parent in [
            ("kitchen.top", "kitchen.island"),
            ("kitchen.hob", "kitchen.top"),
            ("dining.runner", "dining.table"),
            ("dining.bowl", "dining.runner"),
            ("suite.counter", "suite.vanity"),
            ("suite.basinNear", "suite.counter"),
            ("suite.basinFar", "suite.counter"),
            ("porch.mat", "entry.porch"),
        ]:
            top = objects[parent][2] + objects[parent][5]
            objects[child] = translated(objects[child], [0, top - objects[child][2], 0])
        # The open and closed leaf share one slab. Carry the hardware with it.
        open_leaf = movable["entry.door"].copy()
        open_leaf[4:7] = objects["entry.door"][4:7]
        opened = moved(
            movable, {k: "entry.door" for k in LEAF[1:]}, "entry.door", open_leaf
        )
        lock = {
            "objects": objects,
            "open": opened,
            "cameras": {},
            "offsets": offsets,
            "strategy": name,
        }
        checks = {}
        for i, v in views.items():
            world = scene(lock, i)
            start = v["pose"]
            if str(i) in offsets:
                poses = [[*np.add(start[:3], offsets[str(i)]).tolist(), *start[3:]]]
            else:
                poses = [start, refine(v, world, start)]
            trials = [
                (score(result), p, result)
                for p in poses
                if (result := evaluate(v, world, p))
            ]
            _, lock["cameras"][str(i)], checks[i] = max(trials, key=lambda t: t[0])
        scores = [float(score(checks[i])) for i in views]
        versions.append(
            ((-len(regressions(checks)), sum(scores) + min(scores)), lock, checks)
        )
    _, lock, checks = max(versions, key=lambda t: t[0])
    lock, checks = compare_trials(views, lock)
    lock["regressions"] = regressions(checks)
    lock["round"] = 8
    lock["checks"] = {
        str(i): {str(k): r for k, r in rows.items()} for i, rows in checks.items()
    }
    lock["seal"] = digest([lock[k] for k in ("objects", "open", "cameras")])
    return lock


def verify(lock):
    if lock.get("round") != 8 or lock.get("seal") != digest(
        [lock[k] for k in ("objects", "open", "cameras")]
    ):
        raise ValueError("Reconciled geometry must be locked before appearance tuning")
