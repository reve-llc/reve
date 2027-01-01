"""Bake cosine-weighted sky visibility, local occlusion and one diffuse bounce."""

import gzip
import math
from pathlib import Path

import numpy as np
from embreex.mesh_construction import TriangleMesh
from embreex.rtcore_scene import EmbreeScene
from geometry import read, save

TRANSPARENT = {"glass", "frost", "sheer", "water"}


def unpack(folder):
    meta = read(folder / "mesh.json")
    buf = (folder / "mesh.bin").read_bytes()
    offset = 0
    batches = []
    for info in meta["draws"]:
        count, size = info["count"], info["size"]
        v = np.frombuffer(buf, "<f4", count * 12, offset).reshape(-1, 12)
        offset += v.nbytes
        idx = np.frombuffer(buf, "<u4", size, offset).reshape(-1, 3)
        offset += idx.nbytes
        if not np.isfinite(v).all() or idx.max() >= count:
            raise ValueError("Invalid vertex in " + info["finish"])
        batches.append((info, v, idx))
    if offset != len(buf):
        raise ValueError("Trailing mesh data")
    return meta, batches


def scene_arrays(batches):
    positions = []
    indices = []
    start = 0
    for info, v, idx in batches:
        positions.append(v)
        if (
            info["group"] not in ("service", "cut", "entrance")
            and info["finish"] not in TRANSPARENT
        ):
            indices.append(idx.astype("i") + start)
        start += len(v)
    return np.vstack(positions), np.vstack(indices)


def bake(v, triangles, samples):
    scene = EmbreeScene()
    geom = TriangleMesh(scene, v[triangles, :3])
    pos = v[:, :3]
    normal = v[:, 3:6]
    origin = np.ascontiguousarray(pos + normal * 0.002)
    # A Fibonacci sphere gives adjacent vertices the same smooth sampling
    # pattern. Fold the far hemisphere and weight by the Lambert cosine.
    ao = np.zeros(len(v), "f")
    sky = ao.copy()
    weights = ao.copy()
    bounce = ao.copy()

    def trace(i):
        y = 2 * (i + 0.5) / samples - 1
        a = i * 2.39996323
        r = math.sqrt(1 - y * y)
        direction = np.array([math.cos(a) * r, y, math.sin(a) * r], "f")
        cosine = np.sum(normal * direction, axis=1)
        rays = np.where((cosine < 0)[:, None], -direction, direction)
        return scene.run(origin, rays, output=1), np.abs(cosine), rays[:, 1]

    for i in range(samples):
        hits, weight, up = trace(i)
        dist = hits["tfar"]
        ao += weight * (0.65 * np.exp(-dist / 0.23) + 0.35 * np.exp(-dist / 1.35))
        sky += weight * (dist > 100) * (0.55 + 0.45 * np.maximum(up, 0))
        weights += weight
    weights = np.maximum(weights, 1e-5)
    sky /= weights
    ao = 1 - ao / weights
    # Incident light from the first intersected surface. Retain a neutral
    # floor for higher bounces, to avoid raising exposure in deep crevices.
    albedo = np.clip(v[:, 8:11].mean(axis=1), 0, 1)
    transport = ((sky + 0.055) * albedo * ao)[triangles].mean(axis=1)
    for i in range(0, samples, 2):
        hits, weight, _ = trace(i)
        face = hits["primID"]
        bounce += np.where(face >= 0, transport[face], 0) * weight
    bounce *= 2 / weights
    del geom
    return np.column_stack([ao, sky, bounce])


def write_mesh(source, dest, samples=48):
    meta, batches = unpack(source)
    v, triangles = scene_arrays(batches)
    light = bake(v, triangles, samples)
    if not np.isfinite(light).all():
        raise ValueError("Invalid irradiance")
    meta["samples"] = samples
    start = 0
    with gzip.open(dest / "villa.bin.gz", "wb", compresslevel=4) as f:
        for info, verts, idx in batches:
            n = len(verts)
            # Separate vertex streams compress well and map directly to WebGL.
            f.write(verts[:, :3].astype("<f4").tobytes())
            f.write(verts[:, 6:8].astype("<f4").tobytes())
            f.write(np.rint(verts[:, 3:6].clip(-1, 1) * 127).astype("i1").tobytes())
            f.write(
                np.rint(np.sqrt(verts[:, 8:11].clip(0, 1)) * 255).astype("u1").tobytes()
            )
            f.write(
                np.rint(light[start : start + n].clip(0, 1) * 255)
                .astype("u1")
                .tobytes()
            )
            f.write(bytes((-n * 29) % 4))
            f.write(idx.tobytes())
            start += n
    save(dest / "villa.json", meta)
    print(
        "Daylight", len(v), "vertices", len(triangles), "opaque triangles", flush=True
    )


if __name__ == "__main__":
    import sys

    write_mesh(Path(sys.argv[1]), Path(sys.argv[2]), int(sys.argv[3]))
