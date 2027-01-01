"""Joint coordinates from the two en suite views, in the surveyed frame."""

from math import cos, radians, sin


def fixtures(o):
    objects = o.copy()

    def place(key, x, y, z, w, h, d, yaw=None, roll=0):
        k = "suite." + key
        row = objects[k]
        objects[k] = [row[0], x, y, z, w, h, d, row[7] if yaw is None else yaw, roll]

    # The countertop corners come from both views. The far edge touches the back
    # wall and the near edge leaves room for the basket under the window.
    rear, near, top, front, wall = -7.07, -9.08, 0.92, 12.20, 12.86
    floor = 0.39
    base = floor + 0.033
    z = (rear + near) / 2
    place(
        "counter",
        (wall + front) / 2,
        top - 0.035,
        z - 0.0375,
        rear - near + 0.075,
        0.035,
        wall - front,
    )
    place("vanity", 12.69, floor, z, rear - near - 0.06, top - 0.035 - floor, 0.34)
    place("bottomShelf", 12.37, floor, z, rear - near - 0.06, 0.033, 0.3)
    for name, pos in (
        ("nearPanel", near + 0.045),
        ("farPanel", rear - 0.045),
        ("middlePanel", -7.936),
    ):
        place(name, 12.37, base, pos, 0.03, top - 0.035 - base, 0.30)
    place("binNear", 12.374, base, -8.747, 0.46, 0.404, 0.26)
    place("binFar", 12.374, base, -7.322, 0.361, 0.404, 0.26)
    place("shelfBasket", 12.374, base, -7.715, 0.331, 0.168, 0.26)
    for j in range(6):
        place(
            "fold" + str(j + 1),
            12.376,
            base + j * 0.062,
            -8.179,
            0.412 - 0.004 * j,
            0.062,
            0.254,
        )
    place("handTowel", 12.595, 0.522, near - 0.075 - 0.0145, 0.238, 0.398, 0.029)
    place("underBasket", 12.536, 0.11, -8.19, 0.509, 0.268, 0.422)
    for end, bowl in (("Near", -8.358), ("Far", -7.518)):
        place("mirror" + end, 12.84, 1.31, bowl, 0.681, 0.954, 0.04)
        place("basin" + end, 12.505, top, bowl, 0.484, 0.173, 0.398)
        place("tap" + end, 12.727, top, bowl + 0.05, 0.058, 0.39, 0.251)
    place("outlet", 12.8525, 1.21, -8.802, 0.15, 0.115, 0.015)
    place("soap", 12.613, top, -8.708, 0.068, 0.194, 0.068)
    place("cup", 12.674, top, -8.811, 0.115, 0.083, 0.115)
    place("orchid", 12.668, top, -7.208, 0.321, 0.806, 0.26)
    # Fit frame, glazing and lintel to the common opening in the wall.
    sill = objects["suite.shower.sillwall"]
    x, y, z = sill[1], sill[2] + sill[5], sill[3]
    width, height = sill[6], 2.63 - y
    place("window", x, y, z, width, height, sill[4])
    place(
        "shower.glazing", x, y + 0.064 * height, z, 0.88 * width, 0.872 * height, 0.009
    )
    place("lintel", x, 2.63, z, sill[4], objects["suite.eastcap"][2] - 2.63, width)
    # Shower fixtures and screen, viewed directly in 02.
    place("shower.head", 12.249, 2.58, -10.94, 0.376, 0.027, 0.325)
    place("shower.arm", 12.249, 2.607, -10.94, 0.036, 0.682618, 0.036)
    place("shower.hand", 12.36, 1.445, -11.23, 0.061, 0.324, 0.057)
    place("hose.left", 12.31, 0.62, -11.222, 0.025, 0.84, 0.025)
    place("hose.right", 12.38, 0.62, -11.222, 0.025, 0.84, 0.025)
    place("hose.base", 12.345, 0.606, -11.222, 0.044, 0.09, 0.044, 0, 90)
    place("shower.mixer", 12.238, 1.278, -11.33218, 0.15515, 0.2354, 0.05564)
    place("shower.dial", 12.218, 1.304, -11.27, 0.064, 0.07, 0.064, 90, 90)
    place("shower.fitting", 12.241, 1.067, -11.323, 0.106, 0.107, 0.074)
    place("shower.screen", 11.64, 0.11, -10.815, 1.09, 2.77, 0.011)
    place("screen.edge", 11.64, 0.11, -10.263, 0.015, 2.77, 0.014)
    place("brush", 10.653, 0.11, -11.013, 0.105, 0.35, 0.105)
    place("brush.handle", 10.653, 0.46, -11.013, 0.022, 0.176, 0.022)
    place("cistern.flush", 11.067, 1.322, -11.176, 0.235, 0.197, 0.016)
    place("cistern.plant", 11.072, 1.65, -11.257, 0.244, 0.216, 0.195)
    place("toilet", 11.063, 0.335, -10.893, 0.422, 0.425, 0.582)
    return objects


def opening(objects):
    a = objects.copy()
    # The apron outside the bathroom must stop at the external wall.
    g = a["porch.ground"].copy()
    outer = g[1] + g[4] / 2
    g[1], g[4] = (outer + 13.05) / 2, outer - 13.05
    a["porch.ground"] = g
    # Existing divider split carries two different roof slopes. Preserve
    # those and the outer ends while carving out the mapped bathroom door.
    frame = a["bedroom.bathOpening"]
    lintel = a["bedroom.bathLintel"]
    high = lintel[2]
    z1, z2 = frame[3] - frame[4] / 2, frame[3] + frame[4] / 2
    for k, head, left in [
        ("suite.westRear", "suite.westRearHead", True),
        ("suite.westwall", "suite.westHead", False),
    ]:
        r = a[k]
        lo, hi = r[3] - r[6] / 2, r[3] + r[6] / 2
        start, end = (lo, z1) if left else (z2, hi)
        x, y = (z1, hi) if left else (lo, z2)
        a[k] = [*r[:3], (start + end) / 2, r[4], r[5], end - start, *r[7:]]
        a[head] = [
            r[0],
            r[1],
            high,
            (x + y) / 2,
            r[4],
            r[2] + r[5] - high,
            y - x,
            *r[7:],
        ]
    # The original window frame includes a sill across the opening.
    # Reuse its clear height for the lintel and separate the jambs.
    front = a["bedroom.eastWall"]
    x1, x2 = (
        front[1] - front[6] / 2,
        a["suite.westRear"][1] + a["suite.westRear"][4] / 2,
    )
    h = 2.28
    w = 0.014
    for k, z in (
        ("bedroom.bathNearJamb", z2 - w / 2),
        ("bedroom.bathFarJamb", z1 + w / 2),
    ):
        a[k] = [
            "panel",
            (x1 + x2) / 2,
            frame[2],
            z,
            w,
            h - frame[2],
            x2 - x1,
            frame[7],
            0,
        ]
    a["bedroom.bathOpening"] = [
        "panel",
        (x1 + x2) / 2,
        h,
        frame[3],
        frame[4],
        high - h,
        x2 - x1,
        frame[7],
        0,
    ]
    a["bedroom.bathLintel"] = [
        lintel[0],
        (x1 + 10.52) / 2,
        high,
        lintel[3],
        lintel[4],
        3.37 - high,
        10.52 - x1,
        *lintel[7:],
    ]
    return a


def register(lock, views):
    for i in (2, 3):
        lock["cameras"][str(i)] = views[i]["pose"].copy()
    associations = {
        "suite.westRear": ["suite.westRear", "suite.westRearHead"],
        "suite.westwall": ["suite.westwall", "suite.westHead"],
        "bedroom.bathOpening": [
            "bedroom.bathOpening",
            "bedroom.bathNearJamb",
            "bedroom.bathFarJamb",
        ],
    }
    bindings = lock.setdefault("bindings", {})
    for i, view in views.items():
        for k, targets in associations.items():
            if k in view["objects"]:
                bindings.setdefault(str(i), {})[k] = targets.copy()
    objects = opening(fixtures(lock["objects"]))
    objects.update(entrance(objects))
    lock["objects"] = objects


def entrance(objects):
    """Return additions to the joint 02/03 fit, in the original survey frame."""
    floor = objects["suite.floor"]
    base = floor[2] + floor[5]
    wall = objects["suite.farwall"]
    rows = {
        "suite.skirting": [
            "panel",
            wall[1],
            base,
            wall[3] - (wall[6] + 0.024) / 2,
            wall[4],
            0.096,
            0.024,
            0,
            0,
        ],
        "suite.mat": ["rug", 11.999, base, -7.959, 0.773, 0.011, 1.439, 0, 0],
    }

    # Plain leaf, opening toward the back wall. The edge in 03 places the
    # free end clear of the camera looking into the shower from 02.
    yaw = -39
    c, s = cos(radians(yaw)), sin(radians(yaw))
    width, depth = 0.90, 0.046
    # Locate the hinged corner at the inside face of the near jamb.
    jamb = objects["bedroom.bathNearJamb"]
    hinge_x = jamb[1] + jamb[6] / 2 - s * depth / 2
    hinge_z = jamb[3] - jamb[4] / 2 - c * depth / 2
    rows["suite.door"] = [
        "panel",
        hinge_x + c * width / 2,
        base + 0.012,
        hinge_z - s * width / 2,
        width,
        2.14,
        depth,
        yaw,
        0,
    ]
    reach, length, diameter = width - 0.169, 0.176, 0.053
    offset = (depth + diameter) / 2
    rows["suite.lever"] = [
        "cylinder",
        hinge_x + c * reach - s * offset,
        base + 1.124 - length / 2,
        hinge_z - s * reach - c * offset,
        diameter,
        length,
        diameter,
        yaw,
        90,
    ]

    # The woven planter sits just beyond the vanity. The pot nests inside
    # the rim so that the leaf tips rise above it in both directions.
    x, z = 12.525, -9.281
    rows["suite.basket"] = ["cylinder", x, base, z, 0.382, 0.294, 0.382, 0, 0]
    rows["suite.foliage"] = ["plant", x, base + 0.218, z, 0.425, 0.251, 0.378, 0, 0]

    # A single rack approximates the splayed legs. Keep the frame outside
    # the doorway. Use the actual rung elevations and exposed back face.
    x, z, height, depth, yaw = 10.7855, -9.501, 1.067, 0.026, 66.7
    rows["suite.ladder"] = ["ladder", x, base, z, 0.445, height, depth, yaw, 0]
    c, s = cos(radians(yaw)), sin(radians(yaw))
    thickness = 0.036
    offset = (depth * 0.91 + thickness) / 2
    for key, rung, along, w, h in (
        ("suite.whiteTowel", 0, -0.101, 0.134, 0.357),
        ("suite.yellowTowel", 2, 0.106, 0.132, 0.381),
    ):
        rows[key] = [
            "panel",
            x + along * c - offset * s,
            base + height * (0.96 - 0.16 * rung) - h,
            z - along * s - offset * c,
            w,
            h,
            thickness,
            yaw,
            0,
        ]
    return rows
