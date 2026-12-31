"""Review each fitted layer before exposing the next inventory to the solver."""

import shutil

import cv2 as cv
import yaml
from construction import parts
from cross_calibration import calibration_checkpoint, read_links, validate
from geometry import OUT, PROP, read, save
from geometry_quality import failures, physical_errors
from metrics import photo, polygon
from object_agent import PHASES, masks_for, measure
from roof_evidence import roof_comparisons
from scene import digest
from shell_connectivity import connections, contact_flags, floor_coverage
from shell_quality import (
    conflicting_edges,
    gable_piercings,
    inspect_shell,
    miter_profiles,
    render_shell,
    roof_crossings,
    shared_member_conflicts,
    shared_roof_conflicts,
    shared_wall_conflicts,
    wall_top_guides,
)
from shell_reviewer import (
    CHECKS,
    add_joint_evidence,
    locate_unsampled_beam,
    native_bounds,
    piece_token,
    request,
    visible_masks,
)
from solid import Camera
from survey_camera import sightline_ranges
from visual_review import fingerprint, verdict


def seal(view, phase):
    keys = [
        m["id"]
        for m in view["marks"]
        if "id" in m and PHASES[m["phase"]] <= PHASES[phase]
    ]
    objects = {k: view["objects"][k] for k in keys}
    if phase == "shell":
        objects.update(view.get("wall_sections", {}))
    return digest([view["photo"], view["pose"], phase, objects])


def require_previous(previous, phase, i):
    if phase == "shell":
        if previous:
            raise ValueError("Start with an empty scene")
        return
    order = (*PHASES, "review", "merge")
    parent = order[order.index(phase) - 1]
    expected = 7 if parent == "review" else PHASES[parent][-1]
    if (
        previous.get("photo") != i
        or previous.get("round") != expected
        or previous.get("phase") != parent
    ):
        raise ValueError(f"Photo {i} requires {parent} before {phase}")
    for name in PHASES:
        if name == phase:
            break
        expected_seal = seal(previous, name)
        deferred = previous.get("deferred", {}).get(name, {})
        if deferred:
            if (
                deferred.get("phase") != name
                or deferred.get("photo") != i
                or deferred.get("seal") != expected_seal
                or not deferred.get("reason")
            ):
                raise ValueError(f"Modified provisional {name} in photo {i}")
        elif previous.get("accepted", {}).get(name) != expected_seal:
            raise ValueError(f"Unverified or modified {name} in photo {i}")


def inspect_pieces(view):
    phase = view["phase"]
    shape = (300, 400)
    camera = Camera(view["pose"], shape, photo(view["photo"]).shape)
    objects = view["objects"]
    physics = physical_errors(objects)
    if phase == "shell":
        for key, flags in contact_flags(objects).items():
            physics.setdefault(key, []).extend(flags)
    jobs = {}
    for m, mask in zip(view["marks"], masks_for(view, objects, camera), strict=True):
        if m["phase"] != phase or "id" not in m:
            continue
        key = m["id"]
        flags = list(physics.get(key, []))
        result = None
        hidden_by = None
        if m["outline"]:
            ref = polygon(shape, m["outline"])
            result = measure(ref, mask)
            result["coverage"] = round(float((mask & ref).sum() / max(1, ref.sum())), 4)
            # Preserve the observed contour and the actual zero visibility.
            # Only accept an expected occlusion if the named wall alone
            # prevents this surface from reaching the marked pixels.
            if phase == "shell" and result["missing"] and (wall := m.get("behind")):
                without = objects.copy()
                del without[wall]
                probe = Camera(view["pose"], shape, photo(view["photo"]).shape)
                exposed = probe.render(without) == list(without).index(key) + 1
                if (exposed & ref).any():
                    hidden_by = wall
            if not hidden_by:
                flags.extend(failures(result))
        if phase in ("shell", "openings") and not all(
            h.get("trials") for h in m["history"]
        ):
            flags.append("Missing piece trials")
        if tuple(h["round"] for h in m["history"]) != PHASES[phase]:
            flags.append("Incomplete fitting history")
        contours, _ = cv.findContours(
            mask.astype("uint8"), cv.RETR_EXTERNAL, cv.CHAIN_APPROX_SIMPLE
        )
        jobs[m["agent"]] = {
            "name": m["name"],
            "number": m["number"],
            "owner": key,
            "geometry": objects[key],
            "hiddenBy": hidden_by,
            "history": m["history"],
            "outline": m["outline"],
            "visible": [
                cv.approxPolyDP(c, 0.6, True).ravel().tolist() for c in contours
            ],
            "scores": result,
            "flags": flags,
        }
    if {job["owner"] for job in jobs.values()} != {
        m["id"] for m in view["marks"] if "id" in m and m["phase"] == phase
    }:
        raise ValueError("Incomplete piece assignments")
    return jobs


def assess(
    view, jobs, token, answers, coverage=None, *, sightlines=(), camera_hold=False
):
    phase = view["phase"]
    view.setdefault("accepted", {}).pop(phase, None)
    view.get("deferred", {}).pop(phase, None)
    if (
        not isinstance(answers, dict)
        or answers.get("token") != token
        or not isinstance(answers.get("jobs"), dict)
    ):
        answers = {"jobs": {}}
    crossings = roof_crossings(view["objects"]) if phase == "shell" else {}
    blocked = 0
    for agent, job in jobs.items():
        answer = answers["jobs"].get(agent)
        job["decision"] = verdict(answer)
        if job["decision"] != "pending":
            job["evidence"] = answer["evidence"]
        # Report cross-camera problems separately. The local reviewer cannot
        # repair a disagreement between the underlying camera surveys.
        job.pop("surveyIssues", None)
        for other in crossings.get(job.get("owner"), []):
            job.setdefault("surveyIssues", []).append(f"Roof passes through {other}")
        for row in sightlines:
            if (
                row["conflict"]
                and row.get("end")
                and row["end"]["owner"] == job["owner"]
                and row["end"].get("measurement", {}).get("basis", "outside")
                == "outside"
            ):
                job.setdefault("surveyIssues", []).append(row["label"])
        blocked += bool(
            job["flags"] or job.get("surveyIssues") or job["decision"] != "pass"
        )
    if phase == "shell":
        coverage = coverage or inspect_shell(view)
        scene = answers.get("scene")
        if (
            camera_hold
            or coverage["pixels"]
            or any(row["conflict"] for row in sightlines)
            or crossings
            or coverage.get("detached")
            or coverage.get("cameraErrors")
            or coverage.get("profileErrors")
            or coverage["wallGaps"]
            or verdict(scene) != "pass"
            or any(
                not isinstance(scene.get(k), str) or not scene[k].strip()
                for k in CHECKS
            )
            or any(
                scene["reviewer"] == r["reviewer"]
                for r in answers["jobs"].values()
                if verdict(r) == "pass"
            )
        ):
            blocked = max(blocked, 1)
    if not blocked:
        view["accepted"][phase] = seal(view, phase)
    return blocked


def individual_inventory(view, jobs):
    """Keep group masks for scoring. Isolate the assigned solid for review."""
    inventory = {job["owner"]: job for job in jobs.values()}
    grouped = {
        m["id"]
        for m in view["marks"]
        if m.get("id") in inventory
        and set(m.get("include", ())) & view["objects"].keys()
    }
    if not grouped:
        return inventory
    _, ids, _ = render_shell(view)
    h, w = ids.shape
    for number, key in enumerate(view["objects"], 1):
        if key not in grouped:
            continue
        mask = (ids == number).astype("uint8")
        contours, _ = cv.findContours(mask, cv.RETR_EXTERNAL, cv.CHAIN_APPROX_SIMPLE)
        x, y, width, height = cv.boundingRect(mask)
        # The viewer uses a 400 × 300 drawing surface even for portrait photos.
        # Keep native bounds separately so subpixel slivers are never enlarged.
        inventory[key] = inventory[key] | {
            "visible": [
                (
                    (cv.approxPolyDP(c, 0.6, True).reshape(-1, 2) + 0.5)
                    * [400 / w, 300 / h]
                )
                .round(2)
                .ravel()
                .tolist()
                for c in contours
            ],
            "individual": {
                "pixels": int(mask.sum()),
                "bounds": [x, y, x + width - 1, y + height - 1] if width else [],
            },
        }
    return inventory


def add_reverse_view(packet, view, views, inventories, surveys, folder):
    """Give a hidden piece one visible reverse view of the identical shell."""
    (key,) = packet["editable"]
    if packet["inventory"][key][1]:
        return
    for ref in view.get("reference_photos", []):
        if (
            ref not in views
            or surveys.get(ref, {}).get("cameraErrors")
            or views[ref]["objects"] != view["objects"]
        ):
            continue
        peer = inventories[ref][key]
        if not peer["visible"]:
            continue
        packet["reverse_view"] = peer_view(
            ref, key, views, inventories, surveys, folder
        )
        return


def peer_view(ref, key, views, inventories, surveys, folder):
    h, w = photo(ref).shape[:2]
    return {
        "photo": ref,
        "size": [w, h],
        "bounds": inventories[ref][key]
        .get("individual", {})
        .get("bounds", native_bounds(inventories[ref][key], w, h)),
        "pose": views[ref]["pose"],
        "measured_beams": [
            row for row in surveys[ref]["measuredBeams"] if row[3] == key
        ],
        "images": {
            name: fingerprint(folder / name)
            for name in (f"photo-{ref}.webp", f"independent-{ref}.webp")
        },
    }


def add_disputed_view(packet, i, views, inventories, surveys, folder, roofs=()):
    """Only compare incompatible placements. A third view may agree with ours."""
    (key,) = packet["editable"]
    if "reverse_view" in packet:
        return
    # A landing can overlap its other estimate and have the same top
    # elevation while its measured front edge lies in a different place.
    disputed = {
        int(ref)
        for row in packet.get("joint_survey", [])
        if row["conflict"] and row["plane"][0] == "y"
        for ref in row["ranges"]
    }
    slopes = {r["peer"]: r for r in roofs if r["owner"] == key}
    candidates = {}
    for ref in views:
        if (
            ref == i
            or surveys.get(ref, {}).get("cameraErrors")
            or not inventories[ref].get(key, {}).get("visible")
        ):
            continue
        pair = {j: {"objects": {key: views[j]["objects"][key]}} for j in (i, ref)}
        if ref not in disputed and not (
            shared_wall_conflicts(pair)[i]
            or shared_roof_conflicts(pair)[i]
            or key in shared_member_conflicts({j: views[j] for j in (i, ref)})[i]
        ):
            continue
        x, y, u, v = native_bounds(inventories[ref][key], 400, 300)
        # Prefer a conflicting patch both cameras can see. A large visible
        # silhouette alone can belong to the other end of the same roof.
        sample = slopes.get(ref, {}).get("sample")
        candidates[ref] = (
            sample is not None,
            sample["gap"] if sample else 0,
            (u - x + 1) * (v - y + 1),
        )
    if candidates:
        ref = max(candidates, key=candidates.get)
        packet["disputed_view"] = peer_view(
            ref, key, views, inventories, surveys, folder
        ) | {"geometry": views[ref]["objects"][key]}
        if ref in slopes:
            packet["disputed_view"]["roof"] = slopes[ref]


def shared_evidence(views, measurements):
    ranges = sightline_ranges(views, measurements)
    walls = shared_wall_conflicts(views)
    roofs = shared_roof_conflicts(views)
    conflicts = {i: walls[i] | roofs[i] for i in views}
    for i, issues in shared_member_conflicts(views).items():
        for key, flags in issues.items():
            conflicts[i].setdefault(key, []).extend(flags)
    return ranges, conflicts


def check_cameras(views, cache):
    """Finish survey and calibration before rendering or issuing any reviews."""
    from geometry_first import independent

    measurements = yaml.safe_load(
        (PROP / "architecture/shell-sightlines.yaml").read_text()
    )
    ranges, conflicts = shared_evidence(views, measurements)
    reports, proposals = calibration_checkpoint(
        views, ranges, conflicts, measurements, cache
    )
    for proposal in proposals or []:
        # Discard all old trials for a changed pose. Keep the original fit
        # available until the refitted set passes together.
        trial = {
            i: independent(i, 2, cache, camera_pose=v["pose"])
            for i, v in proposal.items()
        }
        links = [l for l in read_links(views) if l["photos"].keys() <= trial.keys()]
        controls = [m for m in measurements if m["photos"].keys() <= trial.keys()]
        checks, failures, _ = validate(trial, links, controls)
        key = reports[next(iter(trial))]["checkpoint"]
        path = cache / "calibration" / f"{key}.json"
        save(
            path,
            read(path)
            | {
                "status": "rolled back" if failures else "accepted",
                "shellErrors": failures,
            },
        )
        for i in trial:
            if failures:
                reports[i].update(accepted=False, rejected=failures.get(i, []))
            else:
                reports[i].update(accepted=True, hold=False, checks=checks[i])
        if not failures:
            views.update(trial)
            ranges, conflicts = shared_evidence(views, measurements)
    from shell_compromise import settle_disputes

    settle_disputes(views, ranges, measurements, reports, cache)
    return reports, ranges, conflicts


def local_review_allowed(calibration, coverage):
    """Keep the independent fit reviewable without certifying the joint fit."""
    if not calibration.get("hold") or any(
        coverage.get(k)
        for k in ("pixels", "wallGaps", "profileErrors", "detached", "cameraErrors")
    ):
        return False
    if calibration.get("checkpoint"):
        return calibration.get("accepted") is False and bool(
            calibration.get("candidate")
        )
    # An isolated withheld landmark cannot steer a camera refit. Require
    # independent controls on two other features before using the local pose.
    checks = calibration.get("checks", [])
    failed = [c for c in checks if c["conflict"]]
    if calibration.get("stalled") or len(failed) != 1 or not failed[0]["checkOnly"]:
        return False
    controls = {c["group"] for c in checks if not c["checkOnly"]}
    verified = {c["group"] for c in checks if c["checkOnly"] and not c["conflict"]}
    return len((controls & verified) - {failed[0]["group"]}) >= 2


def check_stage(phase, views, cache, *, reviewed=None):
    from geometry_studio import STUDIO, prepare, render

    if phase == "shell":
        calibration, ranges, conflicts = check_cameras(views, cache)
    else:
        calibration, conflicts = {}, {}
    folder = cache / "stages" / phase
    prepare(folder, {})
    batch = {}
    kinds = set()
    for i, v in views.items():
        h, w = photo(i).shape[:2]
        batch[str(i)] = v | {"width": w, "height": h}
        kinds.update(row[0] for row in v["objects"].values())
        shutil.copy(OUT / f"photos/1018-{i:02}.webp", folder / f"photo-{i}.webp")
    render(
        {"views": batch, "parts": {k: parts(k) for k in sorted(kinds)}},
        folder,
        preview=True,
    )
    # Keep the dedicated stage preview separate from the last complete build.
    dest = OUT / "geometry-stages" / phase
    dest.mkdir(exist_ok=True, parents=True)
    shutil.copy(STUDIO / "stage.html", dest / "index.html")
    if phase == "shell":
        from shell_compromise import render_compromise

        render_compromise(batch, calibration, folder, dest)
    for filename in (
        "comparison.css",
        "marcellus-400-latin.woff2",
        "hanken-grotesk-latin.woff2",
    ):
        shutil.copy(folder / filename, dest / filename)
    report = {}
    assignments = {i: inspect_pieces(v) for i, v in views.items()}
    if phase == "shell":
        surveys = {i: inspect_shell(v) for i, v in views.items()}
        slopes = roof_comparisons(views)
        inventories = {
            i: {job["owner"]: job for job in jobs.values()}
            for i, jobs in assignments.items()
        }
        individual = {
            i: individual_inventory(views[i], jobs) for i, jobs in assignments.items()
        }
    for i, v in views.items():
        jobs = assignments[i]
        held = calibration.get(i, {}).get("hold", False)
        images = {}
        for mode in ("photo", "independent"):
            name = f"{mode}-{i}.webp"
            images[name] = fingerprint(folder / name)
            shutil.copy(folder / name, dest / name)
        coverage = surveys[i] if phase == "shell" else None
        if coverage and (coverage["pixels"] or coverage["wallGaps"]):
            print(
                f"Photo {i} · {coverage['pixels']} exposed pixels · wall gaps {coverage['wallGaps']}"
            )
        if coverage and coverage.get("detached"):
            print(f"Photo {i} · disconnected structural groups {coverage['detached']}")
        if coverage and coverage["profileErrors"]:
            print(f"Photo {i} · photo profile errors {coverage['profileErrors']}")
        references = {}
        if phase == "shell":
            for ref in v.get("reference_photos", []):
                name = f"photo-{ref}.webp"
                shutil.copy(OUT / f"photos/1018-{ref:02}.webp", folder / name)
                references[name] = fingerprint(folder / name)
        contexts = {}
        if phase == "shell":
            by_owner = inventories[i]
            snapshot = v | {
                "profile_errors": coverage["profileErrors"],
                "measured_faces": coverage.get("faceEdges", {}),
                "measured_beams": coverage["measuredBeams"],
            }
            contexts = {
                agent: request(snapshot, by_owner, job["owner"], None)
                for agent, job in jobs.items()
            }
            for context in contexts.values():
                add_reverse_view(context, v, views, inventories, surveys, folder)
        token = digest(
            [
                seal(v, phase),
                images,
                jobs,
                # A successful identity check concerns one member. A failed
                # trace still appears in the photo-wide profile errors.
                {k: v for k, v in coverage.items() if k != "beamTraces"}
                if coverage
                else coverage,
                references,
                v.get("photo_constraints"),
                v.get("wall_profiles"),
                v.get("beam_edges"),
                v.get("wall_tops"),
                contexts,
            ]
        )
        work = folder / token
        work.mkdir(exist_ok=True)
        packet = {
            "token": token,
            "phase": phase,
            "room": v["room"],
            "coverage": coverage,
            "photo": i,
            "images": images,
            "jobs": jobs,
        }
        if phase == "shell":
            # A group must reuse the exact posed shell that produced this pair.
            packet["reconciliationInput"] = digest(v)
            save(work / "shell.json", v)
        local_only = held and local_review_allowed(calibration[i], coverage)
        if coverage:
            if local_only:
                calibration[i]["localOnly"] = True
            for row in ranges[i]:
                if row["conflict"]:
                    print(
                        f"Photo {i} · {row['label']} · survey conflict {row['ranges']} · model {row['end']}"
                    )
            piercings = gable_piercings(v["objects"])
            crossings = roof_crossings(v["objects"])
            bases = floor_coverage(v["objects"])
            packet["survey"] = {
                "calibration": calibration[i],
                "beamJoins": v.get("beam_joins", []),
                "miters": miter_profiles(v),
                "partialBases": {k: f for k, f in bases.items() if f < 1},
                "roofCrossings": crossings,
                "roofComparisons": slopes[i],
                "gablePiercings": piercings,
                "sightlines": ranges[i],
                "conflicts": conflicts[i],
                "edgeComparisons": conflicting_edges(v, views, conflicts[i]),
                "size": [batch[str(i)]["width"], batch[str(i)]["height"]],
                "wallTops": wall_top_guides(v),
                "wallProfiles": v.get("wall_profiles", []),
                "beamEdges": v.get("beam_edges", []),
                "observations": v.get("photo_constraints", []),
                "evidence": v["evidence"],
            }
        # Supplemental evidence affects only the assigned piece. Changes to
        # the local shell or images still invalidate every review for this photo.
        tokens = {}
        mask = visible_masks(v) if phase == "shell" else None
        for agent, job in jobs.items():
            context = contexts.get(agent, {})
            if context and "individual" in individual[i][job["owner"]]:
                # Only the assigned member gets new visibility evidence. The
                # assembly's original outline and IoU still describe its group.
                job.update(individual[i][job["owner"]])
                context = contexts[agent] = request(
                    snapshot, individual[i], job["owner"], None
                )
                add_reverse_view(context, v, views, individual, surveys, folder)
            if context:
                locate_unsampled_beam(
                    context,
                    coverage["measuredBeams"],
                    mask,
                )
                add_joint_evidence(context, ranges[i])
                if supports := context.get("top_seats"):
                    job["topSeats"] = supports
                if trace := coverage.get("beamTraces", {}).get(job["owner"]):
                    context["beam_trace"] = trace
                if (owner := job["owner"]) in bases:
                    context["base_coverage"] = bases[owner]
            if coverage and (faults := piercings.get(job["owner"])):
                job["flags"].extend(faults)
                context["flags"][job["owner"]] = job["flags"]
            # Cross-view disagreements only affect this assignment. Include
            # them after hashing the local image, pose, geometry and jobs.
            if issues := conflicts.get(i, {}).get(job["owner"]):
                job["flags"].extend(issues)
                context["flags"][job["owner"]] = job["flags"]
            if issues or any(
                row["conflict"] and row["plane"][0] == "y"
                for row in context.get("joint_survey", [])
            ):
                add_disputed_view(
                    context, i, views, individual, surveys, folder, slopes[i]
                )
            if local_only:
                context["local_only"] = True
                choice = calibration[i].get("compromise")
                if choice and choice["owners"].get(str(i)) == job["owner"]:
                    context["provisional_end"] = {
                        k: choice[k]
                        for k in ("label", "target", "coordinate", "errors")
                    }
            tokens[agent] = piece_token(token, context)
        save(work / "queue.json", packet)
        # A reviewer can claim one job and submit one result without
        # overwriting the verdicts of concurrent reviewers.
        for agent, job in jobs.items():
            if (held and not local_only) or (coverage and coverage.get("cameraErrors")):
                continue
            save(
                work / f"piece-{job['number']}.json",
                {
                    "token": tokens[agent],
                    "agent": agent,
                    "images": images,
                    "job": job,
                    **({"context": contexts[agent]} if agent in contexts else {}),
                },
            )
        answers = {}
        for agent, job in jobs.items():
            path = work / f"verdict-{job['number']}.json"
            if path.is_file():
                row = read(path)
                if (
                    isinstance(row, dict)
                    and row.get("token") == tokens[agent]
                    and row.get("agent") == agent
                ):
                    answers[agent] = row
        decisions = {"token": token, "jobs": answers}
        if (
            phase == "shell"
            and not held
            and not coverage.get("cameraErrors")
            and all(verdict(answers.get(a)) == "pass" for a in jobs)
        ):
            # A new piece verdict invalidates the downstream whole-image review.
            scene_token = digest(decisions)
            agent = f"photo-{i:02}/scene"
            save(
                work / "scene.json",
                {
                    "agent": agent,
                    "token": scene_token,
                    "images": images,
                    "objects": v["objects"],
                    "instructions": "Use the source photo to check for missing pieces, invented pieces and incorrect relationships. Challenge every object. Revise the source inventory if needed.",
                    "context": request(snapshot, individual[i], None, None)
                    | {
                        "reference_photos": v.get("reference_photos", []),
                        "beam_traces": coverage.get("beamTraces", {}),
                        "roof_crossings": crossings,
                        "partial_bases": packet["survey"]["partialBases"],
                        "conflicts": conflicts[i],
                    },
                    "requiredEvidence": list(CHECKS),
                    "referenceImages": references,
                    "measuredBeams": coverage["measuredBeams"],
                    "sharedTraces": coverage["sharedTraces"],
                    "conflicts": conflicts[i],
                    "wallTops": wall_top_guides(v),
                    "beamEdges": v.get("beam_edges", []),
                    "wallProfiles": v.get("wall_profiles", []),
                    "photoConstraints": v.get("photo_constraints", []),
                    "pose": v["pose"],
                },
            )
            path = work / "verdict-scene.json"
            row = read(path) if path.exists() else {}
            if (
                isinstance(row, dict)
                and row.get("token") == scene_token
                and row.get("agent") == agent
            ):
                decisions["scene"] = row
            packet["scene"] = verdict(decisions.get("scene"))
            if packet["scene"] == "revise":
                packet["sceneEvidence"] = decisions["scene"]["evidence"]
        if reviewed is not None:
            audit = reviewed[i]
            if (
                phase == "shell"
                or audit["token"] != token
                or set(audit["jobs"]) != set(jobs)
            ):
                raise ValueError(f"Stale {phase} review for photo {i}")
            decisions = audit
            packet["scene"] = verdict(audit["scene"])
            packet["cycles"] = audit["cycles"]
        blocked = assess(
            v,
            jobs,
            token,
            decisions,
            coverage,
            sightlines=ranges[i] if coverage else (),
            camera_hold=held,
        )
        if phase != "shell" and reviewed is None:
            # Legacy individual approvals alone are insufficient even if there
            # are no active pieces. A whole-scene check can still find omissions.
            v["accepted"].pop(phase, None)
            blocked = max(1, blocked)
        if reviewed is not None:
            scene = decisions["scene"]
            if verdict(scene) == "pending" or any(
                j["decision"] == "pending" for j in jobs.values()
            ):
                raise ValueError("Incomplete layer review")
            if verdict(scene) != "pass":
                v["accepted"].pop(phase, None)
                blocked = max(1, blocked)
            packet["terminal"] = {
                "reason": decisions["reason"],
                "evidence": [scene["evidence"], *(scene[k] for k in CHECKS)],
            }
            save(work / "reviewed.json", decisions)
        if coverage:
            paths, _ = connections(v["objects"])
            for job in jobs.values():
                job["connection"] = paths.get(job["owner"], [])
                if job["owner"] in bases:
                    job["baseCoverage"] = bases[job["owner"]]
        report[i] = packet | {"blocked": blocked}
        print(
            f"{phase} {i} · {len(jobs)} agents · {blocked} unresolved · {work}",
            flush=True,
        )
    from stage_progress import finish_stage, index_layers

    result = finish_stage(phase, views, report, cache, dest)
    save(dest / "stages.json", report)
    index_layers(dest, phase, report)
    return result
