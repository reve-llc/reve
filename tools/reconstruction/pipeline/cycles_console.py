"""The entry console, its accessories and the wall mirror seen from Living."""

import math


def fit_console(objects):
    # In 10 the front upper corners land at (338, 487) and (470, 493).
    # Their rays cross the plane 41 cm forward of the console wall at these
    # lateral positions. The top is shared by all three tabletop objects.
    slab = objects["main.floor"]
    floor = slab[2] + slab[5]
    wall = objects["view10.consolewall"]
    back = wall[3] - wall[6] / 2
    top = floor + 1.05
    z = back - 0.205
    objects["entry.console"][1:7] = [11.62, floor, z, 1.62, top - floor, 0.41]
    objects["entry.mirror"][1:7] = [11.52, 1.338, back - 0.018, 0.69, 0.69, 0.036]
    objects["entry.consolelamp"][1:7] = [10.886, top, z, 0.27, 0.465, 0.27]
    objects["view10.photo"][1:7] = [11.927, top, z - 0.046, 0.19, 0.14, 0.033]
    objects["view10.vase"][1:7] = [12.216, top, z - 0.046, 0.105, 0.23, 0.105]


def build_console(view, data, box, mesh_for, surface, matrix):
    from mathutils import Vector

    def round_part(
        key, xyz, size, color, *, shape="cylinder", tilt=0, taper=0, shine=0
    ):
        transform = matrix(*xyz, *size, 0, tilt)
        mesh_for(
            key,
            [
                transform @ Vector((x * (1 - y * taper), y, z * (1 - y * taper)))
                for x, y, z in data["primitives"][shape]
            ],
            surface(color, 0.25 if shine else 0.62, shine),
            shape,
        )

    objects = view["objects"]
    key = "entry.console"
    _, x, y, z, w, h, d, *_ = objects[key]
    white = 0xFAF8F5
    front = z - d / 2
    board = 0.031
    level = y + h - 0.805
    mid = (level + y + h) / 2
    pitch = (w - board) / 4
    for j in (-2, -1, 0, 1, 2):
        width = board if abs(j) == 2 else 0.018
        xx = x + j * pitch
        if abs(j) != 2:
            for low, high in (
                (level + board, mid - 0.009),
                (mid + 0.009, y + h - board),
            ):
                box(key, xx, (low + high) / 2, z, width, high - low, d, white)
        else:
            box(key, xx, mid, z, width, 0.805, d, white)
            for side in (-1, 1):
                box(
                    key,
                    xx,
                    (level + y) / 2,
                    z + side * (d / 2 - 0.03),
                    board,
                    level - y,
                    0.038,
                    white,
                )
    for yy in (level + board / 2, mid, y + h - board / 2):
        box(key, x, yy, z, w - 2 * board, 0.018 if yy == mid else board, d, white)

    # Matte drawer fronts catch little specular reflection from the bright door.
    drawer = surface(0x27262A, 0.87).copy()
    drawer.node_tree.nodes.get("Principled BSDF").inputs[
        "Specular IOR Level"
    ].default_value = 0.035
    for side in (-1, 1):
        xx = x + side * pitch / 2
        for j in range(2):
            yy = mid + 0.10 + 0.181 * j
            tr = matrix(xx, yy, z, pitch - 0.026, 0.176, d - 0.008, 0, 0)
            mesh_for(
                key,
                [tr @ Vector(point) for point in data["primitives"]["box"]],
                drawer,
                bevel=0.002,
            )
            round_part(
                key,
                (xx, yy, front),
                (0.022, 0.022, 0.023),
                0xD2CAC5,
                shape="sphere",
                shine=0.7,
            )

    def planter(xx, yy, zz, scale):
        round_part(
            key,
            (xx, yy + scale * 0.4, zz),
            (scale, scale * 0.8, scale),
            white,
            taper=-0.32,
        )
        for i in range(7):
            t = math.tau * i / 7
            round_part(
                key,
                (
                    xx + 0.36 * scale * math.sin(t),
                    yy + scale * 1.15,
                    zz + 0.29 * scale * math.cos(t),
                ),
                (scale * 0.35, scale * 1.12, scale * 0.35),
                0x476133 if i % 2 else 0x758A4B,
                shape="sphere",
                tilt=-40 * math.sin(t),
            )

    planter(x + 1.5 * pitch, mid + 0.009, z, 0.142)
    planter(x - 1.48 * pitch, mid + 0.009, z, 0.122)
    planter(x - 0.047, y + h, z, 0.076)
    planter(x + 0.096, y + h, z, 0.070)
    round_part(
        key,
        (x + 1.5 * pitch, level + board + 0.102, z),
        (0.147, 0.204, 0.147),
        0x244A32,
        taper=0.49,
    )

    key = "entry.mirror"
    _, x, y, z, w, h, d, *_ = objects[key]
    y += h / 2
    # A flat reflective disk keeps the room reflection planar right up to the rim.
    face = z - d / 2
    for radius, front, back, mat in (
        (w / 2, face + 0.002, z + d / 2, surface(0x292527, 0.32, 0.68)),
        (w / 2 - 0.013, face, face + 0.002, surface(0xECEAE9, 0.036, 1)),
    ):
        vertices = []
        rim = [
            (
                x + radius * math.cos(math.tau * i / 64),
                y + radius * math.sin(math.tau * i / 64),
            )
            for i in range(64)
        ]
        for i, p in enumerate(rim):
            q = rim[i - 1]
            a, b, c, e = (*p, front), (*q, front), (*p, back), (*q, back)
            vertices.extend([(x, y, front), a, b, (x, y, back), e, c, b, a, c, c, e, b])
        mesh_for(key, vertices, mat)

    key = "entry.consolelamp"
    _, x, y, z, w, h, d, *_ = objects[key]
    round_part(key, (x, y + 0.015, z), (0.14, 0.03, 0.14), 0x292423, shine=0.47)
    round_part(key, (x, y + h / 2, z), (0.016, h - 0.03, 0.016), 0x3C302A, shine=0.42)
    round_part(
        key, (x, y + h - 0.088, z), (w * 0.827, 0.176, d * 0.827), 0xEDC8A4, taper=0.42
    )

    key = "view10.photo"
    _, x, y, z, w, h, d, *_ = objects[key]
    box(key, x, y + h / 2, z, w, h, d, 0x28232A)
    box(key, x, y + h / 2, z - d / 2 - 0.002, w - 0.03, h - 0.03, 0.004, 0xD9CACA)
    box(key, x, y + h / 2, z - d / 2 - 0.005, w - 0.06, h - 0.057, 0.002, 0x685247)

    key = "view10.vase"
    _, x, y, z, w, h, d, *_ = objects[key]
    round_part(key, (x, y + h / 2, z), (w * 0.82, h, d * 0.82), 0xCBA18B, taper=0.42)
    round_part(key, (x, y + h + 0.036, z), (0.009, 0.138, 0.009), 0x494231)
    for i in (-1, 1):
        round_part(
            key,
            (x + 0.028 * i, y + h + 0.052, z),
            (0.048, 0.102, 0.046),
            0x52653A,
            shape="sphere",
            tilt=-i * 31,
        )
