"""Living sectional, in the fixed 10 camera. The return is nearest the lens."""

import itertools
from math import copysign, cos, pi, sin


def fit_sofa(objects):
    """Metre estimates from the rear foot, two arm tops and cushion corners."""
    # Y is the bottom of each piece. The long axis of the sofa runs along Z.
    floor = objects["main.floor"][2] + objects["main.floor"][5]
    objects["living.sofa"] = ["sofa", 8.73, floor, -0.115, 2.53, 0.77, 0.70, -90, 0]
    objects["living.chaise"] = [
        "pillow",
        7.77,
        floor,
        -0.8025,
        0.735,
        0.35,
        1.22,
        -90,
        0,
    ]
    objects["living.arm"] = ["pillow", 8.43, floor, -1.275, 0.21, 0.62, 1.30, -90, 0]
    objects["living.pillow1"] = [
        "pillow",
        8.60,
        floor + 0.36,
        0.29,
        0.388,
        0.36,
        0.162,
        -112,
        0,
    ]
    objects["living.pillow2"] = [
        "pillow",
        8.676,
        floor + 0.36,
        0.59,
        0.434,
        0.441,
        0.17,
        -104,
        0,
    ]


def _linen(surface, color, contrast=0.56):
    mat = surface(color, 0.89).copy()
    nodes = mat.node_tree.nodes
    link = mat.node_tree.links.new
    shader = nodes.get("Principled BSDF")
    coord = nodes.new("ShaderNodeTexCoord")
    fleck = nodes.new("ShaderNodeTexNoise")
    fleck.inputs["Scale"].default_value = 114
    fleck.inputs["Detail"].default_value = 3
    link(coord.outputs["Object"], fleck.inputs["Vector"])
    tint = nodes.new("ShaderNodeMixRGB")
    base = shader.inputs["Base Color"].default_value
    for i, sign in ((1, -1), (2, 1)):
        tint.inputs[i].default_value = tuple(
            c * (1 + sign * contrast) for c in base[:3]
        ) + (1,)
    link(fleck.outputs[0], tint.inputs[0])
    link(tint.outputs[0], shader.inputs["Base Color"])
    bump = nodes.new("ShaderNodeBump")
    bump.inputs["Strength"].default_value = 0.57
    bump.inputs["Distance"].default_value = 0.0022
    link(fleck.outputs[0], bump.inputs["Height"])
    link(bump.outputs[0], shader.inputs["Normal"])
    shader.inputs["Specular IOR Level"].default_value = 0.23
    return mat


def build_sofa(view, data, box, mesh_for, surface, matrix):
    """Construct soft goods independently of the diagnostic box envelopes."""
    from mathutils import Matrix, Vector

    rows = view["objects"]
    _, cx, floor, cz, length, high, depth, *_ = rows["living.sofa"]
    _, hx, _, hz, span, seat, run, *_ = rows["living.chaise"]
    _, ax, _, az, thick, arm, reach, *_ = rows["living.arm"]
    back, front, far = cx + depth / 2, cx - depth / 2, cz + length / 2
    end, split = hx - run / 2, hz + span / 2
    charcoal = _linen(surface, 0x41393E, 0.97)
    weave = _linen(surface, 0x423C40, 0.98)
    lounge = _linen(surface, 0x53494B, 0.98)
    cream = _linen(surface, 0xE4D9C7)
    print_colors = [
        cream,
        _linen(surface, 0xB29578),
        _linen(surface, 0x17181C),
        _linen(surface, 0x787579),
    ]

    def soft(
        name,
        x,
        y,
        z,
        w,
        h,
        d,
        cloth,
        exponent=0.32,
        yaw=0,
        lean=0,
        tilt=0,
        pattern=False,
    ):
        # Superellipsoid corners roll continuously around each upholstered edge.
        tr = matrix(x, y, z, 1, 1, 1, yaw, lean) @ Matrix.Rotation(tilt, 4, "X")

        def power(a):
            return 0 if abs(a) < 1e-12 else copysign(abs(a) ** exponent, a)

        def point(i, j):
            lat, lon = pi * (j / steps - 0.5), pi * i / steps
            if pattern:
                # Cluster vertices on the printed face for clean triangular joins.
                lat = copysign(abs(lat * 2 / pi) ** 2.2 * pi / 2, lat)
                mid = round(lon / (pi / 2)) * pi / 2
                lon = mid + copysign(
                    abs((lon - mid) * 4 / pi) ** 2.2 * pi / 4, lon - mid
                )
            u = power(cos(lat) * cos(lon))
            v = power(sin(lat))
            q = power(cos(lat) * sin(lon))
            if pattern:
                # The corners of a sewn throw project beyond its fill.
                v *= 0.91 + 0.17 * abs(u) ** 3
                u *= 0.91 + 0.14 * abs(v) ** 3
            if exponent > 0.3:
                u += 0.014 * sin(q * 11 + v * 4) * (1 - v * v)
                v += 0.017 * sin(q * 6 - u * 4) * (1 - u * u)
            return tr @ Vector((u * w / 2, v * h / 2, q * d / 2))

        steps = 48 if pattern else 24
        ring = [[point(i, j) for i in range(steps * 2 + 1)] for j in range(steps + 1)]
        vertices = []
        for low, top in itertools.pairwise(ring):
            for i in range(steps * 2):
                a, b, c, e = low[i], low[i + 1], top[i + 1], top[i]
                vertices.extend((a, b, c, a, c, e))
        ob = mesh_for(name, vertices, cloth, "cloth")
        if pattern:
            # Staggered triangular patches follow the tilted cushion in local space.
            for mat in print_colors[1:]:
                ob.data.materials.append(mat)
            inv = tr.inverted()
            for face in ob.data.polygons:
                p = inv @ face.center
                a, b = (0.5 + p.x / w) * 4, (0.5 + p.y / h) * 4
                diagonal = a % 1 if (int(a) + int(b)) % 2 else 1 - a % 1
                face.material_index = (int(a) * 3 + int(b) + 2 * (b % 1 < diagonal)) % 4

    # Inset feet on both halves meet the slab and clear the rug.
    foot = 0.039
    for x in (front + 0.075, back - 0.075):
        for z in (cz - length / 2 + 0.075, far - 0.075):
            box("Sofa foot", x, floor + foot / 2, z, 0.07, foot, 0.075, 0x201A16)
    for z in (hz - span / 2 + 0.09, split - 0.09):
        box("Chaise foot", end + 0.14, floor + foot / 2, z, 0.085, foot, 0.07, 0x201A16)
    base = 0.161
    soft(
        "Sofa base",
        cx,
        floor + (base + foot) / 2,
        cz,
        depth,
        base - foot,
        length,
        charcoal,
        0.115,
    )
    soft(
        "Back rail",
        back - 0.078,
        floor + 0.38,
        cz,
        0.156,
        0.47,
        length - 0.16,
        charcoal,
        0.17,
    )
    soft(
        "Near arm",
        ax,
        floor + (arm + foot) / 2,
        az,
        reach,
        arm - foot,
        thick,
        charcoal,
        0.11,
    )
    soft("Far arm", cx, floor + 0.37, far - 0.083, depth, 0.38, 0.166, weave, 0.23)
    soft(
        "Chaise base",
        hx,
        floor + (base + foot) / 2,
        hz,
        run,
        base - foot,
        span,
        charcoal,
        0.41,
    )
    # The continuous seat runs over both the return and the corner of the frame.
    lip = back - 0.13
    soft(
        "Chaise seat",
        (lip + end) / 2,
        floor + (seat + base) / 2,
        hz,
        lip - end,
        seat - base,
        span,
        lounge,
        0.49,
    )
    step = (far - 0.153 - split) / 2
    for j in range(2):
        z = split + (j + 0.5) * step
        soft(
            "Seat cushion",
            cx - 0.075,
            floor + (seat + base) / 2,
            z,
            depth - 0.12,
            seat - base,
            step - 0.002,
            weave,
            0.29,
        )
    # The back cushions overhang the rail slightly and rest against one another.
    step = (far - 0.14 - az - thick / 2) / 3
    for j in range(3):
        z = az + thick / 2 + (j + 0.5) * step + (0.06 if j == 0 else 0)
        soft(
            "Loose back",
            back - 0.189,
            floor + (high + seat) / 2 - (0.035 if j == 0 else 0),
            z,
            0.214,
            high - seat + 0.015,
            step - 0.10 if j == 0 else step + 0.008,
            weave,
            0.43,
            lean=-0.21,
            tilt=0.052 * (-1) ** j,
        )
    soft(
        "Arm bolster",
        8.24,
        floor + 0.49,
        -1.045,
        1.08,
        0.334,
        0.184,
        weave,
        0.42,
        yaw=-2,
        lean=0.09,
        tilt=-0.29,
    )
    for j in (1, 2):
        _, x, y, z, w, h, d, yaw, *_ = rows[f"living.pillow{j}"]
        soft(
            "Throw",
            x,
            y + h / 2,
            z,
            w,
            h,
            d,
            cream,
            0.39,
            yaw,
            0.195 * j,
            -0.19,
            j == 1,
        )
    soft(
        "Throw",
        8.619,
        floor + 0.535,
        -0.721,
        0.286,
        0.33,
        0.146,
        cream,
        0.46,
        -133,
        -0.71,
        -0.27,
        True,
    )
