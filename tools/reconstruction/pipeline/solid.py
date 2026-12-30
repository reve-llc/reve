"""Depth-tested diagnostic rendering of the same primitives used by Three.js."""

import json
import subprocess
from functools import lru_cache

import numpy as np
from construction import parts
from embreex.mesh_construction import TriangleMesh
from embreex.rtcore_scene import EmbreeScene
from perspective import rays
from scipy.spatial.transform import Rotation


@lru_cache(None)
def primitives():
    # Keep the curved primitives and their tessellation identical across renderers.
    program = """import * as T from 'three';
    const data = {};
    for (const [key, g] of Object.entries({box:new T.BoxGeometry(), cylinder:new T.CylinderGeometry(.5,.5,1,16), sphere:new T.SphereGeometry(.5,16,10)})) {
      data[key] = Array.from(g.toNonIndexed().attributes.position.array);
    }
    console.log(JSON.stringify(data));"""
    result = json.loads(
        subprocess.check_output(["node", "--input-type=module", "-e", program])
    )
    return {k: np.array(v).reshape(-1, 3) for k, v in result.items()}


@lru_cache(None)
def model(kind):
    mesh = []
    for shape, x, y, z, w, h, d, yaw, roll, _ in parts(kind):
        r = Rotation.from_euler("YZ", [yaw, roll], degrees=True)
        mesh.append(r.apply(primitives()[shape] * [w, h, d]) + [x, y, z])
    return np.concatenate(mesh)


@lru_cache(2048)
def triangles(record):
    kind, x, y, z, w, h, d, yaw, roll = record
    r = Rotation.from_euler("YZ", [yaw, roll], degrees=True)
    return (
        (r.apply(model(kind) * [w, h, d]) + [x, y + h / 2, z])
        .astype("f")
        .reshape(-1, 3, 3)
    )


class Camera:
    def __init__(self, pose, shape, native):
        self.shape = shape
        uv = np.indices(shape)[::-1].reshape(2, -1).T + 0.5
        self.directions = np.ascontiguousarray(
            rays(pose, native, uv * np.divide(native[:2][::-1], shape[::-1])), dtype="f"
        )
        self.origins = np.full_like(self.directions, pose[:3])

    def render(self, objects):
        meshes = [
            triangles(tuple(obj)) if obj[0] != "glass" else np.empty((0, 3, 3), "f")
            for obj in objects.values()
        ]
        scene = EmbreeScene()
        _mesh = TriangleMesh(scene, np.concatenate(meshes))
        hits = scene.run(self.origins, self.directions)
        ids = (
            np.searchsorted(np.cumsum([len(m) for m in meshes]), hits, side="right") + 1
        )
        ids[hits < 0] = 0
        return ids.reshape(self.shape).astype("uint16")
