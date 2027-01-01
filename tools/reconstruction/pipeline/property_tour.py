"""A separate, explicitly hypothetical site plan for exploring the photo study."""

import shutil
from pathlib import Path

import site_plan
from cycles_living import fit_living
from geometry import OUT, WORK, save
from geometry_studio import STUDIO
from object_quality import load_study

DEST = OUT / "geometry-photo"

# Focus point X,Z and view width. Unphotographed rooms have no comparison link.
ROOMS = [
    ("Whole property", 7.3, 0.15, 33, []),
    ("Pool & terrace", 1.2, -1.8, 15, [1]),
    ("Entrance", 14.8, 1.6, 8, [9]),
    ("Hall", 11.4, 1.55, 5.8, [7]),
    ("Living room", 8.25, -0.8, 6.8, [10]),
    ("Dining room", 7.34, 4.55, 5.8, [4]),
    ("Kitchen", 10.35, 5.94, 6.8, [8]),
    ("Office", 8.25, -5.1, 5.8, [4, 7]),
    ("Main bedroom", 8.2, -9.2, 6.3, [12, 13]),
    ("En suite", 11.8, -9.24, 5.8, [2, 3]),
    ("Bedroom 2", 13, -5.25, 6.5, []),
    ("Bathroom 2", 14.28, -1.88, 4.6, [11]),
    ("Bedroom 3", 8.1, 10.05, 5.9, []),
    ("Bathroom 3", 11.65, 10.05, 5.1, [6, 14]),
    ("Laundry", 15.05, 6.5, 5.7, [5]),
    ("Barbecue", 0.2, 6.6, 6.8, []),
    ("Parking & gate", 16.6, 1.9, 7.3, []),
]


def validated_plan(data):
    # Recheck the source survey with the shell calibration used for this lock.
    poses = (
        {int(i): v["pose"] for i, v in data["views"].items()}
        if "plan" in data["lock"]
        else None
    )
    return site_plan.prepare(poses=poses)["site"]


def layout(data, plan=None):
    """Keep the comparison inputs intact. Coordinates are metres, with Y up."""
    plan = plan or validated_plan(data)
    if data["lock"].get("plan", plan["studyRevision"]) != plan["studyRevision"]:
        raise ValueError("Rebuild the shared study after a plan change")
    origins = plan["origins"]
    pieces = {}
    views = data["views"]

    def add(name, kind, x, y, z, w, h, d, color, yaw=0, roll=0, layer="contents"):
        if name in pieces or min(w, h, d) <= 0:
            raise ValueError(name)
        pieces[name] = [kind, x, y, z, w, h, d, yaw, roll, color, layer]

    def place(i, prefixes, offset=(0, 0, 0), exclude=()):
        # The bathroom in 06 faces the opposite end of 14. Both are in
        # the same survey frame after registration. The overall placement
        # of this room on the site remains an estimate.
        merged = "bindings" in data["lock"]
        source = data["lock"] if merged else views[str(i)]
        rows = {k: list(r) for k, r in source["objects"].items()}
        if merged and i in (5, 9):
            offset = tuple(
                t - u for t, u in zip(offset, source["offsets"][str(i)], strict=True)
            )
        if i == 10 and not merged:
            fit_living(rows)
        for k, (kind, x, y, z, w, h, d, yaw, roll, *_) in rows.items():
            if not k.startswith(prefixes) or k.startswith(exclude) or k in pieces:
                continue
            if kind in ("roof", "gable", "beam", "fan") and k != "p06.arm":
                continue
            dx, dy, dz = offset
            color = data["finishes"][k][0]
            add(k, kind, x + dx, y + dy, z + dz, w, h, d, color, yaw, roll)

    # Furniture and fixtures keep their survey orientation.
    place(
        1,
        (
            "pool.water",
            "pool.face",
            "pool.step",
            "pool.lip",
            "pool.tile",
            "terrace.deck",
            "terrace.table",
            "terrace.chair",
            "terrace.pot",
            "terrace.lounger",
            "terrace.back",
            "terrace.lawn",
            "yard.paving",
        ),
    )
    # Photo 01 crops the outer end of the curved steps. Extend their
    # visible arc toward the pool while keeping it clear of the hedge.
    for index, right in enumerate((-1.21, -1.48, -1.75), 1):
        step = pieces[f"pool.step{index}"]
        left = -3.94 + 0.08 * (index - 1)
        step[1], step[4] = (left + right) / 2, right - left
    place(
        10,
        ("living.", "entry.console", "entry.mirror", "view10.vase", "view10.photo"),
        exclude=("living.chest", "living.orchid", "living.light"),
    )
    place(4, "office.", exclude=("office.window",))
    place(
        7,
        (
            "entry.bench",
            "entry.pad",
            "entry.lamp",
            "entry.rack",
            "entry.leg",
            "entry.mat",
            "entry.bin",
            "entry.plant",
            "entry.chest",
        ),
        exclude=("entry.benchwall",),
    )
    place(
        8,
        ("kitchen.", "dining."),
        exclude=(
            "kitchen.rear",
            "kitchen.pier",
            "kitchen.passage",
            "kitchen.east",
            "kitchen.gable",
            "dining.rear",
            "dining.corner",
            "dining.wall",
            "dining.skirting",
            "dining.curtain",
            "dining.print",
        ),
    )
    place(
        13,
        (
            "bedroom.left",
            "bedroom.bench",
            "bedroom.throw",
            "bedroom.binR",
            "bedroom.sprig",
            "p13.ac",
            "p13.vent",
            "bedroom.right",
            "bedroom.lamp",
            "bedroom.bed",
            "bedroom.pillows",
            "bedroom.rail",
            "bedroom.footboard",
            "bedroom.frontLeft",
            "bedroom.coverlet",
            "p13.smallpot",
            "p13.diffuser",
            "p13.cabinet",
            "bedroom.centrePillow",
            "bedroom.accent",
            "bedroom.plant",
            "bedroom.hat",
            "bedroom.shelf",
            "p13.books",
        ),
        exclude=(
            "bedroom.leftJamb",
            "bedroom.leftReturn",
            "bedroom.leftTrim",
            "bedroom.rightJamb",
            "bedroom.rightReturn",
            "bedroom.rightTrim",
        ),
    )
    # Pull the drapes to the jambs to keep the slider openings walkable.
    for z in [1.84, 3.2, 5.41, 7.43]:
        add(
            f"drape.{z}",
            "curtain",
            6.166,
            0.11,
            z,
            0.34,
            2.79,
            0.14,
            0xF6F4EA,
            90,
            layer="window",
        )
    for i, z in enumerate([4.85, 4.32, 3.79], 1):
        name = f"dining.print{i}"
        _, _, y, _, w, h, depth, *_ = views["8"]["objects"][name]
        add(
            name,
            "panel",
            6.07 + depth / 2,
            y,
            z,
            w,
            h,
            depth,
            0x332F2B,
            90,
            layer="window",
        )
    place(12, "bedroom.cubby")
    place(12, ("bedroom.foliage", "bedroom.roundMat", "bedroom.woven"))
    place(
        3,
        (
            "suite.basin",
            "suite.tap",
            "suite.counter",
            "suite.vanity",
            "suite.mirror",
            "suite.fold",
            "suite.mat",
            "suite.orchid",
            "suite.basket",
            "suite.ladder",
            "suite.whiteTowel",
            "suite.yellowTowel",
            "suite.foliage",
            "suite.handTowel",
            "suite.underBasket",
            "suite.binNear",
            "suite.binFar",
            "suite.shelfBasket",
            "suite.soap",
            "suite.cup",
            "suite.bottomShelf",
            "suite.middlePanel",
            "suite.nearPanel",
            "suite.farPanel",
        ),
    )
    place(
        2,
        (
            "suite.cistern",
            "suite.toilet",
            "suite.shower.screen",
            "suite.shower.head",
            "suite.shower.fitting",
            "suite.shower.dial",
            "suite.shower.arm",
            "suite.shower.mixer",
            "suite.shower.hand",
            "suite.hose",
            "suite.brush",
        ),
    )
    place(
        11,
        ("bathB.", "p11."),
        origins[11],
        (
            "bathB.floor",
            "bathB.window",
            "p11.reflectedDoor",
            "p11.marblewall",
            "p11.reveal",
            "p11.header",
            "p11.blind",
            "p11.hem",
            "p11.switch",
        ),
    )
    shower = (
        "p06.hose",
        "p06.rainHead",
        "p06.mixer",
        "p06.handset",
        "p06.arm",
        "p06.valve",
        "p06.pump",
        "p06.drain",
        "p06.shelf",
        "p06.endPanel",
        "p06.divider",
        "p06.basket",
        "p06.towel",
        "p06.handTowel",
    )
    # Older comparisons store a local frame for 06.
    bath = origins[14]
    delta = data["lock"].get("offsets", {}).get("6")
    if delta is None:
        place(
            6,
            shower[:6],
            origins[6],
        )
    else:
        place(6, shower, bath)
    place(
        14,
        "bathC.",
        bath,
        (
            "bathC.floor",
            "bathC.tile",
            "bathC.window",
            "bathC.pane",
            "bathC.eastWall",
            "bathC.westWall",
            "bathC.rearWall",
            "bathC.sill",
            "bathC.blind",
        ),
    )
    # In the compact tour, fit the cabinet to the estimated partition and
    # rest it on the tiled floor. The camera study keeps the surveyed frame.
    if "bathC.greenCabinet" in pieces:
        pieces["bathC.greenCabinet"][2] = 0.112
    place(
        5,
        "laundry.",
        origins[5],
        (
            "laundry.floor",
            "laundry.leftwall",
            "laundry.rearwall",
            "laundry.sinkwall",
            "laundry.baseboard",
            "laundry.bulb",
            "laundry.jamb",
        ),
    )
    place(
        9,
        ("porch.whiteplant", "porch.darkplant", "porch.planter"),
        origins[9],
    )

    place(9, "porch.mat", origins[9])
    # The laundry ceiling in the tour follows the utility wing pitch.
    fan = pieces["laundry.fan"]
    tip = fan[2] + fan[5]
    ceiling = 2.95 + (fan[1] - 13) * 0.364
    add(
        "laundry.rod",
        "cylinder",
        fan[1],
        tip,
        fan[3],
        0.025,
        ceiling - tip,
        0.025,
        0xEEEEEB,
        layer="window",
    )
    pieces["bathB.leftwall"][10] = "wall"
    # A continuous threshold for the tour. The two surveyed views disagree
    # on its depth. Keep the console top at its surveyed lamp contact.
    add("threshold", "box", 12.46, 0.11, 1.425, 1.06, 0.11, 1.81, 0xA67951)
    for number in (1, 2, 3):
        pieces[f"entry.plant{number}"][2] = 0.22
    console = pieces["entry.console"]
    console[0], console[9] = "drawers", 0xFAF7F0
    console[2] += 0.18
    console[5] -= 0.18
    for dx in (-0.65, 0.65):
        for dz in (-0.25, 0.25):
            add(
                f"console.leg.{dx}.{dz}",
                "box",
                console[1] + dx,
                0.11,
                console[3] + dz,
                0.04,
                0.18,
                0.04,
                0x48433D,
            )
    for j in range(4):
        control = pieces["laundry.controls"]
        add(
            f"washer.dial{j}",
            "cylinder",
            control[1] + (j - 1.5) * 0.129,
            control[2] + 0.061,
            control[3] + 0.033,
            0.044,
            0.03,
            0.044,
            0xEDEEF2,
            90,
            65,
        )
    pieces["laundry.washer"][9] = 0xF4F5FB
    pieces["laundry.lid"][9] = 0xBFC0C2
    pieces["office.musicpole"][5] = 0.702

    # Build the connected envelope independently of the per-photo wall cuts.
    def slab(name, x0, x1, z0, z1, color=0xFFFFFF, top=0.11):
        add(
            name,
            "box",
            (x0 + x1) / 2,
            top - 0.16,
            (z0 + z1) / 2,
            x1 - x0,
            0.16,
            z1 - z0,
            color,
            layer="floor",
        )

    slab("ground", -4.9, 19.5, -12.65, 12.95, 0x8DA463, -0.105)
    slab("house", 6, 13, -11.5, 12)
    slab("east", 13, 15.5, -7, -0.3)
    slab("service", 13, 17.1, 4.7, 8.4, 0xA3A1A0)
    slab("drive", 13, 19.5, -0.3, 4.7, 0xD5CFC4, 0.055)
    slab("grill.paving", -2.85, 2, 5, 8, 0xDCCFB8, 0.055)
    slab("path", 2.23, 6, 8.1, 12, 0xDCCFB8, 0.055)
    slab("pool.base", -3.04, 2.22, -7.77, 2.23, 0x2A91A2, 0)
    slab("west.path", -4.9, -3.04, -9, 3.4, 0xDCCFB8, 0.002)
    slab("courtyard", 10.5, 13, -3.5, 0.3, 0xE5DFD2, 0.115)
    wall = 0xF8F1DE

    def run(axis, coord, ends):
        for a, b in ends:
            mid = (a + b) / 2
            x, z = (mid, coord) if axis == "x" else (coord, mid)
            add(
                f"wall.{axis}.{coord}.{a}",
                "panel",
                x,
                0.11,
                z,
                b - a,
                2.84,
                0.14,
                wall,
                0 if axis == "x" else 90,
                layer="wall",
            )

    for axis, coord, ends in plan["walls"]:
        run(axis, coord, ends)
    for x, z, w in plan["windows"]:
        add(
            f"window.{z}",
            "window",
            x,
            0.11,
            z,
            w,
            2.84,
            0.09,
            0xE1DDD2,
            90,
            layer="window",
        )
        add(
            f"pane.{z}",
            "glass",
            x,
            0.11,
            z,
            w,
            2.84,
            0.018,
            0x80AEB0,
            90,
            layer="window",
        )
    # The leaf sits inside the jambs. The tour rotates the same leaf around
    # the hinge when entering Walk. The porch dimensions are approximate.
    for side, z in enumerate([0.56, 2.29]):
        add(
            f"jamb.{side}",
            "panel",
            13,
            0.11,
            z,
            0.08,
            2.5,
            0.18,
            0x34373A,
            90,
            layer="window",
        )
    add(
        "door.head",
        "panel",
        13,
        2.53,
        1.425,
        1.65,
        0.08,
        0.18,
        0x34373A,
        90,
        layer="window",
    )
    add(
        "door.top", "panel", 13, 2.61, 1.425, 1.81, 0.34, 0.14, wall, 90, layer="window"
    )
    add(
        "porch.light",
        "box",
        13.13,
        2.23,
        0.05,
        0.14,
        0.24,
        0.17,
        0x282729,
        layer="window",
    )
    add(
        "entrance",
        "door",
        13,
        0.11,
        1.425,
        1.65,
        2.42,
        0.08,
        0x34373A,
        90,
        layer="window",
    )
    add(
        "pull", "cylinder", 13.09, 0.9, 1.98, 0.04, 1.08, 0.04, 0xB0A593, layer="window"
    )
    add(
        "service.door",
        "door",
        17.1,
        0.11,
        7.01,
        0.96,
        2.84,
        0.08,
        0x777E74,
        90,
        layer="window",
    )
    for n, x, z, yaw in [
        (1, 6.22, -9.5, 90),
        (2, 11.67, -6.81, 0),
        (3, 6.19, 10.1, 90),
    ]:
        add(
            f"ac.{n}",
            "box",
            x,
            2.43,
            z,
            1.04,
            0.31,
            0.21,
            0xF7F6ED,
            yaw,
            layer="window",
        )
    add("generator", "box", 17.97, 0.055, 5.34, 1.21, 0.84, 0.79, 0x7D8A7D)
    slab("generator.pad", 17.23, 18.72, 4.7, 6, 0xAAA69B, 0.055)
    for j in range(6):
        add(
            f"vent{j}",
            "panel",
            17.74,
            0.26 + j * 0.074,
            4.933,
            0.55,
            0.032,
            0.025,
            0x333938,
        )
    add("inverter", "box", 13.22, 0.86, 7.49, 0.62, 0.67, 0.29, 0xE7E9E6, 90)
    add(
        "porch.camera",
        "cylinder",
        13.21,
        2.52,
        0.21,
        0.135,
        0.17,
        0.135,
        0x343638,
        layer="window",
    )
    for n, x, z, w, d in [
        ("main", 9.5, 0.25, 7.6, 24.02),
        ("wing", 14.4, -3.65, 2.8, 7.04),
        ("utility", 15.19, 6.56, 4.38, 4.13),
        ("porch", 14.1, 1.5, 2.2, 3.3),
    ]:
        for sign in [-1, 1]:
            # Two right triangles close each gable under the pitched panels.
            for end in [-1, 1]:
                add(
                    f"gable.{n}.{sign}.{end}",
                    "gable",
                    x + sign * w / 4,
                    2.946,
                    z + end * (d / 2 - 0.19),
                    w / 2,
                    w * 0.18,
                    0.11,
                    wall,
                    0 if sign > 0 else 180,
                    layer="window",
                )
            add(
                f"roof.{n}.{sign}",
                "roof",
                x + sign * w / 4,
                2.95 + w * 0.091,
                z,
                w * 0.536,
                0.14,
                d,
                0x736D67,
                0,
                -20 * sign,
                "roof",
            )

    # Close the interior bedroom partitions under the estimated roof.
    for z in (-7, 8.08):
        for side in (-1, 1):
            add(
                f"partition.top.{z}.{side}",
                "gable",
                9.5 + 1.75 * side,
                2.95,
                z,
                3.5,
                1.27,
                0.14,
                wall,
                0 if side == 1 else 180,
                layer="window",
            )
    for i in range(29):
        for sign in [-1, 1]:
            add(
                f"rafter.{i}.{sign}",
                "beam",
                9.5 + sign * 1.89,
                3.47,
                -11.1 + i * 0.81,
                4.02,
                0.13,
                0.085,
                0xFFFAEF,
                0,
                -20 * sign,
                "window",
            )
    for i, (x, z) in enumerate([(8.2, 4.29), (8.2, -0.57), (8.2, -9.48), (8.2, -5.43)]):
        add(f"fan.{i}", "fan", x, 2.68, z, 1.37, 1.05, 1.37, 0xF9F8F3, layer="window")
    for i, (x, z, width) in enumerate(
        [(7.2, -7, 1), (8.29, 8.08, 1.02), (13.64, -3.5, 0.9)]
    ):
        add(f"lintel.{i}", "panel", x, 2.36, z, width, 0.59, 0.14, wall, layer="window")
    # The two unobserved bedrooms and garden features are illustrative.
    for n, x, z, accent in [(2, 12.77, -5.75, 0x718C81), (3, 8.07, 10.76, 0xBA7860)]:
        sign = 1 if n == 2 else -1
        yaw = 0 if n == 2 else 180
        add(f"bed{n}", "bed", x, 0.11, z, 1.82, 0.91, 2.12, 0xFAF6EB, yaw)
        add(
            f"runner{n}", "pillow", x, 0.685, z + 0.63 * sign, 1.83, 0.065, 0.56, accent
        )
        for side in [-1, 1]:
            add(
                f"night{n}.{side}",
                "table",
                x + side * 1.32,
                0.11,
                z - 0.74 * sign,
                0.55,
                0.5,
                0.49,
                0x966B49,
            )
            add(
                f"lamp{n}.{side}",
                "lamp",
                x + side * 1.32,
                0.61,
                z - 0.74 * sign,
                0.24,
                0.44,
                0.24,
                0xF6D9AB,
            )
            add(
                f"pillow{n}.{side}",
                "pillow",
                x + side * 0.42,
                0.69,
                z - 0.72 * sign,
                0.79,
                0.18,
                0.45,
                0xFFFAEF,
            )
        add(
            f"wardrobe{n}",
            "drawers",
            14.99 if n == 2 else 9.83,
            0.11,
            z,
            0.98,
            2.05,
            0.57,
            0xCCAC87,
            -90,
        )
    # Each adjacent bath has its own floor finish.
    for label, x0, x1, z0, z1 in [
        ("suite", 10.5, 13, -11.5, -7),
        ("second", 13, 15.5, -3.5, -0.3),
        ("third", 10.25, 13, 8.08, 12),
    ]:
        slab("tile." + label, x0, x1, z0, z1, 0xDFD6BF, 0.112)
    add("pantry", "drawers", 11.62, 0.115, -2.94, 1.76, 2.22, 0.55, 0xC2AA88)
    add("bbq.base", "drawers", -0.4, 0.055, 7.51, 3.1, 0.88, 0.72, 0x876145, 180)
    add("bbq.stone", "panel", -0.4, 0.935, 7.51, 3.22, 0.07, 0.78, 0xEDE1CC)
    add("bbq.grill", "box", -0.4, 1.005, 7.51, 1.02, 0.14, 0.56, 0x303638)
    for j in range(13):
        add(
            f"grate{j}",
            "box",
            -0.85 + 0.075 * j,
            1.145,
            7.51,
            0.02,
            0.014,
            0.53,
            0xC9C9C7,
        )
    for j in range(3):
        add(
            f"seat{j}",
            "meshstool",
            -1.34 + j * 0.93,
            0.055,
            6.56,
            0.48,
            0.93,
            0.51,
            0x4B514A,
        )
    for j in range(3):
        add(
            f"parking{j}",
            "panel",
            16.85,
            0.055,
            -0.08 + 2.26 * j,
            4.6,
            0.007,
            0.05,
            0xFFF5D6,
        )
    for j in range(13):
        add(
            f"gate{j}",
            "panel",
            19.4,
            0.09 + 0.114 * j,
            2.2,
            4.9,
            0.075,
            0.066,
            0x47483F,
            90,
        )
    for j, z in enumerate([-0.25, 2.2, 4.65]):
        add(f"post{j}", "box", 19.4, 0.055, z, 0.15, 1.6, 0.15, 0x373E38)
    # Eye positions are chosen for this combined model. They are independent
    # of the calibrated cameras used for the comparison renders.
    eyes = [
        (-2.6, 4.55),
        (-2.6, 4.55),
        (16.52, 3.24),
        (9.85, 2.32),
        (7, -2.78),
        (8.35, 6.6),
        (8.63, 2.38),
        (8.14, -2.85),
        (8.02, -7.56),
        (10.94, -7.68),
        (10.99, -4.18),
        (13.73, -3.07),
        (8.45, 8.58),
        (10.63, 8.78),
        (16.1, 7.22),
        (1.69, 5.18),
        (15.72, 3.68),
    ]
    pieces = site_plan.apply(plan, pieces)
    # The foliage grows inside the basket, even when its site position differs
    # from the detached survey. Keep the stem base just inside the rim.
    if "suite.foliage" in pieces:
        basket = pieces["suite.basket"]
        pieces["suite.foliage"][1:4] = [
            basket[1],
            basket[2] + basket[5] * 0.8,
            basket[3],
        ]
    return {
        "plan": plan["revision"],
        "studyRevision": plan["studyRevision"],
        "objects": pieces,
        "parts": data["parts"],
        "rooms": ROOMS,
        "eyes": eyes,
    }


def comparison_notes(data, plan):
    """Keep the camera render verdict separate from the site clearance result."""
    notes = {}
    for i, view in data["views"].items():
        rows = {}
        for mark in view["marks"]:
            key = mark.get("id")
            name = plan["aliases"].get(key, key)
            if name not in plan["footprints"] or mark.get("visual") != "revise":
                continue
            if (
                mark.get("evidence")
                and mark["outline"]
                and not mark.get("reflected_by")
            ):
                rows[name] = mark["evidence"]
        notes[i] = rows
    return notes


def export(data, dest=DEST):
    dest.mkdir(exist_ok=True, parents=True)
    plan = validated_plan(data)
    site = layout(data, plan)
    site_plan.export(
        plan | {"corrections": comparison_notes(data, plan)}, dest, tour=True
    )
    # Only the rectified artwork is copied. The room surfaces stay procedural.
    site["prints"] = {}
    for image in sorted(
        (WORK / "geometry-first/photo-match/8").glob("dining.print*.png")
    ):
        if image.stem in site["objects"]:
            shutil.copy(image, dest)
            site["prints"][image.stem] = image.name
    save(dest / "tour.json", site)
    for file in ["tour.html", "tour.css", "tour.js", "shapes.js", "renderer.js"]:
        shutil.copy(STUDIO / file, dest)
    three = Path("node_modules/three")
    for file in ["three.module.js", "three.core.js"]:
        shutil.copy(three / "build" / file, dest)
    shutil.copy(three / "examples/jsm/controls/OrbitControls.js", dest)
    shutil.copy(three / "examples/jsm/objects/Reflector.js", dest)
    shutil.copy(three / "LICENSE", dest / "three-license.txt")
    for file in [
        "wood_floor.webp",
        "fine_grained_wood.webp",
        "rough_linen.webp",
        "marble_01.webp",
        "concrete_tiles.webp",
        "grass_ground.webp",
        "grey_roof_tiles_02.webp",
    ]:
        shutil.copy(Path("engine/assets") / file, dest)


if __name__ == "__main__":
    export(load_study(OUT / "geometry-draft")[0])
