"""Assess likely materials by physical item, surface and listing camera."""

import argparse
import gzip
import itertools
import shutil
import subprocess
import tempfile
from collections import Counter, defaultdict
from copy import deepcopy
from pathlib import Path

import cv2 as cv
import numpy as np
from daylight import unpack
from geometry import OUT, WORK, read, save
from geometry_studio import STUDIO
from item_materials import PROFILES, fitted, infer, observations
from metrics import bbox, iou, photo, polygon
from object_quality import load_study
from realism import digest, evaluation, fingerprint, freeze
from walk_quality import PHOTOS, check_bounds, views, visibility

SOURCE = OUT / "geometry-realism"
DEST = OUT / "geometry-surfaces"
ROOT = WORK / "geometry-first/surfaces"


def parts(villa, batches, source):
    keys = [r["name"] for r in villa["audit"]]
    parts = {}
    ranges = defaultdict(list)
    tagged = []
    # Recompiled IDs are safe to transfer only to the exact published vertices
    # and triangles. Draw counts alone do not establish their correspondence.
    with gzip.open(source / "villa.bin.gz", "rb") as f:
        for j, (draw, v, idx) in enumerate(batches):
            n = len(v)
            if (
                f.read(n * 12) != v[:, :3].tobytes()
                or f.read(n * 8) != v[:, 6:8].tobytes()
            ):
                raise ValueError("Stale vertex or UV data")
            f.read(n * 9 + (-n * 29) % 4)
            if f.read(idx.nbytes) != idx.tobytes():
                raise ValueError("Stale triangle data")
            if draw["group"] == "cut":
                continue
            # Retain each submaterial of mixed objects, even those sharing a draw.
            labels = v[:, 11].astype("i")
            if not (labels[idx] == labels[idx[:, :1]]).all():
                raise ValueError("Mixed object triangle")
            surface_ids = np.zeros(len(keys), "i")
            for owner in np.unique(labels):
                surface = (keys[owner], draw["finish"])
                surface_ids[owner] = parts.setdefault(surface, len(parts))
            tagged_v = v.copy()
            tagged_v[:, 11] = surface_ids[labels]
            tagged.append((draw, tagged_v, idx))
            ids = surface_ids[labels[idx[:, 0]]]
            boundary = np.r_[0, np.flatnonzero(np.diff(ids)) + 1, len(ids)]
            for start, stop in itertools.pairwise(boundary):
                ranges[j].append(
                    [int(3 * start), int(3 * (stop - start)), int(ids[start])]
                )
        if f.read(1):
            raise ValueError("Trailing villa data")
    return parts, ranges, tagged


def apply(dest, villa, ranges, profiles):
    data = deepcopy(villa)
    data["finishes"] = profiles
    for j, rows in ranges.items():
        data["draws"][j]["ranges"] = [r for r in rows if r[2] in profiles]
    save(dest / "villa.json", data)


def setup(source, dest, study, raw):
    site = read(source / "tour.json")
    plan = read(source / "layout.json")
    villa = read(source / "villa.json")
    if site["realism"]["geometry"] != digest(freeze(study, site, plan)):
        raise ValueError("Rebuild the registered walkthrough")
    subprocess.run(
        ["node", "pipeline/walk_mesh.mjs", source / "tour.json", raw], check=True
    )
    meta, batches = unpack(raw)
    check_bounds(site["objects"], meta["audit"])
    if meta != {k: villa[k] for k in ("draws", "audit")}:
        raise ValueError("Rebuild the walk mesh before assessing materials")
    catalog, ranges, tagged = parts(villa, batches, source)
    annotations = observations(study, plan, site["objects"])
    parents = read("properties/1018/patterns.json")
    profiles = {}
    for (key, finish), sid in catalog.items():
        profile = infer(key, finish, annotations[key])
        source_key = parents.get(key)
        if not profile and source_key and not annotations[key]:
            profile = infer(source_key, finish, annotations[source_key])
            if profile:
                profile["evidence"] = "inherited"
        model = site.get("references", {}).get(key, {})
        family = model.get("surface", {}).get("profiles", {}).get(finish)
        if not profile and family:
            base, roughness, metalness, pitch = PROFILES[family]
            profile = {
                "material": family,
                "base": base,
                "roughness": roughness,
                "metalness": metalness,
                "pitch": pitch,
                "vertical": False,
                "evidence": "design",
            }
        if profile:
            profiles[sid] = profile
    print(
        len(catalog),
        "parts",
        len(profiles),
        "identified finishes",
        Counter(p["material"] for p in profiles.values()),
        flush=True,
    )
    shutil.copytree(source, dest, dirs_exist_ok=True)
    for script in ("daylight.js", "item-materials.js"):
        shutil.copy(STUDIO / script, dest)
    return site, plan, villa, catalog, ranges, tagged, annotations, profiles


def features(image):
    # A scale-specific appearance check. Gloss can also come from a window or
    # exposure, so highlight contrast never determines a material by itself.
    g = cv.cvtColor(image, cv.COLOR_BGR2GRAY).astype("f")
    dx = cv.Sobel(g, cv.CV_32F, 1, 0, scale=0.125)
    dy = cv.Sobel(g, cv.CV_32F, 0, 1, scale=0.125)
    return np.dstack((g, g - cv.GaussianBlur(g, (7, 7), 1.3), dx, dy, image))


def describe(samples):
    light, grain, x, y = samples[:, :4].T
    texture = float(np.mean(np.abs(grain)))
    highlight = float(np.percentile(light, 95) - np.median(light))
    contrast = float(light.std())
    gradient = float(np.mean(np.hypot(x, y)))
    return {
        "texture": round(texture, 3),
        "highlight": round(highlight, 3),
        "contrast": round(contrast, 3),
        "gradient": round(gradient, 3),
    }


def measure(mat, target):
    a, b = describe(mat), describe(target)
    loss = sum(
        abs(a[k] - b[k]) * w
        for k, w in (
            ("texture", 2),
            ("highlight", 0.25),
            ("contrast", 0.5),
            ("gradient", 1),
        )
    )
    rgb = float(np.abs(mat[:, 4:] - target[:, 4:]).mean())
    return {**a, "rgb": round(rgb, 3), "loss": round(loss, 3)}


def masks(group, owner, ids, actual, marks):
    choices = []
    for keys, mark in marks:
        if not mark["outline"] or mark["material"] in ("", "Unconfirmed"):
            continue
        if any(k not in owner for k in keys):
            continue
        expected = polygon(ids.shape, mark["outline"])
        full = np.isin(ids, [p for k in keys for p in owner[k]])
        fraction = float(iou(expected, full))
        mask = expected & actual
        interior = cv.erode(mask.astype("uint8"), np.ones((3, 3), "uint8")).astype(bool)
        choices.append((fraction, len(keys) == 1, interior.sum(), interior, mark))
    if not choices:
        return None
    overlap, individual, n, mask, mark = max(
        choices, key=lambda x: (x[0] >= 0.1 and x[2] >= 80, x[1], x[0], x[2])
    )
    if not n:
        return None
    y, x = np.nonzero(mask)
    test = (x // 8 + y // 8) % 2 == 1
    eligible = overlap >= 0.10 and n >= 80 and min(test.sum(), (~test).sum()) >= 25
    contours = cv.findContours(
        mask.astype("uint8"), cv.RETR_EXTERNAL, cv.CHAIN_APPROX_SIMPLE
    )[0]
    outline = [
        cv.approxPolyDP(c, 0.9, True).reshape(-1, 2).tolist()
        for c in contours
        if cv.contourArea(c) >= 3
    ]
    return {
        "part": group,
        "mark": mark["number"],
        "overlap": round(overlap, 3),
        "individual": individual,
        "pixels": int(n),
        "eligible": bool(eligible),
        "region": bbox(mask),
        "outline": outline,
        "_coords": (y[test], x[test]),
        "_fit": (y[~test], x[~test]),
        "_visible": np.nonzero(actual),
    }


def evidence(site, plan, catalog, tagged, annotations, folder):
    owner = defaultdict(list)
    for (key, finish), sid in catalog.items():
        owner[key].append(sid)
    samples = []
    for opened in (True, False):
        trace, geom = visibility(tagged, site["objects"], opened)
        for i in PHOTOS:
            pose = plan["cameras"][str(i)]["site"]
            if (pose[0] < 14.95) != opened:
                continue
            im = cv.imread(str(folder / f"{i}.png"))
            ids = trace(pose, photo(i).shape, im.shape[:2])
            visible = set(np.unique(ids))
            src = features(
                cv.resize(photo(i), im.shape[1::-1], interpolation=cv.INTER_AREA)
            )
            for (key, finish), sid in catalog.items():
                if sid not in visible or key not in site["objects"]:
                    continue
                marks = [(keys, m) for view, keys, m in annotations[key] if view == i]
                row = masks(sid, owner, ids, ids == sid, marks)
                if row is None:
                    continue
                row.update(view=i, shape=list(ids.shape))
                if row["eligible"]:
                    row["_target"] = src[row["_coords"]]
                    row["_whole"] = src[row["_visible"]]
                    row["photo"] = describe(row["_target"])
                    row["fit"] = describe(src[row["_fit"]])
                samples.append(row)
        del trace, geom
    return samples


def assess(samples, folder, stage):
    for i in PHOTOS:
        mat = features(cv.imread(str(folder / f"{i}.png")))
        for row in samples:
            if row["view"] != i or not row["eligible"]:
                continue
            score = measure(mat[row["_coords"]], row["_target"])
            score["whole"] = measure(mat[row["_visible"]], row["_whole"])["loss"]
            row[stage] = score
            if stage == "before":
                row["baselineFit"] = describe(mat[row["_fit"]])


def calibrate(samples, profiles):
    result = {}
    for sid, profile in profiles.items():
        rows = [r for r in samples if r["part"] == sid and r["eligible"]]
        if not rows:
            result[sid] = profile
            continue

        def delta(k, rows=rows):
            return np.median([r["fit"][k] - r["baselineFit"][k] for r in rows])

        result[sid] = fitted(profile, delta("texture"), delta("highlight"))
    return result


def select(samples, profiles):
    by_id = defaultdict(list)
    for row in samples:
        if row["eligible"]:
            by_id[row["part"]].append(row)
    decisions = {}
    for sid in profiles:
        rows = by_id[sid]
        if not rows:
            decisions[sid] = "unmeasured"
            continue
        # Match the material class first. Tune the physical finish only when
        # every supported camera favours it. RGB cannot select a class.
        use_fit = all(
            r["fitted"]["loss"] + 0.25 < r["standard"]["loss"]
            and r["fitted"]["whole"] <= r["standard"]["whole"]
            and r["fitted"]["rgb"] <= r["standard"]["rgb"] + 1
            for r in rows
        )
        decisions[sid] = "fitted" if use_fit else "standard"
    return decisions


def trial(dest, root, variant, villa, ranges, profiles):
    apply(dest, villa, ranges, profiles)
    folder = root / variant
    stamp = root / (variant + ".json")
    revision = fingerprint(dest / "villa.json")
    if not stamp.exists() or read(stamp) != {
        "revision": revision,
        "images": [
            fingerprint(folder / f"{i}.png") if (folder / f"{i}.png").exists() else None
            for i in PHOTOS
        ],
    }:
        subprocess.run(
            ["node", "pipeline/walk_capture.mjs", dest, folder, "lit"], check=True
        )
        save(
            stamp,
            {
                "revision": revision,
                "images": [fingerprint(folder / f"{i}.png") for i in PHOTOS],
            },
        )
    return folder


def serial(row):
    return {k: v for k, v in row.items() if not k.startswith("_")}


def report(
    site, catalog, annotations, samples, profiles, decisions, chosen, token, root
):
    inventory = {
        key: {
            "key": key,
            "kind": r[0],
            "parts": [],
            "sources": [
                {
                    "view": i,
                    "name": m["name"],
                    "note": m["material"],
                    "mark": m["number"],
                    "group": len(keys) > 1,
                }
                for i, keys, m in annotations[key]
                if m["material"] and m["material"] != "Unconfirmed"
            ],
        }
        for key, r in site["objects"].items()
    }
    for (key, finish), sid in catalog.items():
        if key not in inventory:
            continue
        rows = sorted(
            [serial(r) for r in samples if r["part"] == sid],
            key=lambda r: (-int(r["eligible"]), -r["pixels"]),
        )
        part = {
            "previous": finish,
            "profile": profiles.get(sid),
            "applied": chosen.get(sid),
            "decision": decisions.get(sid, "existing"),
            "views": rows,
        }
        inventory[key]["parts"].append(part)
    count = Counter()
    queue = root / "items"
    queue.mkdir(exist_ok=True)
    for key, item in inventory.items():
        item["status"] = (
            "Applied"
            if any(p["applied"] for p in item["parts"])
            else "Retained"
            if any(p["profile"] for p in item["parts"])
            else "Review"
            if item["sources"]
            else "Estimate"
        )
        count[item["status"]] += 1
        save(queue / f"{key}.json", {"token": token, **item})
    return {"items": list(inventory.values()), "counts": count, "token": token}


def run(dest, source, study):
    with tempfile.TemporaryDirectory() as tmp:
        site, plan, villa, catalog, ranges, tagged, annotations, profiles = setup(
            source, dest, study, Path(tmp)
        )
    baseline = read(source / "quality.json")
    if baseline["selected"] != site["realism"]["preset"]:
        raise ValueError("Walk lighting changed since the reference capture")
    if evaluation(views(source / "after")) != {
        **baseline["results"][baseline["selected"]],
        "views": {
            int(k): v
            for k, v in baseline["results"][baseline["selected"]]["views"].items()
        },
    }:
        raise ValueError("Stale walkthrough reference frames")
    for i in PHOTOS:
        if fingerprint(source / f"1018-{i:02}.webp") != fingerprint(
            OUT / f"photos/1018-{i:02}.webp"
        ):
            raise ValueError("Changed source photo")
    from closeups import capture, export
    from references import prepare

    initial = deepcopy(site)
    assessment = prepare(study, initial, plan, offline=True)
    if initial["references"] != site.get("references"):
        raise ValueError("Rebuild the walkthrough after changing a reference")
    token = digest(
        [
            baseline["token"],
            {
                p.name: fingerprint(p)
                for p in [
                    *sorted(dest.glob("*.js")),
                    *sorted(dest.glob("*.gz")),
                    *sorted(dest.glob("*.webp")),
                    *sorted((dest / "after").glob("*.png")),
                    dest / "tour.json",
                    dest / "layout.json",
                    Path("pipeline/walk_capture.mjs"),
                    Path("pipeline/item_materials.py"),
                    Path(__file__),
                ]
            },
            annotations,
        ]
    )
    root = ROOT / token
    root.mkdir(parents=True, exist_ok=True)
    samples = evidence(site, plan, catalog, tagged, annotations, source / "after")
    assess(samples, source / "after", "before")
    save(root / "evidence.json", [serial(r) for r in samples])
    calibrated = calibrate(samples, profiles)
    for variant in ("standard", "fitted"):
        folder = trial(
            dest,
            root,
            variant,
            villa,
            ranges,
            calibrated if variant == "fitted" else profiles,
        )
        assess(samples, folder, variant)
    decisions = select(samples, profiles)
    for r in samples:
        sid = r["part"]
        if not r["eligible"] or sid not in profiles or decisions[sid] == "retain":
            continue
        a, b = r["before"], r[decisions[sid]]
        if b["loss"] > a["loss"] + 2 or b["rgb"] > a["rgb"] + 7:
            decisions[sid] = "retain"
    chosen = {
        k: calibrated[k] if decisions[k] == "fitted" else p
        for k, p in profiles.items()
        if decisions[k] != "retain"
    }
    folder = trial(dest, root, "assembled", villa, ranges, chosen)
    assess(samples, folder, "after")
    # Catch changes due to occlusion and reflections when the individual
    # material decisions are assembled. Roll back once and check again.
    bad = {
        r["part"]
        for r in samples
        if r["eligible"]
        and r["part"] in chosen
        and (
            r["after"]["loss"] > r["before"]["loss"] + 2
            or r["after"]["rgb"] > r["before"]["rgb"] + 7
        )
    }
    if bad:
        for sid in bad:
            del chosen[sid]
            decisions[sid] = "retain"
        folder = trial(dest, root, "rollback", villa, ranges, chosen)
        assess(samples, folder, "after")
    inventory = report(
        site, catalog, annotations, samples, profiles, decisions, chosen, token, root
    )
    summary = {
        "source": baseline["token"],
        "selection": Counter(decisions.values()),
        "items": inventory["counts"],
        "families": Counter(p["material"] for p in chosen.values()),
    }
    measured = [r for r in samples if r["eligible"] and r["part"] in profiles]
    summary["measured"] = len(measured)
    summary["measuredParts"] = len({r["part"] for r in measured})
    for stage in ["before", "standard", "fitted", "after"]:
        summary[stage] = (
            {
                k: round(float(np.mean([r[stage][k] for r in measured])), 4)
                for k in ["loss", "rgb"]
            }
            if measured
            else None
        )
    print(summary, flush=True)
    (dest / "after").rename(dest / "previous")
    shutil.copytree(folder, dest / "after")
    baseline["results"]["previous"] = baseline["results"][baseline["selected"]]
    baseline["results"]["surfaces"] = evaluation(views(folder))
    baseline["selected"] = "surfaces"
    baseline["materials"] = summary
    site["realism"]["materials"] = token
    save(dest / "tour.json", site)
    for script in ("items.html", "walk-review.html", "tour.js"):
        shutil.copy(STUDIO / script, dest)
    # Inspect the selected lighting and final shader choices after rollback.
    inspected = capture(dest, assessment, final=True)
    baseline["inspection"] = inspected.name
    save(dest / "quality.json", baseline)
    export(dest, inspected, inventory["items"])
    save(dest / "items.json", inventory)
    save(root / "results.json", summary)
    return {"token": token, "root": str(root)}


def publish(study, *, require_verified=False):
    from object_review import collect

    with tempfile.TemporaryDirectory(dir=OUT) as tmp:
        result = run(Path(tmp), SOURCE, study)
        if not collect(Path(tmp)) and require_verified:
            raise ValueError(
                "Unresolved object or source reviews. Kept the previous walk."
            )
        if DEST.exists():
            shutil.rmtree(DEST)
        shutil.move(tmp, DEST)
    save(ROOT / "latest.json", result)
    print("Walk and material review", DEST)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--study", type=Path, default=OUT / "geometry-draft")
    parser.add_argument("--require-verified", action="store_true")
    args = parser.parse_args()
    publish(load_study(args.study)[0], require_verified=args.require_verified)
