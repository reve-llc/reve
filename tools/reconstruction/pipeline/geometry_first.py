"""Independent geometry workflow. The accepted reconstruction is a read-only control."""

import hashlib
from copy import deepcopy
from pathlib import Path

import numpy as np
from geometry import PROP, WORK, read, save
from metrics import bbox, photo, polygon
from object_agent import (
    GRID,
    PHASES,
    Coordinator,
    activate,
    masks_for,
    measure,
    observations,
)
from perspective import fit_camera, project, survey
from scene import digest, order
from shell_quality import camera_errors
from solid import Camera

CACHE = WORK / "geometry-first"
PLAN = read(PROP / "architecture/plan.json")
PILOT = [4, 7, 8, 10]


def signature(v):
    sources = [
        "geometry_first",
        "solid",
        "perspective",
        "construction",
        "object_agent",
        "reflection_fit",
        "laundry_fit",
        "geometry_stages",
        "shell_quality",
        "shell_connectivity",
        "roof_joints",
        "geometry_quality",
        "metrics",
    ]
    return digest(
        [
            v,
            PLAN,
            Path("studio/geometry-first/shapes.js").read_text(),
            hashlib.sha256(photo(v["photo"])).hexdigest(),
            read(PROP / "annotations/landmarks.json")[str(v["photo"])],
            [Path("pipeline", f + ".py").read_text() for f in sources],
        ]
    )


def checkpoint(path, version, view):
    save(path, {"version": version, "view": view})


def load(path, version):
    if path.exists():
        data = read(path)
        if data["version"] == version:
            return data["view"]


def evaluate(view, objects, pose):
    camera = Camera(pose, GRID, photo(view["photo"]).shape)
    scores = {}
    for m, mask in zip(view["marks"], masks_for(view, objects, camera), strict=True):
        if m["outline"]:
            scores[m["number"]] = measure(polygon(GRID, m["outline"]), mask)
    return scores


def score(metrics):
    return np.mean([r["iou"] + 0.2 * r["edges"] for r in metrics.values()])


def refine(view, objects, start):
    """Keep sparse landmarks plus visible object centres as weak constraints."""
    i = view["photo"]
    h, w = photo(i).shape[:2]
    anchors = []
    for m in view["marks"]:
        if not m.get("id") or not m["outline"]:
            continue
        _, x, y, z, _, height, *_ = objects[m["id"]]
        u, v, a, b = bbox(polygon(GRID, m["outline"]))
        if min(a, b) < 6 or not (u * v and u + a < GRID[1] and v + b < GRID[0]):
            continue
        target = np.array([(u + a / 2) * w / GRID[1], (v + b / 2) * h / GRID[0]])
        point = [x, y + height / 2, z]
        if np.linalg.norm(project(start, (h, w), point) - target) < w * 0.075:
            anchors.append((point, target, max(12, (a + b) * w / GRID[1] * 0.15)))
    return fit_camera(i, start, anchors)


def independent(i, until, folder, previous=None, *, camera_pose=None):
    """Fit one layer. Validate the preceding review before consulting the cache."""
    from geometry_stages import require_previous
    from stage_progress import protect

    previous = previous or {}
    phase = next((p for p, rounds in PHASES.items() if until in rounds), "review")
    require_previous(previous, phase, i)
    if phase == "review":
        view = previous | {"phase": "review"}
        rounds = (7,)
    else:
        view = activate(observations(i), previous, phase)
        rounds = PHASES[phase]
    if previous:
        # Review history and dictionaries belong to the new checkpoint.
        view = deepcopy(view)
    if camera_pose is not None:
        if phase != "shell":
            raise ValueError("Only the shell can reopen calibration")
        view["pose"] = camera_pose
        view["shell_landmarks"] = []
    protect(previous, view)
    version = signature(view)
    if phase == "openings":
        version = digest(
            [
                version,
                Path("pipeline/opening_fit.py").read_text(),
                (PROP / "architecture/opening-seats.yaml").read_text(),
            ]
        )
    folder = folder / f"{i:02}" / version
    folder.mkdir(exist_ok=True, parents=True)
    for r in rounds:
        if r > until:
            break
        path = folder / f"r{r}.json"
        completed = load(path, version)
        if completed:
            protect(previous, completed)
            view = completed
            continue
        wave = folder / f"wave{r}.json"
        resumed = load(wave, version)
        if resumed:
            protect(previous, resumed)
            view = resumed
        elif phase == "shell" and r == rounds[0] and view["shell_landmarks"]:
            start = view["pose"]
            candidate = fit_camera(i, start, shell=view["shell_landmarks"])

            def objective(p, view=view):
                return score(evaluate(view, view["objects"], p))

            valid = [
                p for p in (start, candidate) if not camera_errors(view | {"pose": p})
            ]
            if valid:
                view["pose"] = max(valid, key=objective)
        if phase == "shell" and r == rounds[0] and (errors := camera_errors(view)):
            # Render the source inventory for diagnosis without fitting against
            # a camera that no vertical wall can satisfy.
            print(f"Photo {i} · check camera and measurements · {errors}", flush=True)
            return view
        jobs = []
        if r != 7:
            c = Coordinator(view)
            jobs = c.agents
            # Establish the planes before seating members on them.
            jobs.sort(key=lambda a: view["objects"][a.key][0] == "beam")
            for j, a in enumerate(jobs):
                if a.mark["history"] and a.mark["history"][-1]["round"] == r:
                    continue
                c.accept(a, r)
                if j % 6 == 5:
                    checkpoint(wave, version, view)
        if r == 7:
            checks = evaluate(view, view["objects"], view["pose"])
            for m in view["marks"]:
                result = checks.get(m["number"])
                m["history"].append(
                    dict(
                        round=7,
                        decision="review" if result else "inferred",
                        **(result or {}),
                    )
                )
            view["survey"] = survey(
                i, view["pose"], PLAN, view["room"], view["objects"], view["evidence"]
            )
            view["quality"] = float(score(checks))
            if (
                not np.isfinite(view["pose"]).all()
                or view["quality"] <= 0
                or sum("id" in m for m in view["marks"]) != len(view["objects"])
            ):
                raise ValueError(f"Failed independent validation: {i}")
        if phase == "openings" and r == rounds[-1]:
            from opening_fit import fit_openings

            view = fit_openings(view)
        if phase == "details":
            from geometry_quality import seat_details

            seat_details(view)
        protect(previous, view)
        view["round"] = r
        checkpoint(path, version, view)
        wave.unlink(missing_ok=True)
        print(
            "Geometry",
            i,
            "round",
            r,
            "agents",
            len(jobs),
            view.get("quality", ""),
            flush=True,
        )
    return view


def run(until=10, *, workers=0):
    from geometry_studio import DEST, bundle, finish, preview_geometry
    from reconcile import reconcile, verify

    if not 1 <= until <= 10:
        raise ValueError("Ten rounds per photograph")
    from geometry_stages import check_stage

    views = {}
    sequence = PILOT + [j for j in order if j not in PILOT]
    for phase, rounds in PHASES.items():
        target = min(until, rounds[-1])
        prior = views
        views = {i: independent(i, target, CACHE, prior.get(i)) for i in sequence}
        if phase == "furniture":
            from furniture_fit import recover

            recover(views, prior)
        if target < rounds[-1]:
            return
        if phase == "shell":
            result = check_stage(phase, views, CACHE)
        else:
            from layer_review import iterate

            result = iterate(phase, views, CACHE, workers)
        for i, v in views.items():
            if i in prior:
                # Check the layer transition again after scene corrections.
                from stage_progress import check_visibility, protect

                protect(prior[i], v, completed=phase)
                check_visibility(prior[i], v)
        if result["status"] == "blocked" or until == target:
            return result
    views = {i: independent(i, 7, CACHE, views[i]) for i in sequence}
    preview_geometry({i: views[i] for i in PILOT}, CACHE / "pilot")
    preview_geometry(
        {i: v for i, v in views.items() if i not in PILOT}, CACHE / "independent"
    )
    if until == 7:
        return result
    dependencies = ["reconcile.py", "merge_trials.py", "geometry_quality.py"]
    dependencies.extend(sorted(p.name for p in Path("pipeline").glob("*_fit.py")))
    dependencies.extend(sorted(p.name for p in Path("pipeline").glob("cycles_*.py")))
    version = digest(
        [
            views,
            [Path("pipeline", p).read_text() for p in dependencies],
            (PROP / "architecture/office-hip.yaml").read_text(),
        ]
    )
    folder = CACHE / "shared" / version
    folder.mkdir(exist_ok=True, parents=True)
    lock = load(folder / "r8.json", version)
    if not lock:
        lock = reconcile(deepcopy(views))
        checkpoint(folder / "r8.json", version, lock)
    verify(lock)
    if until == 8:
        return result
    version = digest(
        [
            lock["seal"],
            Path("pipeline/geometry_studio.py").read_text(),
            Path("studio/geometry-first/renderer.js").read_text(),
        ]
    )
    finishes = load(folder / "r9.json", version)
    if not finishes:
        finishes = finish(views, lock)
        checkpoint(folder / "r9.json", version, finishes)
    if until == 9:
        return result
    # A disputed merge is a separate draft. It must never replace the
    # previous full studio or any individual layer's evidence.
    from geometry_stages import require_previous
    from stage_progress import publish_verified

    output = DEST.with_name("geometry-draft")
    data = bundle(views, lock, finishes, folder=output)
    verify(lock)
    for i, v in views.items():
        require_previous(v, "merge", i)
    from visual_review import review

    review(data, output, CACHE)
    deferred = {str(i): v["deferred"] for i, v in views.items() if v.get("deferred")}
    save(output / "issues.json", deferred)
    if deferred:
        data["deferred"] = deferred
        if data["quality"]["status"] == "verified":
            data["quality"]["status"] = "provisional"
    save(output / "comparison.json", data)
    checkpoint(
        folder / "r10.json",
        version,
        {
            "scores": {k: v["scores"] for k, v in data["views"].items()},
            "quality": data["quality"],
            "reviews": {k: v["review"] for k, v in data["views"].items()},
        },
    )
    output = publish_verified(data, output, DEST)
    print(data["quality"], output / "index.html")
    return data["quality"] | {"folder": str(output)}
