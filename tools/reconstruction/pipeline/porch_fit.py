"""Reconcile the entry apron with its interior and exterior observations."""

from math import cos, radians, sin


def porch_fit(views, lock):
    o = lock["objects"]
    b = lock["bindings"]

    def alias(i, key, new):
        del o[key]
        b.setdefault(str(i), {})[key] = [new]

    # The recessed doorway in 07 opens on the tiled apron seen from 09.
    # The closed pose is registered by the slab centre in reconcile.
    alias(7, "entry.porch", "porch.floor")
    alias(7, "entry.lintel", "p10.upperEntry")
    alias(9, "porch.lintel", "p10.upperEntry")
    alias(9, "porch.leftwall", "kitchen.east")
    alias(9, "porch.rightwall", "p10.east")
    floor = o["porch.floor"].copy()
    top = floor[2] + floor[5]
    face = o["p10.east"][1] + o["p10.east"][6] / 2
    end = floor[1] + floor[4] / 2
    floor[1], floor[4] = (face + end) / 2, end - face
    o["porch.floor"] = floor
    # The same stone threshold continues under the retracted leaf.

    o["entry.threshold"] = ["box", 13.0, 0.11, 1.24, 0.1, 0.10, 1.84, 0, 0]
    # The measured head runs continuously across the opening, directly above the trim.
    o["porch.trim"] = ["frame", 13.0, 0.053, 1.24, 1.84, 2.66, 0.100, 90, 0]
    h = o["p10.upperEntry"].copy()
    h[5] -= 2.713 - h[2]
    h[2] = 2.713
    o["p10.upperEntry"] = h
    # The stone upstand meets the return skirting at the corner.
    o["porch.baseboard"] = ["panel", 13.060, top, -0.3925, 1.425, 0.105, 0.02, 90, 0]
    o["porch.skirting"] = [
        "panel",
        (13.07 + end) / 2,
        top,
        -1.095,
        end - 13.07,
        0.104,
        0.02,
        0,
        0,
    ]
    o["porch.sconce"] = ["box", face + 0.085, 2.445, -0.282, 0.14, 0.242, 0.17, 90, 0]
    # The linear drain falls on the tile side of the paving joint.
    o["porch.drain"] = ["panel", end - 0.056, top, 0.994, 0.086, 0.005, 4.15, 0, 0]
    o["porch.mat"] = ["rug", 13.421, top, 1.145, 1.166, 0.014, 0.696, 90, 0]
    for key, x, z, sz, hgt in [
        ("whiteplant", 13.303, -0.594, 0.27, 0.45),
        ("planter", 13.265, -0.925, 0.325, 0.32),
        ("darkplant", 13.594, -0.932, 0.306, 0.45),
    ]:
        o["porch." + key] = [o["porch." + key][0], x, top, z, sz, hgt, sz, 0, 0]
    # Recess both glazed panels inside the surveyed openings. The security
    # bars bear on their frames, with no unsupported cantilever over the wall.
    wall = o["porch.sillwall"]
    sill = wall[2] + wall[5]
    a = wall[1] + wall[6] / 2
    o["porch.windowheader"] = [
        "panel",
        wall[1],
        sill + 1.17,
        wall[3],
        wall[4],
        0.54,
        wall[6],
        90,
        0,
    ]
    for key, which, outset, pitch, bar, depth in [
        ("near", 1, 0.010, 0.1265, 0.018, 0.023),
        ("far", 2, 0.020, 0.125, 0.036, 0.012),
    ]:
        r = o[f"porch.pier{which}"]
        s = o[f"porch.pier{which + 1}"]
        front, back = r[3] - r[4] / 2, s[3] + s[4] / 2
        z, w = (back + front) / 2, front - back
        o["porch." + key + "trim"] = [
            "frame",
            a + outset - 0.026,
            sill,
            z,
            w,
            1.17,
            0.06,
            90,
            0,
        ]
        o["porch." + key] = [
            "panel",
            a + outset - 0.005,
            sill + 0.07488,
            z,
            w * 0.88,
            1.02024,
            0.01,
            90,
            0,
        ]
        for j in range(1, 7):
            o["porch." + key[0] + str(j)] = [
                "beam",
                a + outset + depth / 2,
                sill + 0.07488,
                z + w * (3.5 - j) * pitch,
                bar,
                1.02024,
                depth,
                90,
                0,
            ]
    o["porch.security"] = ["box", a + 0.046, 2.593, -2.325, 0.14, 0.09, 0.092, 90, 0]
    # The three steps visible from the hall climb to the opposite eave
    # beyond the viewing position of 09. The distant run is inferred.
    for j in range(1, 4):
        o[f"entry.step{j}"] = [
            "box",
            16.78 + (j - 1) * 0.35,
            top,
            -0.034,
            0.35,
            j * 0.094,
            1.32,
            0,
            0,
        ]
    # Keep the console on the lower floor and against the wall. The rear
    # depth and lamp footprint are estimated from the two room views.
    wall = o["view10.consolewall"]
    rear = wall[3] - wall[6] / 2
    front = 2.56
    o["entry.console"] = [
        "shelf",
        11.995,
        0.11,
        (rear + front) / 2,
        1.45,
        0.98,
        rear - front,
        180,
        0,
    ]
    o["entry.consolelamp"] = ["lamp", 11.48, 1.09, 2.9, 0.24, 0.58, 0.24, 0, 0]

    # The escutcheon and tall pull are at the free edge in both views.
    # A pivot inset from the right post lets the broad leaf clear the rack.
    # Its exact axis and opening angle are inferred from the silhouettes.
    door = o["entry.door"] = ["door", 13.015, 0.23, 1.24, 1.614, 2.301, 0.070, 90, 0]
    pull = o["entry.pull"] = ["cylinder", 13.132, 0.93, 1.8, 0.036, 0.93, 0.036, 0, 0]
    o["entry.lock"] = ["box", 13.063, 1.414, 2.019, 0.05, 0.073, 0.027, 90, 0]
    mounts = ["entry.mount1", "entry.mount2"]
    for i in (4, 7, 9):
        b.setdefault(str(i), {})["entry.pull"] = ["entry.pull", *mounts]
    for key, y in zip(mounts, (1.032, 1.749), strict=True):
        # The pull sits on one of the recessed fields of the door.
        start = door[1] + door[6] * 0.38
        o[key] = [
            "box",
            (start + pull[1]) / 2,
            y,
            pull[3],
            pull[1] - start,
            0.033,
            0.033,
            0,
            0,
        ]
    pivot = door[3] - door[4] / 2 + 0.655
    s, c = sin(radians(80)), cos(radians(80))
    for k in ("entry.door", "entry.pull", "entry.lock", *mounts):
        g = o[k].copy()
        x, z = g[1] - door[1], g[3] - pivot
        g[1], g[3] = door[1] + c * x - s * z, pivot + s * x + c * z
        g[7] -= 80
        lock["open"][k] = g


def landing(views, lock):
    """A provisional L-shaped landing supports the lamp, rack and three pots.

    07 puts its front at X11.932. The other end projects at X12.73 in 10.
    The concealed turn remains an estimate. Extending the wide step as far as
    Z1.93 toward the cabinet would hide the measured edge in 10. Keep the
    remaining disagreement with the samples in 07 for structural review.
    """
    o = lock["objects"]
    r = o["entry.landing"]
    end = r[1] - r[4] / 2
    start = (
        views[7]["objects"]["entry.landing"][1]
        - views[7]["objects"]["entry.landing"][4] / 2
    )
    front = r[3] - r[6] / 2
    rear = 1.61
    o["entry.landingWest"] = [
        "box",
        (start + end) / 2,
        r[2],
        (front + rear) / 2,
        end - start,
        r[5],
        rear - front,
        0,
        0,
    ]
    for i in [4, 7, 10]:
        lock["bindings"].setdefault(str(i), {})["entry.landing"] = [
            "entry.landing",
            "entry.landingWest",
        ]

    def end_at(key, x):
        g = o[key].copy()
        left = g[1] - g[4] / 2
        g[1], g[4] = (left + x) / 2, x - left
        o[key] = g

    end_at("entry.bench", start)
    end_at("entry.mat", start)
    o["entry.lamp"] = ["lamp", 12.227, 0.22, 0.557, 0.284, 1.695, 0.284, 0, 0]
    o["entry.rack"] = ["shelf", 12.632, 0.22, 0.54, 0.498, 1.85, 0.285, 0, 0]
    o["entry.plant1"] = ["plant", 12.064, 0.22, 0.841, 0.247, 0.445, 0.247, 0, 0]
    o["entry.plant2"] = ["plant", 12.335, 0.22, 0.846, 0.285, 0.514, 0.285, 0, 0]
    o["entry.plant3"] = ["plant", 12.598, 0.22, 0.785, 0.184, 0.253, 0.184, 0, 0]
    o["view10.plant"] = ["plant", 12.84, 0.22, 2.36, 0.204, 0.653, 0.204, 0, 0]
