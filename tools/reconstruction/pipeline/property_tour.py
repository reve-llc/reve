"""A separate, explicitly hypothetical site plan for exploring the photo study."""

import shutil
from pathlib import Path

from cycles_living import fit_living
from geometry import OUT, save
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
    ("Bathroom 2", 14.28, -1.88, 4.6, [6, 11]),
    ("Bedroom 3", 8.1, 10.05, 5.9, []),
    ("Bathroom 3", 11.65, 10.05, 5.1, [14]),
    ("Laundry", 15.05, 6.5, 5.7, [5]),
    ("Barbecue", 0.2, 6.6, 6.8, []),
    ("Parking & gate", 16.6, 1.9, 7.3, []),
]


def layout(data):
    """Keep the comparison inputs intact. Coordinates are metres, with Y up."""
    pieces = {}
    views = data["views"]

    def add(name, kind, x, y, z, w, h, d, color, yaw=0, roll=0, layer="contents"):
        if name in pieces or min(w, h, d) <= 0:
            raise ValueError(name)
        pieces[name] = [kind, x, y, z, w, h, d, yaw, roll, color, layer]

    def place(i, prefixes, offset=(0, 0, 0), exclude=()):
        rows = {k: list(r) for k, r in views[str(i)]["objects"].items()}
        if i == 10:
            fit_living(rows)
        for k, (kind, x, y, z, w, h, d, yaw, roll, *_) in rows.items():
            if not k.startswith(prefixes) or k.startswith(exclude) or k in pieces:
                continue
            if kind in ("roof", "gable", "beam", "fan"):
                continue
            dx, dy, dz = offset
            color = data["finishes"][k][0]
            add(k, kind, x + dx, y + dy, z + dz, w, h, d, color, yaw, roll)

    # Furniture and fixtures keep their survey orientation. The shower and
    # vanity in 06 and 11 disagree, so use only the shower end of 06.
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
            "bedroom.right",
            "bedroom.lamp",
            "bedroom.bed",
            "bedroom.pillows",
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
    place(12, "bedroom.cubby")
    place(12, ("bedroom.foliage", "bedroom.roundMat"), (-0.67, 0, 0))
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
        (-15.72, 0.096, -1.89),
        (
            "bathB.floor",
            "bathB.window",
            "p11.marblewall",
            "p11.reveal",
            "p11.header",
            "p11.blind",
            "p11.switch",
        ),
    )
    place(
        6,
        (
            "p06.screen",
            "p06.hose",
            "p06.rainHead",
            "p06.mixer",
            "p06.handset",
            "p06.arm",
        ),
        (-15.72, 0.096, -1.89),
    )
    place(
        14,
        "bathC.",
        (-38.28, 0.11, 10.06),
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
    place(
        5,
        "laundry.",
        (-4.9, 0.11, 6.56),
        (
            "laundry.floor",
            "laundry.leftwall",
            "laundry.rearwall",
            "laundry.sinkwall",
            "laundry.baseboard",
            "laundry.bulb",
            "laundry.bracket",
            "laundry.leftupper",
            "laundry.leftlower",
            "laundry.rightupper",
            "laundry.rightlower",
        ),
    )
    place(
        9,
        ("porch.whiteplant", "porch.darkplant", "porch.planter"),
        (-25.18, 0.055, 1.48),
    )

    place(9, "porch.mat", (-25.18, 0.055, 0.6))
    pieces["entry.plant2"][2] = pieces["entry.plant3"][2] = 0.11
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

    run("x", -11.5, [(6, 13)])
    run("x", -7, [(6, 6.7), (7.7, 15.5)])
    run("x", -3.5, [(10.5, 13.19), (14.09, 15.5)])
    run("x", -0.3, [(13, 15.5)])
    run("x", 0.3, [(10.5, 13)])
    run("x", 3.29, [(10.62, 13)])
    run("x", 8.08, [(6, 7.78), (8.8, 13)])
    run("x", 12, [(6, 13)])
    run("x", 4.7, [(13, 17.1)])
    run("x", 8.4, [(13, 17.1)])
    run(
        "z",
        6,
        [
            (-11.5, -10.6),
            (-8.35, -4.1),
            (-2.91, -0.38),
            (0.15, 1.67),
            (3.37, 5.24),
            (7.6, 9.16),
            (11.12, 12),
        ],
    )
    run("z", 10.5, [(-11.5, -9.2), (-8.27, -5.97), (-4.93, -1.65), (-0.66, 0.3)])
    run("z", 10.25, [(8.08, 8.66), (9.6, 12)])
    run("z", 13, [(-11.5, -10.9), (-9.94, -7), (-3.5, 0.52), (2.33, 12)])
    run("z", 15.5, [(-7, -6.23), (-4.32, -0.3)])
    run("z", 17.1, [(4.7, 6.53), (7.49, 8.4)])
    for x, z, w in [
        (6, -9.475, 2.25),
        (6, -3.505, 1.19),
        (6, -0.115, 0.53),
        (6, 2.52, 1.7),
        (6, 6.42, 2.36),
        (6, 10.14, 1.96),
        (13, -10.42, 0.96),
        (15.5, -5.275, 1.91),
    ]:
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
    add(
        "entrance",
        "door",
        13,
        0.11,
        1.425,
        1.81,
        2.84,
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
        (-2.6, 4.64),
        (-2.6, 4.64),
        (17.2, 3.5),
        (9.85, 2.32),
        (7, -2.78),
        (8.35, 6.6),
        (8.63, 2.38),
        (8.14, -2.85),
        (7.36, -7.48),
        (10.94, -7.68),
        (10.99, -4.18),
        (13.73, -3.07),
        (8.45, 8.58),
        (10.63, 8.78),
        (16.42, 7.76),
        (0.9, 4.2),
        (13.93, 3.68),
    ]
    return {"objects": pieces, "parts": data["parts"], "rooms": ROOMS, "eyes": eyes}


def export(data, dest=DEST):
    dest.mkdir(exist_ok=True, parents=True)
    save(dest / "tour.json", layout(data))
    for i in range(1, 15):
        shutil.copy(OUT / f"photos/1018-{i:02}.webp", dest)
    for file in ["tour.html", "tour.css", "tour.js", "shapes.js", "renderer.js"]:
        shutil.copy(STUDIO / file, dest)
    three = Path("node_modules/three")
    for file in ["three.module.js", "three.core.js"]:
        shutil.copy(three / "build" / file, dest)
    shutil.copy(three / "examples/jsm/controls/OrbitControls.js", dest)
    shutil.copy(three / "LICENSE", dest / "three-license.txt")
    for file in [
        "wood_floor.webp",
        "concrete_tiles.webp",
        "grass_ground.webp",
        "grey_roof_tiles_02.webp",
        "hanken-grotesk-latin.woff2",
        "marcellus-400-latin.woff2",
        "licenses.txt",
    ]:
        shutil.copy(Path("engine/assets") / file, dest)


if __name__ == "__main__":
    export(load_study(OUT / "geometry-draft")[0])
