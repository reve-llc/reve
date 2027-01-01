"""Align the terrace openings and the furniture seen across the pool."""


def terrace_fit(views, lock):
    o = lock["objects"]
    # Project the canopy back along the viewing ray until it clears the
    # rear roof. Its distance beyond the wall and size are estimates.
    tree = views[1]["objects"]["yard.tree"].copy()
    eye = lock["cameras"]["1"]
    scale = 1.42
    for index in (1, 3):
        tree[index] = eye[index - 1] + (tree[index] - eye[index - 1]) * scale
    tree[4] *= scale
    tree[6] *= scale
    tree[5] = (tree[5] - eye[1]) * scale + eye[1]
    o["yard.tree"] = tree

    # Match the outside jamb behind the drape and the wall in Kitchen.
    # Widths run along Z. The sliding panels sit under one continuous lintel.
    o["dining.west"] = views[8]["objects"]["dining.west"].copy()
    for name, source in [("terrace.pier", 1), ("terrace.pierM", 4), ("dining.wall", 4)]:
        o[name] = views[source]["objects"][name].copy()
    for name in ("terrace.nearSlider", "terrace.midSlider", "terrace.pier"):
        r = o[name].copy()
        r[5] = o["terrace.header"][2] - r[2]
        o[name] = r
    pier = o["terrace.pier"]
    wall = o["dining.wall"]
    start, jamb, end = pier[3] + pier[4] / 2, 3.565, wall[3] + wall[4] / 2
    wall[3:5] = [(jamb + end) / 2, end - jamb]
    o["terrace.nearSlider"][3:5] = [(jamb + start) / 2, jamb - start]

    # The coping hides the feet. Intersect rays through the tabletop
    # and backrests with their positions across the width of the deck.
    deck = o["terrace.deck"]
    y = deck[2] + deck[5]
    height = 0.91
    for key, x, base, z, w, h, d, yaw in [
        ("table", 4.02, y, -1.85, 1.126, height, 1.267, 0),
        ("chair1", 3.19, y, -2.53, 0.51, 1.139, 0.525, 79),
        ("chair2", 3.19, y, -1.88, 0.53, 1.139, 0.525, 90),
        ("chair3", 4.96, y, -2.02, 0.545, 1.17, 0.53, -92),
        ("chair4", 4.14, y, -0.879, 0.562, 1.151, 0.535, -164),
        ("pot", 4.03, y + height, -2.013, 0.351, 0.542, 0.344, 0),
    ]:
        k = "terrace." + key
        o[k] = [o[k][0], x, base, z, w, h, d, yaw, 0]
