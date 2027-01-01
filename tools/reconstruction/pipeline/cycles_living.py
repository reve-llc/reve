"""Furniture fitted on copies of the fixed Living view."""

from cycles_coffee import build_coffee, fit_coffee
from cycles_console import build_console, fit_console
from cycles_lounge import build_lounge, fit_lounge
from cycles_media import build_media, fit_media
from cycles_sofa import build_sofa, fit_sofa

ASSEMBLIES = (
    (
        fit_sofa,
        build_sofa,
        (
            "living.sofa",
            "living.arm",
            "living.chaise",
            "living.pillow1",
            "living.pillow2",
        ),
    ),
    (fit_lounge, build_lounge, ("living.chair",)),
    (fit_coffee, build_coffee, ("living.coffee", "living.tableplant", "living.rug")),
    (fit_media, build_media, ("living.tv", "living.media", "living.mediaplant")),
    (
        fit_console,
        build_console,
        (
            "entry.console",
            "entry.mirror",
            "entry.consolelamp",
            "view10.photo",
            "view10.vase",
        ),
    ),
)


def fit_living(objects):
    for fit, _, _ in ASSEMBLIES:
        fit(objects)
    # Visible contact points projected onto the west roof, entrance return and slab.
    objects["living.fan"][1:7] = [8.544, 2.86, 0.981, 1.72, 0.954, 1.72]
    objects["view10.drape"][3] = -1.53
    objects["view10.curtain"][3] = 1.918
    objects["living.light"][1:7] = [10.372, 2.21, -0.25, 0.132, 0.209, 0.132]
    objects["view10.switch"][1:4] = [10.423, 1.04, -0.136]
    objects["view10.outlet"][1:4] = [10.423, 0.49, -0.142]
    objects["living.chest"][1:8] = [10.216, 0.11, -1.36, 0.724, 0.888, 0.414, -90]
    objects["view10.chestplant"][1:4] = [10.18, 0.998, -1.076]
    objects["living.orchidstand"][1:7] = [10.179, 0.11, -0.596, 0.425, 0.386, 0.425]
    objects["living.orchid"][1:7] = [10.179, 0.496, -0.596, 0.595, 0.515, 0.322]


def botanical(view, data, box, mesh_for, surface, matrix):
    """The orchid and three drawers sit just inside the side doorway."""
    import math

    from mathutils import Vector

    rows = view["objects"]

    def ellipsoid(p, w, h, d, c, a=0, shape="sphere"):
        m = matrix(*p, w, h, d, 0, a)
        mesh_for(
            "Orchid",
            [m @ Vector(v) for v in data["primitives"][shape]],
            surface(c),
            shape,
        )

    _, x, y, z, w, h, d, *_ = rows["living.chest"]
    for side in (-1, 1):
        for end in (-1, 1):
            box(
                "Drawer leg",
                x + side * (d - 0.02) / 2,
                y + h / 2,
                z + end * (w - 0.02) / 2,
                0.018,
                h,
                0.018,
                0x242428,
            )
    for j in range(3):
        wy = y + h - 0.045 - j * 0.196
        box(
            "Drawer",
            x,
            wy - 0.095,
            z,
            d,
            0.186,
            w - 0.033,
            0xB8A69A if j < 2 else 0x47302B,
        )
        box("Pull", x - d / 2 - 0.007, wy - 0.06, z, 0.014, 0.016, 0.126, 0x2C2525)
    box("Chest top", x, y + h - 0.02, z, d, 0.04, w, 0x684B3B)
    _, x, y, z, w, h, d, *_ = rows["living.orchidstand"]
    ellipsoid((x, y + h - 0.018, z), w, 0.036, d, 0x9E6D4A, shape="cylinder")
    ellipsoid((x, y + h / 2, z), 0.054, h - 0.04, 0.054, 0x7E4F32, shape="cylinder")
    ellipsoid((x, y + 0.019, z), 0.25, 0.038, 0.25, 0x956745, shape="cylinder")
    _, x, y, z, w, h, d, *_ = rows["living.orchid"]
    ellipsoid((x, y + 0.073, z), 0.157, 0.146, 0.157, 0x585355, shape="cylinder")
    for sign in (-1, 1):
        for j in range(3):
            ellipsoid(
                (x + 0.038 * sign, y + 0.154, z - 0.025 * j),
                0.052,
                0.183,
                0.04,
                0x36401C,
                sign * (35 + j * 13),
            )
        last = Vector((x, y + 0.127, z))
        for j in range(1, 25):
            t = j / 24
            q = Vector(
                (
                    x + sign * 0.188 * t * t,
                    y + 0.13 + 0.384 * math.sin(2.35 * t),
                    z - sign * 0.252 * t * t,
                )
            )
            diff = q - last
            rot = diff.to_track_quat("Y", "Z").to_matrix()
            mesh_for(
                "Stem",
                [
                    (last + q) / 2
                    + rot @ Vector((i * 0.006, k * diff.length, l * 0.006))
                    for i, k, l in data["primitives"]["cylinder"]
                ],
                surface(0x37311C),
                "cylinder",
            )
            if j >= 12 and j % 2 == 0:
                for n in range(5):
                    a = math.tau * n / 5
                    ellipsoid(
                        q + Vector((0.022 * math.sin(a), 0.024 * math.cos(a), -0.012)),
                        0.024,
                        0.042,
                        0.012,
                        0xC57E97 if n % 2 else 0x8F3C60,
                        -math.degrees(a),
                    )
                ellipsoid(q + Vector((0, 0, -0.028)), 0.019, 0.019, 0.019, 0x611A2E)
            last = q
