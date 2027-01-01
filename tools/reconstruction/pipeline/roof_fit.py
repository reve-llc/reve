"""Register shared exposed roof members to both undersides of the main roof."""

from math import cos, radians, tan


def roof_fit(objects):
    """Return corrections in metres, preserving existing rafter identities."""
    west, east = objects["main.roof1"], objects["main.roof2"]
    updates = {}

    def underside(roof, x):
        slope = radians(roof[8])
        return roof[2] + roof[5] / 2 * (1 - 1 / cos(slope)) + (x - roof[1]) * tan(slope)

    # The two marked members in photo 4 meet at the ridge. Use the same
    # pitch along Z for both slopes, instead of superposing independent rows.
    station = 4.87
    spacing = 0.635
    names = (
        [f"office.rafter{i}" for i in range(5, 0, -1)]
        + [f"view10.rafter{i}" for i in range(1, 8)]
        + [f"kitchen.rafter{i}" for i in range(1, 4)]
        + ["p04.frontbeam"]
        + [f"kitchen.rafter{i}" for i in range(4, 8)]
    )
    for index in range(-18, 5):
        z = station + index * spacing
        left = names[index + 15] if index >= -15 else f"roof.west{index}"
        right = {0: "p04.rafter", -7: "entry.rafter"}.get(index, f"roof.east{index}")
        for key, roof in [(left, west), (right, east)]:
            if key not in objects:
                continue
            x = roof[1]
            height = 0.14
            y = underside(roof, x) - height / 2 / cos(radians(roof[8]))
            updates[key] = [
                "beam",
                x,
                y - height / 2,
                z,
                roof[4],
                height,
                0.075,
                0,
                roof[8],
            ]

    # Close the small apex seam from the opposite end cuts of the two slopes.
    ridge = west[1] + west[4] / 2 * cos(radians(west[8]))
    apex = min(underside(roof, ridge) for roof in (west, east))
    updates["roof.ridge"] = [
        "beam",
        ridge,
        apex - 0.17,
        west[3],
        0.11,
        0.17,
        west[6],
        0,
        0,
    ]

    # Collar endpoints must bear on the same pair of rafters. The original
    # right endpoint pierced the roof plane, leaving a short visible stub.
    top = 3.63
    a, b = (
        r[1] + (top - underside(r, r[1])) / tan(radians(r[8])) for r in (west, east)
    )
    updates["kitchen.crossbeam"] = [
        "beam",
        (a + b) / 2,
        top - 0.105,
        station + spacing,
        b - a,
        0.105,
        0.075,
        0,
        0,
    ]

    # Keep the surveyed gable intact. Its bearing and slope are fitted
    # together with the bench wall in the independent views.
    wall = objects["entry.benchwall"]

    # Seat the beam inside both returns instead of leaving an unbound end.
    beam = objects["entry.beam"]
    start, end = sorted((wall[3], objects["view10.consolewall"][3]))
    updates["entry.beam"] = [*beam[:3], (start + end) / 2, end - start, *beam[5:]]

    return updates | porch_fit(objects)


def porch_fit(objects):
    updates = {}
    # Keep the porch roof outside the entry. Preserve its outer eave.
    roof = objects["porch.frontroof"]
    slope = radians(roof[8])
    outer = roof[1] + roof[4] / 2 * cos(slope)
    inner = objects["porch.lintel"][1]
    x = (outer + inner) / 2
    updates["porch.frontroof"] = [
        roof[0],
        x,
        roof[2] + (x - roof[1]) * tan(slope),
        roof[3],
        (outer - inner) / cos(slope),
        *roof[5:],
    ]
    return updates


def return_fit(objects):
    # Trim only the surveyed pier. A missing wedge requires a shell review.
    roof = objects["main.roof2"]
    angle = radians(roof[8])

    def contact(x):
        return roof[2] + roof[5] / 2 * (1 - 1 / cos(angle)) + (x - roof[1]) * tan(angle)

    pier = objects["kitchen.pier"]
    updates = {"kitchen.pier": [*pier[:5], contact(pier[1]) - pier[2], *pier[6:]]}
    return updates
