"""One deterministic agent per object with a separate acceptance authority."""

import math

import cv2 as cv
import numpy as np
import yaml
from construction import parts
from geometry import PROP, read
from metrics import angle, bbox, iou, photo, polygon
from perspective import initial, intersect, rays, rotation
from photo_reviews import validate_polygon
from solid import Camera

ROOT = PROP / "geometry"
GRID = (180, 240)


def observations(i):
    spec = yaml.safe_load((ROOT / f"{i:02}.yaml").read_text())
    raw = read(PROP / f"annotations/photos/{i:02}.json")["parts"]
    marks = [{k: p[k] for k in ("name", "outline", "color", "material")} for p in raw]
    for j, (name, outline) in sorted(spec.get("extras", {}).items()):
        if j != len(marks) + 1:
            raise ValueError((i, "extra", j))
        marks.append(
            {
                "name": name,
                "outline": outline,
                "material": "Unconfirmed",
                "color": "Unconfirmed",
            }
        )
    if set(spec["objects"]) != set(range(1, len(marks) + 1)):
        raise ValueError(f"Observation coverage for photo {i}")
    objects = {}
    parents = spec.get("parents") or {}
    for j, m in enumerate(marks, 1):
        if m["outline"]:
            validate_polygon(m["outline"])
        key, *args = spec["objects"][j]
        m.update(number=j, keys=[], history=[], original=j <= len(raw))
        if key == "group":
            m["keys"] = args
        elif key == "unresolved":
            m["unresolved"] = args[0]
        else:
            if (
                key in objects
                or len(args) not in (8, 9)
                or min(args[4:7]) <= 0
                or not parts(args[0])
            ):
                raise ValueError((i, j, key, args))
            objects[key] = args if len(args) == 9 else [*args, 0]
            m["keys"] = [key]
            m["id"] = key
    for m in marks:
        if not set(m["keys"]) <= objects.keys():
            raise ValueError((i, m["keys"]))
        key = m.get("id")
        chain = []
        while key in parents:
            key = parents[key]
            if key in chain or key not in objects:
                raise ValueError((i, key))
            chain.append(key)
        m["agent"] = f"photo-{i:02}/" + (
            chain[-1] if chain else m.get("id", f"review-{m['number']}")
        )
        m["reference"] = parents.get(
            m.get("id"), spec["room"] + " · layout and photo rays"
        )
    return {
        "photo": i,
        "pose": initial(spec["camera"]),
        "marks": marks,
        "objects": objects,
        "parents": parents,
        "room": spec["room"],
        "evidence": spec["evidence"],
        "round": 0,
    }


def moved(objects, parents, key, new):
    """Return a candidate snapshot. Preserve dependent offsets in the parent's frame."""
    result = objects.copy()
    old = result[key]
    result[key] = new

    def rotate(v, deg):
        a = math.radians(deg)
        return (
            np.array(
                [
                    [math.cos(a), 0, math.sin(a)],
                    [0, 1, 0],
                    [-math.sin(a), 0, math.cos(a)],
                ]
            )
            @ v
        )

    for child, parent in parents.items():
        if parent != key:
            continue
        obj = result[child].copy()
        offset = rotate(np.subtract(obj[1:4], old[1:4]), -old[7])
        offset *= np.divide(new[4:7], old[4:7])
        obj[1:4] = (rotate(offset, new[7]) + new[1:4]).tolist()
        obj[7] += new[7] - old[7]
        result = moved(result, parents, child, obj)
    return result


def measure(ref, pred):
    x, y, w, h = bbox(ref)
    X, Y, W, H = bbox(pred)
    turn = abs(angle(ref) - angle(pred)) % math.pi

    def edge(m):
        return cv.morphologyEx(
            m.astype("uint8"), cv.MORPH_GRADIENT, np.ones((3, 3), "uint8")
        )

    return {
        "iou": round(float(iou(ref, pred)), 4),
        "missing": not W,
        "width": abs(W - w),
        "height": abs(H - h),
        "position": None
        if not W
        else round(math.hypot(x - X + (w - W) / 2, y - Y + (h - H) / 2), 2),
        "angle": None if not W else round(math.degrees(min(turn, math.pi - turn)), 2),
        "occluded": bool(W and pred.sum() < ref.sum() * 0.35),
        "edges": round(float(iou(edge(ref), edge(pred))), 4),
    }


def visible(ids, indices):
    if len(indices) == 1:
        return ids == indices[0]
    return np.isin(ids, indices)


def stage(key, obj, parent):
    kind, _, _, _, w, h, d, *_ = obj
    if kind in ("beam", "roof", "window", "door", "frame", "curtain") or any(
        t in key.lower()
        for t in ("wall", "floor", "ceiling", "partition", "rafter", "threshold")
    ):
        return 1
    if (
        parent
        or kind in ("chair", "stool", "lamp", "plant", "tap", "pillow", "cylinder")
        or max(w, h, d) < 1
    ):
        return 5
    return 3


class ObjectAgent:
    def __init__(self, view, mark):
        self.mark = mark
        self.key = mark["id"]
        self.parent = view["parents"].get(self.key)
        self.stage = stage(self.key, view["objects"][self.key], self.parent)
        self.ref = polygon(GRID, mark["outline"])

    def propose(self, view, pred, round_number):
        obj = view["objects"][self.key]
        kind, x, y, z, w, h, d, yaw, roll = obj
        if not self.ref.any() or not pred.any():
            return
        u, v, a, b = bbox(self.ref)
        U, V, A, B = bbox(pred)
        # A truncated mask is a lower bound, never a reason to shrink the assembly.
        unclipped = (
            min(u, v, U, V) > 0
            and max(u + a, U + A) < GRID[1]
            and max(v + b, V + B) < GRID[0]
        )
        if unclipped and self.stage != 1:
            sx, sy = np.clip([a / A, b / B], 0.93, 1.07)
            yield "dimensions", [kind, x, y, z, w * sx, h * sy, d * sx, yaw, roll]
        # Keep the sill, wall or threshold fixed while testing extents.
        if (
            unclipped
            and self.stage == 1
            and kind in ("panel", "door", "frame", "window", "beam", "roof")
            and "floor" not in self.key
        ):
            sx, sy = np.clip([a / A, b / B], 0.97, 1.03)
            yield "span", [kind, x, y, z, w * sx, h * sy, d, yaw, roll]
        if self.stage == 1 and kind not in ("beam", "curtain", "window", "frame"):
            return
        pose = view["pose"]
        H, W = photo(view["photo"]).shape[:2]
        ground = (
            not self.parent and y < 0.27 and v + b < GRID[0] - 1 and V + B < GRID[0] - 1
        )
        normal = [0, 1, 0] if ground else rotation(pose)[:, 2]
        point = [x, y if ground else y + h / 2, z]

        def hit(xy):
            ray = rays(pose, (H, W), np.multiply(xy, [W / GRID[1], H / GRID[0]]))
            return intersect(pose[:3], ray, point, normal)

        f = 1 if ground else 0.5
        one, two = hit([u + a / 2, v + b * f]), hit([U + A / 2, V + B * f])
        if one is not None and two is not None:
            shift = np.clip((one - two) * 0.65, -0.12, 0.12)
            shift[1] = 0
            if self.parent:
                shift = np.clip(shift, -0.025, 0.025)
            yield (
                "contact",
                [kind, *(np.array([x, y, z]) + shift).tolist(), w, h, d, yaw, roll],
            )
        if kind in ("chair", "sofa", "table", "fan", "stool", "pillow", "lamp"):
            yield "yaw", [*obj[:7], yaw + (4 if round_number % 2 else -4), roll]


class Coordinator:
    def __init__(self, view):
        self.view = view
        self.camera = Camera(view["pose"], GRID, photo(view["photo"]).shape)
        self.ids = self.camera.render(view["objects"])
        self.numbers = {key: n for n, key in enumerate(view["objects"], 1)}
        self.agents = [ObjectAgent(view, m) for m in view["marks"] if "id" in m]

    def accept(self, agent, round_number):
        v = self.view
        idx = self.numbers[agent.key]
        pred = self.ids == idx
        before = measure(agent.ref, pred)
        best = before
        choice = "retained"
        current = v["objects"]
        if round_number in (agent.stage, agent.stage + 1):
            for change, proposal in agent.propose(v, pred, round_number):
                candidate = moved(current, v["parents"], agent.key, proposal)
                ids = self.camera.render(candidate)
                trial = measure(agent.ref, ids == idx)
                if (
                    trial["iou"] <= best["iou"] + 0.002
                    or trial["edges"] < best["edges"] - 0.05
                ):
                    continue
                # Reject a change hiding another observed object or harming its fit.
                for other in self.agents:
                    n = self.numbers[other.key]
                    if n == idx or not other.ref.any():
                        continue
                    old = self.ids == n
                    new = ids == n
                    if (old.any() and not new.any()) or iou(other.ref, new) < iou(
                        other.ref, old
                    ) - 0.025:
                        break
                else:
                    choice = change
                    v["objects"] = candidate
                    self.ids = ids
                    best = trial
        agent.mark["history"].append(
            dict(round=round_number, decision=choice, before=before["iou"], **best)
        )
