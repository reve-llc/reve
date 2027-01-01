"""One deterministic agent per object with a separate acceptance authority."""

import math

import cv2 as cv
import numpy as np
import yaml
from construction import parts
from geometry import PROP, read
from geometry_quality import physical_errors
from metrics import angle, bbox, iou, photo, polygon
from perspective import initial, intersect, rays, rotation
from photo_reviews import validate_polygon
from shell_connectivity import disconnected, floor_contacts, lost_support, trim_roofs
from shell_quality import holes, roof_crossings, wall_gaps
from solid import Camera

ROOT = PROP / "geometry"
GRID = (180, 240)
PHASES = {"shell": (1, 2), "openings": (3, 4), "furniture": (5,), "details": (6,)}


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
    phases = spec["stages"]
    shared_objects = {}
    member_ids = {}
    if name := phases.get("shared_members"):
        if not name.isidentifier() or "shared_shell" in phases:
            raise ValueError(f"Invalid shared members in photo {i}")
        shared = yaml.safe_load((ROOT / "shared" / f"{name}.yaml").read_text())
        aliases = shared.get("aliases", {}).get(i, {})
        members = shared["objects"]
        local = {key: aliases.get(key, key) for key in members}
        shared_objects = {local[key]: row for key, row in members.items()}
        if (
            not members
            or len(shared_objects) != len(members)
            or not aliases.keys() <= members.keys()
            or not shared_objects.keys() <= set(phases["shell"]) & set(phases["fixed"])
        ):
            raise ValueError(f"Photo {i} must lock each {name} member exactly once")
        member_ids = {val: f"{name}/{key}" for key, val in local.items()}
    if name := phases.get("shared_shell"):
        if not name.isidentifier() or "wall_runs" in phases:
            raise ValueError(f"Invalid shared shell in photo {i}")
        shared = yaml.safe_load((ROOT / "shared" / f"{name}.yaml").read_text())
        shared_objects = shared["objects"]
        if not set(shared_objects) == set(phases["shell"]) <= set(phases["fixed"]):
            raise ValueError(f"Photo {i} must lock the complete {name} shell")
        phases["wall_runs"] = shared["wall_runs"]
        for field in (
            "roof_hips",
            "roof_stops",
            "roof_seats",
        ):
            phases[field] = shared.get(field, [])
        for field in (
            "beam_stops",
            "beam_miters",
            "rafter_bearings",
            "eave_runs",
            "floor_bearings",
            "cap_bearings",
        ):
            if field in shared:
                phases[field] = shared[field]
    objects = {}
    parents = spec.get("parents") or {}
    for j, m in enumerate(marks, 1):
        if m["outline"]:
            validate_polygon(m["outline"])
        key, *args = spec["objects"][j]
        if key in shared_objects:
            if args != ["shared"]:
                raise ValueError(f"Local override of shared piece {key} in photo {i}")
            args = shared_objects[key].copy()
        m.update(number=j, keys=[], history=[], original=j <= len(raw))
        m["include"] = spec.get("include", {}).get(j, [])
        m["component"] = spec.get("components", {}).get(j)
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
    assignments = [(k, phase) for phase in PHASES for k in phases[phase]]
    owners = dict(assignments)
    if len(owners) != len(assignments) or objects.keys() != owners.keys():
        raise ValueError(f"Every piece needs exactly one stage in photo {i}")
    for number, mirror in spec.get("reflections", {}).items():
        if number not in spec["objects"] or objects.get(mirror, [None])[0] != "mirror":
            raise ValueError(f"Invalid reflected observation in photo {i}")
        mark = marks[number - 1]
        if not mark["keys"] or any(
            PHASES[owners[k]] < PHASES[owners[mirror]] or objects[k][0] == "glass"
            for k in mark["keys"]
        ):
            raise ValueError("Reflected mark requires its mirror and an opaque target")
        mark["reflected_by"] = mirror
    fixed = set(phases.get("fixed", []))
    if not fixed <= set(phases["shell"]):
        raise ValueError(
            f"Unknown shell constraints in photo {i}: {fixed - set(phases['shell'])}"
        )
    if any(k.startswith("shell.") and phase != "shell" for k, phase in assignments):
        raise ValueError("Temporary wall sections belong to the shell")
    # An observed member can be identified across photos before its two
    # independent estimates are good enough to share one transform.
    for key in phases.get("compare_members", []):
        if key not in fixed or key in member_ids or objects[key][0] != "beam":
            raise ValueError(f"Invalid compared beam {key} in photo {i}")
        member_ids[key] = f"survey/{key}"
    hips = phases.get("roof_hips", [])
    stops = phases.get("roof_stops", [])
    seats = phases.get("roof_seats", [])
    beam_stops = phases.get("beam_stops", [])
    miters = phases.get("beam_miters", [])
    if not all(
        a in fixed and b in fixed
        for a, b, *_ in [*hips, *stops, *seats, *miters, *beam_stops]
    ):
        raise ValueError(f"Fitted roof joints must lock both pieces in photo {i}")
    objects = trim_roofs(objects, hips, stops, seats, miters, beam_stops)
    behind = phases.get("behind", {})
    for key, wall in behind.items():
        if (
            owners.get(key) != "shell"
            or wall not in objects
            or not wall.startswith("shell.")
            or objects[wall][0] != "panel"
        ):
            raise ValueError(f"Invalid shell occlusion in photo {i}")
    for child, parent in parents.items():
        if PHASES[owners[child]] < PHASES[owners[parent]]:
            raise ValueError(f"Support {parent} must precede {child}")
    for m in marks:
        if not set(m["keys"]) <= objects.keys():
            raise ValueError((i, m["keys"]))
        m["phase"] = max(
            (owners[k] for k in m["keys"]), key=PHASES.get, default="details"
        )
        key = m.get("id")
        if key in behind:
            m["behind"] = behind[key]
        if key in fixed or (key and key.startswith("shell.")):
            m["fixed"] = True
        chain = []
        while key in parents:
            key = parents[key]
            if key in chain or key not in objects:
                raise ValueError((i, key))
            chain.append(key)
        m["agent"] = f"photo-{i:02}/" + m.get("id", f"review-{m['number']}")
        m["assembly"] = chain[-1] if chain else m.get("id")
        m["reference"] = parents.get(
            m.get("id"), spec["room"] + " · layout and photo rays"
        )
    pose = initial(spec["camera"])
    pose[6] = math.radians(spec.get("camera_roll_deg", 0))
    if "principal_offset_px" in spec:
        offset = spec["principal_offset_px"]
        if len(offset) != 2 or not all(math.isfinite(v) for v in offset):
            raise ValueError(f"Invalid camera offset in photo {i}")
        pose.extend(offset)
    traces = yaml.safe_load((PROP / "architecture/shell-traces.yaml").read_text())
    shared = []
    for trace in traces:
        photos = trace.pop("photos")
        if len(photos) < 2 or not photos.keys() <= set(range(1, 15)):
            raise ValueError(f"Invalid shared survey for {trace['label']}")
        if i in photos:
            shared.append(
                trace
                | {"samples": photos[i], "references": sorted(photos.keys() - {i})}
            )
    return {
        "photo": i,
        "shared_traces": shared,
        "camera_survey": spec.get("camera_survey", {}),
        "shared_members": member_ids,
        "wall_tops": phases.get("wall_tops", []),
        "beam_edges": phases.get("beam_edges", []),
        "face_edges": phases.get("face_edges", []),
        "beam_faces": phases.get("beam_faces", []),
        "beam_traces": phases.get("beam_traces", []),
        "floor_edges": phases.get("floor_edges", []),
        "beam_joins": phases.get("beam_joins", []),
        "rafter_bearings": phases.get("rafter_bearings", []),
        "wall_profiles": phases.get("wall_profiles", []),
        "reference_photos": phases.get("reference_photos", []),
        "photo_constraints": phases.get("photo_constraints", []),
        "wall_runs": phases.get("wall_runs", []),
        **{
            key: phases[key]
            for key in ("eave_runs", "floor_bearings", "cap_bearings")
            if phases.get(key)
        },
        "roof_hips": hips,
        "roof_stops": stops,
        "roof_seats": seats,
        "beam_miters": miters,
        "beam_stops": beam_stops,
        "exterior": phases.get("exterior", False),
        "shell_landmarks": phases["shell_landmarks"],
        "pose": pose,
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


def masks_for(view, objects, camera):
    """Separate the evidence target from the editable object that owns it."""
    ids = camera.render(objects)
    numbers = {k: j for j, k in enumerate(objects, 1)}
    glass = {k for k, v in objects.items() if v[0] == "glass"}
    # Transparent surfaces have their own visibility pass, without hiding fixtures.
    panes = {}
    reflections = {}
    for mark in view["marks"]:
        keys = mark["keys"] + [k for k in mark.get("include", []) if k in objects]
        projection = ids
        if mirror := mark.get("reflected_by"):
            from reflection_fit import reflected_ids

            if mirror not in reflections:
                reflections[mirror] = reflected_ids(camera, objects, ids, mirror)
            projection = reflections[mirror]
        mask = visible(projection, [numbers[k] for k in keys])
        if mark.get("component"):
            mask &= camera.component(mark["keys"][0], mark["component"])
        # A shower screen and a window beyond it may both be visible.
        # Test each marked pane against the opaque scene independently.
        for k in glass.intersection(keys):
            if k not in panes:
                scene = {name: r for name, r in objects.items() if name not in glass}
                scene[k] = objects[k]
                panes[k] = camera.render(scene, glass=True) == len(scene)
            mask |= panes[k]
        yield mask


def temporary(photo_id, key):
    return key.startswith("shell.") and key in WALL_INFILL.get(photo_id, [])


WALL_INFILL = yaml.safe_load((PROP / "architecture/wall-infill.yaml").read_text())


def activate(seed, previous, phase):
    """Add one layer. Earlier fits remain fixed and later pieces do not exist yet."""
    marks = [m for m in seed["marks"] if PHASES[m["phase"]] <= PHASES[phase]]
    # Keep temporary wall sections in the shell seal when openings take over.
    archive = previous.get("wall_sections", {})
    if phase != "shell":
        marks = [m for m in marks if not temporary(seed["photo"], m.get("id", ""))]
        archive = archive | {
            k: o
            for k, o in previous.get("objects", {}).items()
            if temporary(seed["photo"], k)
        }
    known = {m["number"]: m for m in previous.get("marks", [])}
    marks = [known.get(m["number"], m) for m in marks]
    keys = {m["id"] for m in marks if "id" in m}
    parents = {k: p for k, p in seed["parents"].items() if k in keys}
    fitted = previous.get("objects", {})
    objects = {k: o for k, o in seed["objects"].items() if k in keys}
    introduced = {k: p for k, p in parents.items() if k not in fitted}
    for key in set(introduced.values()) & fitted.keys():
        objects = moved(objects, introduced, key, fitted[key])
    objects.update({k: o for k, o in fitted.items() if k in keys})
    return (
        seed
        | previous
        | {
            "wall_sections": archive,
            "objects": objects,
            "marks": marks,
            "parents": parents,
            "phase": phase,
        }
    )


class ObjectAgent:
    def __init__(self, view, mark):
        self.mark = mark
        self.key = mark["id"]
        self.parent = view["parents"].get(self.key)
        self.phase = mark["phase"]
        self.rounds = PHASES[self.phase]
        self.stage = self.rounds[0]
        self.ref = polygon(GRID, mark["outline"])
        self.group = next(
            (
                m
                for m in view["marks"]
                if not mark["outline"] and self.key in m["keys"] and m["outline"]
            ),
            None,
        )

    def structure(self, view, obj, round_number):
        # Seat exposed rafters on their own roof slope even when the source
        # only has a group outline. Preserve the surveyed beam station.
        if obj[0] == "beam" and abs(obj[8]) > 5 and "main.roof1" in view["objects"]:
            roof = view["objects"].get("main.roof1" if obj[8] > 0 else "main.roof2")
            if roof:
                a = math.radians(roof[8])
                y = (
                    roof[2]
                    + roof[5] / 2
                    - (roof[5] + obj[5]) / 2 / math.cos(a)
                    - obj[5] / 2
                )
                yield (
                    "seat rafter",
                    [obj[0], roof[1], y, obj[3], roof[4], *obj[5:8], roof[8]],
                )
                if self.ref.any():
                    for dz in (-0.16, -0.08, 0.08, 0.16):
                        trial = [
                            obj[0],
                            roof[1],
                            y,
                            obj[3] + dz,
                            roof[4],
                            *obj[5:8],
                            roof[8],
                        ]
                        yield "station", trial
                return
        # Keep floor datums, thicknesses and pitch fixed. Revisit the piece
        # at a finer resolution once neighbouring pieces have settled.
        scale = 1 if round_number == self.stage else 0.4
        # Without an individual polygon the agent tests the group or
        # photo edges. Keep these searches local to the estimated surface.
        if not self.ref.any() and not self.group:
            scale *= 0.35
        horizontal = obj[5] < min(obj[4], obj[6])
        axes = [1, 3, 4, 6] if horizontal else [1, 3, 4, 5]
        for axis in axes:
            for sign in (-1, 1):
                trial = obj.copy()
                delta = 0.07 if axis < 4 else min(0.14, 0.045 * obj[axis])
                trial[axis] += sign * delta * scale
                yield ("x", "base", "z", "width", "height", "depth")[axis - 1], trial

    def propose(self, view, pred, round_number):
        obj = view["objects"][self.key]
        kind, x, y, z, w, h, d, yaw, roll = obj[:9]
        if self.phase in ("shell", "openings"):
            yield from self.structure(view, obj, round_number)
            return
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
        if unclipped:
            sx, sy = np.clip([a / A, b / B], 0.93, 1.07)
            yield "dimensions", [kind, x, y, z, w * sx, h * sy, d * sx, yaw, roll]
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
        if kind in (
            "meshchair",
            "meshstool",
            "chair",
            "sofa",
            "table",
            "fan",
            "stool",
            "pillow",
            "lamp",
        ):
            yield "yaw", [*obj[:7], yaw + (4 if round_number % 2 else -4), roll]


class Coordinator:
    def __init__(self, view):
        self.view = view
        self.camera = Camera(view["pose"], GRID, photo(view["photo"]).shape)
        self.masks = list(masks_for(view, view["objects"], self.camera))
        self.gaps = self.uncovered()
        self.references = [polygon(GRID, m["outline"]) for m in view["marks"]]
        edges = cv.Canny(cv.resize(photo(view["photo"]), GRID[::-1]), 50, 120)
        self.edge_distance = cv.distanceTransform(255 - edges, cv.DIST_L2, 3)
        self.indices = {m["number"]: n for n, m in enumerate(view["marks"])}
        self.agents = [
            ObjectAgent(view, m)
            for m in view["marks"]
            if "id" in m and m["phase"] == view.get("phase", m["phase"])
        ]

    def uncovered(self):
        if self.view.get("phase") == "shell":
            return holes(self.camera, self.camera.hits < 0, self.view["exterior"])

    def alignment(self, mask):
        edge = cv.morphologyEx(
            mask.astype("uint8"), cv.MORPH_GRADIENT, np.ones((3, 3), "uint8")
        )
        edge[:2] = edge[-2:] = 0
        edge[:, :2] = edge[:, -2:] = 0
        distances = self.edge_distance[edge > 0]
        return float(np.exp(-distances / 2).mean()) if len(distances) >= 10 else 0.0

    def accept(self, agent, round_number):
        v = self.view
        if agent not in self.agents or round_number not in agent.rounds:
            raise ValueError("Proposal from inactive piece")
        idx = self.indices[agent.mark["number"]]
        if agent.group:
            idx = self.indices[agent.group["number"]]
        reference = self.references[idx]
        pred = self.masks[idx]
        before = measure(reference, pred)
        best = before
        alignment = self.alignment(pred)
        choice = "retained"
        current = v["objects"]
        trials = 0
        issues = physical_errors(current)
        constrained = agent.phase in ("shell", "openings")
        if agent.ref.any() or constrained:
            for change, proposal in agent.propose(v, pred, round_number):
                # A transform update cannot replace the owner's construction.
                # That would invalidate its attached component references.
                if (
                    proposal[0] != current[agent.key][0]
                    or min(proposal[4:7]) <= 0
                    or not np.all(np.isfinite(proposal[1:]))
                ):
                    continue
                trials += 1
                candidate = current | {agent.key: proposal}
                if any(
                    set(problems) - set(issues.get(k, []))
                    for k, problems in physical_errors(candidate).items()
                ):
                    continue
                masks = list(masks_for(v, candidate, self.camera))
                trial = measure(reference, masks[idx])
                if change == "seat rafter":
                    if (
                        proposal == current[agent.key]
                        or trial["iou"] < before["iou"] - 0.025
                    ):
                        continue
                elif not reference.any():
                    # An inferred surface cannot gain credit by disappearing.
                    if (
                        masks[idx].sum() < 0.95 * pred.sum()
                        or self.alignment(masks[idx]) <= alignment + 0.04
                    ):
                        continue
                elif (
                    trial["iou"] <= best["iou"] + 0.002
                    or trial["edges"] < best["edges"] - 0.05
                ):
                    continue
                # Surveyed joints require a coordinated source revision. Keep
                # their individual fitting trials diagnostic.
                if agent.mark.get("fixed"):
                    continue
                gaps = self.uncovered()
                if gaps is not None and (
                    (gaps & ~self.gaps).any()
                    or wall_gaps(candidate, v["wall_runs"])
                    or disconnected(candidate) - disconnected(current)
                    or floor_contacts(current) - floor_contacts(candidate)
                    or lost_support(current, candidate)
                ):
                    continue
                if (
                    gaps is not None
                    and proposal[0] == "roof"
                    and set(roof_crossings(candidate).get(agent.key, []))
                    - set(roof_crossings(current).get(agent.key, []))
                ):
                    continue
                # Reject a change hiding another observed object or harming its fit.
                for n, ref in enumerate(self.references):
                    if n == idx or not ref.any():
                        continue
                    old, new = self.masks[n], masks[n]
                    if np.array_equal(old, new):
                        continue
                    previous, proposed = iou(ref, old), iou(ref, new)
                    if (
                        (old.any() and not new.any())
                        or (previous and not proposed)
                        or proposed < previous - 0.025
                    ):
                        break
                else:
                    choice = change
                    selected = candidate, masks, gaps
                    best = trial
                    alignment = self.alignment(masks[idx])
        if choice != "retained":
            v["objects"], self.masks, self.gaps = selected
        elif agent.mark.get("fixed"):
            choice = "constrained"
        elif not agent.ref.any():
            choice = "inferred"
        agent.mark["history"].append(
            dict(
                round=round_number,
                decision=choice,
                trials=trials,
                alignment=round(alignment, 4),
                target=agent.group["number"] if agent.group else agent.mark["number"],
                before=before["iou"],
                **best,
            )
        )
