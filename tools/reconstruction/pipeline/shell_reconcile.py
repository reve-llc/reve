"""Try one common structural assembly across all its photos, inside Stage 1."""

import argparse
from itertools import product

import return_fit
import yaml
from geometry import OUT, PROP, read, save
from geometry_first import CACHE
from geometry_stages import shared_evidence
from scene import digest, order
from shell_assignments import checked_images
from shell_connectivity import contact
from shell_loop import (
    LIMIT,
    affected,
    apply_changes,
    check_geometry,
    check_reply,
    coverage_faults,
    inventory,
    newly_hidden,
    render_revision,
)
from shell_quality import gable_piercings, inspect_shell
from shell_reviewer import SCHEMA, review

STAGE = OUT / "geometry-stages/shell"
PROMPT = """You own one disputed structural assembly across all listed cameras.
Each pair is original then independent shell. Doors and windows are solid.
Compare the named members only. Inspect which original supports each joint.
The trials list edits already tested and reasons for rejection. Pixel residuals
are excess beyond measured bands. Keep the cameras and neighbours fixed.
If supported, fix the shared assembly yourself with one update per changed ID
relative to base, in metres [x,baseY,z,width,height,depth,yawDeg,rollDeg].
The same change applies everywhere. Preserve all contacts. Never add or remove
members. If the evidence is incompatible, return blocked with the specific
visible contradiction or occlusion. A local match cannot approve a group.
Do not use tools."""


def stock(view, group):
    return {k: view["objects"][k][:9] for k in group["members"] if k in view["objects"]}


def proposals(views, group, samples):
    if samples:
        template = stock(views[group["template"]], group)
        for i, v in views.items():
            yield (
                f"footprint {i:02}",
                return_fit.assemble(template, return_fit.footprint(v["objects"])),
            )
        shape = return_fit.fit(views, samples)
        if shape:
            yield "joint corners", return_fit.assemble(template, shape)
    else:
        whole, partial = {}, {}
        for i, v in views.items():
            rows = stock(v, group)
            target = whole if len(rows) == len(group["members"]) else partial
            target[i] = rows
        for i, rows in whole.items():
            yield f"assembly {i:02}", rows
        # Include partial surveys as well. Use the specified complete
        # inventory for pieces that cannot be observed from that camera.
        if partial:
            donor = group["complete_from"]
            for i, rows in partial.items():
                yield f"assembly {i:02} + {donor:02}", whole[donor] | rows


def rebuild(view, rows, wall_keys):
    wall = wall_keys and "p04.returnGable" in view["objects"]
    edits = []
    for key, g in rows.items():
        old = view["objects"].get(key)
        if old is None and not (wall and key in wall_keys):
            # A camera which only covers one roof slope need not gain a second.
            continue
        if old is None or old[:9] != g:
            edits.append(
                {
                    "action": "update" if old else "add",
                    "owner": key,
                    "kind": g[0],
                    "transform": g[1:],
                }
            )
    candidate = apply_changes(view, edits)
    if wall:
        candidate["wall_runs"] = return_fit.move_runs(view, rows)
    return candidate


def inspect_trial(view, before, candidate):
    after = inventory(candidate)
    coverage = inspect_shell(candidate)
    faults = [e["label"] for e in coverage["profileErrors"]]
    if reason := coverage_faults(coverage):
        faults.append(reason)
    for errors in gable_piercings(candidate["objects"]).values():
        faults.extend(errors)
    try:
        check_geometry(before, after)
        hidden = newly_hidden(view, candidate, before, after)
        if hidden:
            faults.append(f"New occlusions {hidden}")
    except ValueError as exc:
        faults.append(str(exc))
    return faults, sorted(affected(before, after, candidate["parents"]))


def lost_joints(before, after, members):
    """Retain contact with neighbours even when the whole group is grounded."""

    def neighbours(objects):
        return {
            key
            for key in objects.keys() - members
            if any(
                contact(tuple(objects[key]), tuple(objects[part]))[0]
                for part in objects.keys() & members
            )
        }

    return sorted(neighbours(before) - neighbours(after))


def experiment(views, before, rows, samples, controls, wall_keys=()):
    """Apply atomically in memory. No trial may write a verdict or replace a fit."""
    reasons, dirty, trial = {}, {}, {}
    for i, v in views.items():
        try:
            candidate = rebuild(v, rows, wall_keys)
            issues, dirty[i] = inspect_trial(v, before[i], candidate)
            for key in lost_joints(v["objects"], candidate["objects"], rows.keys()):
                issues.append(f"Lost assembly contact with {key}")
            trial[i] = candidate
        except ValueError as exc:
            issues = [str(exc)]
        if issues:
            reasons[i] = issues
    errors = {}
    if samples:
        errors = return_fit.residuals(views, samples, return_fit.footprint(rows))
        for i in return_fit.outside(views, samples, return_fit.footprint(rows)):
            reasons.setdefault(i, []).append("Corner outside measured bands")
    if len(trial) == len(views):
        ranges, conflicts = shared_evidence(trial, controls)
        _, previous = shared_evidence(views, [])
        for i in trial:
            for key, issues in conflicts[i].items():
                # Never blame a local edit for an unchanged neighbouring dispute.
                new = [
                    s
                    for s in issues
                    if key in rows or s not in previous[i].get(key, [])
                ]
                if new:
                    reasons.setdefault(i, []).extend(new)
            for line in ranges[i]:
                if line["conflict"] and (line.get("end") or {}).get("owner") in rows:
                    reasons.setdefault(i, []).append(line["label"])
    return {
        "stock": rows,
        "errors": errors,
        "rejected": reasons,
        "affected": dirty,
    }, trial


def group_review(name, views, group, stage, attempts, folder):
    """One scoped reviewer can diagnose and submit a new shared transform."""
    images = []
    context = {}
    for i, v in views.items():
        entry = stage[str(i)]
        images.extend(checked_images(STAGE, entry["images"]))
        context[i] = {"room": v["room"], "pose": v["pose"], "local": stock(v, group)}
    packet = {
        "group": name,
        "photos": context,
        "base": attempts[-1]["stock"],
        "trials": [
            {
                "source": a["source"],
                "errors": a["errors"],
                "rejected": {i: r[:4] for i, r in a["rejected"].items()},
            }
            for a in attempts
        ],
    }
    token = digest([PROMPT, SCHEMA, packet, [stage[str(i)]["token"] for i in views]])
    path = folder / f"review-{token}.json"
    if not path.exists():
        save(path, review(packet, images, PROMPT, SCHEMA))
    reply = read(path)
    check_reply(reply, group["members"])
    rows = packet["base"].copy()
    for edit in reply["changes"]:
        if edit["action"] != "update" or edit["kind"] not in (
            "keep",
            rows[edit["owner"]][0],
        ):
            raise ValueError("Group review can only move or resize existing members")
        key = edit["owner"]
        rows[key] = [rows[key][0], *edit["transform"]]
    return reply, rows


def sightlines(views):
    return [
        m
        for m in yaml.safe_load(
            (PROP / "architecture/shell-sightlines.yaml").read_text()
        )
        if m["photos"].keys() <= views.keys()
    ]


def reconcile(name, group, all_views, stage, folder, *, visual=False, capture=False):
    views = {i: v for i, v in sorted(all_views.items()) if stock(v, group)}
    if len(views) < 2:
        raise ValueError(f"Missing views for {name}")
    folder.mkdir(parents=True, exist_ok=True)
    for i, v in views.items():
        entry = stage[str(i)]
        objects = {j["owner"]: j["geometry"] for j in entry["jobs"].values()}
        if objects != v["objects"] or entry["phase"] != "shell":
            raise ValueError(f"Rebuild Stage 1 before reconciling photo {i}")
        cov = entry["coverage"]
        if coverage_faults(cov) or cov.get("cameraErrors") or cov["profileErrors"]:
            raise ValueError(f"Repair local shell {i} first")
    controls = sightlines(views)
    samples = return_fit.measurements(views, group) if group.get("corners") else []
    before = {i: inventory(v) for i, v in views.items()}
    attempts = []
    report = {"photos": list(views), "trials": attempts, "status": "unresolved"}
    if samples:
        report["leaveOneOut"] = {
            i: return_fit.residuals(views, samples, a)
            for i in views
            if (a := return_fit.fit(views, samples, skip=i))
        }

    def attempt(source, rows):
        if len(attempts) >= LIMIT or any(a["stock"] == rows for a in attempts):
            return
        result, trial = experiment(
            views, before, rows, samples, controls, group["members"] if samples else ()
        )
        result["source"] = source
        attempts.append(result)
        failures = list(result["rejected"])
        print(
            f"{name} · {source} · rejected in {failures}"
            if failures
            else f"{name} · {source} · needs review",
            flush=True,
        )
        if not failures:
            report["status"] = "needs review"
        if capture or not failures:
            for i, v in trial.items():
                image = render_revision(v, folder / "render")
                result.setdefault("renders", {})[i] = image.name

    for source, rows in proposals(views, group, samples):
        attempt(source, rows)
    if not attempts:
        raise ValueError(f"No complete source for {name}")
    path = folder / "result.json"
    save(path, report)
    if visual and len(attempts) < LIMIT:
        reply, rows = group_review(name, views, group, stage, attempts, folder)
        report["review"] = reply
        if reply["changes"]:
            attempt("group reviewer", rows)
        save(path, report)
    return report


def snapshot(entry, folder):
    path = folder / entry["token"] / "shell.json"
    if path.exists():
        view = read(path)
        if view["photo"] == entry["photo"] and entry.get(
            "reconciliationInput"
        ) == digest(view):
            return view
    raise ValueError(f"Rebuild Stage 1 for photo {entry['photo']} before reconciling")


def combine(views, groups, reports):
    """Try the groups together, including alternatives that failed in isolation.

    Apply all edits before deriving even the first cut. A shared wall, hip or
    ridge can make a previously rejected neighbour fit, and vice versa.
    """
    subset = {
        i: views[i] for i in sorted({i for r in reports.values() for i in r["photos"]})
    }
    before = {i: inventory(v) for i, v in subset.items()}
    controls = sightlines(subset)
    wall = groups["return"]
    samples = return_fit.measurements(subset, wall)
    results = []
    for selection in product(*(r["trials"] for r in reports.values())):
        rows = {}
        for choice in selection:
            if rows.keys() & choice["stock"].keys():
                raise ValueError("Two groups claim the same member")
            rows.update(choice["stock"])
        sources = {
            name: choice["source"]
            for name, choice in zip(reports, selection, strict=True)
        }
        # A failed finite cut cannot produce a solid. Avoid rendering or
        # issuing reviews for those combinations.
        failures = {}
        for i, v in subset.items():
            try:
                rebuild(v, rows, wall["members"])
            except ValueError as exc:
                failures[i] = [str(exc)]
        if failures:
            results.append({"sources": sources, "rejected": failures})
            continue
        result, _ = experiment(subset, before, rows, samples, controls, wall["members"])
        results.append({"sources": sources, **result})
    return results


def main():
    groups = yaml.safe_load((PROP / "architecture/shell-groups.yaml").read_text())
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--group", choices=groups)
    parser.add_argument("--review", action="store_true")
    parser.add_argument("--capture", action="store_true")
    args = parser.parse_args()
    stage = read(STAGE / "stages.json")
    views = {i: snapshot(stage[str(i)], CACHE / "stages/shell") for i in order}
    reports = {}
    for name, group in groups.items():
        if args.group and name != args.group:
            continue
        folder = CACHE / "reconciliation" / name
        report = reconcile(
            name, group, views, stage, folder, visual=args.review, capture=args.capture
        )
        reports[name] = report
        print(name, report["status"], folder / "result.json", flush=True)
    if not args.group:
        results = combine(views, groups, reports)
        path = CACHE / "reconciliation" / "combined.json"
        save(path, results)
        print(
            f"{sum(not r['rejected'] for r in results)}/{len(results)} combinations ready for review · {path}"
        )


if __name__ == "__main__":
    main()
