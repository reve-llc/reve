const { data, raw } = require("./read.cjs");
function get(d) {
  const { name, n, l, begin, axis, xyz, id } = d;
  const idx = Array.from({ length: l });
  for (let i = 0, v = 0; i < l; i++)
    idx[i] = v +=
      n < 65536
        ? raw.readInt16LE(begin + 25 * n + 2 * i)
        : raw.readInt32LE(begin + 25 * n + 4 * i);
  const parent = Array.from({ length: n }, (_, i) => i);
  const root = (i) => (parent[i] === i ? i : (parent[i] = root(parent[i])));
  const join = (i, j) => {
    i = root(i);
    j = root(j);
    if (i !== j) parent[Math.max(i, j)] = Math.min(i, j);
  };
  const byPos = new Map();
  for (let i = 0; i < n; i++) {
    let pos = axis.map((a) => a[i]).join();
    if (byPos.has(pos)) join(i, byPos.get(pos));
    else byPos.set(pos, i);
  }
  for (let i = 0; i < l; i += 3) {
    join(idx[i], idx[i + 1]);
    join(idx[i + 1], idx[i + 2]);
  }
  const groups = {};
  for (let i = 0; i < n; i++) {
    let k = root(i);
    (groups[k] ??= []).push(i);
  }
  const parts = Object.entries(groups).map(([j, ids]) => {
    const min = [],
      max = [],
      mid = [],
      size = [];
    for (let k = 0; k < 3; k++) {
      const a = ids.map((i) => axis[k][i] / 2350);
      min.push(Math.min(...a));
      max.push(Math.max(...a));
      mid.push((min[k] + max[k]) / 2);
      size.push(max[k] - min[k]);
    }
    return { d, name, key: id + "." + j, ids, min, max, mid, size };
  });
  return { parts, idx };
}
module.exports = { get };
