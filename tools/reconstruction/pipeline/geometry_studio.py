"""Round 9 surface estimates, round 10 lighting and paired inspection exports."""

import base64
import os
import shutil
from collections import defaultdict
from pathlib import Path
from urllib.parse import urlparse

import cv2 as cv
import numpy as np
from assembly_fit import bound_view
from construction import parts
from geometry import OUT, PROP, WORK, read, save
from metrics import appearance, family, iou, landmarks, photo, polygon
from object_agent import masks_for, measure, visible
from perspective import project
from playwright.sync_api import sync_playwright
from reconcile import scene, verify
from scene import digest
from solid import Camera, triangles

STUDIO = Path("studio/geometry-first")
DEST = OUT / "geometry-first"
GRID = (300, 400)


def finish(views, lock):
    verify(lock)
    colors = defaultdict(list)
    descriptions = {}
    for i, v in views.items():
        image = cv.resize(photo(i), GRID[::-1])
        for m in bound_view(v, lock)["marks"]:
            if not m["outline"]:
                continue
            sample = image[polygon(GRID, m["outline"])]
            for key in m["keys"]:
                colors[key].append(np.median(sample, axis=0)[::-1])
                if m["original"]:
                    descriptions[key] = m["material"].lower()
    result = {}
    for key, (kind, *_) in (lock["objects"] | lock["open"]).items():
        rgb = np.median(colors[key], axis=0) if colors[key] else [215, 210, 201]
        desc = descriptions.get(key, "")
        file = None
        if kind in ("beam", "roof") and key.startswith(
            ("kitchen.", "entry.", "roof.", "main.", "office.", "p04.", "view10.")
        ):
            rgb = [242, 239, 235]
        elif key in ("kitchen.top", "kitchen.island.end", "kitchen.island.left"):
            rgb = [211, 182, 157]
        elif kind == "blind":
            rgb = [209, 190, 172]
        elif key.startswith(("kitchen.fridge", "kitchen.tall")):
            rgb = [161, 160, 163]
        elif key in (
            "kitchen.gable",
            "dining.gable",
            "kitchen.passage",
            "kitchen.rear",
        ):
            rgb = [219, 218, 212]
        elif key == "entry.door":
            rgb = [54, 58, 60]
        elif key == "porch.trim":
            rgb = [229, 228, 217]
        elif key == "p11.reflectedDoor":
            rgb = [114, 77, 56]
        elif key == "bathC.counter":
            rgb = [208, 172, 128]
            file = "fine_grained_wood"
        elif key == "bathC.greenCabinet":
            rgb = [140, 158, 142]
        elif key == "bedroom.coverlet":
            rgb = [192, 189, 182]
            file = "rough_linen"
        elif kind in ("plant", "tree"):
            rgb = [92, 115, 69]
        elif (
            kind == "fan"
            or key.startswith(("view10.infill", "entry.gable"))
            or key
            in ("entry.benchwall", "view10.consolewall", "kitchen.pier", "entry.header")
        ):
            rgb = [233, 231, 229]
        elif key.startswith(("entry.mount", "entry.pull", "entry.lock")):
            rgb = [75, 73, 70]
        elif kind == "curtain":
            rgb = [210, 209, 207]
            file = "rough_linen"
        elif key in ("living.sofa", "living.arm", "living.southarm", "living.chaise"):
            rgb = [95, 91, 94]
            file = "rough_linen"
        elif key.startswith(("living.pillow", "living.north")):
            rgb = [180, 177, 168]
            file = "rough_linen"
        elif kind in ("meshchair", "meshstool"):
            rgb = [105, 104, 106]
        elif kind == "oven":
            rgb = [108, 106, 104]
        elif kind == "hob":
            rgb = [66, 65, 70]
        elif kind == "petal":
            rgb = [142, 138, 132]
        elif kind == "islandfront":
            rgb = [175, 169, 163]
        elif "floor" in key.lower():
            file = "wood_floor" if "tile" not in desc else "marble_01"
        elif kind in ("curtain", "bed", "sofa", "pillow", "rug"):
            file = "rough_linen"
        elif "wood" in desc or "timber" in desc:
            file = "fine_grained_wood"
        elif "wall" in key.lower():
            file = "white_stucco"
        elif "marble" in desc:
            file = "marble_01"
        color = np.clip(np.array(rgb) * (1.22 if file else 1.05), 18, 250).astype(int)
        result[key] = [int(color @ [65536, 256, 1]), file]
    # Independent studies still address each member by its local name.
    for local in lock.get("bindings", {}).values():
        for alias, keys in local.items():
            result.setdefault(alias, result[keys[0]])
    return result


def baseline_control():
    from photo_reviews import current, stamp

    if not (OUT / "survey.json").exists():
        raise ValueError("Build the frozen studio with npm run build first")
    poses = read(OUT / "poses.json")
    if poses != read(PROP / "revisions/accepted.json")["scene"]["poses"]:
        raise ValueError("Control poses changed. Rebuild the frozen accepted scene.")
    for i in range(1, 15):
        marks = read(PROP / f"annotations/photos/{i:02}.json")
        if not current(marks["review"], stamp(i, marks)):
            raise ValueError(f"Control {i} no longer matches review at 8001003")
    return poses


def prepare(folder, finishes):
    folder.mkdir(exist_ok=True, parents=True)
    shutil.copytree(STUDIO, folder, dirs_exist_ok=True)
    three = Path("node_modules/three")
    module = (three / "examples/jsm/objects/Reflector.js").read_text()
    (folder / "Reflector.js").write_text(
        module.replace("from 'three'", "from './three.module.js'")
    )
    shutil.copy(three / "LICENSE", folder / "three-license.txt")
    for file in ["three.module.js", "three.core.js"]:
        shutil.copy(Path("node_modules/three/build") / file, folder)
    for file in {
        "licenses.txt",
        "hanken-grotesk-latin.woff2",
        "marcellus-400-latin.woff2",
    } | {file + ".webp" for _, file in finishes.values() if file}:
        shutil.copy(Path("engine/assets") / file, folder)


def preview_geometry(views, folder):
    """Publish neutral evidence locally as soon as the pilot finishes."""
    from geometry_quality import failures

    prepare(folder, {})
    models = {o[0] for v in views.values() for o in v["objects"].values()}
    batch = {}
    for i, v in views.items():
        h, w = photo(i).shape[:2]
        batch[str(i)] = v | {"height": h, "width": w}
        shutil.copy(OUT / f"photos/1018-{i:02}.webp", folder / f"photo-{i}.webp")
    render(
        {"views": batch, "parts": {k: parts(k) for k in sorted(models)}},
        folder,
        preview=True,
    )
    for i, v in views.items():
        issues = {
            str(m["number"]): reasons
            for m in v["marks"]
            if m["outline"] and m["history"] and (reasons := failures(m["history"][-1]))
        }
        save(folder / f"review-{i}.json", {"issues": issues, "marks": v["marks"]})
        print(
            f"Independent photo {i} · {len(issues)} flagged · {folder}/independent-{i}.webp",
            flush=True,
        )


def render(data, folder, preview=False, *, cache=None):
    # Export the exact world triangles used by the first-hit and joint tests.
    data["cutMeshes"] = {
        i: {
            key: triangles(tuple(row)).ravel().tolist()
            for key, row in v["objects"].items()
            if row[0] in ("panel", "roof", "beam") and len(row) > 9
        }
        for i, v in (
            data["views"] | ({"lock": data["lock"]} if "lock" in data else {})
        ).items()
    }
    cache = cache or WORK / "geometry-first" / "captures"
    cache.mkdir(parents=True, exist_ok=True)
    version = digest(
        [data, Path(__file__).read_text(), (folder / "renderer.js").read_text()]
    )
    with sync_playwright() as pw:
        flags = ["--disable-dev-shm-usage", "--ignore-gpu-blocklist"]
        if os.getenv("SOFTWARE"):
            flags += ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"]
        browser = pw.chromium.launch(
            executable_path=shutil.which("google-chrome") or shutil.which("chromium"),
            args=flags,
        )
        page = browser.new_page()
        page.route(
            "http://localhost/**",
            lambda route: route.fulfill(
                path=folder / urlparse(route.request.url).path.lstrip("/")
            ),
        )
        page.goto("http://localhost/capture.html")
        page.evaluate(
            """async data=>{
           window.data=data;
           const {Viewer}=await import('./renderer.js');
           window.viewer=new Viewer(document.querySelector('canvas'));
        }""",
            data,
        )
        for i in data["views"]:
            path = cache / (("preview-" if preview else "") + f"{i}.json")
            saved = read(path) if path.exists() else {}
            modes = (
                ("independent",) if preview else ("independent", "reconciled", "final")
            )
            if saved.get("version") == version and all(
                (folder / f"{mode}-{i}.webp").is_file() for mode in modes
            ):
                if not preview:
                    data["views"][i]["exposure"] = saved["exposure"]
                continue
            for mode in modes:
                encoded = page.evaluate(
                    """async ([i,mode])=>{
                  await viewer.load(data,data.views[i],mode);
                  return document.querySelector('canvas').toDataURL('image/png').split(',')[1];
                }""",
                    [i, mode],
                )
                image = cv.imdecode(np.frombuffer(base64.b64decode(encoded), "u1"), 1)
                if image.shape != photo(int(i)).shape or image.std() < 2:
                    raise ValueError(f"Invalid {mode} capture for photo {i}")
                if mode == "final":
                    # Bounded exposure fit on a diagnostic grid, repeated in the walkthrough.
                    source = cv.resize(photo(int(i)), (160, 120)).astype(float)
                    trial = cv.resize(image, (160, 120)).astype(float)
                    gain = min(
                        np.linspace(0.8, 1.25, 19),
                        key=lambda g: np.abs(
                            source - np.minimum(255, trial * g)
                        ).mean(),
                    )
                    data["views"][i]["exposure"] = float(gain)
                    adjusted = page.evaluate(
                        """gain=>{
                        viewer.expose(gain);
                        return document.querySelector('canvas').toDataURL().split(',')[1];
                    }""",
                        float(gain),
                    )
                    image = cv.imdecode(
                        np.frombuffer(base64.b64decode(adjusted), "u1"), 1
                    )
                if not cv.imwrite(
                    str(folder / f"{mode}-{i}.webp"),
                    image,
                    [cv.IMWRITE_WEBP_QUALITY, 101 if data.get("objectStudy") else 94],
                ):
                    raise OSError("Failed to write camera render")
            save(
                path, {"version": version, "exposure": data["views"][i].get("exposure")}
            )
            print("Captured", i, flush=True)
        browser.close()


def compare(view, pose, offset, image, masks, label):
    i = view["photo"]
    original = cv.resize(photo(i), GRID[::-1])
    image = cv.resize(image, GRID[::-1])
    scores = appearance(original, image)
    native = photo(i).shape
    points = landmarks[str(i)]["points"]
    errors = [
        np.linalg.norm(project(pose, native, np.add(xyz, offset)) - uv)
        for _, xyz, uv, _ in points
    ]
    scores["landmark"] = float(np.mean(errors))
    dist = cv.distanceTransform(255 - cv.Canny(image, 45, 105), cv.DIST_L2, 3)
    lines = np.zeros(GRID, "uint8")
    for a, b, *_ in landmarks[str(i)]["lines"]:
        u, v = np.rint(
            np.array([a, b]) * GRID[::-1] / np.array(native[:2][::-1])
        ).astype(int)
        cv.line(lines, u, v, 1)
    scores["architecture"] = (
        float((dist[lines > 0] <= 3).mean()) if lines.any() else None
    )
    rows = []
    for m, mask in zip(view["marks"], masks, strict=True):
        if not m["outline"]:
            continue
        ref = polygon(GRID, m["outline"])
        row = measure(ref, mask)
        row["color"] = float(cv.absdiff(original, image)[ref].mean() / 255)
        contours, _ = cv.findContours(
            mask.astype("uint8"), cv.RETR_EXTERNAL, cv.CHAIN_APPROX_SIMPLE
        )
        row["contours"] = [
            cv.approxPolyDP(c, 0.65, True).ravel().tolist() for c in contours
        ]
        m[label] = row
        if m["original"]:
            rows.append(row)
    for k in (
        "missing",
        "occluded",
        "iou",
        "width",
        "height",
        "position",
        "angle",
        "edges",
    ):
        vals = [r[k] for r in rows if r[k] is not None]
        scores[k] = (
            sum(vals)
            if k in ("missing", "occluded")
            else (float(np.mean(vals)) if vals else None)
        )
    return {k: round(v, 4) if v is not None else None for k, v in scores.items()}


def paired_overlap(annotations, ids, mask_list, registry):
    """Compare depth passes only on marks linked to both inventories."""
    groups = defaultdict(list)
    for j, p in enumerate(annotations):
        if p["object"]:
            groups[p["object"]].append(j)
    scores = []
    for key, indices in groups.items():
        ref = np.logical_or.reduce(
            [polygon(GRID, annotations[j]["outline"]) for j in indices]
        )
        pred = (
            visible(ids, family(registry, key))
            if ids is not None
            else np.logical_or.reduce([mask_list[j] for j in indices])
        )
        scores.append(iou(ref, pred))
    return round(float(np.mean(scores)), 4) if scores else None


def assess(data, poses, folder):
    lock = data["lock"]
    registry = read(OUT / "registry.json")
    for key, v in data["views"].items():
        i = int(key)
        original = photo(i)
        shutil.copy(OUT / f"photos/1018-{i:02}.webp", folder / f"photo-{i}.webp")
        frozen = cv.imread(str(OUT / f"after/{i}.png"))
        cv.imwrite(
            str(folder / f"existing-{i}.webp"), frozen, [cv.IMWRITE_WEBP_QUALITY, 94]
        )
        frozen = cv.imread(str(folder / f"existing-{i}.webp"))
        annotations = read(PROP / f"annotations/photos/{i:02}.json")["parts"]
        old = [polygon(GRID, p["render"]) for p in annotations]
        old.extend([np.zeros(GRID, bool)] * (len(v["marks"]) - len(old)))
        v["scores"] = {
            "existing": compare(v, poses[i - 1], [0] * 3, frozen, old, "existing")
        }
        old_ids = cv.resize(
            cv.imread(str(OUT / f"after/{i}-ids.png"), -1),
            GRID[::-1],
            interpolation=cv.INTER_NEAREST,
        )
        v["scores"]["existing"]["paired"] = paired_overlap(
            annotations, old_ids, None, registry
        )
        for mode in ["independent", "reconciled", "final"]:
            single = mode == "independent"
            objects = v["objects"] if single else scene(lock, i)
            pose = v["pose"] if single else lock["cameras"][key]
            offset = [0] * 3 if single else lock["offsets"].get(key, [0] * 3)
            target = v if single else bound_view(v, lock)
            masks = list(masks_for(target, objects, Camera(pose, GRID, original.shape)))
            image = cv.imread(str(folder / f"{mode}-{i}.webp"))
            v["scores"][mode] = compare(v, pose, offset, image, masks, mode)
            v["scores"][mode]["paired"] = paired_overlap(
                annotations, None, masks, registry
            )
        for m in v["marks"]:
            if m.get("final"):
                r = m["final"]
                m["finding"] = m.get("unresolved") or (
                    "Hidden or absent"
                    if r["missing"]
                    else "Possible occlusion"
                    if r["occluded"]
                    else "Weak silhouette"
                    if r["iou"] < 0.35
                    else "Check edges"
                    if r["edges"] < 0.3
                    else "Visible correspondence"
                )
            else:
                m["finding"] = "Inferred structure · no outline"
        print(
            i, v["scores"]["existing"]["iou"], v["scores"]["final"]["iou"], flush=True
        )


def bundle(views, lock, finishes, folder=DEST):
    verify(lock)
    poses = baseline_control()
    prepare(folder, finishes)
    for i, v in views.items():
        v["height"], v["width"] = photo(i).shape[:2]
    kinds = {o[0] for v in [*views.values(), lock] for o in v["objects"].values()}
    data = {
        "area": sum(
            w * d
            for name, _, _, w, d in read(PROP / "architecture/plan.json")["rooms"]
            if name not in {"Pool", "Terrace", "Entrance"}
        ),
        "views": {str(k): v for k, v in views.items()},
        "lock": lock,
        "finishes": finishes,
        "parts": {k: parts(k) for k in sorted(kinds)},
    }
    render(data, folder)
    assess(data, poses, folder)
    return data
