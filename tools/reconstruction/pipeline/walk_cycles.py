"""Render the distributed walk mesh with indirect and specular transport (bpy)."""

import argparse
import gzip
import json
import math
import sys
from pathlib import Path

import bpy
import numpy as np
from mathutils import Matrix, Vector

sys.path.insert(0, str(Path(__file__).resolve().parent))
from cycles_render import area, camera

MAPS = {
    "floor": ("wood_floor", 0.33, 1),
    "tile": ("concrete_tiles", 0.38, 0.45),
    "stone": ("marble_01", 0.7, 0.45),
    "marble": ("marble_01", 0.58, 0.55),
    "timber": ("fine_grained_wood", 0.95, 0.48),
    "linen": ("rough_linen", 2.65, 0.47),
    "cane": ("rough_linen", 1.7, 0.65),
    "velvet": ("ribbed_corduroy", 1.6, 0.43),
    "plaster": ("white_stucco", 0.55, 0.09),
    "grass": ("grass_ground", 0.25, 1),
    "slate": ("grey_roof_tiles_02", 0.45, 0.85),
    "bathTile": ("concrete_tiles", 0.48, 0.18),
}


def material(folder, name):
    mat = bpy.data.materials.new(name)
    nodes = mat.node_tree.nodes
    link = mat.node_tree.links.new
    shader = next(n for n in nodes if n.type == "BSDF_PRINCIPLED")
    attr = nodes.new("ShaderNodeVertexColor")
    attr.layer_name = "Pigment"
    colour = attr.outputs["Color"]
    if name == "paisley":
        MAPS["paisley"] = ("paisley", 1, 1)
    if name in MAPS or name.startswith("art"):
        artwork = name.startswith("art")
        file, scale, factor = (name[3:], 1, 1) if artwork else MAPS[name]
        image = nodes.new("ShaderNodeTexImage")
        image.image = bpy.data.images.load(
            str(
                (
                    folder
                    / (file + (".png" if artwork or name == "paisley" else ".webp"))
                ).resolve()
            ),
            check_existing=True,
        )
        uv = nodes.new("ShaderNodeTexCoord")
        repeat = nodes.new("ShaderNodeVectorMath")
        repeat.operation = "SCALE"
        repeat.inputs["Scale"].default_value = scale
        link(uv.outputs["UV"], repeat.inputs[0])
        link(repeat.outputs[0], image.inputs[0])
        mix = nodes.new("ShaderNodeMixRGB")
        mix.blend_type = "MULTIPLY"
        mix.inputs[0].default_value = factor
        link(colour, mix.inputs[1])
        link(image.outputs[0], mix.inputs[2])
        colour = mix.outputs[0]
        if not artwork:
            bump = nodes.new("ShaderNodeBump")
            bump.inputs["Strength"].default_value = 0.35
            bump.inputs["Distance"].default_value = 0.018 if name == "grass" else 0.0025
            link(image.outputs[0], bump.inputs["Height"])
            link(bump.outputs[0], shader.inputs["Normal"])
    link(colour, shader.inputs["Base Color"])
    shader.inputs["Metallic"].default_value = {"metal": 0.57, "steel": 0.92}.get(
        name, 0
    )
    shader.inputs["Roughness"].default_value = {
        "floor": 0.34,
        "metal": 0.28,
        "ceramic": 0.22,
        "steel": 0.1,
        "water": 0.09,
        "marble": 0.33,
        "screen": 0.15,
    }.get(name, 0.7)
    if name in ("sheer", "glass"):
        shader.inputs["Alpha"].default_value = 0.075 if name == "glass" else 0.64
    if name == "frost":
        shader.inputs["Emission Color"].default_value = (1, 0.95, 0.88, 1)
        shader.inputs["Emission Strength"].default_value = 3.8
    if name == "water":
        noise = nodes.new("ShaderNodeTexNoise")
        noise.inputs["Scale"].default_value = 42
        bump = nodes.new("ShaderNodeBump")
        bump.inputs["Distance"].default_value = 0.012
        link(noise.outputs[0], bump.inputs["Height"])
        link(bump.outputs[0], shader.inputs["Normal"])
    return mat


def import_mesh(scene, folder):
    meta = json.loads((folder / "villa.json").read_text())
    buf = gzip.decompress((folder / "villa.bin.gz").read_bytes())
    offset = 0
    materials = {}
    doors = []
    objects = []
    for draw in meta["draws"]:
        n = draw["count"]
        size = draw["size"]
        vertices = np.frombuffer(buf, "<f4", 3 * n, offset)
        uv = np.frombuffer(buf, "<f4", 2 * n, offset + 12 * n).reshape(n, 2)
        normals = (
            np.frombuffer(buf, "i1", 3 * n, offset + 20 * n).reshape(n, 3).astype("f")
            / 127
        )
        colour = np.frombuffer(buf, "u1", 3 * n, offset + 23 * n).reshape(n, 3)
        offset = (offset + n * 29 + 3) & ~3
        index = np.frombuffer(buf, "<i4", size, offset)
        offset += 4 * size
        if draw["group"] in ("service", "cut"):
            objects.append(None)
            continue
        name = draw["finish"]
        mesh = bpy.data.meshes.new(name)
        mesh.vertices.add(n)
        mesh.vertices.foreach_set("co", vertices)
        mesh.loops.add(size)
        mesh.loops.foreach_set("vertex_index", index)
        mesh.polygons.add(size // 3)
        mesh.polygons.foreach_set("loop_start", np.arange(0, size, 3, dtype="i"))
        mesh.update(calc_edges=True)
        mesh.polygons.foreach_set("use_smooth", np.ones(size // 3, dtype=bool))
        mesh.normals_split_custom_set_from_vertices(normals)
        attr = mesh.color_attributes.new("Pigment", "FLOAT_COLOR", "POINT")
        rgba = np.ones((n, 4), "f")
        rgba[:, :3] = (colour / 255.0) ** 2
        attr.data.foreach_set("color", rgba.ravel())
        mesh.uv_layers.new().data.foreach_set("uv", uv[index].ravel())
        obj = bpy.data.objects.new(name, mesh)
        scene.collection.objects.link(obj)
        objects.append(obj)
        if name not in materials:
            materials[name] = material(folder, name)
        mesh.materials.append(materials[name])
        if draw["group"] == "entrance":
            doors.append(obj)
    if offset != len(buf):
        raise ValueError("Incomplete geometry")
    return doors, objects


def illuminate(scene, folder):
    scene.world = bpy.data.worlds.new("Tropical daylight")
    background = next(n for n in scene.world.node_tree.nodes if n.type == "BACKGROUND")
    nodes = scene.world.node_tree.nodes
    link = scene.world.node_tree.links.new
    # Y is vertical in the site coordinate system.
    coords = nodes.new("ShaderNodeTexCoord")
    rotate = nodes.new("ShaderNodeVectorRotate")
    rotate.inputs["Axis"].default_value = (1, 0, 0)
    rotate.inputs["Angle"].default_value = math.pi / 2
    link(coords.outputs["Generated"], rotate.inputs["Vector"])
    sky = nodes.new("ShaderNodeTexEnvironment")
    sky.image = bpy.data.images.load(str((folder / "table_mountain_1.webp").resolve()))
    sky.image.colorspace_settings.name = "Non-Color"
    link(rotate.outputs["Vector"], sky.inputs["Vector"])
    rays = nodes.new("ShaderNodeLightPath")
    mix = nodes.new("ShaderNodeMixRGB")
    mix.inputs[1].default_value = (0.52, 0.62, 0.74, 1)
    link(rays.outputs["Is Camera Ray"], mix.inputs[0])
    # A separate display gain brightens the low-dynamic-range sky without
    # multiplying the irradiance used for indoor transport.
    gain = nodes.new("ShaderNodeMixRGB")
    gain.blend_type = "MULTIPLY"
    gain.inputs[0].default_value = 1
    gain.inputs[2].default_value = (3.2, 4.6, 6.8, 1)
    link(sky.outputs[0], gain.inputs[1])
    link(gain.outputs[0], mix.inputs[2])
    link(mix.outputs[0], background.inputs["Color"])
    background.inputs["Strength"].default_value = 1.4
    light = bpy.data.lights.new("Sun", "SUN")
    light.energy = 5.8
    light.angle = math.radians(3)
    sun = bpy.data.objects.new("Sun", light)
    scene.collection.objects.link(sun)
    sun.rotation_euler = Vector((24, -10, -12)).to_track_quat("-Z", "Y").to_euler()
    for z, w in [
        (-9.475, 2.12),
        (-3.505, 1.12),
        (-0.115, 0.39),
        (2.52, 1.6),
        (6.42, 2.23),
        (10.14, 1.8),
    ]:
        area("Terrace", (6.19, 1.57, z), (9.1, 1.48, z), w, 1.82, w * 64)
    for x, y, z, dx, dz, power in [
        (14.6, 1.9, -2, 0, 0, 80),
        (12.87, 1.72, -10.42, -1, 0, 180),
        (12.82, 1.63, 1.5, -1, 0, 225),
        (11.78, 1.7, 11.85, 0, -1, 210),
        (14, 1.65, -0.76, 0, -1, 97),
        (15.1, 2.76, 6.7, 0, 0, 90),
    ]:
        area("Window", (x, y, z), (x + dx, y - 0.1, z + dz), 1.2, 1.2, power)
    area("Porch bounce", (15.75, 2.68, 2.45), (13, 1.48, 1.28), 3.5, 2.4, 175)
    area("Bedroom bounce", (8.5, 2.83, -9.12), (8, 1, -10.5), 2, 1.8, 95)
    for x, y, z in [(9.65, 1.17, -11.05), (6.5, 1.17, -11.05), (12.13, 1.56, 0.56)]:
        lamp = area("Lamp", (x, y, z), (x, y - 0.3, z), 0.23, 0.23, 6)
        lamp.data.color = (1, 0.62, 0.29)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("folder", type=Path)
    parser.add_argument("dest", type=Path)
    parser.add_argument("photos", type=int, nargs="*")
    parser.add_argument("--samples", type=int, default=16)
    parser.add_argument("--bake", action="store_true")
    args = parser.parse_args()
    args.dest.mkdir(exist_ok=True, parents=True)
    site = json.loads((args.folder / "tour.json").read_text())
    plan = json.loads((args.folder / "layout.json").read_text())
    if (
        not bpy.ops.wm.read_factory_settings.poll()
        or "FINISHED" not in bpy.ops.wm.read_factory_settings(use_empty=True)
    ):
        raise RuntimeError("Cannot initialize Blender")
    scene = bpy.context.scene
    scene.render.engine = "CYCLES"
    scene.cycles.samples = args.samples
    scene.cycles.use_denoising = True
    scene.cycles.max_bounces = 7
    scene.cycles.diffuse_bounces = 5
    scene.cycles.sample_clamp_indirect = 8
    scene.render.resolution_percentage = 100
    scene.render.use_persistent_data = True
    scene.view_settings.view_transform = "AgX"
    scene.view_settings.look = "AgX - Medium High Contrast"
    scene.render.image_settings.file_format = "PNG"
    doors, objects = import_mesh(scene, args.folder)
    illuminate(scene, args.folder)
    _, x, _, z, w, *_ = site["objects"]["entrance"]
    pivot = Matrix.Translation((x, 0, z - w / 2))
    if args.bake:
        camera(scene, {"pose": plan["cameras"]["10"]["site"], "height": 420})
        for ob in doors:
            ob.hide_render = True
        bpy.data.objects["Sun"].hide_render = True
        meta = json.loads((args.folder / "villa.json").read_text())
        scene.render.bake.target = "VERTEX_COLORS"
        for ob in objects:
            if ob is None or ob.hide_render:
                continue
            ob.select_set(True)
            bpy.context.view_layer.objects.active = ob
            c = ob.data.color_attributes.new("Irradiance", "FLOAT_COLOR", "POINT")
            ob.data.color_attributes.active_color = c
        if not bpy.ops.object.bake.poll() or "FINISHED" not in bpy.ops.object.bake(
            type="DIFFUSE", pass_filter={"DIRECT", "INDIRECT"}
        ):
            raise RuntimeError("Cannot bake vertex light")
        with gzip.open(args.dest / "light.gz", "wb") as f:
            for ob, draw in zip(objects, meta["draws"], strict=True):
                rgb = np.zeros((draw["count"], 4), "f")
                if ob is not None and not ob.hide_render:
                    ob.data.color_attributes["Irradiance"].data.foreach_get(
                        "color", rgb.ravel()
                    )
                    if not np.isfinite(rgb).all():
                        raise ValueError("Invalid transport for " + ob.name)
                    # Average only adjacent vertices. Creases are split in the exported mesh.
                    faces = np.empty(len(ob.data.loops), "i")
                    ob.data.loops.foreach_get("vertex_index", faces)
                    edges = faces.reshape(-1, 3)
                    counts = np.maximum(1, np.bincount(faces, minlength=len(rgb)))
                    for channel in range(3):
                        values = rgb[:, channel]
                        values[:] = values.clip(0, 4)
                        for _ in range(6):
                            means = values[edges].mean(axis=1)
                            smooth = (
                                np.bincount(
                                    faces, np.repeat(means, 3), minlength=len(rgb)
                                )
                                / counts
                            )
                            values[:] = 0.32 * values + 0.68 * smooth
                f.write(
                    np.rint(np.sqrt(rgb[:, :3].clip(0, 4)) * 127.5)
                    .astype("u1")
                    .tobytes()
                )
        return
    for i in args.photos or range(1, 15):
        pose = plan["cameras"][str(i)]["site"]
        for ob in doors:
            ob.matrix_world = (
                pivot
                @ Matrix.Rotation(math.pi / 2 if pose[0] < 14.95 else 0, 4, "Y")
                @ pivot.inverted()
            )
        image = bpy.data.images.load(str((args.folder / f"1018-{i:02}.webp").resolve()))
        width, height = image.size
        bpy.data.images.remove(image)
        camera(scene, {"pose": pose, "height": height})
        scene.render.resolution_y = 420
        scene.render.resolution_x = round(420 * width / height)
        # A shaded porch, sunlit garden and interior need different metering.
        scene.view_settings.exposure = -0.88 if i == 1 else -0.29 if i == 9 else -0.60
        scene.render.filepath = str((args.dest / f"{i}.png").resolve())
        if not bpy.ops.render.render.poll() or "FINISHED" not in bpy.ops.render.render(
            write_still=True
        ):
            raise RuntimeError("Cycles rendering failed")


if __name__ == "__main__":
    main()
