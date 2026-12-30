"""Reconcile the reverse angle of the en suite with the vanity close-up."""

import math

from object_agent import observations


def suite_candidates(objects, cameras):
    """Restore the whole open cabinet from the view that sees inside it."""
    view = observations(3)
    measured = view["objects"]
    cabinet = {
        m["id"]: measured[m["id"]]
        for m in view["marks"]
        if m["assembly"] == "suite.vanity"
    }
    # The tap and basin heights must follow the new counter surface.
    counter = cabinet["suite.counter"]
    top = counter[2] + counter[5]
    for key in (
        "suite.basinNear",
        "suite.basinFar",
        "suite.tapNear",
        "suite.tapFar",
        "suite.orchid",
        "suite.soap",
        "suite.cup",
    ):
        row = objects[key].copy()
        row[2] = top
        cabinet[key] = row
    wall = objects["suite.eastwall"]
    for key in ("suite.mirrorNear", "suite.mirrorFar", "suite.outlet"):
        row = objects[key].copy()
        row[1] = wall[1] - (wall[4] + row[6]) / 2 - 0.003
        cabinet[key] = row
    yield cabinet

    # The close-up gives the rack height and angle. The reverse angle
    # constrains how far the rack can extend toward the toilet brush.
    ladder = measured["suite.ladder"].copy()
    ladder[1], ladder[3], ladder[5], ladder[7] = 10.91, -9.48, 1.32, 80
    rack = {"suite.ladder": ladder}
    angle = math.radians(ladder[7])
    for key, rung, along in (
        ("suite.whiteTowel", 0, -0.095),
        ("suite.yellowTowel", 3, 0.19),
    ):
        row = measured[key].copy()
        # Position the fabric against the rung face in rack coordinates.
        depth = (ladder[6] * 0.91 + row[6]) / 2
        row[1] = ladder[1] + math.cos(angle) * along + math.sin(angle) * depth
        row[2] = ladder[2] + ladder[5] * (0.96 - 0.16 * rung) - row[5]
        row[3] = ladder[3] - math.sin(angle) * along + math.cos(angle) * depth
        row[7] = ladder[7]
        rack[key] = row
    yield cabinet | rack
    yield rack
