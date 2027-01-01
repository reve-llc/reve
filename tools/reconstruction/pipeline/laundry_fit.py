"""Photo 05 assembly. Y-up metres in the independent Laundry coordinate frame."""

from math import atan2, cos, degrees, hypot, pi, sin


def placements(objects):
    def put(key, kind, x, base, z, width, height, depth, yaw=0, roll=0):
        objects["laundry." + key] = [kind, x, base, z, width, height, depth, yaw, roll]

    # Front corner of the jamb meets the image edge at the left of the floor.
    put("jamb", "beam", 19.566, 0, 0.761, 0.1, 2.28, 0.085)
    # View 05 has a suspended, caged fan under joist 3 and a lamp under joist 4.
    put("fan", "cagefan", 19.441, 2.0094, -0.645, 0.50, 0.436, 0.5)
    put("bulb", "lightbulb", 20.031, 2.309, -0.66, 0.104, 0.136, 0.104)
    # The left and back shelves stop either side of the stepladder.
    put("leftupper", "panel", 18.14, 1.739, -0.350, 2.01, 0.036, 0.28, 90)
    put("leftlower", "panel", 18.14, 1.316, -0.31, 1.93, 0.037, 0.28, 90)
    put("rearupper", "panel", 19.191, 1.709, -1.66, 1.45, 0.036, 0.28)
    put("rearlower", "panel", 19.225, 1.318, -1.66, 1.47, 0.037, 0.28)
    for i, (x, z, board, yaw, base) in enumerate(
        [
            (18.135, -0.233, "leftupper", 90, 1.396),
            (18.135, -0.420, "leftlower", 90, 1.054),
            (18.11, -1.136, "leftlower", 90, 1.054),
            (18.684, -1.665, "rearupper", 0, 1.396),
            (19.698, -1.675, "rearupper", 0, 1.396),
            (18.558, -1.665, "rearlower", 0, 1.05),
            (19.875, -1.69, "rearlower", 0, 1.05),
        ],
        1,
    ):
        put(
            f"bracket{i}",
            "kneebrace",
            x,
            base,
            z,
            0.055,
            objects["laundry." + board][2] - base,
            2 * (x - 18 if yaw else z + 1.8),
            yaw,
        )
    put("rack", "basketstand", 18.177, 0, -0.797, 0.537, 0.683, 0.264, 90)
    put("ladder", "stepladder", 18.307, 0, -1.501, 0.409, 1.819, 0.159, -26)
    # The washer was fitted to the three visible vertices of its footprint.
    wx, wz = 19.443, -1.275
    put("washer", "box", wx, 0, wz, 0.622, 0.855, 0.632)
    put("lid", "panel", wx, 0.855, wz, 0.625, 0.036, 0.642)
    put("controls", "dialpanel", wx, 0.891, wz - 0.241, 0.615, 0.145, 0.15)
    for i, x in enumerate([19.331, 19.467, 19.609], 1):
        put(f"dial{i}", "cylinder", x, 0.951, wz - 0.158, 0.068, 0.046, 0.065, 90, 63)
    put("fitting", "cylinder", 18.969, 0, -1.573, 0.132, 1.028, 0.134)
    # Counter and support meet the back wall, clear of the water supply post.
    put("sink", "doublecounter", 21.073, 0.81, -1.53, 1.854, 0.036, 0.54)
    put("support", "panel", 20.185, 0, -1.53, 0.078, 0.81, 0.54)
    put("baseboard", "panel", 21.112, 0, -1.785, 1.776, 0.105, 0.03)
    put("faucet", "tap", 20.603, 0.846, -1.648, 0.07, 0.309, 0.237)
    for j, x in enumerate([20.417, 20.839], 1):
        put(f"basin{j}", "basin", x, 0.66, -1.488, 0.384, 0.188, 0.388)
    for j, x in enumerate([20.5, 20.753], 1):
        put(f"drain{j}", "cylinder", x, 0.556, -1.431, 0.056, 0.104, 0.056)
    put("trap", "cylinder", 20.729, 0.508, -1.431, 0.052, 0.078, 0.05)
    put("pipe", "beam", 20.6265, 0.55, -1.431, 0.253, 0.037, 0.04)


def construction(kind):
    pieces = []

    def add(x, y, z, w, h, d, tone=1, shape="box", yaw=0, roll=0):
        pieces.append([shape, x, y, z, w, h, d, yaw, roll, tone])

    def rod(a, b, r, tone):
        dx, dy, dz = [q - p for p, q in zip(a, b, strict=True)]
        add(
            *[(p + q) / 2 for p, q in zip(a, b, strict=True)],
            2 * r,
            hypot(dx, dy, dz),
            2 * r,
            tone,
            "cylinder",
            degrees(atan2(dz, -dx)),
            degrees(atan2(hypot(dx, dz), dy)),
        )

    if kind == "lightbulb":
        add(0, 0.409, 0, 1, 0.182, 1, 0.88, "cylinder")
        add(0, 0.189, 0, 0.47, 0.29, 0.47, 0.91, "cylinder")
        add(0, -0.024, 0, 0.302, 0.253, 0.302, 0.95, "cylinder")
        add(0, -0.279, 0, 0.515, 0.442, 0.515, 1.7, "sphere")
    elif kind == "cagefan":
        # Annular fan guard with spokes, three blades, motor and the joist bracket.
        add(0, 0.41, 0, 0.22, 0.18, 0.137, 1.33, "cylinder")
        add(0, 0.269, 0, 0.092, 0.232, 0.092, 0.92, "cylinder")
        add(0, 0.069, 0, 0.24, 0.294, 0.24, 0.66, "cylinder")
        add(0, -0.17, 0, 0.22, 0.229, 0.22, 0.52, "cylinder", 79, 160)

        def point(u, v, n):
            return (
                0.982 * u - 0.179 * v - 0.066 * n,
                -0.188 + 0.397 * v - 1.075 * n,
                0.19 * u + 0.921 * v + 0.34 * n,
            )

        def rim(i, r, n):
            return point(r * cos(i * pi / 16), r * sin(i * pi / 16), n)

        for i in range(32):
            for r, n in [(0.486, 0), (0.456, 0.06), (0.456, -0.06), (0.29, 0.091)]:
                rod(rim(i, r, n), rim(i + 1, r, n), 0.005, 0.39)
            for side in (-1, 1):
                rod(rim(i, 0.088, side * 0.1), rim(i, 0.456, side * 0.06), 0.003, 0.42)
                rod(rim(i, 0.456, side * 0.06), rim(i, 0.486, 0), 0.004, 0.43)
        for i in range(3):
            rod(point(0, 0, 0), rim(32 * i / 3, 0.365, 0), 0.062, 0.48)
        add(0, -0.282, 0.036, 0.18, 0.071, 0.18, 0.25, "cylinder", 79, 160)
    elif kind == "basketstand":
        for x in (-0.469, 0.469):
            for z in (-0.42, 0.42):
                add(x, 0, z, 0.042, 1, 0.102, 1.25)
        for i in range(3):
            y = -0.341 + i * 0.325
            add(0, y, 0, 0.96, 0.293, 0.926, 1.21, "cushion")
            add(0, y + 0.143, 0, 0.993, 0.041, 0.988, 1.53, "cushion")
            add(0, y + 0.165, 0, 0.891, 0.013, 0.867, 0.74, "cushion")
    elif kind == "stepladder":
        for side in (-1, 1):
            add(side * 0.438, -0.016, 0, 0.107, 0.968, 0.61, 2.19)
            add(side * 0.427, -0.482, 0, 0.134, 0.036, 0.81, 0.39)
        for j in range(6):
            add(0, -0.386 + j * 0.155, 0, 0.79, 0.031, 0.79, 2.38)
        add(0.245, -0.145, -0.421, 0.294, 0.69, 0.081, 0.36)
        add(0, 0.476, 0, 1, 0.048, 1, 0.74)
    elif kind == "kneebrace":
        add(0, 0, 0, 1, 1, 1, 1, "gable", -90, -90)
    elif kind == "dialpanel":
        add(0, -0.22, 0, 1, 0.56, 1, 1)
        add(0, 0.10, -0.145, 0.97, 0.792, 0.63, 0.68, "cushion")
        add(0, 0.015, 0.266, 0.206, 0.802, 0.92, 0.59, "box", 90, -24)
    elif kind == "doublecounter":
        # Full-width back and front rails with a stone web between bowls.
        for a, b in [(-1.8, -1.656), (-1.32, -1.26)]:
            add(0, 0, ((a + b) / 2 + 1.53) / 0.54, 1, 1, (b - a) / 0.54)
        for a, b in [(20.146, 20.249), (20.585, 20.671), (21.007, 22)]:
            add(
                ((a + b) / 2 - 21.073) / 1.854,
                0,
                0.042 / 0.54,
                (b - a) / 1.854,
                1,
                0.336 / 0.54,
            )
    else:
        raise ValueError(kind)
    return pieces
