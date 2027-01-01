import copy
import shutil

import cv2
import numpy as np
from geometry import OUT, PROP, WORK, read, save
from metrics import evidence
from photo_reviews import observations
from scene import info, order, state


def adjusted(reg, scene):
    accepted = copy.deepcopy(reg)
    params = state(scene, reg)
    for key, r in accepted.items():
        if "profile" not in r:
            continue
        profile = r["profile"]
        axis = np.deg2rad(profile.get("axis", 0))
        c, s = np.cos(axis), np.sin(axis)
        transform = np.array(params["transforms"].get(key, np.eye(4))).reshape(4, 4).T
        basis = transform[:3, :3] @ [[c, 0, s], [0, 1, 0], [-s, 0, c]]
        profile["local_size"] = (
            profile["local_size"] * np.linalg.norm(basis, axis=0)
        ).tolist()
        profile["yaw"] = float(np.rad2deg(np.arctan2(-basis[2, 0], basis[0, 0])))
        profile["rgb_gain"] = params["tints"].get(key, [1, 1, 1])
    for k, values in params["transforms"].items():
        m = np.array(values).reshape(4, 4).T
        r = accepted[k]
        r["center"] = (m @ np.r_[r["center"], 1])[:3].tolist()
        r["size"] = (np.abs(m[:3, :3]) @ r["size"]).tolist()
    return accepted


def bundle(before, after, run, config, initial):
    reg = read(WORK / "registry.json")
    scene = run["scene"]
    for folder in ("before", "after"):
        for i in order:
            mask = cv2.imread(str(OUT / f"{folder}/{i}-ids.png"), -1)
            cv2.imwrite(
                str(OUT / f"{folder}/{i}-pick.png"),
                np.stack([np.zeros_like(mask), mask >> 8, mask & 255], axis=-1).astype(
                    "uint8"
                ),
            )
    save(OUT / "parts.json", observations(order, reg, run.get("photo_reviews"), after))
    save(OUT / "registry.json", adjusted(reg, scene))
    save(OUT / "poses.json", scene["poses"])
    # The transforms always use the imported pivots.
    save(OUT / "state.json", state(scene, reg))
    shutil.copytree("studio", OUT, dirs_exist_ok=True)
    save(
        OUT / "survey.json",
        dict(
            property=info,
            plan=read(PROP / "architecture/plan.json"),
            evidence=evidence,
            run={k: run[k] for k in ["progress", "history", "tokens"]},
            before=before,
            after=after,
            base=adjusted(reg, initial),
            base_materials=initial["materials"],
            config={k: config[k] for k in ("property", "targets", "scope", "stop")},
        ),
    )
