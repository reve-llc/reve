"""Shared proposals for the sectional, with cushions attached to their seats."""


def sofa_candidates(objects, cameras):
    _, x, floor, z, length, height, depth, *_ = objects["living.sofa"]
    # The coffee table's long axis runs along Z. Leave a gap to the chaise.
    table = objects["living.coffee"]
    limit = table[3] - table[4] / 2 - 0.025
    # The two end caps cover the built-in sofa arms. The near arm wraps
    # onto the chaise by 34 cm, as seen from the doorway in photo 10.
    for extension, shift, reach, drop in [
        (0.60, -0.025, 1.18, 0.08),
        (0.66, -0.025, 1.22, 0.10),
        (0.69, -0.04, 1.24, 0.11),
        (0.73, -0.06, 1.22, 0.11),
    ]:
        centre = x + shift
        front = centre - depth / 2
        north = z - length / 2 - 0.08
        south = z + length / 2 + extension
        seat = floor + 0.604 * (height - drop)  # seat cushion top in construction.py
        chaise_depth = min(1.07, limit - north)
        if chaise_depth < 0.86 or height - drop < 0.72:
            continue
        arm = (south - north) * 0.1
        yield {
            "living.sofa": [
                "sofa",
                centre,
                floor,
                (south + north) / 2,
                south - north,
                height - drop,
                depth,
                -90,
                0,
            ],
            "living.chaise": [
                "box",
                front - reach / 2,
                floor,
                north + chaise_depth / 2,
                reach,
                seat - floor,
                chaise_depth,
                0,
                0,
            ],
            "living.arm": [
                "box",
                centre - 0.17,
                floor,
                north + arm / 2 - 0.015,
                depth + 0.34,
                0.72,
                arm + 0.03,
                0,
                0,
            ],
            "living.southarm": [
                "box",
                centre,
                floor + 0.31,
                south - arm / 2 + 0.015,
                depth,
                0.39,
                arm + 0.03,
                0,
                0,
            ],
            "living.northcream": [
                "pillow",
                front - 0.22,
                seat,
                north + 0.76,
                0.44,
                0.39,
                0.2,
                0,
                0,
            ],
            "living.northprint": [
                "pillow",
                front + 0.13,
                seat,
                north + 0.87,
                0.47,
                0.39,
                0.2,
                -65,
                0,
            ],
            "living.pillow1": [
                "pillow",
                centre - 0.13,
                seat,
                z + 0.31,
                0.47,
                0.41,
                0.19,
                -100,
                0,
            ],
            "living.pillow2": [
                "pillow",
                centre - 0.15,
                seat,
                z + 0.79,
                0.44,
                0.45,
                0.17,
                -108,
                0,
            ],
        }
