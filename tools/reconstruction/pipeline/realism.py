"""Freeze the connected study and evaluate the actual walking renderer."""

import argparse
import json
import os
import shutil
import subprocess
import tempfile
from hashlib import sha256
from pathlib import Path

from daylight import unpack, write_mesh
from geometry import OUT, WORK, read, save
from geometry_studio import STUDIO
from object_quality import load_study
from property_tour import export
from references import prepare
from walk_quality import PHOTOS, average, check_bounds, handoffs, views

ROOT = WORK / "geometry-first/realism"
DEST = OUT / "geometry-realism"
ASSETS = Path("engine/assets")
PRESETS = ("coastal", "clear", "diffuse", "indirect")
# Living sees both the dining room and kitchen. Keep its score and the
# reverse bathroom and bedroom angles out of automatic lighting selection.
VALIDATION = (3, 10, 12, 14)


def digest(data):
    return sha256(
        json.dumps(data, sort_keys=True, allow_nan=False).encode()
    ).hexdigest()


def fingerprint(path):
    return sha256(path.read_bytes()).hexdigest()


def freeze(study, site, plan):
    if (
        set(plan["cameras"]) != {str(i) for i in PHOTOS}
        or site["plan"] != plan["revision"]
        or site["studyRevision"] != study["lock"]["plan"]
    ):
        raise ValueError("Stale site registration")
    if set(plan["footprints"]) - set(site["objects"]):
        raise ValueError("Missing plan furniture")
    return {
        "seal": study["lock"]["seal"],
        "quality": study["quality"],
        "site": site["plan"],
        "objects": site["objects"],
        "cameras": plan["cameras"],
        "footprints": plan["footprints"],
    }


def assemble(dest, study):
    export(study, dest)
    plan, site = read(dest / "layout.json"), read(dest / "tour.json")
    frozen = freeze(study, site, plan)
    plan["realism"] = True
    site["realism"] = {
        "geometry": digest(frozen),
        "preset": PRESETS[0],
        "eyes": {k: v["site"] for k, v in plan["cameras"].items()},
    }
    save(dest / "layout.json", plan)
    save(dest / "tour.json", site)
    shutil.copy(dest / "tour.html", dest / "walk.html")
    for name in ("daylight.js", "upholstery.js", "walk-review.html"):
        shutil.copy(STUDIO / name, dest)
    for name in (
        "white_stucco",
        "ribbed_corduroy",
        "wood_floor",
        "concrete_tiles",
        "grass_ground",
        "grey_roof_tiles_02",
        "fine_grained_wood",
        "rough_linen",
        "marble_01",
    ):
        for suffix in ("", "_n"):
            shutil.copy(ASSETS / (name + suffix + ".webp"), dest)
    for name in ("table_mountain_1", "wood_floor_r"):
        shutil.copy(ASSETS / (name + ".webp"), dest)
    return site, plan, frozen


def score(rows):
    mean = average(rows)
    return round(
        mean["color"] + 0.25 * (1 - mean["edge"]) + 0.15 * (1 - mean["ssim"]), 6
    )


def evaluation(rows):
    return {
        "views": rows,
        "average": average(rows),
        "fit": score({i: r for i, r in rows.items() if i not in VALIDATION}),
        "validation": score({i: rows[i] for i in VALIDATION}),
    }


def choose(results):
    best = PRESETS[0]
    for p in PRESETS[1:]:
        if (
            p in results
            and results[p]["fit"] < results[best]["fit"]
            and results[p]["validation"] <= results[best]["validation"]
        ):
            best = p
    return best


def capture(dest, root, variant):
    folder = root / variant
    stamp = root / (variant + ".json")
    if not stamp.exists() or read(stamp) != {
        str(i): fingerprint(folder / f"{i}.png")
        if (folder / f"{i}.png").exists()
        else None
        for i in PHOTOS
    }:
        subprocess.run(
            ["node", "pipeline/walk_capture.mjs", dest, folder, variant],
            env={**os.environ, "HEIGHT": "420"},
            check=True,
        )
        save(stamp, {i: fingerprint(folder / f"{i}.png") for i in PHOTOS})
    return evaluation(views(folder))


def build(dest, study, trials, blender, **options):
    site, plan, frozen = assemble(dest, study)
    inventory = prepare(study, site, plan, **options)
    save(dest / "tour.json", site)
    raw = dest / "raw"
    subprocess.run(
        ["node", "pipeline/walk_mesh.mjs", dest / "tour.json", raw], check=True
    )
    meta, batches = unpack(raw)
    check_bounds(site["objects"], meta["audit"])
    # Cache only identical, integrity-checked transport and rendered frames.
    key = digest(
        [
            fingerprint(p)
            for p in (raw / "mesh.bin", raw / "mesh.json", Path("pipeline/daylight.py"))
        ]
    )
    baked = ROOT / "bakes" / key
    baked.mkdir(exist_ok=True, parents=True)
    names = ("villa.json", "villa.bin.gz")
    stamp = baked / "checksums.json"
    if not stamp.exists() or any(
        not (baked / n).exists() or fingerprint(baked / n) != read(stamp)[n]
        for n in names
    ):
        write_mesh(raw, baked, 128)
        save(stamp, {n: fingerprint(baked / n) for n in names})
    for name in names:
        shutil.copy(baked / name, dest)
    from closeups import inspect

    inspected = inspect(dest, study, inventory)
    inputs = [
        *sorted(
            p
            for p in dest.iterdir()
            if p.is_file() and p.suffix in (".webp", ".js", ".png", ".json", ".gz")
        ),
        dest / "tour.html",
        Path("pipeline/walk_capture.mjs"),
        Path("pipeline/walk_quality.py"),
        Path(__file__),
    ]
    if blender:
        inputs.extend(
            [Path("pipeline/walk_cycles.py"), Path("pipeline/cycles_render.py")]
        )
    token = digest([trials, str(blender), {p.name: fingerprint(p) for p in inputs}])
    root = ROOT / token
    root.mkdir(parents=True, exist_ok=True)
    save(root / "freeze.json", frozen)
    save(root / "assessments.json", inventory)
    results = {}
    results["base"] = capture(dest, root, "base")
    if blender:
        # The pattern is drawn by the same module in both renderers.
        if (root / "paisley.png").exists():
            shutil.copy(root / "paisley.png", dest)
        else:
            shutil.copy(dest / "paisley.png", root)
        cmd = [
            blender,
            "-I",
            "pipeline/walk_cycles.py",
            dest,
            root / "cycles",
            "--samples",
            "32",
        ]
        stamp = root / "cycles.json"
        paths = [root / "cycles" / f"{i}.png" for i in PHOTOS] + [
            root / "cycles/light.gz"
        ]
        if not stamp.exists() or any(
            not p.exists() or fingerprint(p) != read(stamp).get(p.name) for p in paths
        ):
            subprocess.run(cmd + ["--bake"], check=True)
            subprocess.run(cmd, check=True)
            save(stamp, {p.name: fingerprint(p) for p in paths})
        shutil.copy(root / "cycles/light.gz", dest)
        shutil.copytree(
            root / "cycles", dest / "cycles", ignore=shutil.ignore_patterns("*.gz")
        )
    for variant in [*PRESETS[:trials], *(["indirect"] if blender else [])]:
        results[variant] = capture(dest, root, variant)
        print(variant, results[variant]["average"], flush=True)
    selected = choose(results)
    site["realism"]["preset"] = selected
    save(dest / "tour.json", site)
    if freeze(study, read(dest / "tour.json"), read(dest / "layout.json")) != frozen:
        raise ValueError("A finish or light changed the survey")
    queue = root / "queue"
    queue.mkdir(exist_ok=True)
    objects = handoffs(queue, study, site, plan, meta, batches, root / selected, token)
    for variant, name in [("base", "before"), (selected, "after")]:
        shutil.copytree(root / variant, dest / name)
    shutil.rmtree(raw)
    summary = {
        "token": token,
        "inspection": inspected.name,
        "selected": selected,
        "geometry": study["quality"],
        "results": results,
        "validationPhotos": VALIDATION,
        "measurements": objects,
        "status": "diagnostic",
        "detailed": sum(
            r["recipe"] != "survey"
            for r in meta["audit"]
            if r["name"] in site["objects"]
        ),
        "total": len(site["objects"]),
    }
    if blender:
        summary["cycles"] = evaluation(views(dest / "cycles"))
        summary["cycles"]["samples"] = 32
    save(root / "quality.json", summary)
    save(dest / "quality.json", summary)
    save(
        ROOT / "latest.json", {"token": token, "path": str(root), "selected": selected}
    )
    print("Selected", selected, "Review", root, objects, flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--study", type=Path, default=OUT / "geometry-draft")
    parser.add_argument("--trials", type=int, choices=range(1, 4), default=3)
    parser.add_argument(
        "--require-verified",
        action="store_true",
        help="Require verified source geometry and final object reviews",
    )
    parser.add_argument(
        "--python",
        type=Path,
        default=Path(".work/real/venv/bin/python"),
        help="Interpreter with Blender bpy",
    )
    parser.add_argument("--no-cycles", action="store_true")
    parser.add_argument("--offline", action="store_true")
    parser.add_argument(
        "--researcher", help="Trusted product research worker executable"
    )
    args = parser.parse_args()
    study, _ = load_study(args.study)
    if args.require_verified and study["quality"]["status"] != "verified":
        parser.error("Source geometry has unresolved reviews")
    with tempfile.TemporaryDirectory(dir=OUT) as stage:
        build(
            Path(stage),
            study,
            args.trials,
            None if args.no_cycles else args.python,
            offline=args.offline,
            command=args.researcher,
        )
        if DEST.exists():
            shutil.rmtree(DEST)
        shutil.move(stage, DEST)
    print("Diagnostic walkthrough", DEST / "walk.html")
    from surface_study import publish

    publish(study, require_verified=args.require_verified)


if __name__ == "__main__":
    main()
