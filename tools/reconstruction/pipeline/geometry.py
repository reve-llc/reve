"""Read the walkthrough's packed geometry. Retain one semantic ID per vertex."""

import json
from pathlib import Path

import numpy as np
from scipy.sparse import coo_matrix
from scipy.sparse.csgraph import connected_components

WORK = Path(".work")
OUT = Path("dist")
PROP = Path("properties/1018")


def read(path):
    return json.loads(Path(path).read_text())


def save(path, data):
    path = Path(path)
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(data, allow_nan=False, indent=2))
    tmp.replace(path)


def meshes():
    data = np.memmap(WORK / "staging.bin", mode="r", dtype="uint8")
    off = 0
    for m, n, l, *shift in read(WORK / "staging.json"):
        p = data[off : off + 6 * n].view("<i2").reshape(3, n).T.astype("f") / 2350
        if shift:
            p[:, 0] += shift[0]
        off += 25 * n
        k = 2 if n < 65536 else 4
        t = data[off : off + l * k].view(f"<i{k}").cumsum().astype("i")
        if k == 2:
            t &= 65535
        off += k * l
        yield m, p, t.reshape(-1, 3)
    assert off == len(data)


def parts(p, t):
    # Weld duplicate vertex positions along UV seams before finding components.
    q = np.round(p * 2350).astype("i8")
    _, w = np.unique((q[:, 0] << 36) + (q[:, 1] << 18) + q[:, 2], return_inverse=True)
    a, b, c = w[t].T
    graph = coo_matrix(
        (np.ones(len(a) * 2, dtype="b"), (np.r_[a, b], np.r_[b, c])),
        shape=(w.max() + 1,) * 2,
    )
    count, labels = connected_components(graph, directed=False)
    label = labels[w]
    lo = np.full((count, 3), np.inf)
    hi = -lo
    np.minimum.at(lo, label, p)
    np.maximum.at(hi, label, p)
    return label, (lo + hi) * 0.5, hi - lo


def index():
    import gzip
    import runpy

    classify = runpy.run_path(str(PROP / "objects/classify.py"))["classify"]
    links = read(PROP / "constraints/links.json")
    records = {}
    priority = read(PROP / "annotations/priority.json")
    # Measure local extents from vertices, before world-aligned boxing.
    bounds = {}

    def measure(key, vertices):
        axis = np.deg2rad(priority[key].get("axis", 0))
        c, s = np.cos(axis), np.sin(axis)
        v = vertices @ np.array([[c, 0, s], [0, 1, 0], [-s, 0, c]])
        lo, hi = bounds.get(key, (np.inf, -np.inf))
        bounds[key] = (np.minimum(lo, v.min(0)), np.maximum(hi, v.max(0)))

    def add(key, lo, hi, m):
        parent = key.rpartition(".")[0] or "villa"
        r = records.setdefault(
            key, dict(lo=lo, hi=hi, materials=set(), children=set(), parent=parent)
        )
        r["materials"].add(m)
        r["lo"] = np.minimum(r["lo"], lo)
        r["hi"] = np.maximum(r["hi"], hi)
        if key != "villa":
            add(parent, lo, hi, m)
            records[parent]["children"].add(key)

    ids = []
    ranges = read(WORK / "labels.json")
    for batch, (m, p, t) in enumerate(meshes()):
        labels, centers, dims = parts(p, t)
        names = [classify(m, center, size) for center, size in zip(centers, dims)]
        # A procedural label overrides the spatial fallback. Split shared
        # positions at a tag boundary without adding a draw call.
        for start, count, key in ranges.get(str(batch), []):
            labels[start : start + count] = len(names)
            names.append(key)
        if np.any(labels[t[:, 0]] != labels[t[:, 1]]) or np.any(
            labels[t[:, 0]] != labels[t[:, 2]]
        ):
            raise ValueError(f"Triangle crosses object boundary in batch {batch}")
        low = np.full((len(names), 3), np.inf)
        high = -low
        np.minimum.at(low, labels, p)
        np.maximum.at(high, labels, p)
        for j in np.unique(labels):
            add(names[j], low[j], high[j], m)
        for key in priority:
            group = [
                j
                for j, name in enumerate(names)
                if name == key or name.startswith(key + ".")
            ]
            if group:
                v = p[np.isin(labels, group)]
                if len(v):
                    measure(key, v)
        ids.append((names, labels))
    # Renderer-only groups are separate from baked geometry.
    add("terrace.pool.water", [-3.354, 0.59, -4.61], [0.344, 0.59, 2.008], "water")
    add("terrace.lanterns", [-0.64, 0.165, -4.83], [3.38, 1.23, 7.41], "light")
    add("shell.reflections", [5.29, 0.11, -11.4], [12.96, 2.65, 8.21], "reflection")
    keys = sorted(records)
    numbers = {k: i + 1 for i, k in enumerate(keys)}
    packed = np.concatenate(
        [
            np.array([numbers.get(n, 0) for n in names], "<u2")[labels]
            for names, labels in ids
        ]
    )
    (OUT / "ids.gz").write_bytes(gzip.compress(packed.tobytes(), mtime=0))
    result = {}
    for k in keys:
        r = records[k]
        room = k.split(".")[0]
        category = (
            "room"
            if "." not in k
            else "architecture"
            if room == "shell"
            or any(
                x in k.split(".")
                for x in [
                    "door",
                    "windows",
                    "side-door",
                    "blinds",
                    "window",
                    "shower-window",
                ]
            )
            or k.split(".")[-1]
            in [
                "walls",
                "floor",
                "roof",
                "window",
                "windows",
                "door",
                "pool",
                "deck",
                "boundary",
            ]
            else "fixture"
            if room in ("laundry", "guest-bath", "suite-bath", "window-bath")
            else "furniture"
        )
        result[k] = dict(
            number=numbers[k],
            parent=r["parent"] if k != "villa" else None,
            children=sorted(r["children"]),
            category=category,
            room=room,
            center=((r["hi"] + r["lo"]) / 2).round(4).tolist(),
            size=(r["hi"] - r["lo"]).round(4).tolist(),
            materials=sorted(r["materials"]),
            related=links.get(k, []) + [a for a, b in links.items() if k in b],
            source="renderer"
            if k in ("terrace.pool.water", "terrace.lanterns", "shell.reflections")
            else "engine/all.mjs",
            confidence="low"
            if room in ("entrance", "guest-bath", "laundry", "window-bath")
            else "estimated",
        )
    for key, profile in priority.items():
        lo, hi = bounds[key]
        result[key]["profile"] = dict(profile, local_size=(hi - lo).round(4).tolist())
    save(WORK / "registry.json", result)
    print(len(result), "objects,", len(packed), "vertices")
