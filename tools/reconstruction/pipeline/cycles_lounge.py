"""Living's low, reclined sling chair. Coordinates are local to the floor contact."""

import math


def fit_lounge(objects):
    # Photo 10. Right feet at (858,699) and (868,671), top corners near
    # (787,552) and (857,557). The left front foot is behind the coffee table.
    floor = objects["main.floor"]
    objects["living.chair"] = [
        "chair",
        7.396,
        floor[2] + floor[5],
        1.61,
        0.624,
        0.723,
        0.723,
        181.8,
        0,
    ]


def build_lounge(view, data, box, mesh_for, surface, matrix):
    from mathutils import Vector

    _, x, y, z, w, h, d, yaw, roll = view["objects"]["living.chair"]
    frame = matrix(x, y, z, w, h, d, yaw, roll)
    enamel = surface(0x232226, 0.42, 0.23)
    canvas = surface(0x231E1F, 0.76)
    seat_fabric = surface(0x17151B, 0.83).copy()
    shader = seat_fabric.node_tree.nodes["Principled BSDF"]
    shader.inputs["Specular IOR Level"].default_value = 0.065

    def rail(a, b, thickness):
        verts = []
        for u, v, t in data["primitives"]["box"]:
            center = Vector(a).lerp(Vector(b), t + 0.5)
            verts.append(frame @ (center + Vector((u * thickness, v * thickness, 0))))
        mesh_for("Lounge stretcher", verts, enamel, bevel=0.002)

    # Cut the feet horizontally, including the splayed rear pair.
    for side in (-1, 1):
        u = 0.469 * side
        for foot, shoulder in ((0.468, 0.38), (-0.413, -0.205)):
            verts = []
            for i, j, k in data["primitives"]["box"]:
                t = j + 0.5
                center = foot + (shoulder - foot) * t
                verts.append(
                    frame @ Vector((u + i * 0.06, 0.469 * t, center + k * 0.058))
                )
            mesh_for("Lounge leg", verts, enamel, bevel=0.003)
        rail((u, 0.456, -0.22), (u, 0.455, 0.395), 0.055)

    for level, pos in ((0.307, 0.41), (0.438, 0.38), (0.448, -0.216)):
        tr = frame @ matrix(0, level, pos, 0.956, 0.045, 0.04, 0, 0)
        mesh_for(
            "Lounge tie",
            [tr @ Vector(v) for v in data["primitives"]["box"]],
            enamel,
            bevel=0.002,
        )

    def panel(name, point, material):
        # Bend each panel across the frame and roll its bound edges.
        verts = []
        for i in range(36):
            for j in range(24):
                a, b, c, e = (
                    frame @ Vector(point((i + u) / 18 - 1, (j + v) / 24))
                    for u, v in ((0, 0), (1, 0), (1, 1), (0, 1))
                )
                verts.extend((a, b, c, a, c, e))
        obj = mesh_for(name, verts, material, "cloth")
        obj.modifiers.new("Fabric", "SOLIDIFY").thickness = 0.007

    def back(u, t):
        rounded = 1 - math.sqrt(1 - min(1, max(0, (t - 0.85) / 0.15)) ** 2)
        r = 0.465 - 0.035 * t - 0.076 * rounded
        sag = (1 - u * u) * math.sin(math.pi * t)
        # Tension folds run up from the lower corners of the mesh.
        folds = 0.006 * math.sin(42 * t - 9 * u * u) * sag * (1 - t)
        return u * r, 0.46 + 0.525 * t, -0.202 - 0.245 * t - 0.078 * sag + folds

    def seat(u, t):
        return (
            u * 0.468,
            0.463 + 0.014 * t - 0.043 * (1 - u * u) * math.sin(math.pi * t),
            -0.211 + 0.613 * t,
        )

    panel("Black sling back", back, canvas)
    panel("Black sling seat", seat, seat_fabric)

    # One continuous U-shaped tube around the rounded back.
    import bpy

    path = [back(-1, i / 48) for i in range(49)]
    path.extend(back(1, i / 48) for i in reversed(range(49)))
    curve = bpy.data.curves.new("Lounge bow", "CURVE")
    curve.dimensions = "3D"
    curve.bevel_depth = 0.011
    curve.bevel_resolution = 3
    curve.use_fill_caps = True
    spine = curve.splines.new("POLY")
    spine.points.add(len(path) - 1)
    for q, p in zip(spine.points, path, strict=True):
        q.co = (*(frame @ Vector(p)), 1)
    curve.materials.append(enamel)
    obj = bpy.data.objects.new("Lounge bow", curve)
    bpy.context.scene.collection.objects.link(obj)
