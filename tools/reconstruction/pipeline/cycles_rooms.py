"""Materials and estimated daylight for the remaining fixed survey cameras."""

import bpy
from mathutils import Vector


def finish(key, kind, index, color, photo, surface, planks, oak):
    if photo == 5:
        if kind == "cagefan":
            if index < 3:
                return surface(0xF8F7F4, 0.35)
            return surface(0x756F65 if index < 260 else 0x504E4B, 0.31, 0.53)
        if kind == "lightbulb":
            return surface(0xFCF9F5, 0.25, emit=0.26 if index == 3 else 0)
        if kind == "stepladder":
            if index == 11:
                return surface(0xBA3442, 0.48)
            if index in (1, 3, 10):
                return surface(0x383443)
            return surface(0xD0CFCA, 0.37, 0.61)
        if kind == "basketstand":
            return surface(0xDDDBDE if index < 4 or index % 3 == 2 else 0xACACAD, 0.39)
        if kind == "dialpanel":
            return surface(0x716F6E if index == 2 else 0xE8E6EA, 0.34)
        if key.startswith("laundry.dial"):
            return surface(0x44423F, 0.29, 0.24)
        if key in ("laundry.leftwall", "laundry.leftgable", "laundry.rearwall"):
            return surface(0xE7E0D8)
        if "upper" in key or "lower" in key or kind == "kneebrace":
            return surface(0xFBF5EC, 0.4)
        if key in ("laundry.lid", "laundry.sink", "laundry.support"):
            return surface(0xF9F7F4, 0.41)
        if key == "laundry.pipe":
            return surface(0xB3B4BD, 0.3, 0.59)

    def texture(asset, scale=1, rough=0.55, tint=None):
        mat = surface(
            0xFFFFFF,
            rough,
            texture=f"engine/assets/{asset}.webp",
            scale=(scale, scale, 1),
        )
        if tint:
            mat = mat.copy()
            tree = mat.node_tree
            shader = tree.nodes.get("Principled BSDF")
            mix = tree.nodes.new("ShaderNodeMixRGB")
            mix.inputs[0].default_value = 0.82
            mix.inputs[2].default_value = (*tint, 1)
            tree.links.new(
                shader.inputs["Base Color"].links[0].from_socket, mix.inputs[1]
            )
            tree.links.new(mix.outputs[0], shader.inputs["Base Color"])
        mat["mapping"] = "world"
        return mat

    if key in ("suite.shower.glazing", "bathC.pane", "p11.blind"):
        return surface(0xF5F7FF, emit=4.5)
    if kind == "glass":
        m = surface(0xEAFAFA, 0.035).copy()
        shader = m.node_tree.nodes.get("Principled BSDF")
        shader.inputs["Transmission Weight"].default_value = 1
        shader.inputs["IOR"].default_value = 1.48
        return m
    if kind == "mirror":
        return surface(0xEEEEEE, 0.055, 0.96)
    if (
        kind == "tap"
        or any(
            s in key.lower()
            for s in (
                "hose",
                "handle",
                "lever",
                "drain",
                "head",
                "mixer",
                "fitting",
                "dial",
                "flush",
                "valve",
            )
        )
        and kind in ("cylinder", "panel")
        and "wall" not in key.lower()
    ):
        return surface(0xC6C5C4, 0.19, 0.86)
    if key == "pool.water":
        m = surface(0x008AC2, 0.15, 0.20).copy()
        tree = m.node_tree
        noise = tree.nodes.new("ShaderNodeTexNoise")
        noise.inputs["Scale"].default_value = 6
        tree.links.new(
            tree.nodes.new("ShaderNodeTexCoord").outputs["Object"], noise.inputs[0]
        )
        bump = tree.nodes.new("ShaderNodeBump")
        bump.inputs["Distance"].default_value = 0.018
        tree.links.new(noise.outputs[0], bump.inputs["Height"])
        tree.links.new(
            bump.outputs[0], tree.nodes.get("Principled BSDF").inputs["Normal"]
        )
        return m
    if key == "terrace.lawn":
        return texture("grass_ground", 0.38, 0.75, (0.055, 0.155, 0.017))
    if key in (
        "terrace.deck",
        "yard.paving",
        "porch.floor",
        "porch.approach",
        "porch.gravel",
    ):
        tint = {
            "porch.floor": (0.42, 0.45, 0.5),
            "porch.gravel": (0.54, 0.42, 0.31),
        }.get(key, (0.81, 0.78, 0.71))
        return texture("concrete_tiles", 0.37, 0.69, tint)
    if key in (
        "main.floor",
        "bedroom.floor",
        "suite.floor",
        "bathB.floor",
        "bathC.floor",
        "p06.showerFloor",
        "suite.shower.wall",
        "p06.woodRight",
    ):
        return texture("wood_floor", 0.48, 0.43)
    if key in (
        "p06.tiles",
        "p11.marblewall",
        "bathC.tileE",
        "bathC.tileW",
        "bathC.tileBase",
        "bathC.eastWall",
    ):
        return texture("marble_01", 0.53, 0.35, (0.94, 0.9, 0.9))
    if key in ("p06.counter", "bathC.counter", "entry.bench"):
        return oak()
    if kind == "roof":
        if photo in (1, 9) and key not in ("porch.soffit", "pool.eave"):
            return texture("grey_roof_tiles_02", 0.48)
        return planks()
    if key == "entry.door":
        return surface(0x292932 if index else 0x14141D, 0.45)
    if key == "laundry.washer":
        return surface(0xF2F1FA, 0.42)
    if key == "bedroom.hat":
        return surface(0xCFA373)
    if key == "office.shelves":
        return surface(0x302521)
    if key == "porch.mat":
        return surface(0xAA8568)
    if key == "entry.pull":
        return surface(0x151313, 0.25, 0.57)
    if key.startswith("terrace.") and kind == "curtain":
        return surface(0xA2BAB8)
    if key.startswith(("pool.step", "pool.lip")) or key == "pool.face":
        return surface(0xE5DFD9)
    if kind == "sofa":
        return surface(0x3E3940 if index < 5 else 0x4D4649, 0.85)
    if kind == "rug" or "basket" in key.lower():
        return texture("rough_linen", 1.2, 0.88, (0.48, 0.32, 0.18))
    if kind == "plant":
        return surface(0x334C1F if index > 2 else 0xB09A83)
    if kind == "tree":
        return surface(0x6E5140)
    if kind == "bed" and index == 7:
        return texture("rough_linen", 1.4, 0.85, (0.66, 0.67, 0.63))
    if key == "bedroom.headwall":
        return surface(0xBCBFAE)
    if key == "bedroom.lampR" and index > 1:
        return surface(0xFFE4B9, emit=3)
    if kind == "blind":
        return surface(0xFFECD7, emit=0.9 if index else 3.4)
    if kind in ("beam", "gable", "fan", "basin", "toilet", "frame"):
        return surface(0xF9F8F5, 0.32 if kind in ("basin", "toilet") else 0.65)
    return surface(color)


# Locations and targets use the same Y-up metre frame as the independent rooms.
LIGHTS = {
    2: [
        ((11.42, 2.54, -8.76), (11.12, 0.6, -11.15), 1.2, 1.5, 64),
        ((12.78, 1.94, -10.2), (10.8, 1, -10.3), 0.73, 1.52, 176),
    ],
    3: [((12.78, 1.94, -10.2), (11, 1, -8), 0.73, 1.52, 190)],
    5: [((21, 1.74, 1.7), (19.5, 1, -1.64), 2, 1.93, 148)],
    6: [
        ((29.9, 2.21, 0.24), (30.1, 0.69, -1.35), 1.4, 0.94, 79),
        ((30, 1.8, 1.5), (30, 1, -1.55), 1.1, 1.4, 150),
    ],
    7: [
        ((6.2, 1.7, -1.9), (10, 1.3, -0.1), 2.1, 3.6, 260),
        ((13, 1.4, 1.41), (10, 0.8, 1.28), 1.85, 2.2, 240),
    ],
    11: [
        ((30.66, 2.35, -0.3), (29.5, 0.8, 0.87), 1.65, 1.2, 54),
        ((29.91, 1.92, 1.39), (29, 1, -0.2), 1, 1, 97),
    ],
    12: [
        ((7.5, 2.75, -7.1), (8, 1, -10), 2, 1.5, 83),
        ((6.24, 1.7, -9.42), (9.6, 0.58, -9.8), 1.9, 1.5, 255),
    ],
    13: [((6.24, 1.7, -9.42), (9.6, 0.58, -9.8), 1.9, 1.5, 285)],
    14: [
        ((49.9, 2.7, -1), (50.3, 0.7, 0.47), 1.7, 1.3, 150),
        ((49.89, 1.81, 1.56), (50.53, 1, 0.13), 0.72, 1.56, 210),
    ],
}


def illuminate(photo, scene, area):
    # A world colour in the viewport does not light a node-based Cycles world.
    sky = scene.world.node_tree
    background = sky.nodes.get("Background")
    background.inputs["Color"].default_value = (0.88, 0.91, 1, 1)
    background.inputs["Strength"].default_value = {
        2: 1.5,
        3: 0.62,
        5: 1.47,
        6: 2,
        7: 1.2,
        11: 0.83,
        12: 0.84,
        13: 0.66,
        14: 2.7,
    }.get(photo, 2.65)
    if photo in (1, 9):
        rays = sky.nodes.new("ShaderNodeLightPath")
        skycolor = sky.nodes.new("ShaderNodeMixRGB")
        skycolor.inputs[1].default_value = (0.82, 0.86, 1, 1)
        skycolor.inputs[2].default_value = (0.048, 0.22, 1.15, 1)
        sky.links.new(rays.outputs["Is Camera Ray"], skycolor.inputs[0])
        sky.links.new(skycolor.outputs[0], background.inputs["Color"])
        sun = bpy.data.lights.new("Tropical daylight", "SUN")
        sun.energy = 4.5
        sun.angle = 0.08
        ob = bpy.data.objects.new("Sun", sun)
        scene.collection.objects.link(ob)
        ob.rotation_euler = (
            Vector((0.62 if photo == 1 else -0.23, -1, -0.3))
            .to_track_quat("-Z", "Y")
            .to_euler()
        )
    for light in LIGHTS.get(photo, []):
        area("Daylight", *light)
    if photo in (12, 13):
        lamp = area(
            "Bedside light", (9.58, 1, -11.12), (9.59, 1.14, -11.4), 0.25, 0.2, 11
        )
        lamp.data.color = (1, 0.66, 0.31)


def canopy(key, row, mesh_for, surface):
    """Curved, fan-shaped banana leaves in the surveyed crown envelope."""
    from math import cos, pi, sin

    _, x, y, z, width, height, depth, *_ = row
    for j in range(27):
        angle = 2.4 * j
        spread = 0.47 - 0.075 * (j % 5)

        def point(t, side, angle=angle, spread=spread, j=j):
            radius = spread * t
            transverse = side * 0.088 * sin(pi * t) ** 0.61
            lift = 0.37 * t - 1.55 * spread * t * t - 0.018 * abs(side) * sin(pi * t)
            return (
                x + width * (cos(angle) * radius - sin(angle) * transverse),
                y + height * (0.63 + lift + j * 0.003),
                z + depth * (sin(angle) * radius + cos(angle) * transverse),
            )

        vertices = []
        for i in range(12):
            for side in (-1, 0):
                a, b, c, d = (
                    point(i / 12, side),
                    point((i + 1) / 12, side),
                    point((i + 1) / 12, side + 1),
                    point(i / 12, side + 1),
                )
                vertices.extend((a, b, c, a, c, d))
        mesh_for(
            key,
            vertices,
            surface((0x546E26, 0x25461B, 0x3E6317, 0x597323)[j % 4]),
            "leaf",
        )
