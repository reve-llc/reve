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
    if floor or art or steel:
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


def surface(color, rough=0.62, metal=0, texture=None, scale=(1, 1, 1), emit=0):
    spec = str((color, rough, metal, texture, scale, emit))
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
        if "wood_floor" in texture or metal:
            mix = nodes.new("ShaderNodeMixRGB")
            mix.blend_type = "MULTIPLY"
            mix.inputs[0].default_value = 1
            mix.inputs[2].default_value = rgb(color) if metal else (0.68, 0.65, 0.67, 1)
            contrast = nodes.new("ShaderNodeGamma")
            contrast.inputs[1].default_value = 1.58 if metal else 1.45
            tree.links.new(tex.outputs["Color"], contrast.inputs[0])
            tree.links.new(contrast.outputs[0], mix.inputs[1])
            tree.links.new(mix.outputs[0], p.inputs["Base Color"])
        else:
            tree.links.new(tex.outputs["Color"], p.inputs["Base Color"])
        bump = nodes.new("ShaderNodeBump")
        bump.inputs["Distance"].default_value = 0.0012
        bump.inputs["Strength"].default_value = 0.36
        tree.links.new(tex.outputs["Color"], bump.inputs["Height"])
        tree.links.new(bump.outputs["Normal"], p.inputs["Normal"])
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


def look(key, kind, index, color, tone):
    if key in ("main.floor", "kitchen.passage.floor"):
        return surface(
            0xFFFFFF,
            0.6,
            texture="engine/assets/wood_floor.webp",
            scale=(0.53, 0.46, 1),
        )
    if key == "kitchen.island":
        return surface(0xC4BEB4, 0.6)
    if key == "kitchen.counter":
        return surface(0xCEC7C0, 0.48)
    if key == "kitchen.return":
        return surface(0xBDB6B1, 0.48)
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
    if key == "dining.south" and tone >= 0.3:
        return surface(0x858585)
    if kind in ("meshchair", "meshstool"):
        return surface(
            0x222127 if tone < 0.3 else (0x696664 if kind == "meshstool" else 0x626062),
            0.54,
            0.15,
        )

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


def curtain(name, row):
    from math import pi, sin

    _, x, y, z, w, h, d, *_ = row
    front = name.endswith("front")
    if not front:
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
        name, vertices, surface(0xFDFCFB, 0.85, emit=0.065 if front else 6.5), "cloth"
    )
    ob.modifiers.new("Linen", "SOLIDIFY").thickness = 0.001


def build(data):
    v = data["view"]

    def box(name, x, y, z, w, h, d, color, rough=0.62, metal=0):
        tr = matrix(x, y, z, w, h, d, 0, 0)
        mesh_for(
            name,
            [tr @ Vector(point) for point in data["primitives"]["box"]],
            surface(color, rough, metal, emit=5.0 if name == "Voile" else 0),
            bevel=0.003,
        )

    if v["photo"] == 8:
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

        box("Countertop", 11.35, 1.01, 7.64, 3.21, 0.04, 0.75, 0xC2A78E)
        box("Worktop", 12.49, 1.014, 6.67, 0.71, 0.04, 1.17, 0xC2A78E)
        box("Backsplash", 11.35, 1.11, 7.99, 3.21, 0.16, 0.04, 0xC2A78E)

        box("Skirting", 6.91, 0.165, 8.005, 1.82, 0.11, 0.03, 0xFCFCFC)
        box("Trim", 10.625, 0.165, 3.292, 0.196, 0.11, 0.169, 0xFFFFFF)
    for k, r in v["objects"].items():
        kind, x, y, z, w, h, d, yaw, roll = r[:9]
        base = matrix(x, y + h / 2, z, w, h, d, yaw, roll)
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
        if k == "kitchen.fan":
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
        if kind == "curtain":
            curtain(k, r)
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
                look(k, kind, 0, color, 1),
            )
            continue
        for idx, (shape, u, t, s, width, height, depth, a, b, tone) in enumerate(
            data["parts"][kind]
        ):
            if kind == "hob" and idx > 0:
                t += 0.38 * (t + 0.32)
                height *= 1.38
            if kind == "plant" and idx < 3:
                width *= 1.52
                depth *= 1.52
            tr = base @ matrix(u, t, s, width, height, depth, a, b)
            verts = [tr @ Vector(vec) for vec in data["primitives"][shape]]
            radius = (
                min(0.003, min(w * width, h * height, d * depth) * 0.15)
                if shape == "box"
                else 0
            )
            mesh_for(k, verts, look(k, kind, idx, color, tone), shape, radius)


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
    if data["view"]["photo"] != 8 or args.samples < 1:
        raise ValueError("Only the calibrated kitchen rig is available")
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
    print_maps.update(data["prints"])
    build(data)
    area("Narrow window", (10.02, 1.6, 2.4), (9.3, 1.7, 7.34), 0.24, 2.5, 19)
    area("Kitchen bounce", (10, 2.15, 4.42), (10, 4, 4.42), 4.5, 3, 54)
    area("Terrace", (6.27, 1.61, 6.53), (10, 1.5, 6.53), 2.45, 2.26, 183)
    area("Dining", (6.49, 1.54, 2.17), (10, 1.6, 3), 2.4, 1.6, 117)
    area("Passage", (8.3, 3.3, 8.6), (8.3, 0.1, 9.3), 0.8, 0.8, 23)
    area("Hall", (8.6, 2.48, 1.35), (9, 1.55, 5), 4, 2.2, 160)
    scene.render.filepath = str(args.output.absolute())
    bpy.ops.render.render(write_still=True)


if __name__ == "__main__":
    main()
