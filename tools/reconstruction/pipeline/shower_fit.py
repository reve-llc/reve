"""Register the shower looking back toward the double vanity in photo 14."""


def shower_fit(views, lock):
    """The shared screen, oak vanity, rounded bowls and white taps support
    this correspondence. The single basin and pitched ceiling in 11 occupy
    a separate inset. The concealed doorway and ceiling junction are estimates.
    """
    from reconcile import translated

    o = lock["objects"]
    bindings = lock.setdefault("bindings", {})
    shower = bindings.setdefault("6", {})
    reverse = bindings.setdefault("14", {})
    # Floor seam in 06 at -0.465 and foot of the glass in 14 at -0.645.
    dx, dy, dz = delta = [20.034, -0.014, -0.180]
    lock["offsets"]["6"] = delta
    p = views[6]["pose"]
    lock["cameras"]["6"] = [*[v + d for v, d in zip(p[:3], delta, strict=True)], *p[3:]]
    for i in (11, 14):
        lock["cameras"][str(i)] = views[i]["pose"].copy()
        o.update({k: r.copy() for k, r in views[i]["objects"].items()})
    o.update(
        {
            k: translated(r, delta)
            for k, r in views[6]["objects"].items()
            if k != "bathB.floor"
        }
    )
    shower["bathB.floor"] = ["bathC.floor"]
    for local, shared in (
        ("counter", "counter"),
        ("basin", "basinNear"),
        ("tap", "tapNear"),
        ("mirror", "mirror"),
        ("soap", "lotion"),
        ("screen", "screen"),
        ("screenRail", "rail"),
        ("vanityWall", "eastWall"),
    ):
        k = "p06." + local
        member = "bathC." + shared
        o[member] = o.pop(k)
        shower[k] = [member]
    # Photo 14 sees the end panel as well as the open shelf underneath.
    reverse["bathC.vanity"] = [
        "p06.shelf",
        "p06.endPanel",
        "p06.divider",
        "bathC.vanity",
    ]

    def put(key, *values):
        o[key][1 : 1 + len(values)] = values

    # Split both slabs at the screen. Keep the wet side seated on its own
    # slab and a continuous top plane over both sets of upper wall panels.
    z = dz - 0.465
    x = dx + 30.93
    rear = z - 1.05
    head = 3.18
    front = 1.69
    for key in ("bathC.floor", "bathC.ceiling", "bathC.beamE", "bathC.beamW"):
        row = o[key]
        row[3] = (z + front) / 2
        row[6] = front - z
    o["bathC.eastWall"][3:5] = [(z + front) / 2, front - z]
    o["p06.upperRight"][3:5] = [(rear + front) / 2, front - rear]
    o["p06.upperLeft"][3:5] = [(rear + z) / 2, z - rear]
    for key in ("p06.upperBack", "p06.upperLeft", "p06.upperRight"):
        o[key][5] = head - o[key][2]
    # The doorway is visible beyond the WC in 14. Continue the hall wall
    # over the opening and carry it on the concealed end of the shower wall.
    jamb = 48.79
    inner = x - 1.91
    put("p06.leftReturn", 48.83, 2.12, (z + 0.34) / 2, 0.34 - z, head - 2.12, 0.08)
    for key in ("p06.upperLeft", "p06.leftwall"):
        o[key][1] = (inner + jamb) / 2
        o[key][6] = inner - jamb
    for key in ("bathC.tileE", "bathC.rearWall"):
        row = o[key]
        start = row[1] - row[4] / 2
        row[1], row[4] = (start + x) / 2, x - start
    put("p06.ceiling", x - 0.955, head, z - 0.566, 2.07, 0.1, 1.132)
    for key in ("p06.ceiling", "p06.showerFloor"):
        o[key][1] = (x + 0.08 + jamb) / 2
        o[key][4] = x + 0.08 - jamb
    for key in ("bathC.screen", "bathC.rail"):
        row = o[key]
        row[1], row[4] = (x + 49.997) / 2, x - 49.997
    # The lamp over the vanity and the square rain shower are distinct.
    put("p06.highHook", dx + 29.053, 1.985 + dy, dz - 1.055, 0.038, 0.066, 0.038)
    put("p06.lowHook", dx + 29.053, 1.783 + dy, dz - 1.055, 0.039, 0.066, 0.039)
    put("p06.armPlate", x - 0.011, 2.242, dz - 1.035, 0.088, 0.022, 0.088)
    put("p06.arm", x - 0.2155, 2.262, dz - 1.035, 0.431, 0.027, 0.027)
    put("p06.armElbow", dx + 30.506, 2.20, dz - 1.035, 0.058, 0.087, 0.058)
    put("p06.rainHead", dx + 30.506, 2.181, dz - 1.035, 0.332, 0.019, 0.332)
    put("p06.mixer", dx + 30.875, 0.908 + dy, dz - 0.926, 0.071, 0.11, 0.071)
    put("p06.handset", dx + 30.817, 0.949 + dy, dz - 0.855, 0.046, 0.259, 0.046)
    put("p06.valve", dx + 30.862, 1.196 + dy, dz - 0.866, 0.052, 0.136, 0.052)
    put("p06.hose", dx + 30.843, 0.447, dz - 0.855, 0.023, 0.488, 0.023)
    # Size the cabinet from the near corner and continue the counter under
    # the second bowl. The open face in 06 constrains the shelf supports.
    low, end = -0.589, 1.50
    top = 0.83
    put(
        "bathC.counter",
        x - 0.323,
        top - 0.042,
        (low + end) / 2,
        end - low,
        0.042,
        0.646,
    )
    put("p06.shelf", x - 0.319, 0.381, (low + end) / 2, end - low - 0.028, 0.034, 0.638)
    o["bathC.vanity"] = o["p06.endPanel"].copy()
    for key, station in (
        ("p06.endPanel", low + 0.031),
        ("p06.divider", 0.184),
        ("bathC.vanity", end - 0.031),
    ):
        put(key, x - 0.319, 0.415, station, 0.034, top - 0.042 - 0.415, 0.638)
    put("p06.basket", x - 0.30, 0.415, low + 0.204, 0.302, 0.341, 0.496)
    put("p06.towelBottom", x - 0.38, 0.415, -0.02, 0.321, 0.143, 0.434)
    put("p06.towelTop", x - 0.408, 0.558, -0.008, 0.285, 0.16, 0.422)
    put("bathC.basinNear", x - 0.35, top, -0.094, 0.527, 0.128, 0.453)
    put("p06.drain", x - 0.35, top + 0.19 * 0.128, -0.075, 0.079, 0.006, 0.079)
    put("bathC.tapNear", x - 0.14, top, -0.175, 0.064, 0.384, 0.264)
    put("bathC.soap", x - 0.314, top, -0.464, 0.09, 0.186, 0.09)
    put("bathC.lotion", x - 0.203, top, -0.429, 0.072, 0.144, 0.072)
    put("bathC.jar", x - 0.21, top, -0.541, 0.076, 0.119, 0.076)
    put("p06.pump", x - 0.203, 0.974, -0.429, 0.034, 0.041, 0.025)
    put("bathC.mirror", x - 0.016, 0.965, 0.51, 1.792, 0.992, 0.032)
    return lock
