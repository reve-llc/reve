"""Semantic regions in the imported survey's metre coordinate system.
Classify connected parts, never individual triangles of an assembly.
"""


def classify(m, center, size):
    x, y, z = center
    w, h, d = size
    if x > 35:
        if y > 2.55:
            return "entrance.roof"
        if m == "stone" or m == "doormat" or m == "utility":
            return "entrance.paving"
        return "entrance." + (
            "walls" if m == "porch" else "paving" if y < 0.1 else "planting"
        )
    if x > 26:
        r = "guest-bath."
        if m in ("porch", "calacatta") or h > 2.7 or y > 2.6:
            return r + "walls"
        if y < 0.05:
            return r + "floor"
        if z < -0.44:
            return r + "shower"
        if z > 1.13 and y > 1.2:
            return r + "window"
        if x < 29.5:
            return r + ("mirror" if y > 1.28 else "vanity")
        if x < 30.4:
            return r + "toilet"
        return r + "counter"
    if x > 18:
        r = "laundry."
        if y < 0:
            return r + "floor"
        if h > 2.4 or y > 2.5:
            return r + "walls"
        if y > 2:
            return r + "fan"
        if x > 19.02 and x < 19.9 and y < 1.21:
            return r + "washer"
        if x > 20 and y < 1.24:
            return r + "sink"
        if x < 18.85 and z < -0.95 and w < 0.7:
            return r + "ladder"
        return r + "shelves"
    if m == "dayglass":
        if x > 12.8:
            return "suite-bath.shower-window"
        if x > 11.5:
            return "suite-bath.window"
        if x < 6.2:
            return "bedroom.window"
    if 6.1 < x < 6.45 and -10.8 < z < -7.75:
        return "bedroom.air-conditioner" if y > 2.8 else "bedroom.window"
    if (
        6.35 < x < 9.9
        and z < -10.6
        and (abs(x - 6.756) < 0.32 or abs(x - 9.472) < 0.32)
        and h < 1.1
        and w < 0.65
    ):
        return "bedroom.lamps." + ("left" if x < 8 else "right")
    if m == "grass":
        return "terrace.lawn"
    if -4.4 < x < 0.91 and -5.3 < z < 3.5 and y < 0.71 and h < 1:
        return "terrace.pool"
    if m in ("roof", "boards", "rafters"):
        return "shell." + m
    if m == "stone":
        return "terrace.deck"
    if m == "oak" and y < 0.2:
        return "shell.floor"
    if m in ("trunk", "stem", "fronds", "banana", "fern_02", "shrub_02", "shrub_03"):
        return "terrace.planting"
    if m == "curtain":
        return "shell.curtains"
    if (
        m in ("wall", "plaster", "sage", "bathWall", "bathDeck", "sunDoor", "dayglass")
        or w > 4
        or d > 4
        or h > 2.53
    ):
        if m in ("dayglass", "sunDoor"):
            return "shell.windows"
        if m == "bathDeck":
            return "suite-bath.floor"
        return "shell.walls"
    if x < 5.65:
        if y < 1.38 and 1.7 < x < 4.5 and 2.1 < z < 6.88 and h < 1.35:
            return "terrace.loungers"
        if "outdoor" in m or (y < 1.3 and 1.9 < x < 4.8 and -3.5 < z < -1):
            return "terrace.table"
        return "terrace.boundary"
    if y > 2.47:
        if 7.4 < x < 9.2 and m in (
            "chalk",
            "iron",
            "white",
            "wood",
            "nickel",
            "light",
            "steel",
        ):
            return "shell.fans"
        return "shell.beams"
    if x > 10.54 and z < -6.8:
        if z < -9.86:
            return "suite-bath." + ("toilet" if x < 11.6 else "shower")
        if x > 12.18 and d < 2.3:
            return "suite-bath." + ("mirrors" if y > 1.33 else "vanity")
        if m == "mist":
            return "suite-bath.screen"
        return "suite-bath.trim"
    if z < -6.96:
        if x < 6.48:
            return "bedroom.trim"
        if z > -8.75:
            return "bedroom." + (
                "plant" if 7.4 < x < 8.4 else "trim"
            )
        if y > 1.31:
            return "bedroom.decor"
        if 7.02 < x < 9.21:
            return "bedroom.bed." + ("pillows" if y > 0.72 else "base")
        return "bedroom.trim"
    if z < -3.58:
        if x > 10.48:
            return "shell.partition"
        if 8.38 < x < 10.5 and -5.1 < z < -4.31 and y < 2.48 and d < 0.77:
            return "office.shelves"
        if z < -5.21 and 7.44 < x < 9.4 and y < 1.3:
            return "office.desk"
        return "office.trim"
    if z < 1.91:
        if m == "rug":
            return "living-room.rug"
        if m in ("woven", "linen", "facet") and 7.8 < x < 10.25:
            part = "frame"
            if m != "woven":
                part = "decorative-pillow-%02d" % min(
                    range(1, 5),
                    key=lambda i: abs(z - [-2.69, -2.45, -0.74, -0.46][i - 1]),
                )
            elif z < -3.01:
                part = "left-arm"
            elif z > -0.18:
                part = "right-arm"
            elif z < -2.3 and x < 9.35:
                part = "chaise"
            elif x < 9.56 and y > 0.34:
                part = "cushion-%02d" % (1 if z < -1.5 else 2 if z < -0.83 else 3)
            return "living-room.sectional." + part
        if x > 12.65:
            return "living-room.jamb"
        if x > 10.5 and z > 0.12:
            return "living-room.lamp" if x > 12.22 else "living-room.trim"
        if x > 10.53:
            return "living-room." + ("bench" if z > 0.12 else "cabinet")
        if 8.82 < x < 10.1 and -3.45 < z < 0.31 and y < 0.4:
            return "living-room.sectional.frame"
        if x < 6.99:
            return "living-room.media"
        if x > 8.6 or y > 1.2 or z < -2.85:
            return "living-room.trim"
        return "living-room." + ("coffee-table" if z < -1.24 else "trim")
    if x > 10.68 and z < 3:
        return "living-room.trim"
    if x < 8.32:
        if x < 6.39:
            return "dining.prints"
        if z > 6:
            return "dining.trim"
        return "dining." + ("chairs" if m in ("meshback", "charcoal") else "table")
    if 8.61 < x < 11.26 and 3.62 < z < 5.67 and y < 1.8:
        if (z < 4.38 or (z < 4.66 and m in ("meshback", "charcoal"))) and m not in (
            "milled",
            "lacquer",
        ):
            return "kitchen.oven"
        if z > 5.38 and w < 0.54 and y < 0.96:
            num = 1 + 3 * round((x - 9.21) / 0.506) + round((y - 0.378) / 0.244)
            return f"kitchen.island.drawer-{num:02}." + (
                "handle" if m != "lacquer" else "front"
            )
        return "kitchen.island." + (
            "hob" if y > 1.045 else "countertop" if y >= 1 else "frame"
        )
    if x < 9.59 and z > 7.1:
        return "kitchen.refrigerator." + (
            "upper-door" if y > 1.54 else "lower-door" if z < 7.54 else "body"
        )
    if x > 11.3 and z < 4.96:
        return "kitchen.oven"
    return "kitchen.cabinets"
