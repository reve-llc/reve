"""Independent geometry workflow. The accepted reconstruction is a read-only control."""

import hashlib
from pathlib import Path

import numpy as np
from geometry import PROP, WORK, read, save
from metrics import bbox, photo, polygon, residual
from object_agent import GRID, Coordinator, masks_for, measure, observations
from perspective import fit_camera, project, survey
from scene import digest, order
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


def independent(i, until, folder):
    seed = observations(i)
    version = signature(seed)
    folder = folder / f"{i:02}" / version
    folder.mkdir(exist_ok=True, parents=True)
    view = seed
    for r in range(1, min(7, until) + 1):
        path = folder / f"r{r}.json"
        completed = load(path, version)
        if completed:
            view = completed
            continue
        wave = folder / f"wave{r}.json"
        resumed = load(wave, version)
        if resumed:
            view = resumed
        elif r <= 2:
            candidates = [
                view["pose"],
                fit_camera(i, view["pose"])
                if r == 1
                else refine(view, view["objects"], view["pose"]),
            ]

            def objective(p, view=view):
                return score(evaluate(view, view["objects"], p)) - 0.00035 * np.mean(
                    np.abs(residual(i, p, True))
                )

            view["pose"] = max(candidates, key=objective)
        c = Coordinator(view)
        jobs = [a for a in c.agents if r in (a.stage, a.stage + 1)]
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
                or len(c.agents) != len(view["objects"])
            ):
                raise ValueError(f"Failed independent validation: {i}")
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


def run(until=10):
    from geometry_studio import DEST, bundle, finish, preview_geometry
    from reconcile import reconcile, verify

    if not 1 <= until <= 10:
        raise ValueError("Ten rounds per photograph")
    views = {}
    for i in PILOT + [j for j in order if j not in PILOT]:
        views[i] = independent(i, until, CACHE)
        if until >= 7 and i == PILOT[-1]:
            preview_geometry(views, CACHE / "pilot")
        if until >= 7 and len(views) == 14:
            preview_geometry(
                {i: v for i, v in views.items() if i not in PILOT},
                CACHE / "independent",
            )
    if until <= 7:
        return
    dependencies = ["reconcile.py", "merge_trials.py", "geometry_quality.py"]
    dependencies.extend(sorted(p.name for p in Path("pipeline").glob("*_fit.py")))
    version = digest([views, [Path("pipeline", p).read_text() for p in dependencies]])
    folder = CACHE / "shared" / version
    folder.mkdir(exist_ok=True, parents=True)
    lock = load(folder / "r8.json", version)
    if not lock:
        lock = reconcile(views)
        checkpoint(folder / "r8.json", version, lock)
    verify(lock)
    if until == 8:
        return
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
        return
    data = bundle(views, lock, finishes)
    from visual_review import review

    review(data, DEST, CACHE)
    save(DEST / "comparison.json", data)
    checkpoint(
        folder / "r10.json",
        version,
        {
            "scores": {k: v["scores"] for k, v in data["views"].items()},
            "quality": data["quality"],
            "reviews": {k: v["review"] for k, v in data["views"].items()},
        },
    )
    print(data["quality"], DEST / "index.html")
    return data["quality"]
