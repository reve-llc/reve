"""Reconcile the two roof slopes visible above the Villa Jambo entrance."""

from math import atan, degrees, hypot

from hip_fit import height, timber


def pitched(start, end, z, depth, width, base, slope):
    """Timber or board on a downward X slope, located by its lower edge."""
    row = timber(
        [end, base, z],
        [start, base + (end - start) * slope, z],
        depth,
        width,
    )
    row[7:] = [0, -degrees(atan(slope))]
    return row


def hall_fit(views, lock):
    o = lock["objects"]
    binding = lock["bindings"].setdefault("7", {})
    o["entry.switches"] = ["panel", 10.684, 1.061, 0.382, 0.41, 0.104, 0.026, 0, 0]
    # Rest the broad-leaf pot at the left end of the bookcase.
    plant = o["office.broadleaf"].copy()
    plant[1], plant[4], plant[5] = 8.86, 0.80, 0.70
    o["office.broadleaf"] = plant

    # The lintel spans the bench and console partitions.
    x, base, fall, depth = 12.53, 2.617, 0.0156, 0.168
    start, end = 0.2815, 3.292
    o["entry.beam"] = [
        "beam",
        x,
        base - fall * ((start + end) / 2 - 0.37),
        (start + end) / 2,
        (end - start) * hypot(1, fall),
        depth,
        0.104,
        90,
        degrees(atan(fall)),
    ]

    def top(z):
        return base + depth - fall * (z - 0.37) + depth * (hypot(1, fall) - 1) / 2

    u, v = 1.166, 2.54
    o["shell.grilleBase"] = [
        "gable",
        x,
        top(v),
        (u + v) / 2,
        v - u,
        top(u) - top(v),
        0.09,
        -90,
        180,
    ]
    # Terminate the grille against the higher slope verified in Living.
    grille = o["entry.grille"].copy()
    high = height(o["entry.pitch"], x, u)
    grille[1], grille[2], grille[5] = x, top(u), high - top(u)
    o["entry.grille"] = grille
    o["p07.grillebrace"] = timber(
        [x - 0.04, top(u) - 0.01, u],
        [x - 0.04, high - 0.01, u + 0.44],
        0.072,
        0.062,
    )

    # The Dining and Living masks identify the upper east rafter.
    # Hall shows the lower truss and the inclined boards above it.
    binding["entry.rafter"] = ["entry.foyerRafter"]
    slope = 0.480
    scale = hypot(1, slope)
    eave = top(0.65) - 0.002 + 0.13 * scale
    for key, z, width in [
        ("hall.brace0", 0.435, 0.055),
        ("entry.foyerRafter", 0.65, 0.098),
        ("hall.brace1", 0.817, 0.056),
        ("hall.brace4", 0.951, 0.054),
        ("hall.brace2", 1.085, 0.056),
    ]:
        foot = top(z) - 0.002
        o[key] = pitched(10.46, x, z, (eave - foot) / scale, width, foot, slope)
    roof = pitched(10.425, x + 0.082, 0.765, 0.055, 0.79, eave - 0.082 * slope, slope)
    roof[0] = "roof"
    o["entry.foyerPitch"] = roof
    for i in (4, 7):
        if "entry.pitch" in views[i]["objects"]:
            lock["bindings"].setdefault(str(i), {})["entry.pitch"] = [
                "entry.foyerPitch"
            ]

    # Continue each tail from the same beam to the door header.
    for j in range(8):
        key = f"entry.short{j}" if j else "entry.soffit"
        g = o[key]
        level = 2.666 - (g[5] * hypot(1, 0.092) if j else 0)
        row = pitched(x, 12.998, g[3], g[5], g[6], level, 0.092)
        row[0] = g[0]
        o[key] = row
