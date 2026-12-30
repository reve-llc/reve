"""Review each fitted layer before exposing the next inventory to the solver."""

import shutil

import cv2 as cv
from construction import parts
from geometry import OUT, read, save
from geometry_quality import failures, physical_errors
from metrics import photo, polygon
from object_agent import PHASES, masks_for, measure
from scene import digest
from solid import Camera
from visual_review import fingerprint, verdict


def seal(view, phase):
    keys = [
        m["id"]
        for m in view["marks"]
        if "id" in m and PHASES[m["phase"]] <= PHASES[phase]
    ]
    return digest(
        [view["photo"], view["pose"], phase, {k: view["objects"][k] for k in keys}]
    )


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
    for name in ("shell", "openings", "furniture"):
        if name == phase:
            break
        if previous.get("accepted", {}).get(name) != seal(previous, name):
            raise ValueError(f"Unverified or modified {name} in photo {i}")


def inspect_pieces(view):
    phase = view["phase"]
    shape = (300, 400)
    camera = Camera(view["pose"], shape, photo(view["photo"]).shape)
    objects = view["objects"]
    physics = physical_errors(objects)
    jobs = {}
    for m, mask in zip(view["marks"], masks_for(view, objects, camera), strict=True):
        if m["phase"] != phase or "id" not in m:
            continue
        key = m["id"]
        flags = list(physics.get(key, []))
        result = None
        if m["outline"]:
            ref = polygon(shape, m["outline"])
            result = measure(ref, mask)
            result["coverage"] = round(float((mask & ref).sum() / max(1, ref.sum())), 4)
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


def assess(view, jobs, token, answers):
    phase = view["phase"]
    view.setdefault("accepted", {}).pop(phase, None)
    if (
        not isinstance(answers, dict)
        or answers.get("token") != token
        or not isinstance(answers.get("jobs"), dict)
    ):
        answers = {"jobs": {}}
    blocked = 0
    for agent, job in jobs.items():
        answer = answers["jobs"].get(agent)
        job["decision"] = verdict(answer)
        if job["decision"] != "pending":
            job["evidence"] = answer["evidence"]
        blocked += bool(job["flags"] or job["decision"] != "pass")
    if not blocked:
        view["accepted"][phase] = seal(view, phase)
    return blocked


def check_stage(phase, views, cache):
    from geometry_studio import STUDIO, prepare, render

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
    for filename in (
        "comparison.css",
        "marcellus-400-latin.woff2",
        "hanken-grotesk-latin.woff2",
    ):
        shutil.copy(folder / filename, dest / filename)
    count = 0
    report = {}
    for i, v in views.items():
        jobs = inspect_pieces(v)
        images = {}
        for mode in ("photo", "independent"):
            name = f"{mode}-{i}.webp"
            images[name] = fingerprint(folder / name)
            shutil.copy(folder / name, dest / name)
        token = digest([seal(v, phase), images, jobs])
        work = folder / token
        work.mkdir(exist_ok=True)
        packet = {
            "token": token,
            "phase": phase,
            "room": v["room"],
            "photo": i,
            "images": images,
            "jobs": jobs,
        }
        save(work / "queue.json", packet)
        # A reviewer can claim one job and submit one result without
        # overwriting the verdicts of concurrent reviewers.
        for agent, job in jobs.items():
            save(
                work / f"piece-{job['number']}.json",
                {"token": token, "agent": agent, "images": images, "job": job},
            )
        answers = {}
        for agent, job in jobs.items():
            path = work / f"verdict-{job['number']}.json"
            if path.is_file():
                row = read(path)
                if (
                    isinstance(row, dict)
                    and row.get("token") == token
                    and row.get("agent") == agent
                ):
                    answers[agent] = row
        blocked = assess(v, jobs, token, {"token": token, "jobs": answers})
        count += blocked
        report[i] = packet | {"blocked": blocked}
        print(
            f"{phase} {i} · {len(jobs)} agents · {blocked} unresolved · {work}",
            flush=True,
        )
    save(dest / "stages.json", report)
    return {
        "stage": phase,
        "blocked": count,
        "status": "blocked" if count else "verified",
        "folder": str(dest),
    }
