import hashlib
import json
import shutil
import subprocess
from pathlib import Path

import cv2
import numpy as np
from geometry import OUT, PROP, WORK, read, save
from metrics import bbox, compare, optics, photo, priority
from scipy.spatial.transform import Rotation

info = read(PROP / "property.json")
order = info["order"]
axes = ["x", "y", "z", "yaw", "pitch", "vfov", "roll"]
transform = ["x", "y", "z", "width", "height", "depth", "yaw"]


def baseline():
    return dict(
        poses=[p + [0] for p in read(PROP / "cameras/baseline.json")],
        objects={},
        materials=read(PROP / "materials/finish.json"),
        lighting=read(PROP / "lighting/day.json"),
    )


channels = ("red", "green", "blue")


def state(scene, reg):
    matrices = {}
    tints = {}
    names = sorted(scene["objects"], key=len)
    for k, r in reg.items():
        t = np.eye(4)
        tint = np.ones(3)
        for name in names:
            if k != name and not k.startswith(name + "."):
                continue
            params = scene["objects"][name]
            pivot = np.array(reg[name]["center"])
            pivot[1] -= reg[name]["size"][1] / 2
            profile = priority.get(name, {})
            tint *= [params.get(c, 1) for c in channels]
            if not set(params).intersection(transform):
                continue
            pivot = np.array(profile.get("pivot", pivot))
            m = np.eye(4)
            axis = np.deg2rad(profile.get("axis", 0))
            m[:3, :3] = (
                Rotation.from_euler("y", axis + params.get("yaw", 0)).as_matrix()
                @ np.diag([params.get(a, 1) for a in transform[3:6]])
                @ Rotation.from_euler("y", -axis).as_matrix()
            )
            m[:3, 3] = (
                pivot + [params.get(a, 0) for a in transform[:3]] - m[:3, :3] @ pivot
            )
            t = t @ m
        if (tint != 1).any():
            tints[k] = tint.tolist()
        if not np.array_equal(t, np.eye(4)):
            matrices[k] = t.T.ravel().tolist()
    return dict(
        materials=scene["materials"],
        lighting=scene["lighting"],
        transforms=matrices,
        tints=tints,
    )


def prepare():
    WORK.mkdir(exist_ok=True)
    OUT.mkdir(exist_ok=True)
    shutil.copytree("engine/assets", OUT, dirs_exist_ok=True)
    shutil.copyfile("engine/index.html", OUT / "walk.html")
    for f in ["app.js", "style.css"]:
        shutil.copy("engine/" + f, OUT)
    (OUT / "photos").mkdir(exist_ok=True)
    for i in order:
        shutil.copy(Path(info["photos"]) / f"1018-{i:02}.webp", OUT / "photos")
    subprocess.run(["node", "all.mjs"], cwd="engine", check=True)


def export(scene, reg):
    save(OUT / "registry.json", reg)
    save(OUT / "poses.json", scene["poses"])
    save(OUT / "state.json", state(scene, reg))


def digest(data):
    return hashlib.sha256(json.dumps(data, sort_keys=True).encode()).hexdigest()[:24]


def fingerprint():
    h = hashlib.sha256()
    for path in [
        OUT / "geo.dat",
        OUT / "ids.gz",
        OUT / "view.js",
        *sorted(OUT.glob("*.webp")),
        *sorted((OUT / "photos").glob("*")),
        *[
            Path("pipeline") / f
            for f in ("metrics.py", "geometry.py", "scene.py", "capture.py")
        ],
        OUT / "app.js",
        WORK / "registry.json",
        *sorted(PROP.glob("annotations/*.json")),
    ]:
        h.update(path.read_bytes())
    return h.hexdigest()


class Evaluator:
    def __init__(self, browser, reg, version, regions, marks=None):
        self.browser = browser
        self.reg = reg
        self.marks = marks or {}
        self.version = digest([version, marks]) if marks else version
        self.regions = regions
        self.cache = WORK / "cache"
        self.cache.mkdir(exist_ok=True)

    def evaluate(self, scene, i, folder=None):
        pose = scene["poses"][i - 1]
        h, w = photo(i).shape[:2]
        scale = 360 / max(w, h)
        dw, dh = round(w * scale), round(h * scale)
        params = state(scene, self.reg)
        region = self.regions.get(str(i))
        key = digest([self.version, i, pose, params, region])
        path = self.cache / (key + ".json")
        if not folder and path.exists():
            return read(path)
        image = self.browser.shot(
            params, pose, w if folder else dw, h if folder else dh
        )
        mask, depth = self.browser.pixels(dw, dh)
        metrics = compare(
            self.reg, i, pose, image, mask, region, self.marks.get(str(i))
        )
        if not folder:
            save(path, metrics)
            return metrics
        folder.mkdir(exist_ok=True)
        cv2.imwrite(str(folder / f"{i}.png"), image)
        cv2.imwrite(str(folder / f"{i}-ids.png"), mask)
        cv2.imwrite(str(folder / f"{i}-depth.png"), depth)
        by_id = {v["number"]: k for k, v in self.reg.items()}
        visible = {}
        for num in np.unique(mask):
            if not num:
                continue
            object_key = by_id[num]
            sil = mask == num
            count = int(sil.sum())
            item = dict(pixels=count, box=bbox(sil), occluded=None)
            if count > 30 and object_key not in ("shell.walls", "shell.floor"):
                alone, _ = self.browser.pixels(dw, dh, int(num))
                item["occluded"] = max(
                    0.0, float(1 - count / max(1, (alone == num).sum()))
                )
            visible[object_key] = item
        return dict(
            metrics=metrics,
            visible=visible,
            camera=optics(i, pose),
            grid=[dw, dh],
            hash=key,
        )
