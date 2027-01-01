import numpy as np, json, sys

from embreex.rtcore_scene import EmbreeScene
from embreex.mesh_construction import TriangleMesh

layout = json.load(open("../.work/staging.json"))
raw = np.memmap("../.work/staging.bin", mode="r+", dtype="uint8")
cut = int(sys.argv[1])


def read(layout, raw):
    off = 0
    for j, (m, n, l, *shift) in enumerate(layout):
        a = raw[off : off + n * 25]
        p = a[: 6 * n].view("<i2").reshape(3, n).T.astype("f") / 2350
        if shift:
            p[:, 0] += shift[0]
        norm = a[6 * n : 9 * n].view("i1").reshape(3, n).T.astype("f") / 127
        rgb = a[13 * n : 16 * n].reshape(3, n).T
        gi = a[16 * n :].reshape(9, n).T
        off += n * 25
        k = 2 if n < 65536 else 4
        tri = (
            (
                raw[off : off + l * k].view("<i%d" % k).cumsum() % n
                if n > 65535
                else raw[off : off + l * k].view("<i2").cumsum() % 65536
            )
            .astype("i")
            .reshape(-1, 3)
        )
        off += l * k
        yield j, m, p, norm, rgb, gi, tri
    assert off == len(raw)


s = EmbreeScene()
objects = []
query = []
refs = []
cache = []
for j, m, p, n, r, g, t in read(layout, raw):
    if p[:, 0].max() < 5.2 or m.startswith(
        ("trunk", "frond", "shrub", "stem", "blades", "banana", "grass", "fig")
    ):
        continue

    x, y, z = p.T
    mask = (x > 5.79) & (x < 13.5) & (z > -11.67) & (z < 8.85) & (y > 0.08) & (y < 4.66)
    if j >= cut or np.any(mask):
        query.append((m, p, n, g, mask, j))
    if m not in ("mist", "dayglass", "sunDoor", "leaves"):
        objects.append(TriangleMesh(s, np.ascontiguousarray(p), t))
pts = np.vstack([np.hstack([p, n * 0.105]) for m, p, n, g, mask, j in query])


def ao(p, n):
    rng = np.random.default_rng(321)
    o = np.ascontiguousarray(p + n * 0.0013, dtype="f")
    b = np.cross(
        n, np.where((np.abs(n[:, 1]) > 0.78)[:, None], [1, 0, 0], [0, 1, 0])
    ).astype("f")
    b /= np.maximum(0.001, np.linalg.norm(b, axis=1, keepdims=True))
    c = np.cross(n, b)
    power = np.zeros(len(p))
    phase = rng.random((len(p), 1), dtype=np.float32) * np.pi * 2
    samples = int(__import__("os").getenv("RAYS", "12"))
    for i in range(samples):
        theta = phase + 2.399963 * i
        u = (i + 0.5) / samples
        d = np.ascontiguousarray(
            (b * np.sin(theta) + c * np.cos(theta)) * np.sqrt(u) + n * np.sqrt(1 - u),
            dtype="f",
        )
        h = s.run(o, d, query="DISTANCE")
        power += np.maximum(0, 1 - h / 0.417) ** 1.7
    return np.maximum(0.37, 1 - 0.695 * power[:, None] / samples)


vis = np.vstack(
    [ao(block[:, :3], block[:, 3:] / 0.105) for block in np.array_split(pts, 8)]
)
start = 0


def sky(p, n):
    x, y, z = p.T
    boost = np.zeros(x.shape, "f")
    for lx, ly, lz, width in [
        (6, 1.65, -9.25, 1.35),
        (6, 1.43, -5.23, 0.83),
        (6, 1.55, -1.32, 1.23),
        (6, 1.58, 2.526, 0.687),
        (5.99, 1.67, 6.69, 1.41),
        (13.07, 1.3, 1.236, 0.915),
        (12.892, 1.893, -10.257, 0.795),
        (11.89, 1.976, -7.13, 0.714),
    ]:
        d = np.array([lx, ly, lz], dtype="f") - p
        ld = np.linalg.norm(d, axis=1)
        k = np.maximum(0, (n * d).sum(1) / (ld + 0.01))
        boost += width * (0.38 + 0.75 * k) / (1.0 + 0.257 * ld**2)
    # interior gradients and light bounced off oak
    factor = 0.738 + 0.102 * n[:, 1] + 0.46 * boost + 0.064 * np.clip(y - 1.9, 0, 1)
    factor *= np.where(y < 0.22, 0.89, 1.0)
    factor *= np.where((x > 10.48) & (z < -6.8), 1.052, 1.0)
    warm = np.clip(0.185 * (1.82 - y), 0, 0.21)
    day = factor[:, None] * [116.0, 111.0, 105.0] + warm[:, None] * [8.0, 2.0, -6.0]
    late = factor[:, None] * [111.0, 93.0, 75.0]
    night = np.zeros_like(factor) + 0.175
    for a, b, c in [
        (8.0, 2.94, -1.5),
        (8.42, 2.87, -5.6),
        (12.49, 1.67, 0.44),
        (9.94, 2.62, 5.29),
        (11.51, 1.82, 7.58),
        (6.76, 1.15, -11.0),
        (9.47, 1.15, -11.0),
        (11.87, 2.5, -8.97),
    ]:
        v = np.array([a, b, c], dtype="f") - p
        rd = np.linalg.norm(v, axis=1)
        night += (0.268 + 0.59 * np.maximum(0, (v * n).sum(1) / (rd + 0.04))) / (
            1.0 + rd**2 * 0.45
        )
    return np.hstack((day, late, night[:, None] * [99.0, 79.0, 57.0] + [4, 6, 11]))


for m, p, n, g, mask, j in query:
    end = start + len(p)
    light = sky(p, n)
    if p[0, 0] < 5.79 and m == "meshback":
        light[:] = [153, 151, 145, 150, 127, 108, 47, 46, 48]
    if p[0, 0] > 15:
        x, y, z = p.T
        factor = (
            0.93 + n[:, 1] * 0.155 + 0.117 * np.cos(z * 1.8) + 0.076 * np.sin(x * 1.9)
        )
        color = (
            [117, 117, 120, 115, 106, 93, 77, 65, 55]
            if x[0] < 25
            else [148, 146, 145, 152, 127, 111, 94, 84, 72]
            if x[0] < 35
            else [153, 161, 179, 129, 103, 101, 48, 48, 54]
        )
        # directional bounce from the opening in each supplemental view
        if x[0] > 46:
            source = np.array([50.14, 1.68, 1.54])
        elif x[0] < 25:
            source = np.array([19.4, 1.76, 1.29])
        elif x[0] < 35:
            source = np.array([29.91, 1.873, 1.31])
        else:
            source = np.array([43, 7, 2.3])
        inc = source - p
        length = np.linalg.norm(inc, axis=1)
        inc /= length[:, None] + 0.0001
        dots = np.maximum(0, (inc * n).sum(1))
        factor = 0.64 + 0.32 * dots + 0.085 * n[:, 1] + 0.041 * np.sin(z * 1.77)
        if 35 < x[0] < 46:
            factor += 0.35 * dots + 0.1
        else:
            factor += 0.27 / (0.7 + length * 0.545)
        light = factor[:, None] * color
    # Limit leakage near bright shelving
    light = np.minimum(light, [[156, 142, 138, 158, 142, 135, 152, 135, 122]])
    out = np.clip(np.round(light * vis[start:end]), 1, 255)
    if j < cut:
        g[mask] = out[mask]
    else:
        g[:] = out
    start = end
raw.flush()
