"""Align the paired bedroom surveys in their common, fixed shell."""

from geometry_quality import contact_fit


def bedroom_fit(views, lock):
    objects = lock["objects"]
    mapping = lock.setdefault("bindings", {}).setdefault("12", {})
    # Both surveys now have the same doorway. The foreground return screens
    # the bench in 12, and is behind the camera looking across the room in 13.
    objects["bedroom.rightReturn"] = views[12]["objects"]["bedroom.rightReturn"].copy()
    # The exterior fabric lies inside the slider, behind the blind. Both are
    # visible, on opposite sides. Concealed fabric thickness is inferred.
    curtain = objects["terrace.farDrape"].copy()
    curtain[1] = objects["terrace.farSlider"][1] + 0.075
    curtain[6] = 0.03
    objects["terrace.farDrape"] = curtain

    def place(name, *spec):
        row = objects[name].copy()
        row[1 : 1 + len(spec)] = spec
        objects[name] = row
        return row

    # Fit the two nightstand tops to the lamp feet in both views. The lamp
    # positions are constrained by the headwall, with the bins under the tops.
    objects["bedroom.left"] = views[13]["objects"]["bedroom.left"].copy()
    left = place("bedroom.left", 6.50, 0.11, -11.06, 0.59, 0.64)
    right = place("bedroom.right", 9.70, 0.11, -11.025, 0.58, 0.64)
    place("bedroom.left.bin", left[1], left[2], left[3] + 0.02)
    place("bedroom.lampL", 6.51, left[2] + left[5], -11.19)
    place("bedroom.leftPot", 6.34, left[2] + left[5], -10.92, 0.128, 0.162, 0.128)
    place("bedroom.lampR", objects["bedroom.lampR"][1], right[2] + right[5])

    # The left rail observation continues along the front until hidden by
    # the plant. The separate footboard mark covers the right end only.
    bed = place("bedroom.bed", 8.24, 0.11, -10.05, 2.18, 1.047, 2.22)
    edge = bed[1] - bed[4] / 2
    rail = place("bedroom.rail", edge - 0.036, 0.19, bed[3], 0.072, 0.28, bed[6])
    start, split, end = edge - rail[4], 8.03, bed[1] + bed[4] / 2 + rail[4]
    front = place(
        "bedroom.footboard",
        (split + end) / 2,
        rail[2],
        bed[3] + bed[6] / 2 + 0.02,
        end - split,
        rail[5],
        0.04,
    )
    objects["bedroom.frontLeft"] = [
        front[0],
        (start + split) / 2,
        *front[2:4],
        split - start,
        *front[5:],
    ]
    mapping["bedroom.rail"] = ["bedroom.rail", "bedroom.frontLeft"]
    place(
        "bedroom.centrePillow",
        *objects["bedroom.centrePillow"][1:4],
        0.769,
        0.522,
        0.174,
    )
    place("bedroom.accent", *objects["bedroom.accent"][1:5], 0.236)
    for key, row in contact_fit(objects).items():
        if key.startswith("bedroom."):
            objects[key] = row

    # The partial wood unit in 13 aligns with the end of the linen bench.
    # Its concealed width is estimated. The return screens it in 12.
    place("p13.cabinet", 8.144, 0.11, -7.396, 0.152, 0.823, 0.556)
    bench = place("bedroom.bench", 8.465, 0.11, -7.388, 0.49, 0.43, 0.54)
    place(
        "bedroom.throw",
        bench[1],
        bench[2] + bench[5],
        bench[3],
        bench[4],
        0.134,
        bench[6],
    )
    # Keep the mat clear of the return and both items on the mat.
    place("bedroom.foliage", 7.439, 0.12, -7.595, 0.57, 0.95, 0.372)
    place("bedroom.woven", 7.659, 0.12, -7.525, 0.116, 0.47, 0.12, 0)
    place("bedroom.roundMat", 7.471, 0.11, -7.644, 0.614, 0.01, 0.614)
    place("bedroom.leftTrim", 6.80, 0.11, -8.03, 0.23, 0.102, 0.025)
    place("bedroom.rightPot", 9.882, right[2] + right[5], -10.895, 0.183, 0.19, 0.162)
    place("p13.vent", 6.323, 2.69, -9.532, 0.804, 0.051, 0.016)

    # The wall is 320 mm deep. Both controls and the five loaded boards
    # must be on its room face. The recessed depth is an estimate.
    wall = objects["bedroom.eastWall"]
    x = wall[1] - wall[6] / 2
    place("bedroom.controls", x - 0.01, 1.282, -9.454)
    place("bedroom.plate", x - 0.01, 0.59, -9.444)
    place("bedroom.rightTrim", x - 0.018, 0.11, -9.565, 0.68, 0.145, 0.036)
    shelf = place("bedroom.cubby", x - 0.127, 0.493, -10.264, 0.735, 1.562, 0.254)
    contents = []
    for j, name in enumerate(("top", "bag", "bin", "blue", "bottom")):
        key = "bedroom.cubby." + name
        item = objects[key]
        place(
            key,
            shelf[1],
            shelf[2] + shelf[5] * (1 - 0.242 * j),
            shelf[3] - 0.079,
            *item[4:6],
            0.214,
        )
        contents.append(key)
    mapping["bedroom.cubby"] = ["bedroom.cubby", *contents]

    # One wall pot, and one ledge with three decorations. The wider view
    # labels the ledge contents individually and the other groups them.
    del objects["bedroom.hanging"]
    mapping["bedroom.hanging"] = ["p13.smallpot"]
    place("p13.smallpot", 7.071, 1.799, -11.297, 0.257, 0.197, 0.18)
    plant = objects["bedroom.plant"]
    place("bedroom.plant", *plant[1:4], 0.395)
    shelf = objects["bedroom.shelf"]
    top = shelf[2] + shelf[5]
    place("bedroom.sprig", 7.842, top, -11.305, 0.236, 0.284, 0.185)
    place("p13.diffuser", 7.996, top, -11.289, 0.15, 0.179, 0.129)
    place("p13.books", 8.258, top, -11.300, 0.288, 0.068, 0.161)
    mapping["bedroom.sprig"] = ["bedroom.sprig", "p13.diffuser", "p13.books"]
