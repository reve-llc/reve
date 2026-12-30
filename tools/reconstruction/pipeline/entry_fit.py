"""Entry assembly hypotheses constrained by the hall, dining and kitchen views."""


def entry_candidates(objects, cameras):
    """Preserve both door states and move the console with its backing wall."""
    # Photo 7 shows a single board resting on two already-modelled supports.
    # A table construction adds four false legs in front of the storage bins.
    bench = objects["entry.bench"]
    top = bench[2] + bench[5]
    back = objects["entry.benchwall"]
    back_face = back[3] + back[6] / 2
    base = objects["entry.leg1"]
    seat = base[2] + base[5]
    side = objects["entry.side"]
    lower = {
        "entry.bench": [
            "panel",
            11.315,
            seat,
            back_face + 0.21,
            1.45,
            top - seat,
            0.42,
            0,
            0,
        ],
        "entry.lamp": [
            objects["entry.lamp"][0],
            12.4,
            0.23,
            0.60,
            *objects["entry.lamp"][4:],
        ],
        "entry.switches": ["panel", 10.705, 1.118, 0.382, 0.39, 0.10, 0.026, 0, 0],
        "entry.side": ["door", 10.5, side[2], side[3], side[4], 2.13, *side[6:]],
        "entry.lever": ["box", 10.453, 1.15, -1.08, 0.16, 0.035, 0.056, -90, 0],
        "entry.header": [
            "panel",
            10.5,
            side[2] + 2.13,
            side[3],
            side[4],
            1.85,
            0.172,
            -90,
            0,
        ],
    }
    for key in ("entry.leg1", "entry.leg2"):
        leg = objects[key]
        lower[key] = [leg[0], leg[1], leg[2], back_face + leg[6] / 2, *leg[4:]]
    yield lower
    # The kitchen end of the pier is well constrained by photo 8. Its
    # hidden end determines how much of the entrance is visible in 4 and 7.
    pier = objects["kitchen.pier"]
    end = pier[3] + pier[4] / 2
    wall = objects["view10.consolewall"]
    for start in (3.08, 3.15, 3.23):
        if start >= end:
            continue
        changed = lower.copy()
        changed["kitchen.pier"] = [*pier[:3], (start + end) / 2, end - start, *pier[5:]]
        # Keep the beam supported by the two returns as the recess changes.
        changed["view10.consolewall"] = [*wall[:3], start + wall[6] / 2, *wall[4:]]
        beam = objects["entry.beam"]
        origin = objects["entry.benchwall"][3]
        stop = start + wall[6] / 2
        changed["entry.beam"] = [
            *beam[:3],
            (origin + stop) / 2,
            stop - origin,
            *beam[5:],
        ]
        for key in ("entry.console", "entry.consolelamp", "entry.mirror"):
            row = objects[key]
            changed[key] = [
                row[0],
                row[1] + 0.24,
                row[2],
                row[3] + stop - wall[3],
                *row[4:],
            ]
        # Fit the console inside the porch return and seat its lamp on top.
        limit = objects["porch.leftwall"]
        right = limit[1] - limit[6] / 2 - 0.02
        left = changed["entry.console"][1] - changed["entry.console"][4] / 2
        if left >= right:
            continue
        changed["entry.console"][1] = (left + right) / 2
        changed["entry.console"][4] = right - left
        changed["entry.consolelamp"][1] = left + changed["entry.consolelamp"][4] / 2
        mirror = changed["entry.mirror"]
        mirror[3] = start - mirror[6] / 2
        yield changed


def hardware_fit(opened):
    """Fit the visible pull and escutcheon from their offsets on the open leaf."""
    door = opened["entry.door"]
    updates = {}
    for key, inset, base, width in [
        ("entry.pull", 0.43, 0.46, 0.04),
        ("entry.lock", 0.24, 0.895, 0.074),
    ]:
        row = opened[key]
        updates[key] = [
            row[0],
            door[1] - door[4] / 2 + inset,
            door[2] + base,
            row[3],
            width,
            *row[5:],
        ]
    pull = updates["entry.pull"]
    front = door[3] + door[6] / 2
    for j in range(2):
        updates[f"entry.mount{j}"] = [
            "box",
            pull[1],
            pull[2] + 0.06 + j * (pull[5] - 0.15),
            (pull[3] + front) / 2,
            0.03,
            0.03,
            pull[3] - front,
            0,
            0,
        ]
    return updates
