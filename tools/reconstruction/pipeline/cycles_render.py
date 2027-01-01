"""Headless CPU path tracing. The renderer receives a scene and surface maps only."""

import argparse
import json
import math
from pathlib import Path

import bpy
from mathutils import Matrix, Vector


def rotation(yaw, roll):
    return Matrix.Rotation(math.radians(yaw), 4, "Y") @ Matrix.Rotation(
        math.radians(roll), 4, "Z"
    )


def matrix(x, y, z, w, h, d, yaw, roll):
    return (
        Matrix.Translation((x, y, z))
        @ rotation(yaw, roll)
        @ Matrix.Diagonal((w, h, d, 1))
    )


def rgb(value):
    return tuple(((value >> s & 255) / 255) ** 2.2 for s in (16, 8, 0)) + (1,)


def mesh_for(name, vertices, mat, shape="box", bevel=0):
    # Weld the triangle soup from the depth estimator. Preserve all world cuts.
    mesh = bpy.data.meshes.new(name)
    mesh.from_pydata(
        vertices, [], [(j, j + 1, j + 2) for j in range(0, len(vertices), 3)]
    )
    import bmesh

    bm = bmesh.new()
    bm.from_mesh(mesh)
    bmesh.ops.remove_doubles(bm, verts=bm.verts[:], dist=0.000001)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces[:])
    if shape == "box":
        bmesh.ops.dissolve_limit(
            bm, angle_limit=0.0001, verts=bm.verts[:], edges=bm.edges[:]
        )
    bm.to_mesh(mesh)
    bm.free()
    mesh.update()
    if shape not in ("box", "gable"):
        for face in mesh.polygons:
            face.use_smooth = True
    ob = bpy.data.objects.new(name, mesh)
    bpy.context.scene.collection.objects.link(ob)
    mesh.materials.append(mat)
    floor = name in ("main.floor", "kitchen.passage.floor")
    art = name.startswith("dining.print")
    steel = name in ("kitchen.fridge.upper", "kitchen.fridge.lower")
    textured = mat.get("mapping")
    if textured:
        # World coordinates keep tiles continuous across adjoining wall panels.
        uv = mesh.uv_layers.new()
        for face in mesh.polygons:
            axis = max(range(3), key=lambda i: abs(face.normal[i]))
            for j in face.loop_indices:
                x, y, z = mesh.vertices[mesh.loops[j].vertex_index].co
                uv.data[j].uv = ((z, y), (x, z), (x, y))[axis]
    elif floor or art or steel:
        uv = mesh.uv_layers.new()
        for loop in mesh.loops:
            x, y, z = mesh.vertices[loop.vertex_index].co
            uv.data[loop.index].uv = (x, z) if floor else (-z if art else -x, y)
        if not floor:
            for j in (0, 1):
                lo = min(v.uv[j] for v in uv.data)
                hi = max(v.uv[j] for v in uv.data)
                for v in uv.data:
                    v.uv[j] = (v.uv[j] - lo) / (hi - lo)

    if bevel:
        mod = ob.modifiers.new("Edge radius", "BEVEL")
        mod.segments = 3
        mod.width = bevel
        mod.harden_normals = True
    return ob


def surface(
    color, rough=0.62, metal=0, texture=None, scale=(1, 1, 1), emit=0, floor_view=None
):
    spec = str((color, rough, metal, texture, scale, emit, floor_view))
    if spec in materials:
        return materials[spec]
    m = bpy.data.materials.new(str(len(materials)))
    materials[spec] = m
    if not m.node_tree:
        m.use_nodes = True
    tree = m.node_tree
    nodes = tree.nodes
    p = nodes.get("Principled BSDF")
    p.inputs["Base Color"].default_value = rgb(color)
    p.inputs["Roughness"].default_value = rough
    p.inputs["Metallic"].default_value = metal
    if emit:
        p.inputs["Emission Color"].default_value = rgb(color)
        p.inputs["Emission Strength"].default_value = emit
    if texture:
        coord = nodes.new("ShaderNodeTexCoord")
        mapping = nodes.new("ShaderNodeMapping")
        mapping.inputs["Scale"].default_value = scale
        tex = nodes.new("ShaderNodeTexImage")
        tex.image = bpy.data.images.load(
            str(Path(texture).resolve()), check_existing=True
        )
        tree.links.new(coord.outputs["UV"], mapping.inputs["Vector"])
        tree.links.new(mapping.outputs["Vector"], tex.inputs["Vector"])
        if floor_view or metal:
            mix = nodes.new("ShaderNodeMixRGB")
            mix.blend_type = "MULTIPLY"
            mix.inputs[0].default_value = 1
            if metal:
                gamma, tint = 1.58, rgb(color)
            else:
                # Approximate the different exposure of the same boards under each light rig.
                gamma, tint = (
                    (1.17, (0.795, 0.75, 0.785, 1))
                    if floor_view == 4
                    else (1.54, (1.23, 1.35, 1.32, 1))
                )
                finish = nodes.new("ShaderNodeMapRange")
                finish.inputs["From Max"].default_value = 0.5
                finish.inputs["To Min"].default_value = rough + 0.08
                finish.inputs["To Max"].default_value = rough - 0.11
                tree.links.new(tex.outputs["Color"], finish.inputs[0])
                tree.links.new(finish.outputs[0], p.inputs["Roughness"])
            mix.inputs[2].default_value = tint
            contrast = nodes.new("ShaderNodeGamma")
            contrast.inputs[1].default_value = gamma
            tree.links.new(tex.outputs["Color"], contrast.inputs[0])
            tree.links.new(contrast.outputs[0], mix.inputs[1])
            tree.links.new(mix.outputs[0], p.inputs["Base Color"])
        else:
            tree.links.new(tex.outputs["Color"], p.inputs["Base Color"])
        bump = nodes.new("ShaderNodeBump")
        bump.inputs["Distance"].default_value = 0.0012
        bump.inputs["Strength"].default_value = 0.53 if floor_view else 0.36
        tree.links.new(tex.outputs["Color"], bump.inputs["Height"])
        tree.links.new(bump.outputs["Normal"], p.inputs["Normal"])
    return m


def oak():
    m = surface(0xCEAB8C, 0.46).copy()
    tree = m.node_tree
    nodes = tree.nodes
    mapping = nodes.new("ShaderNodeMapping")
    mapping.inputs["Scale"].default_value = (15, 0.78, 19)
    tree.links.new(
        nodes.new("ShaderNodeTexCoord").outputs["Object"], mapping.inputs["Vector"]
    )
    tex = nodes.new("ShaderNodeTexNoise")
    tex.inputs["Detail"].default_value = 4
    tree.links.new(mapping.outputs["Vector"], tex.inputs["Vector"])
    mix = nodes.new("ShaderNodeMixRGB")
    mix.inputs[1].default_value = rgb(0xAE825D)
    mix.inputs[2].default_value = rgb(0xEECDB0)
    tree.links.new(tex.outputs[0], mix.inputs[0])
    tree.links.new(mix.outputs[0], nodes.get("Principled BSDF").inputs["Base Color"])
    return m


def planks():
    m = surface(0xF7F5F2).copy()
    tree = m.node_tree
    nodes = tree.nodes
    coord = nodes.new("ShaderNodeTexCoord")
    split = nodes.new("ShaderNodeSeparateXYZ")
    tree.links.new(coord.outputs["Object"], split.inputs[0])
    prev = split.outputs[0]
    # Long boards run with the ridge. Preserve the actual cut faces.
    for op, val in (
        ("MULTIPLY", math.pi / 0.133),
        ("SINE", 0),
        ("ABSOLUTE", 0),
        ("MULTIPLY", 17),
        ("MINIMUM", 1),
    ):
        node = nodes.new("ShaderNodeMath")
        node.operation = op
        node.inputs[1].default_value = val
        tree.links.new(prev, node.inputs[0])
        prev = node.outputs[0]
    color = nodes.new("ShaderNodeMixRGB")
    color.inputs[1].default_value = rgb(0x71685E)
    color.inputs[2].default_value = rgb(0xF7F5F2)
    tree.links.new(prev, color.inputs[0])
    shader = nodes.get("Principled BSDF")
    tree.links.new(color.outputs[0], shader.inputs["Base Color"])
    bump = nodes.new("ShaderNodeBump")
    bump.inputs["Distance"].default_value = 0.001
    tree.links.new(prev, bump.inputs["Height"])
    tree.links.new(bump.outputs[0], shader.inputs["Normal"])
    return m


materials = {}
print_maps = {}


def look(key, kind, index, color, tone, photo):
    if photo not in (4, 8, 10):
        from cycles_rooms import finish

        return finish(key, kind, index, color, photo, surface, planks, oak)
    if key in ("main.floor", "kitchen.passage.floor"):
        return surface(
            0xFFFFFF,
            0.47 if photo == 4 else 0.6,
            texture="engine/assets/wood_floor.webp",
            scale=(0.53, 0.46, 1),
            floor_view=photo,
        )
    if key == "kitchen.island":
        return surface(0xC4BEB4, 0.6)
    if key == "kitchen.counter":
        return surface(0xCEC7C0, 0.48)
    if key == "kitchen.return":
        return surface(0xBDB6B1, 0.48)
    if key == "office.shelves":
        return surface(0x27201E, 0.39, 0.38)
    if key == "office.window":
        return surface(0xE3D2AA)
    if key in (
        "entry.partition",
        "entry.header",
        "entry.upper",
        "entry.return",
        "p04.officeCrown",
        "p04.officereturn",
    ):
        return surface(0xB3ADA1)
    if key.startswith("entry.") and kind in ("door", "panel", "gable"):
        return surface(0xFFFBF7, emit=0.30)
    if key == "entry.pull":
        return surface(0x45423C, 0.16, 0.84)
    if kind == "sofa":
        return surface(0x343237 if index < 8 else 0x413E43, 0.82)
    if kind == "islandfront":
        return surface(0x968575 if index == 0 else 0xB8AB9E, 0.45)
    if key == "kitchen.drawerfront":
        return surface(0xB8AB9E, 0.45)
    if key == "kitchen.tall":
        return surface(0x767685, 0.42, 0.24)
    if key == "kitchen.passage.edge":
        return surface(0xCFA766)
    if kind == "roof":
        return planks()
    if kind == "fan" and index in (2, 3):
        return surface(0xDBD9D7 if index == 2 else 0x959290, 0.29, 0.38)
    if kind in ("beam", "gable", "fan"):
        return surface(0xF6F4F0)
    if key in (
        "dining.wall",
        "dining.rear",
        "kitchen.rear",
        "kitchen.east",
        "kitchen.gableBase",
        "kitchen.gableWest",
        "p08.hipBase",
        "kitchen.pier",
        "terrace.header",
        "terrace.pier",
        "dining.corner",
    ):
        return surface(0xECECE7)
    if key.startswith("dining.print"):
        return surface(0xFFFFFF, texture=print_maps[key])
    if key == "dining.skirting":
        return surface(0xF7F0E8)
    if key == "dining.basket":
        return surface(0x66452B)
    if key == "dining.plants":
        return surface(0x85634D)
    if key == "kitchen.book":
        return surface(0xE0DDDC)
    if key in ("kitchen.fridge.upper", "kitchen.fridge.lower"):
        return surface(
            0xBCADA5 if key.endswith("upper") else 0xCCC2BB,
            0.28,
            0.55,
            texture=print_maps["steel"],
        )
    if key.startswith("kitchen.fridge"):
        return surface(0x938984, 0.24, 0.58)
    if key in ("kitchen.espresso", "kitchen.mixer", "kitchen.kettle"):
        return surface(0x45433F, 0.23, 0.62)
    if key == "dining.table":
        return surface(0xFFFFFF, 0.43)
    if key == "dining.runner":
        return surface(0x817773, 0.84)
    if key == "dining.switch":
        return surface(0xB5AEA3)
    if key == "kitchen.utensils":
        return surface(0xA69B89)
    if key.startswith("kitchen.jar"):
        return surface(0x957046, 0.32, 0.12)
    if kind == "plant":
        return surface(0x536325 if index > 2 else 0x998366)
    if key in (
        "kitchen.top",
        "kitchen.island.left",
        "kitchen.island.end",
        "kitchen.shelf",
    ):
        return surface(0xB8A08C, 0.48)
    if key in (
        "dining.hutch",
        "kitchen.oven",
    ):
        return surface(0xEAE8E4, 0.43)
    if kind == "oven":
        return surface(0x252528 if tone < 1 else 0xAAAAAA, 0.22, 0.55)
    if kind == "hob":
        return surface(0x151515, 0.19, 0.45)
    if kind in ("tap", "petal"):
        return surface(0xC6C3BF, 0.18, 0.82)
    return surface(color)


def curtain(name, row, photo):
    from math import pi, sin

    _, x, y, z, w, h, d, *_ = row
    front = name.endswith("front")
    if photo == 4:
        front = True
        h = 2.415
        if name.endswith("north"):
            w -= 0.33
            z -= 0.047
            d *= 1.12
        else:
            x += 0.068
    elif not front:
        w += 0.28
        h -= 0.255
    else:
        z += 0.047
        h -= 0.258
    steps = 120
    vertices = []

    def sample(i, j):
        u = i / steps
        v = j / 18
        phase = 2 * pi * (u * round(w * 8) + 0.17 * sin(u * 17) * v + 0.12 * v)
        depth = 0.36 * sin(phase) + 0.09 * sin(phase * 2 + 0.72)
        drape = 0.056 * sin(u * 18 + v * 3) * (1 - v)
        return (
            x + d * depth + drape,
            y + h * v,
            z + w * (u - 0.5) + (0.064 * (1 - v) ** 4 if front else 0),
        )

    for j in range(18):
        for i in range(steps):
            a, b, c, e = (
                sample(i, j),
                sample(i + 1, j),
                sample(i + 1, j + 1),
                sample(i, j + 1),
            )
            vertices.extend((a, b, c, a, c, e))
    ob = mesh_for(
        name,
        vertices,
        surface(
            0xFDFCFB,
            0.85,
            emit=(3.2 if name.endswith("north") else 0.015)
            if photo == 4
            else (0.0 if photo == 10 else (0.065 if front else 6.5)),
        ),
        "cloth",
    )
    ob.modifiers.new("Linen", "SOLIDIFY").thickness = 0.001


def pillow(data, x, y, z, w, h, d, color, angle):
    tr = matrix(x, y, z, w, h, d, angle, 9)
    vertices = []
    for v in data["primitives"]["sphere"]:
        q = Vector([math.copysign(0.5 * abs(2 * c) ** 0.47, c) for c in v])
        vertices.append(tr @ q)
    mesh_for("Throw pillow", vertices, surface(color, 0.89), "cloth")


def build(data):
    v = data["view"]
    joint = data.get("joint", False)

    def box(name, x, y, z, w, h, d, color, rough=0.62, metal=0):
        tr = matrix(x, y, z, w, h, d, 0, 0)
        mesh_for(
            name,
            [tr @ Vector(point) for point in data["primitives"]["box"]],
            surface(color, rough, metal, emit=5.0 if name == "Voile" else 0),
            bevel=0.003,
        )

    if v["photo"] == 4:
        # Rear reveals are localized estimates. Leave the prior wall cuts intact.
        box("Voile", 6.99, 1.69, -6.986, 0.755, 1.37, 0.008, 0xFFFFFF)
        box("Side door head", 10.50, 2.325, -1.155, 0.128, 0.07, 0.95, 0xF3EDE7)
        box("Side door frame", 10.432, 1.258, -1.62, 0.025, 2.296, 0.044, 0xF8F8F6)
        box("Side door frame", 10.432, 1.258, -0.69, 0.025, 2.296, 0.044, 0xF8F8F6)
        box("Side door casing", 10.432, 2.38, -1.155, 0.025, 0.055, 0.963, 0xF8F8F6)
        box("Entry transom", 13, 2.9925, 1.274, 0.10, 1.175, 1.808, 0xF3EDE7)
        # Fill only the triangle over the existing gable, up to its crown.
        points = [
            (
                10.5 + x * 0.13,
                3.963 if y > 0 else 3.963 - 1.289 * (z + 0.5),
                -1.524 + 3.575 * z,
            )
            for x, y, z in data["primitives"]["box"]
        ]
        mesh_for("Office return infill", points, surface(0xB3ADA1))
        box("Voile", 5.982, 1.314, -1.23, 0.012, 2.41, 5.86, 0xFDF9F3)
        box("Voile", 5.982, 1.314, 2.69, 0.012, 2.41, 1.96, 0xFDF9F3)
        box("Voile", 5.982, 1.314, 6.53, 0.012, 2.41, 2.58, 0xFDF9F3)
    if v["photo"] == 10:
        box("Voile", 5.984, 1.31, -1.29, 0.012, 2.40, 2.58, 0xFFFFFF)
        box("Voile", 5.984, 1.31, 2.34, 0.012, 2.40, 1.12, 0xFFFFFF)
        box("Door leaf", 12.995, 1.34, 1.314, 0.06, 2.26, 1.90, 0x3C3936)
        for j in range(8):
            box(
                "Door pane",
                12.958,
                0.42 + j * 0.258,
                1.314,
                0.012,
                0.119,
                1.46,
                0xC6C7C6,
            )
        box("Door stile", 12.902, 1.34, 1.21, 0.1, 2.28, 0.096, 0x292727)
        box("Wall plate", 10.423, 1.80, -0.24, 0.021, 0.23, 0.19, 0xAAA399)
        box("Skirting", 10.416, 0.167, -0.212, 0.034, 0.115, 0.76, 0xAEA194)
        box("Side casing", 10.447, 1.24, -1.155, 0.04, 2.26, 0.95, 0xF0E9E6)
        box("Passage return", 8.29, 1.8, 9.88, 1, 3.38, 0.06, 0xDFCDB8)
        box("Wall light", 10.415, 2.289, -0.25, 0.05, 0.12, 0.08, 0x7E7266)
    if v["photo"] in (8, 10):
        box("Voile", 5.984, 1.32, 6.51, 0.016, 2.44, 2.58, 0xFBF8F4)
        box("Passage soffit", 8.29, 3.45, 9.03, 1.24, 0.05, 1.9, 0xEFE9DD)
        box("Passage header", 8.26, 3.50, 8.08, 0.88, 0.15, 0.12, 0xEBE6E0)
        wedge = [
            (x, 3.575 + (0.38 * (x - 7.82) / 0.88 if y > 0 else 0), 8.08 + 0.12 * z)
            for u, y, z in data["primitives"]["box"]
            for x in (8.26 + 0.88 * u,)
        ]
        mesh_for("Passage slope", wedge, surface(0xEBE6E0))

        box("West reveal", 7.76, 1.77, 9.03, 0.12, 3.32, 1.9, 0xEBE6E0)
        box("East reveal", 8.79, 1.77, 9.03, 0.12, 3.32, 1.9, 0xEBE6E0)
        box("Passage door", 7.863, 1.25, 8.95, 0.08, 2.28, 1.39, 0xBE8A48)
        box("Door jamb", 7.91, 1.25, 8.25, 0.04, 2.28, 0.08, 0xAF8445)
        box("Floor trim", 8.29, 0.16, 9.85, 1.05, 0.10, 0.02, 0xCBBAA8)

        if v["photo"] == 8:
            box("Countertop", 11.35, 1.01, 7.64, 3.21, 0.04, 0.75, 0xC2A78E)
        if not joint and v["photo"] == 8:
            box("Worktop", 12.49, 1.014, 6.67, 0.71, 0.04, 1.17, 0xC2A78E)
        box("Backsplash", 11.35, 1.11, 7.99, 3.21, 0.16, 0.04, 0xC2A78E)

        box("Skirting", 6.91, 0.165, 8.005, 1.82, 0.11, 0.03, 0xFCFCFC)
        box("Trim", 10.625, 0.165, 3.292, 0.196, 0.11, 0.169, 0xFFFFFF)
    detailed = set()
    if v["photo"] == 10:
        from cycles_living import ASSEMBLIES, botanical

        botanical(v, data, box, mesh_for, surface, matrix)
        detailed.update(("living.orchid", "living.orchidstand", "living.chest"))
        for _, builder, keys in ASSEMBLIES:
            builder(v, data, box, mesh_for, surface, matrix)
            detailed.update(keys)
    for k, r in v["objects"].items():
        if k in detailed:
            continue
        kind, x, y, z, w, h, d, yaw, roll = r[:9]
        base = matrix(x, y + h / 2, z, w, h, d, yaw, roll)
        if kind in ("meshchair", "meshstool"):
            from cycles_sling import build_sling

            build_sling(k, kind == "meshstool", base, surface, v["photo"])
            continue
        if v["photo"] == 4 and k == "office.chair":
            pillow(data, x, y + 0.49, z, w, 0.158, d, 0x161416, 0)
            pillow(data, x, y + 0.85, z - d * 0.32, 0.51, 0.57, 0.175, 0x161416, 0)
            box(
                "Desk chair back",
                x,
                y + 0.88,
                z - d * 0.29,
                0.378,
                0.193,
                0.092,
                0xFAF8EF,
            )
            for side in [-1, 1]:
                box(
                    "Arm", x + side * 0.276, y + 0.675, z, 0.064, 0.059, 0.385, 0x191619
                )
                box(
                    "Elbow",
                    x + side * 0.276,
                    y + 0.574,
                    z - 0.075,
                    0.06,
                    0.173,
                    0.06,
                    0x191619,
                )
        if joint and k == "kitchen.return":
            box("Worktop", x, y + h - 0.018, z, d + 0.05, 0.036, w, 0xC2A78E)
            # Side cabinet backing terminates at the end of the rear run.
            box(
                "Cabinet back",
                x + d / 2 + 0.012,
                y + 0.956,
                z,
                0.024,
                1.912,
                w,
                0xECE8E3,
            )
        if not joint and v["photo"] == 4 and k == "kitchen.island":
            top = v["objects"]["kitchen.top"]
            for sign in (-1, 1):
                tr = matrix(
                    x + sign * (w + 0.04) / 2, y + h / 2, top[3], 0.04, h, top[6], 0, 0
                )
                mesh_for(
                    "Island cheek",
                    [tr @ Vector(point) for point in data["primitives"]["box"]],
                    oak(),
                    bevel=0.003,
                )
        if not joint and v["photo"] == 4 and k == "dining.table":
            box("Runner", x, y + h + 0.001, z, 0.32, 0.002, d - 0.044, 0x938780)
        if k == "kitchen.tall":
            for j in range(1, 4):
                box(
                    "Reveal",
                    x - d / 2 - 0.002,
                    y + h * j / 4,
                    z,
                    0.004,
                    0.011,
                    w,
                    0x232128,
                )
                box(
                    "Handle",
                    x - d / 2 - 0.012,
                    y + h * (j + 0.45) / 4,
                    z - w * 0.35,
                    0.024,
                    0.114,
                    0.024,
                    0x27272F,
                    0.4,
                    0.53,
                )
        if v["photo"] == 4 and k == "office.shelves":
            for j, level in enumerate([0.024, 0.264, 0.506, 0.75]):
                for col in range(3):
                    if (j + col) % 3 == 1:
                        continue
                    box(
                        "Shelf contents",
                        x + w * (col - 1) / 3,
                        y + h * level + 0.09,
                        z,
                        0.247,
                        0.18,
                        0.236,
                        (0x735132, 0xF6EEE0, 0x2C2D2D)[(j * 2 + col) % 3],
                    )
        if v["photo"] == 4 and k == "kitchen.fan":
            base = base @ rotation(20 if joint else 53, 0)
        if v["photo"] == 4 and k == "office.desk":
            box("Desk mat", x + 0.13, y + h + 0.003, z, 0.638, 0.006, 0.372, 0x202121)
            box(
                "Desktop",
                x + 0.115,
                y + h + 0.14,
                z - 0.036,
                0.393,
                0.292,
                0.033,
                0x2C2D33,
            )
            box(
                "Screen",
                x + 0.115,
                y + h + 0.14,
                z - 0.018,
                0.347,
                0.222,
                0.006,
                0x6E6D83,
            )
        if v["photo"] == 4 and k == "entry.bench":
            for j in range(3):
                pillow(
                    data,
                    x - w * 0.32 + j * 0.37,
                    y + h + 0.16,
                    z - 0.03,
                    0.34,
                    0.34,
                    0.245,
                    0xF6F2EC if j else 0xB4A197,
                    j * 7,
                )
        if v["photo"] == 4 and k == "living.sofa":
            for j in range(5):
                pillow(
                    data,
                    x + 0.015,
                    y + h * 0.735,
                    z - 0.99 + j * 0.431,
                    0.265,
                    0.418,
                    0.435,
                    (0x2B2A2B, 0xA89B8E, 0x706E6B, 0xD0CCC6, 0x353333)[j],
                    (j - 2) * 8,
                )
        if k == "kitchen.fridge.upper":
            lower = v["objects"]["kitchen.fridge.lower"]
            bottom = lower[2] + lower[5]
            # A folded steel lip and recessed grip between the two doors.
            box(
                "Refrigerator trim",
                x,
                (bottom + y) / 2,
                z,
                lower[4],
                y - bottom,
                d,
                0x948D88,
                0.26,
                0.75,
            )
            box(
                "Refrigerator pull",
                x,
                y - 0.016,
                z - 0.019,
                0.71,
                0.062,
                0.055,
                0x131315,
            )
            box(
                "Folded lip",
                x,
                y + 0.064,
                z - 0.025,
                w,
                0.009,
                0.008,
                0x948D88,
                0.23,
                0.6,
            )
        if (joint and k == "kitchen.fan") or (v["photo"] == 10 and kind == "fan"):
            _, rx, ry, _, _, rh, _, _, tilt, *_ = v["objects"]["main.roof1"]
            angle = math.radians(tilt)
            ceiling = (
                ry + rh / 2 + (x - rx) * math.tan(angle) - rh / (2 * math.cos(angle))
            )
            stem = ceiling - y - h
            if stem < 0:
                raise ValueError("Fan crosses ceiling")
            box(
                "Fan extension",
                x,
                ceiling - stem / 2,
                z,
                0.025,
                stem + 0.012,
                0.025,
                0xF8F6F4,
            )
        if not joint and k == "kitchen.fan" and v["photo"] == 8:
            # The stem extends up to the sloped soffit of the supporting beam.
            _, rx, ry, rz, _, rh, rd, _, slope, *_ = v["objects"]["kitchen.rafter3"]
            angle = math.radians(slope)
            seat = ry + rh / 2 + (x - rx) * math.tan(angle) - rh / (2 * math.cos(angle))
            if abs(z - rz) > rd / 2 or seat < y + h:
                raise ValueError("Fan has no rafter above its anchor")
            stem = seat - (y + h)
            box(
                "Fan canopy",
                x,
                seat - stem / 2,
                z,
                0.045,
                stem + 0.021,
                0.045,
                0xFFFFFF,
            )
            base = base @ rotation(4, 0)
        if k == "dining.pot4":
            # The trailing end plant spills over the rim toward the window.
            for j in range(9):
                angle = 2.4 * j
                center = (
                    x + 0.07 * math.cos(angle),
                    y + h * 0.62 + 0.022 * math.sin(2 * angle),
                    z + 0.05 * math.sin(angle),
                )
                tr = matrix(*center, 0.067, 0.091, 0.048, math.degrees(angle), 57)
                mesh_for(
                    k,
                    [tr @ Vector(q) for q in data["primitives"]["sphere"]],
                    surface(0x718337),
                    "sphere",
                )
        if kind == "curtain" and v["photo"] in (4, 8, 10):
            curtain(k, r, v["photo"])
            continue
        if k == "kitchen.espresso":
            box(
                "Coffee housing",
                x,
                y + h / 2,
                z + 0.085,
                w,
                h,
                0.20,
                0x353230,
                0.21,
                0.56,
            )
            box("Drip tray", x, y + 0.02, z, w, 0.04, d, 0x635F59, 0.18, 0.75)
            box("Coffee controls", x, y + h - 0.08, z, w, 0.16, d, 0x999388, 0.25, 0.8)
            for off in (-0.12, 0, 0.12):
                box(
                    "Coffee dial",
                    x + off,
                    y + h - 0.07,
                    z - d / 2,
                    0.04,
                    0.045,
                    0.02,
                    0x222326,
                    0.19,
                    0.35,
                )
            box(
                "Spout",
                x,
                y + h - 0.23,
                z - 0.09,
                0.105,
                0.15,
                0.096,
                0x242321,
                0.12,
                0.5,
            )
            continue
        if k.startswith("kitchen.jar"):
            box("Lid", x, y + h + 0.008, z, w, 0.016, d, 0xC5B297, 0.26, 0.52)
        if k == "kitchen.book":
            box(
                "Cookbook",
                x - 0.02,
                y + h * 0.55,
                z - 0.026,
                w * 0.58,
                h * 0.68,
                0.009,
                0xBCBDBA,
            )
        if k == "kitchen.utensils":
            for i in range(4):
                box(
                    "Handle",
                    x - 0.045 + 0.03 * i,
                    y + h,
                    z + 0.025 * math.sin(i),
                    0.014,
                    0.22 + 0.04 * math.sin(i),
                    0.014,
                    0x544639,
                )
        if v["photo"] == 10 and k == "kitchen.shelf":
            for j in range(13):
                size = 0.085 + 0.04 * (j % 3)
                centre = x - 0.96 + j * 0.17
                tr = matrix(
                    centre, y + h + size * 0.76, z, 0.085, size * 1.52, 0.09, 0, 0
                )
                mesh_for(
                    "Jar",
                    [tr @ Vector(vtx) for vtx in data["primitives"]["cylinder"]],
                    surface((0x987754, 0xF0DED3, 0x312421)[j % 3]),
                    "cylinder",
                )
                box(
                    "Jar lid",
                    centre,
                    y + h + size * 1.52 + 0.008,
                    z,
                    0.089,
                    0.016,
                    0.09,
                    0x594638,
                )
        if k == "kitchen.shelf":
            box("Rack", 12.52, 2, z - 0.04, 0.76, 0.036, 0.22, 0xB29B80)
            for end in (12.16, 12.88):
                box("Upright", end, 1.93, z - 0.04, 0.022, 0.14, 0.22, 0x967A5A)
        if k == "dining.plants":
            box(
                "Shelf cleat",
                x,
                y + h / 2,
                z + d / 2 + 0.005,
                w - 0.03,
                h,
                0.012,
                0x85634D,
            )
        if k == "dining.hutch":
            box(
                "Hutch backing",
                x,
                y + 0.49,
                z + d / 2 - 0.014,
                w - 0.06,
                0.7,
                0.028,
                0x5F554D,
            )
            box("Hutch top", x, y + h - 0.015, z, w + 0.04, 0.03, d + 0.04, 0x916643)
            for side in (-1, 1):
                for end in (-1, 1):
                    box(
                        "Hutch leg",
                        x + side * (w / 2 - 0.026),
                        y + h / 2,
                        z + end * (d / 2 - 0.026),
                        0.052,
                        h - 0.01,
                        0.052,
                        0xF6F4EF,
                    )
            box("Hutch drawer", x, y + h - 0.08, z, w - 0.06, 0.10, d - 0.025, 0xEEE9E3)
            for level in (0.125, 0.44):
                box("Hutch shelf", x, y + level, z, w, 0.04, d, 0xEFECEA)
                if level < 0.2:
                    for j in range(9):
                        box(
                            "Books",
                            x - 0.11 + 0.048 * j,
                            y + level + 0.137,
                            z,
                            0.044,
                            0.234,
                            d * 0.8,
                            (0x513425, 0x714932, 0x352824)[j % 3],
                        )
                else:
                    for j in range(4):
                        box(
                            "Trays",
                            x + 0.10,
                            y + level + 0.04 + j * 0.038,
                            z,
                            0.49,
                            0.038,
                            d * 0.81,
                            (0x383734, 0x686864)[j % 2],
                        )
            continue
        if k == "dining.microwave":
            box(
                "Microwave glass",
                x + 0.048,
                y + h / 2,
                z - d / 2 - 0.006,
                0.392,
                0.212,
                0.018,
                0x676667,
            )
            box(
                "Microwave display",
                x - 0.231,
                y + h * 0.74,
                z - d / 2 - 0.006,
                0.079,
                0.049,
                0.018,
                0x333333,
            )
            for j in range(5):
                box(
                    "Microwave controls",
                    x - 0.231,
                    y + h * 0.26 + j * 0.02,
                    z - d / 2 - 0.004,
                    0.065,
                    0.007,
                    0.012,
                    0x666666,
                )
        color = data["finishes"][k][0]
        if k in data["cuts"]:
            a = data["cuts"][k]
            mesh_for(
                k,
                [tuple(a[j : j + 3]) for j in range(0, len(a), 3)],
                look(k, kind, 0, color, 1, v["photo"]),
            )
            continue
        for idx, (shape, u, t, s, width, height, depth, a, b, tone) in enumerate(
            data["parts"][kind]
        ):
            if (
                (v["photo"] == 4 or joint)
                and kind == "table"
                and idx >= 3
                and height > 0.85
            ):
                width *= 0.90
                depth *= 0.85
            if kind == "hob" and idx > 0:
                t += 0.38 * (t + 0.32)
                height *= 1.38
            if kind == "plant" and idx < 3:
                width *= 1.52
                depth *= 1.52
            if kind == "tree" and idx > 0:
                from cycles_rooms import canopy

                canopy(k, r, mesh_for, surface)
                break
            if kind == "bed" and idx >= 6:
                # The headboard defines the surveyed height. The top of the
                # duvet follows the underside of the pillows in each view.
                top = (v["objects"]["bedroom.pillows"][2] - y) / h - 0.5
                bottom = -0.15
                t, height = (
                    ((top + bottom - 0.08) / 2, top - bottom - 0.08)
                    if idx == 6
                    else (top - 0.04, 0.08)
                )
                shape = "cushion"
            tr = base @ matrix(u, t, s, width, height, depth, a, b)
            verts = [tr @ Vector(vec) for vec in data["primitives"][shape]]
            radius = (
                min(0.003, min(w * width, h * height, d * depth) * 0.15)
                if shape == "box"
                else 0
            )
            mat = look(k, kind, idx, color, tone, v["photo"])
            if v["photo"] == 4:
                if not joint and k == "dining.bowl":
                    tr = (
                        base
                        @ Matrix.Diagonal((0.76, 0.85, 0.69, 1))
                        @ matrix(u, t, s, width, height, depth, a, b)
                    )
                    verts = [tr @ Vector(vec) for vec in data["primitives"][shape]]
                if k in ("kitchen.island.left", "kitchen.island.end"):
                    mat = oak()
                if k == "kitchen.top":
                    mat = surface(0xA99178, 0.49)
                if k == "dining.table":
                    mat = surface(0xD7D5D3, 0.54)
                if k in ("living.fan", "office.fan", "kitchen.fan"):
                    mat = surface(
                        0xF9F7F6 if idx != 3 else 0xB8B8B8, 0.37, 0.12, emit=0.8
                    )
                if k.startswith("entry.leg"):
                    mat = surface(0xD2AE8F, 0.55)
                if k == "kitchen.siderack":
                    mat = surface(0x9E8169, 0.52)
                if k == "kitchen.east":
                    mat = surface(0xF4F0EC, emit=0.32)
                if k == "office.musicstand":
                    mat = surface(0x201C1E)
                if k.startswith("office.") and kind == "plant" and idx < 3:
                    mat = surface(0x7C4834)
                if k == "office.guitar":
                    mat = surface(0x713412)
                if k == "entry.door":
                    mat = surface(
                        0xFFFBF4 if idx else 0xBAB8B3, 0.48, emit=2.8 if idx else 1.2
                    )
                if k == "dining.bowl":
                    mat = surface(0xAEACA8, 0.14, 0.97)
                if kind == "sofa":
                    radius = 0.045
                    if k == "living.chaise" and idx in (5, 6, 7):
                        continue
            if v["photo"] == 10:
                if k in (
                    "entry.return",
                    "entry.header",
                    "entry.upper",
                    "entry.partition",
                ):
                    mat = surface(0x958D87)
                if k == "view10.consolewall":
                    mat = surface(0xD9CEC2)
                if k == "view10.fridgeline":
                    mat = surface(0x161315, 0.25)
                if k == "kitchen.fridge":
                    mat = surface(0x948888, 0.245, 0.65)
                if kind == "fan":
                    mat = surface(0xE1DCDC if idx != 3 else 0x918A89, 0.3, 0.23)
                    if idx >= 5 or idx == 4:
                        tr = base @ matrix(
                            u,
                            t if idx >= 5 else -0.382,
                            s,
                            width,
                            height * 0.41,
                            depth,
                            a,
                            b,
                        )
                        verts = [tr @ Vector(vec) for vec in data["primitives"][shape]]
            if kind in ("bed", "sofa", "toilet") and v["photo"] not in (4, 8, 10):
                radius = min(0.04, min(w * width, h * height, d * depth) * 0.24)
            mesh_for(k, verts, mat, shape, radius)


def area(name, location, target, width, height, power):
    light = bpy.data.lights.new(name, "AREA")
    light.energy = power
    light.shape = "RECTANGLE"
    light.size = width
    light.size_y = height
    ob = bpy.data.objects.new(name, light)
    bpy.context.scene.collection.objects.link(ob)
    ob.location = location
    ob.rotation_euler = (
        (Vector(target) - Vector(location)).to_track_quat("-Z", "Y").to_euler()
    )
    return ob


def camera(scene, v):
    x, y, z, yaw, pitch, fov, roll, *shift = v["pose"]
    dx, dy = shift or (0, 0)
    lens = bpy.data.cameras.new("Survey")
    lens.sensor_fit = "VERTICAL"
    lens.lens = lens.sensor_height / (2 * math.tan(fov / 2))
    lens.shift_x = -dx / v["height"]
    lens.shift_y = dy / v["height"]
    lens.clip_start = 0.025
    ob = bpy.data.objects.new("Survey", lens)
    scene.collection.objects.link(ob)
    ob.matrix_world = (
        Matrix.Translation((x, y, z))
        @ Matrix.Rotation(-yaw, 4, "Y")
        @ Matrix.Rotation(pitch, 4, "X")
        @ Matrix.Rotation(roll, 4, "Z")
    )
    scene.camera = ob


def check_camera(scene, checks):
    from bpy_extras.object_utils import world_to_camera_view

    bpy.context.view_layer.update()
    for point, expected in checks:
        q = world_to_camera_view(scene, scene.camera, Vector(point))
        px = (q.x * scene.render.resolution_x, (1 - q.y) * scene.render.resolution_y)
        if q.z <= 0 or math.dist(px, expected) > 0.01:
            raise ValueError(f"Camera mismatch at {point}: {px} versus {expected}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("input", type=Path)
    ap.add_argument("output", type=Path)
    ap.add_argument("--samples", type=int, default=5)
    ap.add_argument("--exposure", type=float, default=-1)
    args = ap.parse_args()
    data = json.loads(args.input.read_text())
    if data["view"]["photo"] not in range(1, 15) or args.samples < 1:
        raise ValueError("Unsupported room or sample count")
    bpy.ops.wm.read_factory_settings(use_empty=True)
    scene = bpy.context.scene
    scene.render.engine = "CYCLES"
    scene.cycles.samples = args.samples
    scene.cycles.use_denoising = True
    scene.cycles.max_bounces = 6
    scene.cycles.diffuse_bounces = 4
    scene.cycles.sample_clamp_indirect = 6
    scene.render.threads_mode = "FIXED"
    scene.render.threads = 16
    scene.render.resolution_x = data["view"]["width"]
    scene.render.resolution_y = data["view"]["height"]
    scene.render.resolution_percentage = 100
    scene.render.image_settings.file_format = "PNG"
    scene.view_settings.view_transform = "AgX"
    scene.view_settings.look = "AgX - Medium High Contrast"
    scene.view_settings.exposure = args.exposure
    scene.world = bpy.data.worlds.new("Daylight")
    scene.world.color = (0.7, 0.75, 0.8)
    camera(scene, data["view"])
    check_camera(scene, data["checks"])
    import sys

    sys.path.insert(0, str(Path(__file__).resolve().parent))
    print_maps.update(data["prints"])
    build(data)
    if data["view"]["photo"] == 4:
        area("Floor wash", (6.31, 1.55, 2.54), (8.53, 0.11, 2.75), 2.24, 1.21, 246)
        area("Hall fill", (11.25, 2.48, 1.62), (10.8, 1.04, 0.37), 1.86, 1.0, 95)
        area("Door spill", (8.9, 2.15, -1.86), (8.0, 0.14, -4), 1.74, 1.35, 90)
        area("Living windows", (6.26, 1.46, -1.24), (9, 1.4, -1.24), 2.25, 4.45, 285)
        area(
            "Kitchen daylight", (6.33, 1.48, 5.78), (9.48, 1.33, 4.78), 2.26, 2.46, 168
        )
        area("Terrace daylight", (6.32, 1.48, 2.85), (9.8, 1.76, 2.85), 2.25, 1.55, 102)
        area("Hall", (10.2, 2.64, 2.28), (11, 1.6, 0.42), 2.3, 1.8, 98)
        area("Kitchen bounce", (9.64, 2.75, 6.72), (9.68, 1.54, 4.42), 3.35, 2.18, 125)
        area("Office", (7.0, 1.78, -6.76), (7, 1.45, -4.45), 0.74, 1.34, 100)
    elif data["view"]["photo"] == 10:
        lighting_living()
    elif data["view"]["photo"] == 8:
        lighting_kitchen()
    else:
        from cycles_rooms import illuminate

        illuminate(data["view"]["photo"], scene, area)
    scene.render.filepath = str(args.output.absolute())
    bpy.ops.render.render(write_still=True)


def lighting_living():
    area("Kitchen terrace", (6.25, 1.65, 6.47), (9.5, 1.5, 6.75), 2.05, 2.25, 145)
    area("Curtain light", (6.27, 1.53, 2.11), (8.8, 0.28, 1.05), 1.52, 1.7, 102)
    area("Hall window", (12.84, 1.46, 1.32), (10.68, 1.33, 1.53), 1.8, 1.8, 144)
    area("Office light", (6.3, 1.7, -1.36), (9.5, 1.15, -1.32), 1.95, 2.22, 122)
    area("Top light", (8, 2.7, 2.62), (8, 4.8, 2.62), 3.2, 5.4, 75)
    area("Corridor", (8.28, 3.26, 8.5), (8.24, 0.14, 9.1), 0.65, 0.8, 26)
    area("Side spill", (6.2, 1.77, 2.2), (7.1, 0.14, 1.65), 1.3, 1.55, 73)
    area("Back fill", (7.5, 1.83, -3.6), (8.4, 0.75, -1.1), 2.8, 1.95, 92)
    # Align the long axis of the source with the vertical gaps in the curtains.
    ray = Vector((1, -0.82, -1.70)).normalized()
    width = ray.cross(Vector((0, 1, 0))).normalized()
    frame = Matrix((width, width.cross(ray), -ray)).transposed()
    for off, span, power in [
        (-0.46, 0.12, 14),
        (0.03, 0.29, 28),
        (0.64, 0.085, 12),
        (1.26, 0.186, 18),
        (1.57, 0.105, 15),
    ]:
        start = Vector((6.19, 1.14, 2.47 + off))
        ob = area("Sun through folds", start, start + ray, span, 1.89, power)
        ob.rotation_euler = frame.to_euler()
        ob.data.spread = 0.078
        ob.data.color = (1, 0.79, 0.6)


def lighting_kitchen():
    area("Narrow window", (10.02, 1.6, 2.4), (9.3, 1.7, 7.34), 0.24, 2.5, 19)
    area("Kitchen bounce", (10, 2.15, 4.42), (10, 4, 4.42), 4.5, 3, 54)
    area("Terrace", (6.27, 1.61, 6.53), (10, 1.5, 6.53), 2.45, 2.26, 183)
    area("Dining", (6.49, 1.54, 2.17), (10, 1.6, 3), 2.4, 1.6, 117)
    area("Passage", (8.3, 3.3, 8.6), (8.3, 0.1, 9.3), 0.8, 0.8, 23)
    area("Hall", (8.6, 2.48, 1.35), (9, 1.55, 5), 4, 2.2, 160)


if __name__ == "__main__":
    main()
