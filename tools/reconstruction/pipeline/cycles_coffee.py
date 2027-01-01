"""Bent glass coffee table, woven planter and rug observed in 10 / Living."""

from math import cos, pi, sin, tau


def fit_coffee(objects):
    # With the fixed Living camera, the near rim spans (648,689) to (774,705).
    # Its right edge meets the rug at (773,787). The far bend is less certain.
    floor = objects["main.floor"]
    y = floor[2] + floor[5]
    objects["living.rug"] = ["rug", 7.63, y, 0.35, 1.24, 0.016, 1.62, 0, 0]
    objects["living.coffee"] = [
        "table",
        7.515,
        y + 0.016,
        0.32,
        0.92,
        0.314,
        0.53,
        90,
        0,
    ]
    objects["living.tableplant"] = [
        "plant",
        7.52,
        y + 0.33,
        0.32,
        0.304,
        0.267,
        0.304,
        0,
        0,
    ]


def _glass(row, mesh_for, surface):
    # Sweep a closed U-shaped section across the table. Each curved end is
    # tangent to both the flat top and the vertical leg down to the rug.
    _, x, y, z, length, height, width, *_ = row
    radius = 0.032

    def arc(side, r):
        for i in range(13):
            t = i * pi / 24
            yield (
                y + height - radius + r * sin(t),
                z + side * (length / 2 - radius + r * cos(t)),
            )

    def profile(r):
        end = length / 2 - radius + r
        return [(y, z - end), *arc(-1, r), *reversed(list(arc(1, r))), (y, z + end)]

    outer, inner = profile(radius), profile(radius - 0.011)
    verts = []

    def quad(a, b, c, d):
        verts.extend((a, b, c, a, c, d))

    for s in (-1, 1):
        face = x + s * width / 2
        for i in range(len(outer) - 1):
            quad(
                (face, *outer[i]),
                (face, *outer[i + 1]),
                (face, *inner[i + 1]),
                (face, *inner[i]),
            )
    contour = outer + inner[::-1]
    for i, a in enumerate(contour):
        b = contour[i - 1]
        quad(
            (x - width / 2, *a),
            (x + width / 2, *a),
            (x + width / 2, *b),
            (x - width / 2, *b),
        )

    glass = surface(0xF4FDF9, 0.028).copy()
    tree = glass.node_tree
    shader = tree.nodes["Principled BSDF"]
    shader.inputs["Transmission Weight"].default_value = 1
    shader.inputs["IOR"].default_value = 1.49
    # In the absence of caustic sampling let the sun transmit to the rug.
    shadow = tree.nodes.new("ShaderNodeLightPath")
    clear = tree.nodes.new("ShaderNodeBsdfTransparent")
    blend = tree.nodes.new("ShaderNodeMixShader")
    tree.links.new(shadow.outputs["Is Shadow Ray"], blend.inputs[0])
    tree.links.new(shader.outputs[0], blend.inputs[1])
    tree.links.new(clear.outputs[0], blend.inputs[2])
    tree.links.new(blend.outputs[0], tree.nodes["Material Output"].inputs["Surface"])
    mesh_for("living.coffee", verts, glass, bevel=0.00065)


def _rug(row, mesh_for, data, surface, matrix):
    from mathutils import Vector

    _, x, y, z, w, h, d, *_ = row
    mat = surface(0xCDBEAB, 0.94).copy()
    tree = mat.node_tree
    noise = tree.nodes.new("ShaderNodeTexNoise")
    noise.inputs["Scale"].default_value = 185
    noise.inputs["Detail"].default_value = 3
    bump = tree.nodes.new("ShaderNodeBump")
    bump.inputs["Distance"].default_value = 0.003
    bump.inputs["Strength"].default_value = 0.55
    tint = tree.nodes.new("ShaderNodeMixRGB")
    tint.inputs[1].default_value = (0.31, 0.26, 0.21, 1)
    tint.inputs[2].default_value = (0.85, 0.77, 0.64, 1)
    tree.links.new(noise.outputs[0], tint.inputs[0])
    tree.links.new(tint.outputs[0], tree.nodes["Principled BSDF"].inputs["Base Color"])
    tree.links.new(noise.outputs[0], bump.inputs["Height"])
    tree.links.new(bump.outputs[0], tree.nodes["Principled BSDF"].inputs["Normal"])
    tr = matrix(x, y + h / 2, z, w, h, d, 0, 0)
    mesh_for(
        "living.rug",
        [tr @ Vector(q) for q in data["primitives"]["box"]],
        mat,
        bevel=0.005,
    )


def _planter(row, mesh_for, surface):
    _, x, y, z, w, h, *_ = row

    # Saucer, woven fibre bands and dark soil within a flared lip.
    def band(lo, hi, r1, r2, tone):
        pts = []
        for j in range(96):
            a, b = tau * j / 96, tau * (j + 1) / 96

            def rim(theta, r, t):
                if lo >= 0.014 and hi < 0.093:
                    r += 0.004 * cos(theta * 24 + 260 * t)
                return (x + r * cos(theta), y + t, z + r * sin(theta))

            l, m = rim(a, r1, lo), rim(b, r1, lo)
            p, q = rim(a, r2, hi), rim(b, r2, hi)
            pts.extend((l, m, p, p, m, q, (x, y + lo, z), m, l, (x, y + hi, z), p, q))
        mesh_for("Basket", pts, surface(tone, 0.77), bevel=0.001)

    band(0, 0.014, 0.10, 0.115, 0x795036)
    for j in range(7):
        radius = 0.07 + 0.003 * j
        band(
            0.014 + j * 0.011,
            0.025 + j * 0.011,
            radius,
            radius + 0.004,
            0x926133 if j % 2 else 0xB27D44,
        )
    band(0.091, 0.097, 0.08, 0.08, 0x291C12)

    # The leaf tips of the outer rosette droop while the inner shoots stand up.
    for j in range(44):
        az = 2.39996 * j
        span = (w / 2) * (0.99 - 0.82 * (j / 43) ** 2)
        rise = (h - 0.097) * (0.03 + 0.97 * j / 43)

        def point(t, u, span=span, rise=rise, j=j, az=az):
            r = span * t**1.5
            lateral = u * 0.017 * sin(pi * t) ** 0.6
            dy = (
                rise * t
                + (0.05 + 0.018 * sin(az)) * sin(pi * t) * (1 - j / 43)
                + 0.006 * abs(u) * sin(pi * t)
            )
            return (
                x + r * cos(az) - lateral * sin(az),
                y + 0.094 + dy,
                z + r * sin(az) + lateral * cos(az),
            )

        verts = []
        for i in range(10):
            for side in (-1, 1):
                a, b, c, d = (
                    point(i / 10, 0),
                    point(i / 10, side),
                    point((i + 1) / 10, side),
                    point((i + 1) / 10, 0),
                )
                if i:
                    verts.extend((a, b, c))
                if i < 9:
                    verts.extend((a, c, d))
        mesh_for(
            "Rosette",
            verts,
            surface(
                (
                    0x293218
                    if j < 8
                    else (0x5A7527, 0x93BB40, 0x65881D, 0xB2CC4E)[j % 4]
                ),
                0.53,
            ),
            "leaf",
        )


def build_coffee(view, data, box, mesh_for, surface, matrix):
    objects = view["objects"]
    _rug(objects["living.rug"], mesh_for, data, surface, matrix)
    _glass(objects["living.coffee"], mesh_for, surface)
    _planter(objects["living.tableplant"], mesh_for, surface)
