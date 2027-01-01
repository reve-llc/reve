"""Camera survey and metric floor plan for the connected Villa Jambo model."""

import hashlib
import math
import shutil
from itertools import combinations, pairwise
from pathlib import Path

import yaml
from geometry import OUT, PROP, save
from metrics import photo
from object_agent import activate, moved, observations
from scene import digest
from shell_quality import camera_errors

SOURCE = PROP / "architecture/layout.yaml"
DEST = OUT / "geometry-plan"
PHOTOS = range(1, 15)


def rectangle(bounds):
    x, z, right, bottom = bounds
    if not (right > x and bottom > z and all(map(math.isfinite, bounds))):
        raise ValueError(f"Invalid plan bounds {bounds}")
    return [(x, z), (right, z), (right, bottom), (x, bottom)]


def corners(row):
    x, z, w, d, yaw = row
    if not (w > 0 and d > 0 and all(map(math.isfinite, row))):
        raise ValueError(f"Invalid footprint {row}")
    a = math.radians(yaw)
    c, s = math.cos(a), math.sin(a)
    return [
        (x + c * u + s * v, z - s * u + c * v)
        for u, v in rectangle([-w / 2, -d / 2, w / 2, d / 2])
    ]


def overlaps(left, right):
    """Separating axes of two oriented rectangles. Touching edges are allowed."""
    for box in (left, right):
        for (x, z), (u, v) in pairwise(box[:3]):

            def span(points, dx=u - x, dz=v - z):
                p = [a * dx + b * dz for a, b in points]
                return min(p), max(p)

            a, b = span(left)
            c, d = span(right)
            if min(b, d) <= max(a, c) + 1e-10:
                return False
    return True


def barriers(plan):
    for axis, coord, intervals in plan["walls"]:
        if axis not in ("x", "z"):
            raise ValueError(axis)
        for a, b in intervals:
            yield (
                "wall",
                rectangle(
                    [a, coord - 0.07, b, coord + 0.07]
                    if axis == "x"
                    else [coord - 0.07, a, coord + 0.07, b]
                ),
            )
    for x, z, length in plan["windows"]:
        yield "glazing", corners([x, z, 0.09, length, 0])
    for row in plan["passages"]:
        yield "passage", rectangle(row)


def validate(plan):
    rooms = plan["rooms"]
    for bounds in rooms.values():
        rectangle(bounds)
    for a, b in combinations(rooms, 2):
        if overlaps(rectangle(rooms[a]), rectangle(rooms[b])):
            raise ValueError(f"Room overlap {a} / {b}")
    errors = []
    boxes = {}
    blocks = list(barriers(plan))
    for key, (room, *row) in plan["footprints"].items():
        box = corners(row)
        l, t, r, b = rooms[room]
        if any(not (l <= x <= r and t <= z <= b) for x, z in box):
            errors.append(f"{key} outside {room}")
        for name, obstacle in blocks:
            if name == "passage" and key in plan["mats"]:
                continue
            if overlaps(box, obstacle):
                errors.append(f"{key} crosses {name}")
        if key not in plan["mats"]:
            boxes[key] = box
    for a, b in combinations(boxes, 2):
        if overlaps(boxes[a], boxes[b]):
            errors.append(f"{a} overlaps {b}")
    if errors:
        raise ValueError("\n".join(errors))


def cameras(plan, views):
    """Validate the entire survey before accepting any furniture positions."""
    if set(views) != set(PHOTOS) or set(plan["reviews"]) != set(PHOTOS):
        raise ValueError("One camera and review required per photo")
    result = {}
    for i in PHOTOS:
        v = views[i]
        if v["photo"] != i:
            raise ValueError(f"Wrong camera for photo {i}")
        if errors := camera_errors(v):
            raise ValueError(f"Photo {i} needs camera calibration: {errors}")
        pose = plan["registered"].get(i, v["pose"])
        for p in (v["pose"], pose):
            if (
                len(p) not in (7, 9)
                or not all(map(math.isfinite, p))
                or not (0 < p[5] < math.pi and abs(p[4]) < math.pi / 2)
            ):
                raise ValueError(f"Invalid camera {i}")
        origin = plan["origins"].get(i, [0, 0, 0])
        x, y, z = [a + b for a, b in zip(pose[:3], origin, strict=True)]
        if not (-4.55 < x < 19.5 and -12.3 < z < 12.6 and 0 < y < 3):
            raise ValueError(f"Camera {i} outside site")
        for kind, wall in barriers(plan):
            if kind != "passage" and overlaps(corners([x, z, 0.01, 0.01, 0]), wall):
                raise ValueError(f"Camera {i} inside {kind}")
        h, w = photo(i).shape[:2]
        focal = h / (2 * math.tan(pose[5] / 2))
        principal = w / 2 + (pose[7] if len(pose) == 9 else 0)
        result[i] = {
            "edges": [math.atan2(-principal, focal), math.atan2(w - principal, focal)],
            "site": [x, y, z, *pose[3:]],
            "local": v["pose"],
            "room": v["room"],
        }
    return result


def prepare(shell=None, *, poses=None):
    plan = yaml.safe_load(SOURCE.read_text())
    seeds = {i: observations(i) for i in PHOTOS}
    if shell is None:
        shell = {i: activate(v, {}, "shell") for i, v in seeds.items()}
        if poses:
            for i, v in shell.items():
                v["pose"] = poses[i]
    plan["cameras"] = cameras(plan, shell)
    validate(plan)
    check_evidence(plan, seeds)
    plan["revision"] = digest(plan)
    # Keep tour-only estimates out of the isolated comparison cameras. Both
    # layers must pass before a single object agent is started.
    contents = yaml.safe_load((PROP / "architecture/tour-contents.yaml").read_text())
    if plan["footprints"].keys() & contents["footprints"].keys():
        raise ValueError("The tour cannot replace shared footprints")
    # A new floor contact supersedes a relative assembly reference (e.g. the
    # standing lamp in the office). It now has its own X/Z anchor.
    attachments = {}
    for key, children in plan["attachments"].items():
        relative = [k for k in children if k not in contents["footprints"]]
        if relative:
            attachments[key] = relative
    for key, children in contents["attachments"].items():
        attachments.setdefault(key, []).extend(children)
    site = plan | {
        "studyRevision": plan["revision"],
        "rooms": plan["rooms"] | contents["rooms"],
        "estimated": plan["estimated"] + list(contents["rooms"]),
        "footprints": plan["footprints"] | contents["footprints"],
        "mats": plan["mats"] + contents["mats"],
        "attachments": attachments,
    }
    validate(site)
    check_evidence(site, seeds)
    site["outlines"] = {}
    for key, photos in site["evidence"].items():
        for i, row in photos.items():
            marks = [seeds[i]["marks"][j - 1] for j in row["marks"]]
            # A group outline may span multiple chairs. Draw the individual
            # source contour only if it identifies the selected object.
            single = [m for m in marks if len(m["keys"]) == 1]
            if single:
                site["outlines"].setdefault(key, {})[i] = single[0]["outline"]
    site["revision"] = digest(site)
    plan["site"] = site
    return plan


def check_evidence(plan, seeds):
    evidence = {k: {} for k in plan["footprints"]}
    for i, v in seeds.items():
        dx, _, dz = plan["origins"].get(i, [0, 0, 0])
        for m in v["marks"]:
            if not m["outline"] or "reflected_by" in m:
                continue
            for key in m["keys"]:
                name = plan["aliases"].get(key, key)
                if name in evidence:
                    _, x, _, z, w, _, d, yaw, *_ = v["objects"][key]
                    evidence[name].setdefault(
                        i, {"marks": [], "survey": [x + dx, z + dz, w, d, yaw]}
                    )["marks"].append(m["number"])
        keys, note = plan["reviews"][i]
        if (
            not keys
            or not note.strip()
            or any(i not in evidence.get(k, {}) for k in keys)
        ):
            raise ValueError(f"Photo {i} needs direct plan evidence")
        x, _, z, yaw, *_ = plan["cameras"][i]["site"]
        left, right = plan["cameras"][i]["edges"]
        for key in keys:
            if not any(
                left
                <= math.remainder(math.atan2(a - x, z - b) - yaw, 2 * math.pi)
                <= right
                for a, b in corners(plan["footprints"][key][1:])
            ):
                raise ValueError(f"Camera {i} faces away from {key}")
        plan["cameras"][i]["photoHash"] = hashlib.sha256(
            (OUT / f"photos/1018-{i:02}.webp").read_bytes()
        ).hexdigest()
    children_seen = set()
    for key, children in plan["attachments"].items():
        if (
            children_seen.intersection(children)
            or evidence.keys() & set(children)
            or len(children) != len(set(children))
        ):
            raise ValueError(f"Ambiguous plan support for {key}")
        children_seen.update(children)
        if key not in evidence or not children:
            raise ValueError(f"Unknown or empty support {key}")
    for key, (room, *_) in plan["footprints"].items():
        if not evidence[key] and room not in plan["estimated"]:
            raise ValueError(f"Missing source marks for {key}")
    plan["evidence"] = evidence


def apply(plan, objects, *, site=True):
    """Carry attached parts with the corrected support, leaving camera studies intact."""
    rows = objects.copy()
    parents = {}
    for key, children in plan["attachments"].items():
        for child in children:
            if child in parents or child in plan["footprints"]:
                raise ValueError(f"Ambiguous plan support {child}")
            if site or child in rows:
                parents[child] = key
    if site:
        parents.update(
            {k: "entry.console" for k in rows if k.startswith("console.leg.")}
        )
    for key, (room, x, z, w, d, yaw) in plan["footprints"].items():
        # The detached surveys retain their independent frames until site assembly.
        if not site and (
            room in plan["estimated"]
            or room in ("Entrance", "Laundry", "Bathroom 2", "Bathroom 3")
        ):
            continue
        row = rows[key].copy()
        if key in ("terrace.back1", "terrace.back2"):
            # Resolve the plan projection to the inclined panel's local width.
            tilt = math.radians(abs(row[8]))
            w = (w - row[5] * math.sin(tilt)) / math.cos(tilt)
        row[1], row[3], row[4], row[6], row[7] = x, z, w, d, yaw
        rows = moved(rows, parents, key, row)
    if "dining.runner" in rows:
        rows["dining.runner"][6] = 0.98 * rows["dining.table"][6]
    return rows


def export(plan, dest=DEST, *, tour=False):
    plan = plan.get("site", plan)
    dest.mkdir(exist_ok=True, parents=True)
    for ext in ("html", "css", "js"):
        shutil.copy(Path("studio/geometry-first") / f"plan.{ext}", dest)
    for name in (
        "hanken-grotesk-latin.woff2",
        "marcellus-400-latin.woff2",
        "licenses.txt",
    ):
        shutil.copy(Path("engine/assets") / name, dest)
    for i in PHOTOS:
        shutil.copy(OUT / f"photos/1018-{i:02}.webp", dest)
    save(dest / "layout.json", plan | {"tour": tour})
