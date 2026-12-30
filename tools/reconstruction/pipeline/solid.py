"""Depth-tested diagnostic rendering of the same primitives used by Three.js."""

import json
import subprocess
from functools import lru_cache

import numpy as np
from construction import parts
from embreex.mesh_construction import TriangleMesh
from embreex.rtcore_scene import EmbreeScene
from perspective import rays
from roof_joints import clipped_solid
from scipy.spatial.transform import Rotation


@lru_cache(None)
def primitives():
    # Keep the curved primitives and their tessellation identical across renderers.
    program = """import * as T from 'three';
    import {primitives} from './studio/geometry-first/shapes.js';
    const data = {};
    for (const [key, g] of Object.entries(primitives(T))) {
      data[key] = Array.from((g.index ? g.toNonIndexed() : g).attributes.position.array);
    }
    console.log(JSON.stringify(data));"""
    result = json.loads(
        subprocess.check_output(["node", "--input-type=module", "-e", program])
    )
    return {k: np.array(v).reshape(-1, 3) for k, v in result.items()}


@lru_cache(None)
def model(kind, recipe=None):
    mesh = []
    for shape, x, y, z, w, h, d, yaw, roll, _ in recipe or parts(kind):
        r = Rotation.from_euler("YZ", [yaw, roll], degrees=True)
        mesh.append(r.apply(primitives()[shape] * [w, h, d]) + [x, y, z])
    return np.concatenate(mesh)


@lru_cache(2048)
def triangles(record, recipe=None):
    if record[0] in ("panel", "roof", "beam") and len(record) > 9:
        return clipped_solid(record)[3].astype("f")
    kind, x, y, z, w, h, d, yaw, roll = record
    r = Rotation.from_euler("YZ", [yaw, roll], degrees=True)
    return (
        (r.apply(model(kind, recipe) * [w, h, d]) + [x, y + h / 2, z])
        .astype("f")
        .reshape(-1, 3, 3)
    )


class Camera:
    def __init__(self, pose, shape, native, recipes=None):
        self.recipes = {k: tuple(map(tuple, v)) for k, v in (recipes or {}).items()}
        self.shape = shape
        uv = np.indices(shape)[::-1].reshape(2, -1).T + 0.5
        self.directions = np.ascontiguousarray(
            rays(pose, native, uv * np.divide(native[:2][::-1], shape[::-1])), dtype="f"
        )
        self.origins = np.full_like(self.directions, pose[:3])

    def component(self, key, component):
        # The table recipe emits the +X/+Z leg last. Retain occlusion by
        # testing the actual first hit rather than the isolated component.
        if component != "front-right-leg" or self.objects[key][0] != "table":
            raise ValueError(f"Unknown component {key}/{component}")
        end = self.ends[key]
        return (self.hits >= end - len(primitives()["box"]) // 3) & (self.hits < end)

    def render(self, objects, glass=False):
        meshes = [
            triangles(tuple(obj), self.recipes[obj[0]] if self.recipes else None)
            if glass or obj[0] != "glass"
            else np.empty((0, 3, 3), "f")
            for obj in objects.values()
        ]
        if not any(len(m) for m in meshes):
            return np.zeros(self.shape, dtype="uint16")
        scene = EmbreeScene()
        _mesh = TriangleMesh(scene, np.concatenate(meshes))
        hits = scene.run(self.origins, self.directions)
        if not glass:
            self.ends = dict(
                zip(objects, np.cumsum([len(m) for m in meshes]), strict=True)
            )
            self.objects = objects
            self.hits = hits.reshape(self.shape)
        ids = (
            np.searchsorted(np.cumsum([len(m) for m in meshes]), hits, side="right") + 1
        )
        ids[hits < 0] = 0
        return ids.reshape(self.shape).astype("uint16")
