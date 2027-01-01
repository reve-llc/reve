"""Evaluate shared corrections on all affected views before replacing the candidate."""

import numpy as np
import site_plan
from assembly_fit import bound_view, dining_fit, shared_shell, validate_inventory
from bedroom_fit import bedroom_fit
from bedroom_roof_fit import bedroom_roof_fit
from ensuite_fit import register as register_suite
from entry_fit import entry_candidates, hardware_fit
from geometry_first import evaluate
from geometry_quality import contact_fit, physical_errors, regressions
from hall_fit import hall_fit
from laundry_fit import placements
from living_fit import fit_round
from oven_fit import oven_candidates
from porch_fit import landing
from porch_fit import porch_fit as register_porch
from reconcile import translated
from roof_fit import porch_fit, return_fit
from shower_fit import shower_fit
from sofa_fit import sofa_candidates
from stool_fit import stool_candidates
from table_fit import table_candidates
from terrace_fit import terrace_fit
from vanity_fit import vanity_fit
from window_fit import bath14

PILOT = (4, 8, 7, 10)


def test_views(lock, views, ids):
    results = {}
    for i in ids:
        v = bound_view(views[i], lock)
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


def compare_trials(views, lock, plan):
    # A raw merge is a proposal. Never promote it just for scoring highest.
    log = []
    lock["objects"] = contact_fit(lock["objects"])
    shared_shell(views, lock)
    bedroom_fit(views, lock)
    bedroom_roof_fit(views, lock)
    register_suite(lock, views)
    terrace_fit(views, lock)
    shower_fit(views, lock)
    bath14(lock)
    vanity_fit(views, lock)
    validate_inventory(views, lock)
    inventory = set(lock["objects"])
    lock["objects"].update(porch_fit(lock["objects"]))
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
    # The camera in 3 looks along the transparent shower screen. Its exposed
    # edge is a glass edge, not a solid full-height mullion across the vanity.
    objects["suite.screen.edge"] = ["glass", *objects["suite.screen.edge"][1:]]
    # Keep the sloped ceiling and its rear wall fitted together. Register
    # the fixtures using the same world translation as the room.
    laundry = views[5]["objects"].copy()
    placements(laundry)
    objects.update({k: translated(r, lock["offsets"]["5"]) for k, r in laundry.items()})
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
    # The living room and porch share the console. Fit the shelves and
    # seating first, then use the entrance survey to fix the pivot and apron.
    lock["objects"] = {key: row.copy() for key, row in lock["objects"].items()}
    fit_round(lock["objects"])
    lock["cameras"]["10"] = views[10]["pose"].copy()
    register_porch(views, lock)
    hall_fit(views, lock)
    landing(views, lock)
    dining_fit(lock)
    lock["objects"] = site_plan.apply(plan, lock["objects"], site=False)
    validate_inventory(views, lock)
    lock["trials"] = log
    lock["physical"] = physical_errors(lock["objects"])
    return lock, {
        i: evaluate(
            bound_view(v, lock),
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
