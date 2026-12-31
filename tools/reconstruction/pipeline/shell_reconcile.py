"""Try one common structural assembly across all its photos, inside Stage 1."""

import argparse
from functools import lru_cache
from itertools import product

import cross_calibration
import entrance_fit
import hip_fit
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
from shell_quality import (
    gable_piercings,
    inspect_shell,
    roof_disagreements,
    same_finished_member,
    shared_member_conflicts,
)
from shell_reviewer import SCHEMA, review

STAGE = OUT / "geometry-stages/shell"
SEAM_CONFLICT = "Office hip cut or beam still differs at west roof joint"
PROMPT = """You own one disputed structural assembly across all listed cameras.
Each pair is original then independent shell. Doors and windows are solid.
Compare the named members only. Inspect which original supports each joint.
The trials list edits already tested and reasons for rejection. Pixel residuals
are excess beyond measured bands. Cameras stay fixed. In the office, a
shared slope drives the gables, hip timber, ridge bearing and rafter ends.
The seam and diagonal may remain disputed until the west slope agrees.
The kitchen return carries the attached landing, beam and soffit ends.
If supported, fix the shared assembly yourself with one update per changed ID
relative to base, in metres [x,baseY,z,width,height,depth,yawDeg,rollDeg].
The same change applies everywhere. Preserve all contacts. Never add or remove
members. If the evidence is incompatible, return blocked with the specific
visible contradiction or occlusion. A local match cannot approve a group.
Do not use tools."""


@lru_cache(maxsize=1)
def hip_profile():
    return yaml.safe_load((PROP / "architecture/office-hip.yaml").read_text())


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
    if wall:
        view = view | {"wall_runs": return_fit.move_runs(view, rows)}
        rows = rows | return_fit.move_bearings(view, rows)
    # Recompute the seam from *both* proposed slopes. Do not carry a
    # donor's beam centre or rafter lengths into a different roof joint.
    if hip_fit.HIP in view["objects"] and (
        hip_fit.WEST in rows or (hip_fit.HIP in rows and hip_fit.TIMBER not in rows)
    ):
        view = hip_fit.refit(view, rows, hip_profile())
        rows = {k: g for k, g in rows.items() if k not in view["objects"]}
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
    return apply_changes(view, edits)


def inspect_trial(view, before, candidate):
    after = inventory(candidate)
    coverage = inspect_shell(candidate)
    faults = [e["label"] for e in coverage["profileErrors"]]
    if hip_fit.HIP in candidate["objects"]:
        faults.extend(
            hip_fit.edge_issues(
                candidate["photo"], coverage["measuredBeams"], hip_profile()
            )
        )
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


def unchanged_roof_disputes(before, after):
    """A new hip changes the point of maximum separation on an old west slope.
    Compare the discrepancies themselves, independent of that point's label.
    """

    def gaps(views):
        return {
            (key, i, j): abs(y1 - y2)
            for key, i, j, _, y1, y2, *_ in roof_disagreements(views)
        }

    old = gaps(before)
    current = gaps(after)
    return {k for k, _, _ in current} - {
        pair[0] for pair, value in current.items() if value > old.get(pair, 0) + 1e-7
    }


def experiment(views, before, rows, samples, controls, wall_keys=()):
    """Apply atomically in memory. No trial may write a verdict or replace a fit."""
    reasons, dirty, trial, dependencies = {}, {}, {}, {}
    for i, v in views.items():
        try:
            candidate = rebuild(v, rows, wall_keys)
            issues, dirty[i] = inspect_trial(v, before[i], candidate)
            dependencies[i] = {
                k: g[:9]
                for k, g in candidate["objects"].items()
                if k not in rows and v["objects"].get(k, [])[:9] != g[:9]
            }
            for key in lost_joints(
                v["objects"], candidate["objects"], rows.keys() | dependencies[i].keys()
            ):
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
        unchanged = unchanged_roof_disputes(views, trial)
        # Classify finished-cut conflicts separately from plane disagreements.
        joints = shared_member_conflicts(trial) if hip_fit.HIP in rows else {}
        for i in trial:
            for key, issues in conflicts[i].items():
                # Never blame a local edit for an unchanged neighbouring dispute.
                if key not in rows and key in unchanged:
                    continue
                if joints and key in (hip_fit.HIP, hip_fit.TIMBER):
                    # Both finished members are checked together below.
                    issues = [s for s in issues if s not in joints[i].get(key, [])]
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
    if hip_fit.HIP in rows and len(trial) == len(views):
        peers = {
            i: v["objects"] for i, v in trial.items() if hip_fit.HIP in v["objects"]
        }
        if peers:
            reference = next(iter(peers.values()))
            if any(
                not same_finished_member(reference[k], o[k])
                for k in (hip_fit.HIP, hip_fit.TIMBER)
                for o in peers.values()
            ):
                for i in peers:
                    reasons.setdefault(i, []).append(SEAM_CONFLICT)
    return {
        "dependencies": dependencies,
        "supportChanges": {
            i: {
                k: v[k]
                for k in ("wall_runs", "rafter_bearings")
                if v.get(k) != views[i].get(k)
            }
            for i, v in trial.items()
        },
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


def entrance_trial(all_views, folder, capture):
    """Test a local repair without requiring the entire roof to move with it."""
    profile = yaml.safe_load((PROP / "architecture/entrance-pitch.yaml").read_text())
    # Include every linked camera, even Kitchen which has no entry.pitch.
    links = cross_calibration.read_links(all_views)
    photos = set(profile["braces"])
    while True:
        peers = photos.union(
            *(r["photos"] for r in links if photos & r["photos"].keys())
        )
        if peers == photos:
            break
        photos = peers
    views = {i: all_views[i] for i in sorted(photos)}
    links = [r for r in links if r["photos"].keys() <= photos]
    lines = sightlines(views)
    fit = entrance_fit.Entrance(views, profile)
    report = {"before": entrance_fit.gaps(views)}
    try:
        trial = cross_calibration.propose(views, links, lines, structure=fit)
        if trial is None:
            raise ValueError("Camera fit did not converge")
        _, rejected, _ = cross_calibration.validate(
            trial, links, lines, cameras_only=True
        )
        if not rejected:
            _, rejected, _ = cross_calibration.validate(trial, links, lines)
        report["proposedPoses"] = {i: v["pose"] for i, v in trial.items()}
    except ValueError as exc:
        rejected = {"fit": [str(exc)]}
    report["cameraRejection"] = rejected
    if rejected:
        trial = fit.fixed(views)
    report["mode"] = "fixed" if rejected else "joint"
    report["after"] = entrance_fit.gaps(trial)
    report["edgeErrorsPx"] = (fit.errors(trial) * fit.marks[:, 2]).tolist()
    failures = {}
    if max(abs(fit.errors(trial))) > 1:
        failures[4] = ["Bench wall pitch outside observed edge bands"]
    for pair, gap in report["after"].items():
        if gap > report["before"].get(pair, 0) + 1e-7:
            failures[pair] = ["Entrance roof disagreement increased"]
    if "4-7" in report["after"]:
        failures["4-7"] = ["Dining and Hall still disagree"]
    for i, keys in profile["braces"].items():
        old, new = views[i], trial[i]
        members = ["entry.pitch", "entry.tie", *keys]
        issues, dirty = inspect_trial(old, inventory(old), new)
        for key in lost_joints(old["objects"], new["objects"], set(members)):
            issues.append(f"Lost assembly contact with {key}")
        if issues:
            failures.setdefault(i, []).extend(issues)
        report.setdefault("members", {})[i] = {k: new["objects"][k] for k in members}
        report.setdefault("affected", {})[i] = dirty
        if capture:
            image = render_revision(new, folder / "render")
            report.setdefault("renders", {})[i] = image.name
    report["rejected"] = failures
    report["locallySupported"] = not failures
    return report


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
    if name == "entrance":
        try:
            pitch = entrance_trial(all_views, folder, capture)
        except ValueError as exc:
            pitch = {"locallySupported": False, "rejected": {"fit": [str(exc)]}}
        report["entrancePitch"] = pitch
        print(
            "Entrance plane supported locally",
            pitch["locallySupported"],
            "· remaining gaps in metres",
            pitch.get("after", {}),
            flush=True,
        )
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

    if hip_fit.HIP in group["members"]:
        for plane in hip_fit.alternatives(views, hip_profile()):
            attempt(f"coupled office {plane[8]:.3f} degrees", {hip_fit.HIP: plane})
            result = attempts[-1]
            # Keep the distinction between a common roof plane and an
            # unresolved final cut against independently fitted west slopes.
            result["planeSupported"] = not any(
                reason != SEAM_CONFLICT
                for reasons in result["rejected"].values()
                for reason in reasons
            )
            if result["planeSupported"]:
                if result["rejected"]:
                    print(
                        "Office plane supported locally · west joint unresolved",
                        flush=True,
                    )
                break
    for source, rows in proposals(views, group, samples):
        if len(attempts) >= LIMIT - 1 and visual:
            break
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
        if args.review:
            from stage_progress import record_search

            record_search(CACHE, stage, reports, results)
        print(
            f"{sum(not r['rejected'] for r in results)}/{len(results)} combinations ready for review · {path}"
        )


if __name__ == "__main__":
    main()
