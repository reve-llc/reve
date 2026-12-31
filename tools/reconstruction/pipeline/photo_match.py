"""Separate full-frame renderer for the independent kitchen. Never promote a trial."""

import argparse
import shutil
import subprocess
from pathlib import Path

import cv2 as cv
import numpy as np
from geometry import OUT, WORK, save
from geometry_studio import STUDIO
from material_recipes import textures
from metrics import appearance, photo, polygon
from object_quality import DEST as CONTROL
from object_quality import load_study
from perspective import project
from photo_fit import fit_assemblies
from solid import primitives
from visual_review import fingerprint

ROOT = WORK / "geometry-first/photo-match"
DEST = OUT / "geometry-photo"


def prepare(data, view, target):
    # Pass only meshes, camera parameters and surface maps into Blender.
    maps = {}
    for k, texture in textures(view, target).items():
        if not k.startswith("dining.print") and k != "steel":
            continue
        path = ROOT / f"{k}.png"
        if not cv.imwrite(str(path), np.clip(texture, 0, 255).astype("uint8")):
            raise OSError(path)
        maps[k] = str(path)
    scene = {k: view[k] for k in ("photo", "pose", "width", "height", "objects")}
    checks = []
    for key in (
        "kitchen.pier",
        "kitchen.fridge",
        "kitchen.fan",
        "dining.north",
        "dining.wall",
    ):
        row = scene["objects"][key]
        xyz = row[1:4]
        for point in (xyz, [xyz[0], xyz[1] + row[5], xyz[2]]):
            checks.append([point, project(scene["pose"], target.shape, point).tolist()])
    save(
        ROOT / "scene.json",
        {
            "view": scene,
            "parts": data["parts"],
            "cuts": data["cutMeshes"]["8"],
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


def regions(marks, target, before, after):
    rows = []
    a, b = (cv.absdiff(target, im) for im in (before, after))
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
        rows.append(record)
    return rows


def run(python, samples):
    data, _ = load_study(OUT / "geometry-draft")
    source = data["views"]["8"]
    target = photo(8)
    before = CONTROL / "after-8.webp"
    if fingerprint(CONTROL / "photo-8.webp") != fingerprint(
        OUT / "photos/1018-08.webp"
    ):
        raise ValueError("Mismatched object study")
    control = cv.imread(str(before))
    original = compare(target, control)
    ROOT.mkdir(parents=True, exist_ok=True)
    view, records = fit_assemblies(source)
    save(ROOT / "attempts.json", records)
    prepare(data, view, target)
    frame = ROOT / "render.png"
    subprocess.run(
        [
            str(python),
            "-I",
            "pipeline/cycles_render.py",
            str(ROOT / "scene.json"),
            str(frame),
            "--samples",
            str(samples),
        ],
        check=True,
    )
    image = cv.imread(str(frame))
    trial = compare(target, image)
    rows = regions(view["marks"], target, control, image)
    report = {
        "photo": 8,
        "room": view["room"],
        "samples": samples,
        "control": original,
        "trial": trial,
        "rows": rows,
        "fit": records,
        "deferred": source["deferred"],
        "hashes": {
            p.name: fingerprint(p)
            for p in (
                ROOT / "scene.json",
                before,
                OUT / "photos/1018-08.webp",
                frame,
                Path("pipeline/cycles_render.py"),
            )
        },
    }
    save(ROOT / "comparison.json", report)
    print(original, trial, flush=True)
    export(report)


def export(report):
    DEST.mkdir(parents=True, exist_ok=True)
    for src in (
        OUT / "photos/1018-08.webp",
        CONTROL / "after-8.webp",
        ROOT / "render.png",
        ROOT / "comparison.json",
    ):
        shutil.copy(src, DEST / src.name)
    shutil.copy(STUDIO / "photo.html", DEST / "index.html")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--python", type=Path, default=WORK / "real/venv/bin/python")
    parser.add_argument("--samples", type=int, default=32)
    args = parser.parse_args()
    run(args.python, args.samples)
