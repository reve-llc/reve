"""Place fittings against the rear window, vanity wall and cistern in photo 14."""

from math import cos, radians, sin


def bath14(lock):
    o = lock["objects"]

    def put(k, *v):
        key = "bathC." + k
        g = o[key].copy()
        g[1 : len(v) + 1] = v
        o[key] = g
        return g

    # W.C. fittings fixed to the room face
    base = o["bathC.cistern"]
    face = base[1] + base[6] / 2
    put("flush", face + 0.011, 1.009, 0.835, 0.22, 0.159, 0.022)
    put("switch", face + 0.009, 0.965, 0.328, 0.105, 0.114, 0.018)
    put("toilet", face + 0.294, 0.106, 0.855, 0.404, 0.389, 0.588)
    put("bin", 50.138, 0, 1.366, 0.24, 0.36, 0.24)
    # The two open cubbies end at the cistern return. Their concealed
    # depth is limited by the wall face and the width of the cap.
    wall = o["bathC.westWall"]
    x = wall[1] + wall[6] / 2
    stop = base[3] + base[4] / 2
    front = base[2] + base[5]
    center = (x + face) / 2
    depth = face - x
    o["bathC.cubbies"] = [
        "panel",
        center,
        0.62,
        stop + 0.193,
        0.386,
        0.033,
        depth,
        90,
        0,
    ]
    o["bathC.cubbyMiddle"] = [
        "panel",
        center,
        0.895,
        stop + 0.193,
        0.386,
        0.029,
        depth,
        90,
        0,
    ]
    o["bathC.cubbyBack"] = [
        "panel",
        x + 0.012,
        0.653,
        stop + 0.193,
        0.386,
        0.242,
        0.024,
        90,
        0,
    ]
    o["bathC.cubbyUpper"] = [
        "panel",
        x + 0.012,
        0.924,
        stop + 0.193,
        0.386,
        front - 0.924,
        0.024,
        90,
        0,
    ]
    o["bathC.cubbySide"] = [
        "panel",
        center,
        0.62,
        stop + 0.398,
        0.024,
        front - 0.62,
        depth,
        90,
        0,
    ]
    lock["bindings"]["14"]["bathC.cubbies"] = [
        "bathC.cubbies",
        "bathC.cubbyMiddle",
        "bathC.cubbyBack",
        "bathC.cubbyUpper",
        "bathC.cubbySide",
    ]
    cap = put("cap", center + 0.0075, front, 0.885, 1.42, 0.03, depth + 0.015)
    top = cap[2] + cap[5]
    put("plant", 49.041, top, 0.835, 0.328, 0.316, 0.33)
    put("perfume", 49.053, top, 0.53, 0.067, 0.173, 0.065)
    put("bottle", 49.027, top, 0.452, 0.058, 0.194, 0.058)
    put("spray", 49.052, top, 0.34, 0.075, 0.099, 0.075)
    # Reeds fan out from the glazed vessel by the tiled wall
    x, z = 49.076, 1.321
    put("diffuser", x, top, z, 0.158, 0.163, 0.15)
    for i, (angle, h, u, v) in enumerate(
        ((-24, 0.209, 0.012, -0.014), (0, 0.199, 0, 0.0), (27, 0.203, -0.012, 0.014)), 1
    ):
        a = radians(angle)
        put(
            "reed" + str(i),
            x + u - h * sin(a) / 2,
            top + 0.154 + h * (cos(a) - 1) / 2,
            z + v,
            0.011,
            h,
            0.011,
            0,
            angle,
        )
    # The white reveal sits between the outer painted frame and the
    # translucent centre (u307–379, v182–368 in the 640×960 photograph).
    frame = o["bathC.window"]
    x, y, z, w, h, d = frame[1:7]
    left, right = x - 0.44 * w, x + 0.44 * w
    low, high = y + 0.064 * h, y + 0.936 * h
    a, b, foot, head = 49.622, 50.095, 1.28, 2.408
    put("pane", (a + b) / 2, foot, z, b - a, head - foot, 0.008)
    put("sill", x, y, z - d / 2 - 0.042, w, 0.047, 0.084)
    trim = []
    for side, start, end, u, v in [
        ("Left", left, a, foot, head),
        ("Right", b, right, foot, head),
        ("Top", left, right, head, high),
        ("Base", left, right, low, foot),
    ]:
        k = "bathC.window" + side
        o[k] = ["panel", (start + end) / 2, u, z, end - start, v - u, 0.038, 180, 0]
        trim.append(k)
    lock["bindings"]["14"]["bathC.window"] = ["bathC.window", *trim]
    # Vanity
    c = o["bathC.counter"]
    x = c[1] + c[6] / 2
    top = c[2] + c[5]
    put("basinFar", x - 0.353, top, 0.936, 0.559, 0.129, 0.464)
    put("tapFar", x - 0.15, top, 0.983, 0.064, 0.472, 0.254)
    # Small cylinder lights above mirror secured by horizontal arms
    put("showerHead", x - 0.108, 2.078, 0.121, 0.066, 0.138, 0.066, 0, -24)
    put("arm", x - 0.05, 2.134, 0.121, 0.10, 0.045, 0.045, 0, 0)
    return lock
