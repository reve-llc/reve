"""Living media console fitted against the fixed photograph 10 camera."""

import math


def fit_media(objects):
    """Refit only the freestanding assembly. Dimensions are in metres."""
    floor = objects["main.floor"]
    base = floor[2] + floor[5]
    # The projected top edge runs from (1019,679) to (1055,789).
    # The far side and leg bottoms are partly obscured by soft furnishings.
    stand = ["shelf", 6.271, base, -0.59, 1.094, 0.536, 0.264, 90, 0]
    objects["living.media"] = stand
    top = base + stand[5]
    # Near edge (1106,456) to (1107,726). The oblique screen reflects the room.
    objects["living.tv"] = ["tv", 6.25, top, -0.59, 1.08, 0.755, 0.032, 86.25, 0]
    objects["living.mediaplant"] = [
        "plant",
        6.337,
        top,
        -0.823,
        0.111,
        0.212,
        0.111,
        0,
        0,
    ]


def build_media(view, data, box, mesh_for, surface, matrix):
    from mathutils import Vector

    def part(name, shape, transform, mat, bevel=0):
        mesh_for(
            name,
            [transform @ Vector(p) for p in data["primitives"][shape]],
            mat,
            shape,
            bevel,
        )

    o = view["objects"]
    _, x, y, z, w, h, d, *_ = o["living.media"]
    top = y + h
    black = 0x15141A
    for side in (-1, 1):
        for end in (-1, 1):
            box(
                "Console leg",
                x + side * (d / 2 - 0.017),
                y + (h - 0.023) / 2,
                z + end * (w / 2 - 0.022),
                0.023,
                h - 0.023,
                0.023,
                black,
                0.33,
                0.4,
            )
        box(
            "Console rail",
            x + side * (d / 2 - 0.017),
            top - 0.042,
            z,
            0.023,
            0.038,
            w - 0.044,
            black,
            0.33,
            0.4,
        )
    for level in (y + 0.083, top - 0.159):
        box(
            "Console shelf",
            x,
            level,
            z,
            d - 0.056,
            0.016,
            w - 0.045,
            0x4C4036,
        )
    # Three wood planks with narrow gaps over the open steel frame.
    for j, color in enumerate((0x473B36, 0x53473E, 0x4F4238)):
        box(
            "Timber top",
            x + (j - 1) * d / 3,
            top - 0.0115,
            z,
            d / 3 - 0.001,
            0.023,
            w,
            color,
            0.76,
        )
    box(
        "Media receiver",
        x,
        top - 0.107,
        z - w / 2 + 0.213,
        d - 0.062,
        0.088,
        0.376,
        0x222027,
        0.48,
    )
    box(
        "Receiver face",
        x,
        top - 0.107,
        z - w / 2 + 0.023,
        d - 0.072,
        0.081,
        0.006,
        0x373537,
        0.45,
    )

    _, x, y, z, w, h, d, yaw, _ = o["living.tv"]
    root = matrix(x, y, z, 1, 1, 1, yaw, 0)
    display = w * 9 / 16
    foot = h - display
    part(
        "TV base",
        "box",
        root @ matrix(0, 0.007, 0, 0.244, 0.014, 0.159, 0, 0),
        surface(0x202022, 0.25, 0.32),
        0.003,
    )
    part(
        "TV upright",
        "box",
        root @ matrix(0, foot / 2, 0, 0.092, foot, 0.03, 0, 0),
        surface(black, 0.30, 0.33),
        0.003,
    )
    part(
        "TV bezel",
        "box",
        root @ matrix(0, foot + display / 2, -0.001, w, display, d - 0.002, 0, 0),
        surface(0x10121C, 0.22, 0.44),
        0.002,
    )
    # An anti-glare coating reduces glare from the full-height window at a grazing angle.
    glass = surface(0x151620, 0.052).copy()
    nodes, links = glass.node_tree.nodes, glass.node_tree.links
    coating = nodes.new("ShaderNodeMixShader")
    coating.inputs[0].default_value = 0.17
    tint = nodes.new("ShaderNodeBsdfDiffuse")
    tint.inputs["Color"].default_value = (0.008, 0.009, 0.012, 1)
    links.new(tint.outputs[0], coating.inputs[1])
    links.new(nodes.get("Principled BSDF").outputs[0], coating.inputs[2])
    links.new(coating.outputs[0], nodes.get("Material Output").inputs["Surface"])
    part(
        "Screen",
        "box",
        root
        @ matrix(
            0,
            foot + display / 2,
            (d - 0.002) / 2,
            w - 0.016,
            display - 0.018,
            0.002,
            0,
            0,
        ),
        glass,
        0.0004,
    )

    _, x, y, z, _, h, *_ = o["living.mediaplant"]
    part(
        "Tray",
        "cylinder",
        matrix(x, y + 0.007, z, 0.113, 0.014, 0.231, 0, 0),
        surface(0x8C7060, 0.33, 0.29),
    )
    part(
        "Ceramic pot",
        "cylinder",
        matrix(x, y + 0.0465, z, 0.058, 0.065, 0.058, 0, 0),
        surface(0xE8E0D7, 0.32),
    )
    part(
        "Potting compost",
        "cylinder",
        matrix(x, y + 0.079, z, 0.058, 0.003, 0.058, 0, 0),
        surface(0x3B2921),
    )
    for j in range(25):
        yaw = j * 137.5
        tilt = math.radians(6 + 27 * j / 24)
        length = h - 0.089
        leaf = matrix(x, y + 0.075, z, 1, 1, 1, yaw, 0) @ matrix(
            -length * 0.5 * math.sin(tilt),
            length * 0.5 * math.cos(tilt),
            0,
            0.008,
            length,
            0.014,
            0,
            math.degrees(tilt),
        )
        part("Spike", "sphere", leaf, surface((0x4E6C1E, 0x394A0E, 0x728333)[j % 3]))
