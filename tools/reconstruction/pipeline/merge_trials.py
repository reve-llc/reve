"""Evaluate shared corrections on all affected views before replacing the candidate."""

import numpy as np
from entry_fit import entry_candidates, hardware_fit
from geometry_first import evaluate
from geometry_quality import contact_fit, physical_errors, regressions
from oven_fit import oven_candidates
from roof_fit import return_fit, roof_fit
from sofa_fit import sofa_candidates
from stool_fit import stool_candidates
from suite_fit import suite_candidates
from table_fit import table_candidates

PILOT = (4, 8, 7, 10)


def test_views(lock, views, ids):
    results = {}
    for i in ids:
        v = views[i]
        world = lock["objects"] if i != 7 else lock["objects"] | lock["open"]
        rows = evaluate(v, world, lock["cameras"][str(i)])
        original = {m["number"] for m in v["marks"] if m["original"]}
        results[i] = {j: r for j, r in rows.items() if j in original}
    return results


def overlap(rows):
    return float(np.mean([r["iou"] for r in rows.values()]))


def losses(previous, trial):
    return {
        str(i): issues
        for i, rows in trial.items()
        if (issues := regressions(previous[i], rows))
    }


def rank(rows):
    """Prefer recovery of the weakest views and resolving disjoint observations."""
    scores = [overlap(v) for v in rows.values()]
    zeros = sum(not r["iou"] for v in rows.values() for r in v.values())
    return sum(scores) + min(scores) - 0.008 * zeros


def compare_trials(views, lock):
    # A raw merge is a proposal. Never promote it just for scoring highest.
    inventory = set(lock["objects"])
    log = []
    lock["objects"] = contact_fit(lock["objects"])
    lock["objects"].update(roof_fit(lock["objects"]))
    lock["objects"].update(return_fit(lock["objects"]))
    # Align the boundary with the exterior face of the suite wall.
    wall = lock["objects"]["porch.boundarywall"]
    end = wall[1] + wall[4] / 2
    start = 13.1
    lock["objects"]["porch.boundarywall"] = [
        wall[0],
        (start + end) / 2,
        *wall[2:4],
        end - start,
        *wall[5:],
    ]
    objects = lock["objects"]
    # Keep mirrors in front of the wall independently of the cabinet hypothesis.
    wall = objects["suite.eastwall"]
    for key in ("suite.mirrorNear", "suite.mirrorFar"):
        row = objects[key]
        objects[key] = [row[0], wall[1] - (wall[4] + row[6]) / 2 - 0.003, *row[2:]]
    # The camera in 3 looks along the transparent shower screen. Its exposed
    # edge is a glass edge, not a solid full-height mullion across the vanity.
    objects["suite.screen.edge"] = ["glass", *objects["suite.screen.edge"][1:]]
    # Adjacent wall runs have fixed endpoints. Independent span estimates
    # can leave sunlight showing through a ceiling or an interior corner.
    floor = objects["laundry.floor"]
    rear = objects["laundry.rearwall"]
    start = floor[1] - floor[4] / 2
    post = objects["laundry.post"]
    end = post[1] + post[4] / 2
    objects["laundry.rearwall"] = [
        rear[0],
        (start + end) / 2,
        rear[2],
        rear[3],
        end - start,
        objects["laundry.ceiling"][2] - rear[2],
        *rear[6:],
    ]
    # Keep the storage rack clear of the closed door's inner face.
    rack = objects["entry.rack"]
    leaf = objects["entry.door"]
    objects["entry.rack"] = [
        rack[0],
        leaf[1] - (leaf[6] + rack[4]) / 2 - 0.03,
        *rack[2:],
    ]
    # Leave missing surfaces visible. Guessed ceiling caps can mask
    # disagreement between surveyed openings and their roof supports.
    base = test_views(lock, views, views)
    hardware = hardware_fit(lock["open"])
    opened = lock | {
        "open": {k: hardware.get(k, row) for k, row in lock["open"].items()}
    }
    result = test_views(opened, views, [7])
    if not losses(base, result) and overlap(result[7]) > overlap(base[7]):
        lock = opened
        base.update(result)
    other = [i for i in views if i not in PILOT]
    for name, generate in [
        ("oven", oven_candidates),
        ("tap", tap_candidates),
        ("drape", drape_candidates),
        ("guitar", guitar_candidates),
        ("stools", stool_candidates),
        ("entry", entry_candidates),
        ("table", table_candidates),
        ("sectional", sofa_candidates),
        ("vanity", suite_candidates),
    ]:
        best = rank(base)
        choice = None
        for index, patch in enumerate(generate(lock["objects"], lock["cameras"])):
            if additions := patch.keys() - inventory:
                log.append(
                    {
                        "assembly": name,
                        "trial": index,
                        "selected": False,
                        "veto": {"unreviewed": sorted(additions)},
                        "changes": {},
                    }
                )
                continue
            candidate = lock | {"objects": contact_fit(lock["objects"] | patch)}
            if name == "entry":
                candidate["objects"].update(return_fit(candidate["objects"]))
            results = test_views(candidate, views, PILOT)
            faults = losses(base, results)
            physical = physical_errors(candidate["objects"])
            prior = physical_errors(lock["objects"])
            new = {
                k
                for k, issues in physical.items()
                if set(issues) - set(prior.get(k, []))
            }
            if new:
                faults["contact"] = sorted(new)
            record = {
                "assembly": name,
                "trial": index,
                "veto": faults,
                "selected": False,
            }
            log.append(record)
            if not faults:
                results.update(test_views(candidate, views, other))
                faults.update(losses(base, results))
            record["changes"] = {
                str(i): round(overlap(r) - overlap(base[i]), 4)
                for i, r in results.items()
            }
            if not faults and rank(results) > best:
                best = rank(results)
                choice = candidate, results, record
        if choice:
            lock, base, record = choice
            record["selected"] = True
    if set(lock["objects"]) != inventory:
        raise ValueError("Merge changed the reviewed inventory")
    lock["trials"] = log
    lock["physical"] = physical_errors(lock["objects"])
    return lock, {
        i: evaluate(
            v,
            lock["objects"] | (lock["open"] if i == 7 else {}),
            lock["cameras"][str(i)],
        )
        for i, v in views.items()
    }


def tap_candidates(objects, cameras):
    tap = objects["kitchen.tap"]
    for dx in (0.12, 0.22):
        yield {"kitchen.tap": [tap[0], tap[1] + dx, *tap[2:]]}


def drape_candidates(objects, cameras):
    row = objects["dining.curtain.north"]
    yield {"dining.curtain.north": [row[0], row[1] + 0.07, *row[2:]]}


def guitar_candidates(objects, cameras):
    # The instrument and its neck sit together beside the office shelving.
    for dx in (0.22, 0.36):
        yield {
            k: [objects[k][0], objects[k][1] + dx, *objects[k][2:]]
            for k in ("office.guitar", "office.guitarneck")
        }
