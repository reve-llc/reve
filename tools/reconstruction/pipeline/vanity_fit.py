"""Photo 11. The cistern, pitched ceiling and mirror identify this small WC."""


def vanity_fit(views, lock):
    """Apply only after the shower and second vanity in 06 are registered in 14."""
    from hip_fit import height

    source = views[11]
    lock["cameras"]["11"] = source["pose"].copy()
    objects = lock["objects"]
    o = {k: r.copy() for k, r in source["objects"].items()}

    def place(k, *dims):
        row = o[k]
        row[1 : 1 + len(dims)] = dims
        return row

    wall = o["p11.marblewall"]
    x = wall[1] + wall[6] / 2
    cistern = o["bathB.leftwall"]
    z = cistern[3] - cistern[6] / 2
    # Return jamb, lintel and roller are behind the sill. Keep the roller
    # forward of the frame and close exposed margins of the head.
    from roof_joints import underside_plane

    seat = underside_plane(o["p11.windowRoof"]).tolist()
    place("p11.reveal", 29.15, 1.339, 1.31, 0.42, 1.426, 0.07).extend(seat)
    place("p11.header", 29.855, 2.45, 1.31, 0.99, 0.315, 0.07).extend(seat)
    place("bathB.window", 29.855, 1.339, 1.31, 0.99, 1.111, 0.07)
    place("p11.blind", 29.716, 1.444, 1.2675, 0.643, 0.98, 0.015)
    place("p11.hem", 29.716, 1.415, 1.266, 0.643, 0.029, 0.018)
    place("p11.plant", 29.365, 1.339, 1.162, 0.194, 0.251, 0.18)
    place("p11.switch", 29.058, 1.092, z - 0.006, 0.107, 0.099, 0.012)
    # Resolve the two pendants as separate lamps dropped under the same roof.
    for j, a, b, c, w, h in [
        (1, 29.17, 1.818, 0.925, 0.161, 0.226),
        (2, 29.361, 1.465, 0.948, 0.17, 0.239),
    ]:
        place(f"p11.lantern{j}", a, b, c, w, h, w)
        top = min(height(o[k], a, c) for k in ["p11.ceiling", "p11.windowRoof"])
        place(f"p11.cord{j}", a, b + h, c, 0.019, top - b - h, 0.019)
    # Mirror spans the tall reflected opening. The location of the reflected
    # doorway is not established by any direct view.
    place("bathB.mirror", x + 0.016, 0.908, 0.099, 0.359, 1.226, 0.032)
    place("p11.towel", x + 0.05, 1.066, -0.26, 0.208, 0.305, 0.10)
    top = 0.83
    place("bathB.counter", x + 0.31, top - 0.077, z - 0.78, 1.56, 0.077, 0.62)
    place("bathB.basin", 29.32, top, 0.085, 0.735, 0.148, 0.392)
    place("bathB.tap", 29.069, top, 0.078, 0.112, 0.311, 0.17)
    place("p11.waste", 29.303, 0.554, 0.109, 0.049, top - 0.077 - 0.554, 0.049)
    place("p11.basket", 29.209, top, 0.905, 0.318, 0.068, 0.299)
    place("p11.towel1", 29.284, top + 0.068, 0.934, 0.125, 0.074, 0.095)
    place("p11.towel2", 29.14, top + 0.068, 0.877, 0.139, 0.082, 0.102)
    place("p11.flush", 30.177, 1.032, z - 0.007, 0.223, 0.155, 0.014)
    place("bathB.toilet", 30.09, 0.123, z - 0.243, 0.365, 0.376, 0.486)
    place("p11.holder", 29.791, 0.59, z - 0.025, 0.05, 0.22, 0.05)
    place("p11.roll", 29.81, 0.482, z - 0.085, 0.143, 0.112, 0.143)
    place("p11.mat", 29.753, 0.014, 0.116, 0.872, 0.013, 0.546)
    objects.update(o)
    local = lock.setdefault("bindings", {}).setdefault("11", {})
    # Window and lantern outlines include the blind, lower rail and cords.
    local["bathB.window"] = ["bathB.window", "p11.blind", "p11.hem"]
    local["p11.basket"] = ["p11.basket", "p11.towel1", "p11.towel2"]
    for j in (1, 2):
        local[f"p11.lantern{j}"] = [f"p11.lantern{j}", f"p11.cord{j}"]
