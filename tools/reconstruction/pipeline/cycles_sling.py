"""Tubular frames and bowed fabric in the construction envelope of a dining chair."""

import math


def rear(seat, y):
    # Both curves are tangent at the seat.
    t = (y - seat) / (0.49 - seat if y >= seat else 0.5 + seat)
    return -0.302 - (0.143 if y >= seat else 0.158) * abs(t) ** 1.68


def profile(stool):
    """Rail centrelines, elliptic radii and section axes in normalized coordinates."""
    seat = 0.16 if stool else -0.008
    for side in (-0.465, 0.465):
        yield (
            "upright",
            [
                (side, y, rear(seat, y))
                for y in [-0.5 + 0.99 * i / 36 for i in range(37)]
            ],
            (0.020, 0.028),
            (0, 2),
        )
        yield "front", [(side, -0.5, 0.462), (side, seat, 0.41)], (0.02, 0.023), (0, 2)
        yield (
            "seat",
            [(side, seat - 0.012, -0.302), (side, seat - 0.012, 0.41)],
            (0.024, 0.021),
            (0, 1),
        )
        if stool:
            yield (
                "foot",
                [(side, -0.275, rear(seat, -0.275)), (side, -0.275, 0.445)],
                (0.015, 0.013),
                (0, 1),
            )
    if stool:
        for z in (rear(seat, -0.275), 0.445):
            yield (
                "foot",
                [(-0.465, -0.275, z), (0.465, -0.275, z)],
                (0.012, 0.02),
                (1, 2),
            )
    for z in (-0.302, 0.41):
        yield (
            "seat",
            [(-0.465, seat - 0.012, z), (0.465, seat - 0.012, z)],
            (0.018, 0.018),
            (1, 2),
        )
    for t in (0.049, 0.838 if stool else 0.756):
        y = seat + t * (0.49 - seat)
        yield (
            "brace",
            [
                (
                    0.465 * u,
                    y - 0.014 * (1 - u * u),
                    rear(seat, y) - 0.013 - 0.044 * (1 - u * u),
                )
                for u in [j / 16 - 1 for j in range(33)]
            ],
            (0.010, 0.014),
            (1, 2),
        )


def sling(stool, back):
    seat = 0.16 if stool else -0.008
    for j in range(25):
        t = j / 24
        for i in range(33):
            u = i / 16 - 1
            if back:
                y = seat + 0.023 + t * (0.469 - seat)
                yield (
                    0.455 * u,
                    y - 0.011 * (1 - u * u),
                    rear(seat, y) - 0.033 * (1 - u * u),
                )
            else:
                yield (
                    0.455 * u,
                    seat + 0.006 - 0.017 * (1 - u * u) * math.sin(math.pi * t),
                    -0.311 + 0.74 * t,
                )


def weave(surface, stool, name, photo):
    tone = 0x5D5956 if stool else 0x5A585A
    if name == "dining.south":
        tone = 0x414044 if photo == 4 else 0x787779
    if name == "dining.west" and photo == 4:
        tone = 0x3D3A3C
    m = surface(tone, 0.62, 0.14).copy()
    tree = m.node_tree
    nodes = tree.nodes
    shader = nodes.get("Principled BSDF")
    coord = nodes.new("ShaderNodeTexCoord")
    mapping = nodes.new("ShaderNodeMapping")
    mapping.inputs["Scale"].default_value = (1, 0.008, 0.034)
    tree.links.new(coord.outputs["Generated"], mapping.inputs["Vector"])
    fibres = nodes.new("ShaderNodeTexNoise")
    fibres.inputs["Scale"].default_value = 142
    fibres.inputs["Detail"].default_value = 2
    tree.links.new(mapping.outputs[0], fibres.inputs["Vector"])
    tone = nodes.new("ShaderNodeValToRGB")
    col = shader.inputs["Base Color"].default_value[:3]
    for endpoint, pos, factor in zip(
        tone.color_ramp.elements, (0.33, 0.67), (0.68, 1.32), strict=True
    ):
        endpoint.position = pos
        endpoint.color = (*[v * factor for v in col], 1)
    tree.links.new(fibres.outputs[0], tone.inputs[0])
    tree.links.new(tone.outputs[0], shader.inputs["Base Color"])
    bump = nodes.new("ShaderNodeBump")
    bump.inputs["Distance"].default_value = 0.000075
    bump.inputs["Strength"].default_value = 0.32
    tree.links.new(fibres.outputs[0], bump.inputs["Height"])
    tree.links.new(bump.outputs[0], shader.inputs["Normal"])
    return m


def build_sling(name, stool, base, surface, photo):
    import bpy
    from mathutils import Vector

    def insert(label, points, faces, material):
        mesh = bpy.data.meshes.new(name)
        mesh.from_pydata([base @ Vector(p) for p in points], [], faces)
        mesh.update()
        for face in mesh.polygons:
            face.use_smooth = len(face.vertices) == 4
        mesh.materials.append(material)
        ob = bpy.data.objects.new(name + "." + label, mesh)
        bpy.context.scene.collection.objects.link(ob)
        return ob

    metal = surface(0x26252B, 0.32, 0.54)
    for label, path, radii, axes in profile(stool):
        count = 16
        verts = []
        faces = []
        for i, p in enumerate(path):
            for j in range(count):
                a = math.tau * j / count
                xyz = list(p)
                for axis, r, t in zip(
                    axes, radii, (math.cos(a), math.sin(a)), strict=True
                ):
                    xyz[axis] += r * t
                verts.append(xyz)
                if i:
                    b = i * count + j
                    c = i * count + (j + 1) % count
                    faces.append((b - count, c - count, c, b))
        faces.extend(
            [list(reversed(range(count))), list(range(len(verts) - count, len(verts)))]
        )
        if axes == (0, 2):
            faces = [f[::-1] for f in faces]
        insert(label, verts, faces, metal)
    fabric = weave(surface, stool, name, photo)
    for back in (False, True):
        faces = [
            (k, k + 1, k + 34, k + 33)
            for j in range(24)
            for i in range(32)
            for k in (j * 33 + i,)
        ]
        cloth = insert("back" if back else "seat", sling(stool, back), faces, fabric)
        cloth.modifiers.new("Binding", "SOLIDIFY").thickness = 0.0028
