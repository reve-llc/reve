"""Editable unit constructions in local coordinates, facing +Z.

Each component has shape, centre, full extents, Y yaw and local Z roll in
degrees, then a relative shade. The enclosing object's transform applies last.
"""

from itertools import pairwise
from math import atan2, cos, degrees, hypot, radians, sin


def parts(kind):
    if kind in {
        "cagefan",
        "lightbulb",
        "basketstand",
        "stepladder",
        "kneebrace",
        "dialpanel",
        "doublecounter",
    }:
        from laundry_fit import construction

        return construction(kind)

    pieces = []

    def add(x, y, z, w, h, d, tone=1, *, shape="box", yaw=0, roll=0):
        pieces.append([shape, x, y, z, w, h, d, yaw, roll, tone])

    def drum(y, diameter, height, tone=1):
        add(0, y, 0, diameter, height, diameter, tone, shape="cylinder")

    def rail(x, a, b, thickness, width, tone):
        # Rotate local X towards -Z so that the slope runs in the YZ plane.
        y, z = a
        dy, dz = b[0] - y, b[1] - z
        add(
            x,
            y + dy / 2,
            z + dz / 2,
            thickness,
            hypot(dy, dz),
            width,
            tone,
            yaw=90,
            roll=degrees(atan2(dz, dy)),
        )

    sides = (-1, 1)
    if kind in ("box", "beam", "panel", "roof", "rug", "glass", "mirror"):
        add(0, 0, 0, 1, 1, 1)
    elif kind == "gable":
        add(0, 0, 0, 1, 1, 1, shape="gable")
    elif kind == "cylinder":
        drum(0, 1, 1)
    elif kind == "hob":
        # Low black glass plate, two pairs of burners and cast-iron supports.
        # The plate is roughly twice as wide as it is deep.
        add(0, -0.405, 0, 1, 0.19, 1, 0.18)
        for x in (-0.26, 0.26):
            for z in (-0.26, 0.16):
                diameter = 0.145 if x * z < 0 else 0.105
                add(x, -0.18, z, diameter, 0.26, 2 * diameter, 2, shape="cylinder")
                add(x, 0, z, diameter, 0.10, 2 * diameter, 0.14, shape="cylinder")
                for s in sides:
                    add(x + s * 0.185, -0.01, z, 0.022, 0.60, 0.04, 0.11)
                    add(x + s * 0.121, 0.39, z, 0.15, 0.22, 0.04, 0.13)
                    add(x + s * 0.185, 0.215, z, 0.018, 0.15, 0.39, 0.1)
                    add(x, 0.215, z + s * 0.18, 0.37, 0.15, 0.031, 0.1)
        for i in range(-2, 3):
            add(i * 0.075, -0.105, 0.42, 0.048, 0.41, 0.09, 3, shape="cylinder")
    elif kind == "oven":
        # Flush black door and recessed viewing pane under a brushed fascia.
        add(0, 0, -0.275, 1, 1, 0.45, 0.12)
        add(0, -0.145, -0.02, 0.80, 0.51, 0.06, 0.34)
        add(0, 0.395, 0.01, 1, 0.21, 0.12, 3.3)
        for s in sides:
            add(s * 0.35, 0.4, 0.173, 0.066, 0.066, 0.21, 1, shape="sphere")
            add(s * 0.345, 0.225, 0.17, 0.038, 0.04, 0.44, 1.6)
        add(0, 0.225, 0.438, 0.83, 0.035, 0.124, 4.5)
    elif kind == "mixer":
        # A stand mixer with a tilting head above a steel bowl.
        add(0, -0.445, 0, 0.76, 0.11, 1, 0.45, shape="cylinder")
        add(0, -0.02, -0.308, 0.40, 0.82, 0.32, 0.58, shape="cylinder")
        add(0, 0.4, 0, 0.46, 0.20, 1, 0.67, shape="sphere")
        add(0, 0.13, 0.13, 0.05, 0.38, 0.05, 0.34, shape="cylinder")
        add(0, -0.21, 0.13, 0.74, 0.43, 0.62, 1.6, shape="sphere")
        add(0, -0.10, 0.13, 0.74, 0.18, 0.62, 1.34, shape="cylinder")
        add(0, 0, 0.13, 0.77, 0.025, 0.65, 2.0, shape="cylinder")
    elif kind == "petal":
        # The centrepiece has long, thin leaves flaring upward from a small foot.
        drum(-0.445, 0.38, 0.11, 0.53)
        drum(-0.354, 0.46, 0.09, 0.7)
        for yaw in range(0, 360, 18):
            a = radians(yaw)
            add(
                0.285 * cos(a),
                0.065,
                -0.285 * sin(a),
                0.89,
                0.043,
                0.135,
                0.38 if yaw % 36 else 0.85,
                yaw=yaw,
                roll=65,
                shape="sphere",
            )
    elif kind == "islandfront":
        # Thin shadow joints separate three banks of handleless fronts.
        add(0, 0, -0.37, 1, 1, 0.26, 0.43)
        for i in (-1, 0, 1):
            for j in (-1, 0, 1):
                add(i / 3, j / 3, 0.13, 0.327, 0.322, 0.74, 1.25)
    elif kind in ("meshchair", "meshstool"):
        seat = 0.16 if kind == "meshstool" else -0.008
        # The bowed rear upright carries both seat and mesh. Each strip
        # follows the inclination of the upper part of that upright.
        path = [(-0.492, -0.46), (seat - 0.10, -0.303), (seat, -0.301), (0.49, -0.44)]
        for s in sides:
            x = s * 0.465
            for a, b in pairwise(path):
                rail(x, a, b, 0.042, 0.049, 0.12)
            rail(x, (-0.495, 0.46), (seat, 0.41), 0.045, 0.048, 0.13)
            add(x, seat - 0.012, 0.055, 0.062, 0.04, 0.75, 0.18)
            if kind == "meshstool":
                add(x, -0.275, 0.02, 0.045, 0.026, 0.852, 0.18)
        if kind == "meshstool":
            for z in (-0.405, 0.436):
                add(0, -0.275, z, 0.93, 0.026, 0.043, 0.16)
        for z in (-0.30, 0.41):
            add(0, seat - 0.012, z, 0.93, 0.042, 0.043, 0.15)
        add(0, seat + 0.009, 0.055, 0.90, 0.022, 0.72, 0.36)
        for j in range(60):
            rail(
                (j - 29.5) * 0.015,
                (seat + 0.03, -0.31),
                (0.49, -0.44),
                0.012,
                0.015,
                0.57 if j % 2 else 0.47,
            )
        add(0, 0.435, -0.449, 0.976, 0.021, 0.048, 0.1)
        add(0, seat + 0.035, -0.316, 0.94, 0.02, 0.035, 0.13)
    elif kind in ("chair", "stool"):
        # Dining seats have a bowed rear tube continuing down to the floor.
        # The island stools have a higher sling and front and side foot rails.
        stool = kind == "stool"
        seat = 0.17 if stool else 0
        foot = -0.27
        for s in sides:
            x = s * 0.46
            path = [
                (-0.49, -0.46),
                (seat - 0.02, -0.32),
                (seat + 0.1, -0.32),
                (0.484, -0.45),
            ]
            for a, b in pairwise(path):
                rail(x, a, b, 0.060, 0.068, 0.48)
            add(x, (seat - 0.5) / 2, 0.425, 0.055, seat + 0.5, 0.055, 0.48)
            add(x, seat - 0.015, 0.065, 0.08, 0.042, 0.84, 0.52)
            if stool:
                add(x, foot, 0.02, 0.06, 0.038, 0.84, 0.5)
        if stool:
            for z in (-0.4, 0.425):
                add(0, foot, z, 0.92, 0.038, 0.06, 0.5)
        for z in (-0.32, 0.45):
            add(0, seat - 0.015, z, 0.94, 0.04, 0.06, 0.54)
        add(0, seat + 0.006, 0.065, 0.86, 0.025, 0.8, 0.86)
        rail(0, (seat + 0.05, -0.31), (0.49, -0.44), 0.024, 0.9, 1.12)
        add(0, 0.41, -0.45, 0.98, 0.024, 0.05, 0.46)
    elif kind == "table":
        add(0, 0.47, 0, 1, 0.06, 1)
        for s in sides:
            add(0, 0.395, 0.455 * s, 0.88, 0.09, 0.035, 0.91)
            add(0.44 * s, 0.395, 0, 0.04, 0.09, 0.91, 0.91)
            for t in sides:
                add(0.44 * s, -0.03, 0.455 * t, 0.095, 0.94, 0.062)
    elif kind in ("sofa", "bed"):
        for s in sides:
            for t in sides:
                add(0.43 * s, -0.43, 0.4 * t, 0.05, 0.14, 0.08, 0.42)
        if kind == "sofa":
            add(0, -0.28, 0, 1, 0.3, 1, 0.91)
            add(0, 0.14, -0.415, 0.99, 0.55, 0.17, 0.9)
            for s in sides:
                add(s * 0.45, 0.035, -0.03, 0.1, 0.36, 0.87, 0.95)
            for i in (-1, 0, 1):
                add(i * 0.267, -0.016, 0.075, 0.263, 0.24, 0.84, 1.05, shape="cushion")
                rail(i * 0.267, (0.064, -0.21), (0.473, -0.302), 0.21, 0.257, 1.11)
        else:
            add(0, -0.29, 0, 1, 0.28, 1, 0.96)
            add(0, 0.056, -0.465, 1, 0.888, 0.07, 0.91)
            add(0, -0.03, 0.02, 0.961, 0.26, 0.896)
            add(0, 0.085, 0.132, 0.974, 0.066, 0.673, 1.09)
    elif kind == "pillow":
        add(0, 0, 0, 1, 1, 1, shape="cushion")
    elif kind == "lamp":
        drum(-0.48, 0.7, 0.04, 0.58)
        drum(-0.1, 0.062, 0.76, 0.59)
        for i in range(6):
            drum(0.17 + 0.06 * i, 1 - 0.045 * i, 0.06, 1.27)
        add(0, 0.155, 0, 0.38, 0.17, 0.38, 1.4, shape="sphere")
    elif kind == "fan":
        drum(0.445, 0.115, 0.11)
        drum(0.112, 0.018, 0.56, 0.9)
        drum(-0.216, 0.152, 0.177)
        drum(-0.317, 0.124, 0.044, 0.71)
        add(0, -0.408, 0, 0.114, 0.184, 0.114, 1.09, shape="sphere")
        for yaw in (18, 138, 258):
            a = radians(yaw)
            add(
                0.265 * cos(a), -0.156, -0.265 * sin(a), 0.46, 0.035, 0.1, 1.06, yaw=yaw
            )
    elif kind == "tree":
        # Outdoor foliage grows from the ground. A scaled flowerpot would
        # obscure the entire boundary wall in the entrance view.
        drum(-0.165, 0.075, 0.67, 0.52)
        for i in range(13):
            angle = radians(i * 137.5)
            ring = i % 3
            radius = 0.29 - 0.102 * ring
            add(
                radius * cos(angle),
                0.11 + 0.107 * ring,
                -radius * sin(angle),
                0.4,
                0.35,
                0.34,
                0.72 + 0.075 * (i % 5),
                shape="sphere",
                yaw=i * 137.5,
            )
    elif kind == "plant":
        drum(-0.35, 0.43, 0.3, 0.83)
        drum(-0.206, 0.47, 0.058, 0.96)
        drum(-0.17, 0.407, 0.018, 0.36)
        drum(0.051, 0.043, 0.47, 0.65)
        for i in range(12):
            yaw = i * 137.5
            a = radians(yaw)
            radius = 0.205 - 0.049 * (i % 3)
            add(
                radius * cos(a),
                0.007 + 0.106 * (i % 3),
                -radius * sin(a),
                0.2,
                0.45,
                0.14,
                0.71 + 0.12 * (i % 5),
                shape="sphere",
                yaw=yaw,
                roll=-58 + 15 * (i % 3),
            )
    elif kind in ("frame", "window"):
        for s in sides:
            add(0, s * 0.468, 0, 1, 0.064, 1)
            add(s * 0.47, 0, 0, 0.06, 0.872, 1)
        if kind == "window":
            add(0, 0, 0, 0.038, 0.87, 0.64, 0.91)
    elif kind == "shelf":
        for s in sides:
            for t in sides:
                add(s * 0.49, 0, t * 0.465, 0.02, 1, 0.07, 0.56)
            add(s / 6, 0, 0.465, 0.016, 1, 0.07, 0.56)
        for i in range(5):
            add(0, 0.49 - i * 0.242, 0, 1, 0.02, 1, 0.8)
    elif kind == "basin":
        add(0, 0, 0, 1, 1, 1, shape="bowl")
        drum(-0.30, 0.115, 0.02, 0.37)
    elif kind == "blind":
        add(0, 0, -0.1, 1, 1, 0.8)
        for j in range(8):
            add(0, (j + 0.25) / 8 - 0.5, 0.4, 1, 0.0625, 0.2, 1.65)
    elif kind == "guitar":
        add(0, -0.17, 0, 1, 0.66, 1, shape="cushion")
        add(0, 0.23, 0, 0.78, 0.54, 0.98, shape="cushion")
        add(0, 0.1, 0.47, 0.26, 0.19, 0.06, 0.12, shape="sphere")
        add(0, -0.22, 0.475, 0.44, 0.07, 0.05, 0.27)
    elif kind == "toilet":
        add(0, -0.085, -0.229, 0.898, 0.83, 0.542)
        add(0, -0.044, 0.038, 1, 0.9, 0.91, shape="sphere")
        add(0, 0.344, 0, 0.92, 0.063, 0.93, 0.76)
        add(0, 0.421, 0, 1, 0.158, 1, 1.08, shape="sphere")
    elif kind == "tap":
        add(0, -0.445, -0.36, 1, 0.11, 0.28, 0.84, shape="cylinder")
        add(0, -0.112, -0.36, 0.6, 0.66, 0.14, shape="cylinder")
        path = [
            (0.216 + 0.25 * sin(radians(i)), 0.023 - 0.383 * cos(radians(i)))
            for i in range(0, 181, 30)
        ]
        for a, b in pairwise(path):
            rail(0, a, b, 0.063, 0.39, 1)
        add(0, 0.148, 0.406, 0.47, 0.153, 0.163, 0.91, shape="cylinder")
    elif kind == "curtain":
        for i in range(10):
            add(
                -0.441 + i * 0.098,
                0,
                0.119 * (-1) ** i,
                0.118,
                1,
                0.762,
                1 - 0.085 * (i % 2),
                shape="cylinder",
            )
    elif kind == "drawers":
        add(0, 0, -0.039, 1, 1, 0.922, 0.72)
        for i in (-1, 0, 1):
            add(0, i * 0.333, 0.448, 0.99, 0.319, 0.066)
            add(0, i * 0.333 + 0.068, 0.49, 0.21, 0.018, 0.02, 0.53)
    elif kind == "ladder":
        for s in sides:
            add(0.442 * s, 0, 0, 0.116, 1, 1, 0.86)
        for i in range(6):
            add(0, 0.46 - i * 0.16, 0, 0.79, 0.039, 0.91)
    elif kind == "washer":
        add(0, -0.054, 0, 1, 0.892, 1)
        add(0, 0.406, 0.091, 0.936, 0.028, 0.793, 0.93)
        add(0, 0.446, -0.403, 0.985, 0.108, 0.194, 0.76)
        for i in (-1, 0, 1):
            add(0.309 * i, 0.449, -0.308, 0.1, 0.061, 0.063, 0.38, shape="sphere")
    elif kind == "tv":
        add(0, 0, -0.102, 1, 1, 0.796, 0.48)
        add(0, 0, 0.398, 0.976, 0.957, 0.204, 0.99)
    elif kind == "door":
        add(0, 0, 0, 1, 1, 0.76, 0.81)
        for i in range(5):
            split = 0.131 * (-1) ** i
            for s in sides:
                add(
                    (split + s * 0.41) / 2,
                    i * 0.19 - 0.38,
                    0,
                    0.4 - s * split,
                    0.119,
                    1,
                    1.06,
                )
    else:
        raise ValueError(f"Unknown construction {kind!r}")
    return pieces
