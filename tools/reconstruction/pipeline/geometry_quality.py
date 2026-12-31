"""Diagnostic acceptance policy. A finished run may fail."""

import math
from itertools import combinations

import numpy as np
from roof_joints import (
    TOL,
    beam_end,
    cuts,
    miter_mate,
    retained,
    seated_face,
    wall_bearing,
)
from scipy.spatial.transform import Rotation

PILLOWS = (
    "bedroom.pillows",
    "bedroom.rightPillow",
    "bedroom.centrePillow",
    "bedroom.accent",
)

MAX_VIEW_LOSS = 0.015
MAX_PART_LOSS = 0.20
MIN_OVERLAP = 0.10


def regressions(before, after):
    problems = []
    if set(after) != set(before):
        raise ValueError("Incomplete comparison")
    for key, old in before.items():
        new = after[key]
        if old["iou"] > 0 and not new["iou"]:
            problems.append(f"{key} lost overlap")
        elif not old["missing"] and new["missing"]:
            problems.append(f"{key} disappeared")
        elif old["iou"] - new["iou"] > MAX_PART_LOSS:
            problems.append(f"{key} lost {old['iou'] - new['iou']:.3f} IoU")
    if (
        before
        and np.mean([v["iou"] - after[k]["iou"] for k, v in before.items()])
        > MAX_VIEW_LOSS
    ):
        problems.append("view overlap fell")
    return problems


def failures(row):
    if row["missing"]:
        return ["No visible surface"]
    if not row["iou"]:
        return ["No overlap"]
    flags = []
    if row["iou"] < MIN_OVERLAP:
        flags.append("Very weak overlap")
    if row["occluded"]:
        flags.append("Possible obstruction")
    return flags


def contact_fit(objects):
    """Constrain the co-oriented island panels and table linen to their supports."""
    fitted = objects.copy()
    body = objects["kitchen.island"]
    top = objects["kitchen.top"]
    for sign, key in [(-1, "kitchen.island.end"), (1, "kitchen.island.left")]:
        panel = objects[key]
        fitted[key] = [
            "panel",
            body[1] + sign * (body[4] + panel[4]) / 2,
            body[2],
            top[3],
            panel[4],
            body[5],
            top[6],
            0,
            0,
        ]
    fitted["kitchen.top"] = [
        top[0],
        body[1],
        *top[2:4],
        body[4]
        + sum(fitted[k][4] for k in ("kitchen.island.end", "kitchen.island.left")),
        *top[5:],
    ]
    face = objects["kitchen.drawers"]
    fitted["kitchen.drawers"] = [
        face[0],
        body[1],
        face[2],
        body[3] + (body[6] + face[6]) / 2,
        body[4],
        *face[5:],
    ]
    drawer = objects["kitchen.drawerfront"]
    fitted["kitchen.drawerfront"] = [
        drawer[0],
        body[1] - body[4] / 3,
        drawer[2],
        body[3] + body[6] / 2 + face[6] + drawer[6] / 2,
        body[4] * 0.33,
        *drawer[5:],
    ]
    table = objects["dining.table"]
    runner = objects["dining.runner"]
    fitted["dining.runner"] = [
        runner[0],
        table[1],
        table[2] + table[5],
        table[3],
        min(runner[4], table[4]),
        runner[5],
        table[6] * 0.98,
        table[7],
        0,
    ]
    # Seat each back cushion on the mattress, not the top of the headboard.
    bed = objects["bedroom.bed"]
    sheet = objects["bedroom.coverlet"]
    fitted["bedroom.coverlet"] = [
        sheet[0],
        bed[1],
        sheet[2],
        bed[3] + bed[6] * 0.14,
        bed[4] * 0.98,
        bed[2] + bed[5] * 0.64 - sheet[2],
        bed[6] * 0.71,
        0,
        0,
    ]
    for key, x, z in zip(
        PILLOWS, (-0.26, 0.26, 0, -0.08), (-0.37, -0.37, -0.28, -0.17), strict=True
    ):
        row = objects[key]
        fitted[key] = [
            row[0],
            bed[1] + bed[4] * x,
            bed[2] + bed[5] * 0.64,
            bed[3] + bed[6] * z,
            *row[4:],
        ]
    return fitted


def rafter_fits(beam, roof):
    """Check a full cut bearing face or both ends of a straight rafter."""
    if len(beam) > 9:
        return seated_face(beam, roof)
    relative = math.radians(beam[7] - roof[7])
    yaw = math.radians(roof[7])
    dx, dz = beam[1] - roof[1], beam[3] - roof[3]
    u = dx * math.cos(yaw) - dz * math.sin(yaw)
    v = dx * math.sin(yaw) + dz * math.cos(yaw)
    slope, angle = math.radians(roof[8]), math.radians(beam[8])
    for sign in (-1, 1):
        # Top edge in the rafter's cross-section, rotated about the centre.
        offset = sign * beam[4] / 2 * math.cos(angle)
        x = u + (offset - beam[5] / 2 * math.sin(angle)) * math.cos(relative)
        y = (
            beam[2]
            + beam[5] / 2
            + sign * beam[4] / 2 * math.sin(angle)
            + beam[5] / 2 * math.cos(angle)
        )
        h = y - roof[2] - roof[5] / 2
        # Compare plan extents at the centreline. Square-cut ends can project
        # past the eave by half the beam thickness on a pitched roof.
        run = u + offset * math.cos(relative)
        across = v - offset * math.sin(relative)
        normal = h * math.cos(slope) - x * math.sin(slope)
        if len(roof) > 9:
            edge = offset - beam[5] / 2 * math.sin(angle)
            azimuth = math.radians(beam[7])
            point = [
                beam[1] + edge * math.cos(azimuth),
                y,
                beam[3] - edge * math.sin(azimuth),
            ]
            if not retained(roof, point, 0.03):
                return False
        if (
            abs(across) > roof[6] / 2 + 0.03
            or abs(run) > roof[4] / 2 * abs(math.cos(slope)) + 0.03
            or abs(normal + roof[5] / 2) > 0.03
        ):
            return False
    return True


def wall_meets_ceiling(wall, roof, tolerance=0.01):
    """Test both upper corners of the room-facing (+local Z) wall edge."""
    yaw, pitch = map(math.radians, roof[7:9])
    angle = math.radians(wall[7])
    if wall[8]:
        return False
    for sign in (-1, 1):
        u, v = sign * wall[4] / 2, wall[6] / 2
        x = wall[1] - roof[1] + u * math.cos(angle) + v * math.sin(angle)
        z = wall[3] - roof[3] - u * math.sin(angle) + v * math.cos(angle)
        along = x * math.cos(yaw) - z * math.sin(yaw)
        across = x * math.sin(yaw) + z * math.cos(yaw)
        y = wall[2] + wall[5] - roof[2] - roof[5] / 2
        run = along * math.cos(pitch) + y * math.sin(pitch)
        normal = y * math.cos(pitch) - along * math.sin(pitch)
        if (
            not retained(
                roof, [x + roof[1], y + roof[2] + roof[5] / 2, z + roof[3]], tolerance
            )
            or abs(normal + roof[5] / 2) > tolerance
            or abs(run) > roof[4] / 2 + tolerance
            or abs(across) > roof[6] / 2 + tolerance
        ):
            return False
    return True


def beam_bearings(row, supports):
    """Return both end contacts inside rectangular solids, or none if one is missing."""

    def centre(g):
        return np.array([g[1], g[2] + g[5] / 2, g[3]])

    def rotation(g):
        return Rotation.from_euler("YZ", g[7:9], degrees=True)

    joins = []
    for sign in (-1, 1):
        end = beam_end(row, sign)
        for name, other in supports.items():
            local = rotation(other).inv().apply(end - centre(other))
            margin = np.array(other[4:7]) / 2 - abs(local)
            if min(margin) >= -1e-8 and retained(other, end):
                joins.append(
                    {
                        "point": end.round(5).tolist(),
                        "inside": name,
                        "margin": round(float(min(margin)), 5),
                    }
                )
                break
        else:
            return []
    return joins


def buried_rafter(beam, wall):
    """A wall parallel to a rafter should not contain its entire middle section."""
    if wall[8] or wall[4] <= wall[6] or beam[6] > wall[6]:
        return False
    yaw, pitch = math.radians(wall[7]), math.radians(beam[8])
    dx, dz = beam[1] - wall[1], beam[3] - wall[3]
    across = abs(dx * math.sin(yaw) + dz * math.cos(yaw))
    along = abs(dx * math.cos(yaw) - dz * math.sin(yaw))
    dy = abs(beam[2] + beam[5] / 2 - wall[2] - wall[5] / 2)
    # The full plan width excludes crossing beams and ordinary end bearings.
    angle = math.radians(beam[7] - wall[7])
    c, s = abs(math.cos(angle)), abs(math.sin(angle))
    run = beam[4] * abs(math.cos(pitch)) + beam[5] * abs(math.sin(pitch))
    return (
        2 * across + run * s + beam[6] * c <= wall[6] + 1e-7
        and 2 * along + beam[5] * abs(math.sin(pitch)) * c + beam[6] * s
        <= wall[4] + 1e-7
        and 2 * dy + beam[5] * abs(math.cos(pitch)) <= wall[5] + 1e-7
    )


def seat_details(view):
    """Move only newly fitted details onto their existing support surfaces."""
    objects = view["objects"]
    bed = objects.get("bedroom.bed")
    island = objects.get("kitchen.island")
    for mark in view["marks"]:
        if (
            mark["phase"] != "details"
            or not (key := mark.get("id"))
            or mark.get("fixed")
        ):
            continue
        row = objects[key]
        if bed and key in PILLOWS:
            row[2] = bed[2] + 0.64 * bed[5]
        elif (
            island
            and key.startswith("kitchen.stool")
            and not any(island[7:9] + row[7:9])
        ):
            row[3] = min(row[3], island[3] - (island[6] + row[6]) / 2)


def physical_errors(objects):
    """Check measured supports, solid intersections and rafter endpoints."""
    issues = {}

    def flag(k, reason):
        issues.setdefault(k, []).append(reason)

    for k, row in objects.items():
        if min(row[4:7]) <= 0 or not np.isfinite(row[1:]).all():
            flag(k, "Invalid dimensions or transform")
        if row[0] in ("beam", "panel") and len(row) > 9:
            planes = cuts(row)
            if row[0] == "beam" and np.any(abs(planes[:, 1]) < TOL):
                for plane in planes[abs(planes[:, 1]) < TOL]:
                    if miter_mate(row, plane, objects.values()):
                        continue
                    if not any(
                        wall_bearing(row, plane, wall) for wall in objects.values()
                    ):
                        reason = (
                            "Missing or incomplete wall bearing"
                            if min(abs(plane[0]), abs(plane[2])) < TOL
                            else "Missing or incomplete beam miter"
                        )
                        flag(k, reason)
                planes = planes[abs(planes[:, 1]) >= TOL]
                if not len(planes):
                    continue
            # A valid face on one pitch cannot substitute for the second.
            supports = ("roof", "beam") if row[0] == "panel" else ("roof",)
            above = bool(np.all(planes[:, 1] < -TOL))
            seats = [
                r
                for r in objects.values()
                if r[0] in supports and seated_face(row, r, above=above)
            ]
            if len(seats) != len(planes):
                flag(k, "Missing or incomplete roof seat")
    if {"main.roof1", "main.roof2"} <= objects.keys():
        west, east = objects["main.roof1"], objects["main.roof2"]

        def ridge(r, sign):
            a = math.radians(r[8])
            return np.array(
                [
                    r[1] + sign * r[4] * math.cos(a) / 2,
                    r[2] + (r[5] + sign * r[4] * math.sin(a)) / 2,
                ]
            )

        if np.linalg.norm(ridge(west, 1) - ridge(east, -1)) > 0.045:
            flag("main.roof2", "Disconnected ridge")
        if "main.floor" in objects:
            floor = objects["main.floor"]

            # Where present the surveyed outside wall fixes the slab edge.
            # The uncut roof rectangle can extend beyond the building.
            def off_line(side, slope, wall):
                edge = floor[1] + side * floor[4] / 2
                if wall and wall[7] % 180 == 90:
                    return abs(edge - (wall[1] + side * wall[6] / 2)) > 1e-5
                return abs(edge - ridge(slope, side)[0]) > 0.04

            east_wall = objects.get(
                "p10.kitchenHead",
                objects.get("kitchen.east", objects.get("p07.valleyWall")),
            )
            back = objects.get("p04.officeback", objects.get("shell.officeback"))
            # The office roof ends at the wall centreline. Support the
            # full base out to the opposite face, including the window sill.
            start = back[3] - back[6] / 2 if back else west[3] - west[6] / 2
            if not back and "p07.officecorner" in objects:
                # The openings layer removes the 120 mm temporary wall.
                start -= 0.06
            end = west[3] + west[6] / 2
            if (
                off_line(-1, west, objects.get("terrace.header"))
                or off_line(1, east, east_wall)
                or abs(floor[3] - floor[6] / 2 - start) > 1e-5
                or abs(floor[3] + floor[6] / 2 - end) > 1e-5
            ):
                flag("main.floor", "Floor edge moved off wall line")
    if {"entry.benchwall", "entry.gable"} <= objects.keys():
        wall, cap = objects["entry.benchwall"], objects["entry.gable"]
        if (
            abs(cap[2] - wall[2] - wall[5]) > 0.015
            or abs(cap[3] - wall[3]) > 0.01
            or cap[0] == "gable"
            and (abs(cap[1] - wall[1]) > 0.01 or abs(cap[4] - wall[4]) > 0.01)
        ):
            flag("entry.gable", "Gap above partition")
    if "bedroom.bed" in objects:
        bed = objects["bedroom.bed"]
        for key in PILLOWS:
            if key in objects and abs(objects[key][2] - bed[2] - 0.64 * bed[5]) > 0.02:
                flag(key, "Cushion separated from mattress")
    for child, parent in [
        ("dining.runner", "dining.table"),
        ("dining.bowl", "dining.runner"),
        ("kitchen.top", "kitchen.island"),
        ("kitchen.hob", "kitchen.top"),
        ("kitchen.sidemixer", "kitchen.return"),
        ("suite.counter", "suite.vanity"),
        ("suite.basinNear", "suite.counter"),
        ("suite.basinFar", "suite.counter"),
        ("bathB.basin", "bathB.counter"),
        ("entry.chestlamp", "entry.chest"),
        ("bedroom.lampL", "bedroom.left"),
        ("bedroom.lampR", "bedroom.right"),
    ]:
        if not {child, parent} <= objects.keys():
            continue
        a, b = objects[child], objects[parent]
        if abs(a[2] - b[2] - b[5]) > 0.015:
            flag(child, "Vertical gap or penetration at " + parent)
        theta = math.radians(b[7])
        x, z = a[1] - b[1], a[3] - b[3]
        u, v = (
            x * math.cos(theta) - z * math.sin(theta),
            z * math.cos(theta) + x * math.sin(theta),
        )
        if abs(u) > b[4] / 2 or abs(v) > b[6] / 2:
            flag(child, "Centre outside " + parent)
        if child == "dining.runner" and abs(v) + a[6] / 2 > b[6] / 2 + 0.01:
            flag(child, "Rigid runner overhang")
    if "laundry.rearwall" in objects and "laundry.ceiling" in objects:
        rear = objects["laundry.rearwall"]
        if not wall_meets_ceiling(rear, objects["laundry.ceiling"]):
            flag("laundry.rearwall", "Gap at ceiling")
    if "entry.rack" in objects and "entry.door" in objects:
        rack, door = objects["entry.rack"], objects["entry.door"]
        if door[7] == 90 and rack[1] + rack[4] / 2 > door[1] - door[6] / 2:
            flag("entry.rack", "Rack crosses closed leaf")
    body = objects.get("kitchen.island")
    panels = [(k, g) for k, g in objects.items() if g[0] == "panel"]
    # Stacked sections of a straight wall may touch but cannot occupy the
    # same volume. Exclude corner joints and trim on a different face.
    planes = {}
    for name, g in panels:
        if g[8] or g[7] % 90 or g[6] >= g[4]:
            continue
        along, across = (3, 1) if g[7] % 180 else (1, 3)
        plane = (across, g[across], g[6])
        planes.setdefault(plane, []).append((name, g[along], g[4], g[2], g[2] + g[5]))
    for group in planes.values():
        for (a, x, w, low, high), (b, u, width, bottom, top) in combinations(group, 2):
            if abs(x - u) >= (w + width) / 2 - 1e-7:
                continue
            if min(high, top) - max(low, bottom) > 1e-7:
                flag(a, f"Overlapping panel {b}")
                flag(b, f"Overlapping panel {a}")
    # Independent kitchen and living-room surveys have different supports.
    bearings = {}
    if "p10.kitchenHead" in objects or "p10.hipBrace" in objects:
        bearings["kitchen.crossbeam"] = ("p10.kitchenTie", "p10.kitchenHead")
        bearings["p10.kitchenTie"] = ("p10.hipRafter2", "kitchen.crossbeam")
        bearings["p10.hipBrace"] = ("kitchen.crossbeam", "p10.hipRafter4")
    elif "p08.hip" in objects or "p08.hipBrace" in objects:
        bearings["kitchen.crossbeam"] = ("p10.kitchenTie", "kitchen.east")
        bearings["p10.kitchenTie"] = ("p08.hipRafter5", "kitchen.crossbeam")
        bearings["p08.hipBrace"] = ("kitchen.crossbeam", "p08.hipRafter3")
    if "p08.hip" in objects and "p04.returnGable" in objects:
        # The two concealed rafters flank this gable. Check the entire
        # rotated beam, including its square-cut ends, against the wall faces.
        gable = objects["p04.returnGable"]
        for key, side in (("roof.east-2", -1), ("roof.east-1", 1)):
            if key not in objects:
                continue
            beam = objects[key]
            axis = Rotation.from_euler("YZ", beam[7:9], degrees=True).as_matrix()[2]
            span = np.abs(axis) @ beam[4:7]
            if side * (beam[3] - gable[3]) < (span + gable[6]) / 2 - 1e-7:
                flag(key, "Rafter crosses kitchen return")
                flag("p04.returnGable", f"Rafter {key} crosses return")
    for key, r in objects.items():
        if r[0] == "beam" and r[8]:
            for name, wall in panels:
                if buried_rafter(r, wall):
                    flag(key, f"Rafter midsection inside {name}")
                    flag(name, f"Wall encloses the middle of {key}")
        if (
            body
            and key in ("kitchen.island.end", "kitchen.island.left")
            and abs(abs(body[1] - r[1]) - (body[4] + r[4]) / 2) > 0.005
        ):
            flag(key, "Island end disconnected or buried")
        if (
            body
            and key.startswith("kitchen.stool")
            and r[3] + r[6] / 2 > body[3] - body[6] / 2 + 0.01
        ):
            flag(key, "Seat intersects island")
        if key.startswith("p08.hipRafter") and (
            "p08.hip" not in objects or not rafter_fits(r, objects["p08.hip"])
        ):
            flag(key, "Short rafter detached from kitchen hip")
        if key.startswith(("p10.hipRafter", "p10.officeRafter")):
            support = "p10.rearHip" if key.startswith("p10.hip") else "p10.officeHip"
            if support not in objects or not rafter_fits(r, objects[support]):
                flag(key, f"Rafter detached from {support}")
        if key in bearings:
            names = bearings[key]
            contacts = beam_bearings(r, {k: objects[k] for k in names if k in objects})
            if {c["inside"] for c in contacts} != set(names):
                flag(key, "Kitchen beam missing an end bearing")
            continue
        if (
            r[0] == "beam"
            and abs(r[8]) > 5
            and key.startswith(
                ("roof.", "kitchen.", "office.", "entry.", "p04.", "view10.")
            )
        ):
            roof = objects.get("main.roof1" if r[8] > 0 else "main.roof2")
            if not roof:
                continue
            if not any(
                rafter_fits(r, candidate)
                for candidate in objects.values()
                if candidate[0] == "roof"
            ):
                flag(key, "Rafter end detached from roof")
    return issues
