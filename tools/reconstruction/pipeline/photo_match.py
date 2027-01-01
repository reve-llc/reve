"""Compare per-view and shared geometry in separate full frames. Never promote a trial."""

import argparse
import shutil
import subprocess
from copy import deepcopy
from itertools import product
from pathlib import Path

import cv2 as cv
import numpy as np
from cycles_living import fit_living
from geometry import OUT, WORK, read, save
from geometry_studio import STUDIO
from material_recipes import textures
from metrics import appearance, photo, polygon
from object_quality import DEST as CONTROL
from object_quality import load_study
from perspective import project, rotation
from photo_bundle import audit, fit_pair
from photo_fit import fit_assemblies
from property_tour import export as export_tour
from roof_joints import frame
from scipy.spatial.distance import cdist
from solid import primitives
from survey_tolerance import PIXEL_ERROR, allowance
from visual_review import fingerprint

ROOT = WORK / "geometry-first/photo-match"
DEST = OUT / "geometry-photo"


SHARED_VIEWS = (4, 8, 10)
CHECKS = {
    1: (
        "pool.water",
        "terrace.midSlider",
        "terrace.table",
        "yard.window",
        "terrace.pier",
    ),
    2: (
        "suite.shower.head",
        "suite.toilet",
        "suite.window",
        "suite.cistern",
        "suite.shower.screen",
    ),
    3: (
        "suite.basinNear",
        "suite.tapFar",
        "suite.mirrorNear",
        "suite.ladder",
        "suite.door",
    ),
    5: (
        "laundry.washer",
        "laundry.ladder",
        "laundry.sink",
        "laundry.fan",
        "laundry.rack",
    ),
    6: ("p06.tiles", "p06.rainHead", "p06.screen", "p06.basin", "p06.mirror"),
    7: ("entry.bench", "entry.door", "entry.chest", "living.sofa", "office.shelves"),
    9: ("entry.door", "porch.mat", "porch.neartrim", "porch.fartrim", "porch.sconce"),
    11: ("bathB.toilet", "bathB.mirror", "bathB.basin", "p11.blind", "p11.mat"),
    12: (
        "bedroom.bed",
        "bedroom.left",
        "bedroom.right",
        "bedroom.cubby",
        "bedroom.fan",
    ),
    13: (
        "bedroom.bed",
        "bedroom.window",
        "bedroom.right",
        "bedroom.left",
        "bedroom.fan",
    ),
    14: (
        "bathC.basinNear",
        "bathC.basinFar",
        "bathC.toilet",
        "bathC.window",
        "bathC.mirror",
    ),
    4: (
        "entry.benchwall",
        "office.window",
        "kitchen.fan",
        "kitchen.oven",
        "dining.south",
    ),
    10: ("living.sofa", "living.chair", "living.fan", "kitchen.fan", "dining.table"),
    8: ("kitchen.pier", "kitchen.fridge", "kitchen.fan", "dining.north", "dining.wall"),
}


def prepare(data, view, target, root, *, joint=False):
    # Pass only meshes, camera parameters and surface maps into Blender.
    i = view["photo"]
    maps = {}
    for k, texture in textures(view, target).items() if i == 8 else ():
        if not k.startswith("dining.print") and k != "steel":
            continue
        path = root / f"{k}.png"
        if not cv.imwrite(str(path), np.clip(texture, 0, 255).astype("uint8")):
            raise OSError(path)
        maps[k] = str(path)
    scene = {k: view[k] for k in ("photo", "pose", "width", "height", "objects")}
    checks = []
    for key in CHECKS[i]:
        row = scene["objects"][key]
        xyz = row[1:4]
        for point in (xyz, [xyz[0], xyz[1] + row[5], xyz[2]]):
            checks.append([point, project(scene["pose"], target.shape, point).tolist()])
    save(
        root / "scene.json",
        {
            "view": scene,
            "joint": joint,
            "parts": data["parts"],
            "cuts": data["cutMeshes"][str(i)],
            "finishes": data["finishes"],
            "checks": checks,
            "prints": maps,
            "primitives": {k: p.tolist() for k, p in primitives().items()},
        },
    )


def compare(target, image):
    if image is None or image.shape != target.shape:
        raise ValueError("Missing render or changed camera resolution")
    difference = cv.absdiff(target, image)
    scores = appearance(target, image)
    return {
        "mae": float(difference.mean()),
        "ssim": scores["ssim"],
        "edge": scores["edge"],
        "exact": not difference.any(),
    }


def detail_planes(image):
    """Separate broad brightness changes from fine contrast at native resolution."""
    gray = cv.cvtColor(image, cv.COLOR_BGR2GRAY).astype(np.float32)
    return gray, cv.absdiff(gray, cv.GaussianBlur(gray, (9, 9), 1.5))


def regions(marks, target, before, after):
    rows = []
    a, b = (cv.absdiff(target, im) for im in (before, after))
    planes = {
        k: detail_planes(im)
        for k, im in (("photo", target), ("before", before), ("after", after))
    }
    for m in marks:
        record = {
            "number": m["number"],
            "name": m["name"],
            "key": m.get("id"),
            "phase": m["phase"],
        }
        mask = polygon(target.shape, m["outline"])
        if mask.any():
            x, y, w, h = cv.boundingRect(mask.astype("uint8"))
            record.update(
                box=[x, y, w, h],
                before=float(a[mask].mean()),
                after=float(b[mask].mean()),
            )
            # Keep the entire filter footprint inside the annotated polygon.
            interior = cv.erode(mask.astype("uint8"), np.ones((9, 9), np.uint8)).astype(
                bool
            )
            if interior.sum() >= 64:
                record["interior"] = {
                    k: {
                        "brightness": float(gray[interior].mean()),
                        "contrast": float(detail[interior].mean()),
                    }
                    for k, (gray, detail) in planes.items()
                }
        rows.append(record)
    return rows


def corners(row):
    centre, axes = frame(row)
    return centre + np.array(list(product([-0.5, 0.5], repeat=3))) * row[4:7] @ axes


def distance(a, b):
    # Bidirectional so a smaller volume inside the other cannot hide a discrepancy.
    d = cdist(a, b)
    return float(max(d.min(axis=0).max(), d.min(axis=1).max()))


def projected_miss(view, a, b):
    pose = view["pose"]
    if np.any(((np.vstack((a, b)) - pose[:3]) @ rotation(pose))[:, 2] >= -0.025):
        return None
    shape = view["height"], view["width"]
    return distance(project(pose, shape, a), project(pose, shape, b))


def agreement(first, second):
    """Compare independent oriented envelopes without promoting either solution."""

    def marked(view):
        return {
            m["id"]
            for m in view["marks"]
            if m.get("id") and m["phase"] in ("furniture", "details") and m["outline"]
        }

    rows = []
    for key in sorted(marked(first) & marked(second)):
        a, b = first["objects"][key], second["objects"][key]
        ca, cb = corners(a), corners(b)
        delta = distance(ca, cb)
        limit = allowance(max(a[4:7]), max(b[4:7]))
        misses = {str(v["photo"]): projected_miss(v, ca, cb) for v in (first, second)}
        rows.append(
            {
                "key": key,
                "offset": float(np.linalg.norm(np.subtract(a[1:4], b[1:4]))),
                "maxDistance": delta,
                "allowance": limit,
                "pixels": misses,
                "disputed": delta > limit
                and any(v is None or v > PIXEL_ERROR for v in misses.values()),
            }
        )
    return sorted(rows, key=lambda r: -r["maxDistance"])


def render(data, view, target, root, python, samples, *, joint=False):
    prepare(data, view, target, root, joint=joint)
    frame = root / "render.png"
    subprocess.run(
        [
            str(python),
            "-I",
            "pipeline/cycles_render.py",
            str(root / "scene.json"),
            str(frame),
            "--samples",
            str(samples),
        ],
        check=True,
    )
    return cv.imread(str(frame))


def capture(data, python, samples, i):
    source = data["views"][str(i)]
    root = ROOT / str(i)
    root.mkdir(parents=True, exist_ok=True)
    target = photo(i)
    before = CONTROL / f"after-{i}.webp"
    reference = OUT / f"photos/1018-{i:02}.webp"
    if fingerprint(CONTROL / f"photo-{i}.webp") != fingerprint(reference):
        raise ValueError("Mismatched object study")
    control = cv.imread(str(before))
    original = compare(target, control)
    if i not in SHARED_VIEWS:
        # These views carry their independent geometry and cameras through unchanged.
        view, records, check = source, [], None
        save(root / "attempts.json", records)
    elif i == 10:
        view, records = deepcopy(source), []
        fit_living(view["objects"])
        changes = {
            k: r for k, r in view["objects"].items() if source["objects"].get(k) != r
        }
        allowed = {
            m["id"]
            for m in source["marks"]
            if m.get("id") and m["phase"] in ("details", "furniture")
        }
        if changes.keys() - allowed:
            raise ValueError("Living furniture fit changed an earlier layer")
        check = audit(source, view, {})
        if check["physical"]:
            raise ValueError(check["physical"])
        save(root / "attempts.json", {"estimated": changes, **check})
    else:
        view, records = fit_assemblies(source)
        save(root / "attempts.json", records)
        check = None
    frame = root / "render.png"
    image = render(data, view, target, root, python, samples)
    trial = compare(target, image)
    rows = regions(view["marks"], target, control, image)
    files = [
        root / "scene.json",
        before,
        reference,
        frame,
        *sorted(Path("pipeline").glob("cycles_*.py")),
        Path("pipeline/photo_fit.py"),
        Path("properties/1018/architecture/photo-fit.yaml"),
        *sorted(Path("engine/assets").glob("*.webp")),
        *sorted(p for p in root.glob("*.png") if p != frame),
    ]
    report = {
        "photo": i,
        "room": view["room"],
        "width": view["width"],
        "height": view["height"],
        "samples": samples,
        "control": original,
        "trial": trial,
        "rows": rows,
        "fit": records,
        "geometryCheck": check,
        "deferred": source["deferred"],
        "hashes": {p.name: fingerprint(p) for p in files},
    }
    save(root / "comparison.json", report)
    print(i, original, trial, flush=True)
    return view, report


def capture_pair(data, views, python, samples):
    trial, report = fit_pair(views, data["views"]["10"])
    for i, view in trial.items():
        root = ROOT / "joint" / str(i)
        root.mkdir(parents=True, exist_ok=True)
        target = photo(i)
        before = ROOT / str(i) / "render.png"
        independent = cv.imread(str(before))
        image = render(data, view, target, root, python, samples, joint=True)
        frame = root / "render.png"
        checks = [
            root / "scene.json",
            frame,
            Path("pipeline/photo_bundle.py"),
            Path("properties/1018/architecture/photo-bundle.yaml"),
        ]
        room = report["rooms"][str(i)]
        room.update(
            trial=compare(target, image),
            rows=regions(view["marks"], target, independent, image),
            inputs={p.name: fingerprint(p) for p in checks},
            independentHash=fingerprint(before),
        )
        print(
            "joint",
            i,
            room["trial"],
            "landmarks",
            room["before"]["mean"],
            room["after"]["mean"],
            flush=True,
        )
    save(ROOT / "joint" / "comparison.json", report)
    return report


def assembled(data, i):
    """Compare the sealed draft to the fixed independent WebGL preview."""
    view = data["views"][str(i)]
    token = view["review"]["token"]
    queue = read(WORK / "geometry-first/reviews" / token / "queue.json")
    draft = OUT / "geometry-draft" / f"final-{i}.webp"
    baseline = CONTROL / f"after-{i}.webp"
    if queue["token"] != token or fingerprint(draft) != queue["files"][draft.name]:
        raise ValueError(f"Stale assembled render for photo {i}")
    target = photo(i)
    preview, final = cv.imread(str(baseline)), cv.imread(str(draft))
    return {
        "trial": compare(target, final),
        "rows": regions(view["marks"], target, preview, final),
        "seal": data["lock"]["seal"],
        "token": token,
        "hash": queue["files"][draft.name],
    }


def run(python, samples):
    data, _ = load_study(OUT / "geometry-draft")
    results = [capture(data, python, samples, i) for i in sorted(CHECKS)]
    views = {v["photo"]: v for v, _ in results if v["photo"] in SHARED_VIEWS}
    summary = {
        "rooms": {str(v["photo"]): report for v, report in results},
        "agreement": agreement(views[4], views[8]),
        "joint": capture_pair(data, views, python, samples),
        "assembled": {str(i): assembled(data, i) for i in CHECKS},
    }
    save(ROOT / "comparison.json", summary)
    DEST.mkdir(parents=True, exist_ok=True)
    for i in CHECKS:
        shutil.copy(CONTROL / f"after-{i}.webp", DEST)
        merged = DEST / f"assembled-{i}.webp"
        shutil.copy(OUT / f"geometry-draft/final-{i}.webp", merged)
        if fingerprint(merged) != summary["assembled"][str(i)]["hash"]:
            raise ValueError(f"Render changed during export for photo {i}")
        shutil.copy(ROOT / str(i) / "render.png", DEST / f"render-{i}.png")
        if i in SHARED_VIEWS:
            shutil.copy(ROOT / "joint" / str(i) / "render.png", DEST / f"joint-{i}.png")
    shutil.copy(STUDIO / "photo.html", DEST / "index.html")
    save(DEST / "comparison.json", summary)
    export_tour(data)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--python", type=Path, default=WORK / "real/venv/bin/python")
    parser.add_argument("--samples", type=int, default=32)
    args = parser.parse_args()
    run(args.python, args.samples)
