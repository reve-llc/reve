"""Review the compiled model in site coordinates, including depth occlusion."""

from collections import Counter

import cv2 as cv
import numpy as np
from embreex.mesh_construction import TriangleMesh
from embreex.rtcore_scene import EmbreeScene
from geometry import save
from metrics import appearance, bbox, iou, photo, polygon
from perspective import rays

PHOTOS = range(1, 15)


def check_bounds(objects, audit):
    if [a["name"] for a in audit] != [*objects, "garden", "infill"]:
        raise ValueError("Lost or reordered physical objects")
    for row in audit:
        n = row["name"]
        if (
            not row["triangles"]
            or not row["extents"]
            or not np.isfinite(row["extents"]).all()
        ):
            raise ValueError("Missing geometry for " + n)
        if n not in objects:
            continue
        _kind, _, _, _, w, h, d, *_ = objects[n]
        low = np.array([-w / 2, 0, -d / 2])
        high = np.array([w / 2, h, d / 2])
        left, bottom, back = low - row["extents"][:3]
        right, top, front = row["extents"][3:] - high
        # Baseboards, projecting sills, and the return bar on the inside face.
        depth = 0.051 if objects[n][-1] == "wall" else 0.012
        if (
            left > (0.181 if n == "pull" else 0.012)
            or max(right, bottom, top) > 0.012
            or max(front, back) > depth
        ):
            raise ValueError("Assembly exceeds its footprint or height " + n)


def views(folder):
    result = {}
    for i in PHOTOS:
        frame = cv.imread(str(folder / f"{i}.png"))
        if frame is None or frame.std() < 2:
            raise ValueError(f"Empty browser capture {i}")
        ref = cv.resize(photo(i), frame.shape[1::-1], interpolation=cv.INTER_AREA)
        result[i] = {k: round(v, 5) for k, v in appearance(frame, ref).items()}
    return result


def average(rows):
    return {
        k: round(float(np.mean([row[k] for row in rows.values()])), 5)
        for k in next(iter(rows.values()))
    }


def visibility(batches, objects, opened):
    scene = EmbreeScene()
    points = []
    ids = []
    for batch, v, index in batches:
        if batch["group"] in ("cut", "service") or batch["finish"] in (
            "glass",
            "sheer",
        ):
            continue
        triangles = v[index, :3]
        if batch["group"] == "entrance" and opened:
            _, x, _, z, w, *_ = objects["entrance"]
            pivot = np.array([x, 0, z - w / 2], "f")
            triangles = (triangles - pivot)[..., [2, 1, 0]] * [1, 1, -1] + pivot
        points.append(triangles)
        ids.append(v[index[:, 0], 11])
    geom = TriangleMesh(scene, np.concatenate(points).astype("f"))
    labels = np.concatenate([*ids, [-1]]).astype("i")

    def trace(pose, original, size):
        y, x = np.indices(size)
        uv = np.stack(
            [(x + 0.5) * original[1] / size[1], (y + 0.5) * original[0] / size[0]],
            axis=-1,
        )
        directions = rays(pose, original, uv).reshape(-1, 3).astype("f")
        origins = np.zeros_like(directions)
        origins[:] = pose[:3]
        return labels[scene.run(origins, directions)].reshape(size)

    return trace, geom


def inspect_mark(mark, keys, ids, ref, img):
    row = {
        "mark": mark["number"],
        "name": mark["name"],
        "keys": keys,
        "status": "unmapped",
    }
    if not keys or None in keys or not mark["outline"]:
        return row
    target = polygon(ids.shape, mark["outline"])
    actual = np.isin(ids, keys)
    shared = target & actual
    row.update(
        target=bbox(target),
        visible=bbox(actual),
        overlap=round(float(iou(target, actual)), 4),
    )
    if (
        row["overlap"] < 0.10
        or cv.erode(shared.astype("uint8"), np.ones((3, 3), "uint8")).sum() < 80
    ):
        row["status"] = "insufficient overlap"
    else:
        row["color"] = round(float(cv.absdiff(ref, img)[shared].mean() / 255), 4)
        row["status"] = (
            "placement"
            if row["overlap"] < 0.5
            else "finish"
            if row["color"] > 0.12
            else "inspect"
        )
    return row


def handoffs(root, study, site, plan, meta, batches, folder, token):
    names = [row["name"] for row in meta["audit"]]
    lookup = {k: j for j, k in enumerate(names)}
    lookup.update(
        {
            alias: lookup[key]
            for alias, key in {
                **plan["aliases"],
                "entry.door": "entrance",
                "entry.pull": "pull",
            }.items()
            if key in lookup
        }
    )
    counts = Counter()
    touched = set()
    for opened in [True, False]:
        trace, geom = visibility(batches, site["objects"], opened)
        for i in PHOTOS:
            pose = plan["cameras"][str(i)]["site"]
            if (pose[0] < 14.95) != opened:
                continue
            img = cv.imread(str(folder / f"{i}.png"))
            ref = cv.resize(photo(i), img.shape[1::-1], interpolation=cv.INTER_AREA)
            ids = trace(pose, photo(i).shape, img.shape[:2])
            rows = []
            for mark in study["views"][str(i)]["marks"]:
                keys = mark["keys"]
                indices = [lookup.get(k) for k in keys]
                row = inspect_mark(mark, indices, ids, ref, img)
                row["keys"] = keys
                row["bounds"] = {
                    names[j]: meta["audit"][j]["extents"]
                    for j in indices
                    if j is not None
                }
                counts[row["status"]] += 1
                if row["status"] in ("placement", "finish", "inspect"):
                    touched.update(row["bounds"])
                rows.append(row)
            rows.sort(key=lambda r: r.get("overlap", 2))
            for j in range(0, len(rows), 6):
                save(
                    root / f"photo-{i:02}-{j // 6:02}.json",
                    {
                        "token": token,
                        "camera": pose,
                        "photo": f"1018-{i:02}.webp",
                        "render": f"{folder.name}/{i}.png",
                        "observations": rows[j : j + 6],
                    },
                )
        del geom, trace
    save(root / "no-measurement.json", sorted(set(names) - touched))
    return {"counts": counts, "objectsMeasured": len(touched)}
