// Compile local assemblies once. Keep each triangle's semantic id until review.
import * as T from "three";
import { RoundedBoxGeometry } from "three/addons/geometries/RoundedBoxGeometry.js";
import { readFileSync, writeFileSync, mkdirSync } from "node:fs";
import { primitives } from "../studio/geometry-first/shapes.js";
import { upholstery } from "../studio/geometry-first/upholstery.js";
import { plants, garden } from "../studio/geometry-first/plants.js";
import { plumbing } from "../studio/geometry-first/plumbing.js";
import { joinery } from "../studio/geometry-first/joinery.js";
import { fixtures } from "../studio/geometry-first/fixtures.js";
import { seats } from "../studio/geometry-first/seats.js";
import { architecture } from "./walk_shell.mjs";
import { details } from "./walk_details.mjs";
const [source, output] = process.argv.slice(2);
mkdirSync(output, { recursive: true });
const site = JSON.parse(readFileSync(source));
const types = primitives(T);
const deg = Math.PI / 180,
  Y = new T.Vector3(0, 1, 0);
const batches = new Map(),
  audit = [];
const finishes = {
  glass: "glass",
  mirror: "timber",
  tv: "screen",
  tap: "steel",
  shelf: "timber",
  drawers: "timber",
  table: "timber",
  oven: "metal",
  cylinder: "matte",
  rug: "linen",
  beam: "paint",
  gable: "plaster",
};
const names = Object.keys(site.objects);
function build(name, row, id) {
  const [kind, x, y, z, w, h, d, yaw, roll, color, layer] = row;
  const orientation = new T.Matrix4().makeRotationFromEuler(
    new T.Euler(0, yaw * deg, roll * deg, "YXZ"),
  );
  const parent = orientation
    .setPosition(x, y + h / 2, z)
    .multiply(new T.Matrix4().makeTranslation(0, -h / 2, 0));
  let group =
    name === "infill"
      ? "shell"
      : ["p13.ac", "p13.vent"].includes(name)
        ? "shell"
        : name === "entrance" || name === "pull"
          ? "entrance"
          : kind === "door"
            ? "service"
            : ["wall", "window", "roof"].includes(layer)
              ? "shell"
              : "fixed";
  const spans = new Map();
  let bounds = new T.Box3(),
    count = 0;
  function mesh(g, hex, finish = "matte") {
    const key = group + "/" + finish;
    if (!batches.has(key))
      batches.set(key, { group, finish, vertices: [], indices: [], count: 0 });
    const batch = batches.get(key);
    if (!g.attributes.normal) g.computeVertexNormals();
    const { position: p, normal: n, uv, color: paint } = g.attributes;
    const tint = new T.Color(hex);
    const inherited = site.references?.[name]?.surface.sourceColor;
    if (
      inherited != null &&
      ["linen", "timber", "paint", "sheer"].includes(finish)
    )
      tint.lerp(new T.Color(inherited), 0.18);
    const array = new Float32Array(p.count * 12);
    const v = new T.Vector3(),
      normal = new T.Vector3();
    const override =
      finish === "paisley" || finish.startsWith("art") || finish === "water";
    for (let i = 0; i < p.count; i++) {
      v.fromBufferAttribute(p, i);
      bounds.expandByPoint(v);
      normal.fromBufferAttribute(n, i).normalize();
      const a = Math.abs(normal.x),
        b = Math.abs(normal.y),
        c = Math.abs(normal.z);
      const u = override && uv ? uv.getX(i) : a > Math.max(b, c) ? v.z : v.x;
      const t = override && uv ? uv.getY(i) : b > Math.max(a, c) ? v.z : v.y;
      v.applyMatrix4(parent);
      normal.transformDirection(parent);
      const j = i * 12;
      v.toArray(array, j);
      normal.toArray(array, j + 3);
      array[j + 6] = g.userData.verticalGrain === false ? t : u;
      array[j + 7] = g.userData.verticalGrain === false ? u : t;
      array[j + 8] = tint.r * (paint ? paint.getX(i) : 1);
      array[j + 9] = tint.g * (paint ? paint.getY(i) : 1);
      array[j + 10] = tint.b * (paint ? paint.getZ(i) : 1);
      array[j + 11] = id;
    }
    if (!array.every(Number.isFinite)) throw Error("Nonfinite vertex " + name);
    const idx = Uint32Array.from(
      { length: g.index?.count ?? p.count },
      (_, i) => batch.count + (g.index ? g.index.getX(i) : i),
    );
    const start = batch.size || 0;
    if (!spans.has(key)) spans.set(key, [key, start, 0]);
    spans.get(key)[2] += idx.length;
    batch.size = start + idx.length;
    count += idx.length / 3;
    batch.indices.push(idx);
    batch.vertices.push(array);
    batch.count += p.count;
  }
  function box(x, y, z, w, h, d, tint, finish = "matte", radius = 0) {
    const r = Math.min(radius, w * 0.45, h * 0.45, d * 0.45);
    const g =
      r > 0
        ? new RoundedBoxGeometry(w, h, d, 1, r)
        : kind === "window" && Math.max(w, h) > 0.5
          ? new T.BoxGeometry(
              w,
              h,
              d,
              Math.ceil(w / 0.12),
              Math.ceil(h / 0.12),
              1,
            )
          : new T.BoxGeometry(w, h, d);
    mesh(g.translate(x, y, z), tint, finish);
  }
  function ball(x, y, z, w, h, d, tint, finish) {
    mesh(
      new T.SphereGeometry(0.5, 12, 8).scale(w, h, d).translate(x, y, z),
      tint,
      finish,
    );
  }
  function rod(start, end, r, color, finish, sides = 8, last = r) {
    const a = new T.Vector3(...start),
      b = new T.Vector3(...end),
      axis = b.clone().sub(a);
    if (axis.lengthSq() < 1e-12) return;
    const g = new T.CylinderGeometry(last, r, axis.length(), sides);
    g.applyQuaternion(
      new T.Quaternion().setFromUnitVectors(Y, axis.normalize()),
    );
    mesh(g.translate(...a.lerp(b, 0.5).toArray()), color, finish);
  }
  function tube(points, r, color, finish, sides = 6) {
    const path = new T.CatmullRomCurve3(points.map((p) => new T.Vector3(...p)));
    mesh(
      new T.TubeGeometry(path, Math.max(6, points.length * 2), r, sides),
      color,
      finish,
    );
  }
  const ctx = {
    name,
    kind,
    w,
    h,
    d,
    color,
    layer,
    site,
    reference: site.references?.[name],
    box,
    rod,
    tube,
    ball,
    mesh,
  };
  const selected =
    name === "infill"
      ? infill
      : name === "garden"
        ? garden
        : [
            architecture,
            details,
            fixtures,
            plants,
            upholstery,
            seats,
            plumbing,
            joinery,
          ].find((fn) => fn(ctx));
  if (name === "garden") garden(ctx);
  if (name === "infill") infill(ctx);
  if (!selected) {
    for (const [shape, u, v, t, W, H, D, a, b, tone] of site.parts[kind]) {
      const { geometry, surface, seed } = ctx.reference ?? {};
      // Millimetre edge on exposed stock, bounded in the surveyed frame.
      if (shape === "box" && !a && !b && geometry?.bevel) {
        const tint = new T.Color(color).multiplyScalar(
          tone * (1 + 0.004 * Math.sin(seed + u + v)),
        );
        box(
          u * w,
          (v + 0.5) * h,
          t * d,
          W * w,
          H * h,
          D * d,
          tint,
          finishes[kind] ?? surface.finish,
          geometry.bevel,
        );
        continue;
      }
      const g =
        shape === "cylinder" && geometry?.facets
          ? new T.CylinderGeometry(0.5, 0.5, 1, geometry.facets)
          : types[shape].clone();
      g.applyMatrix4(
        new T.Matrix4().compose(
          new T.Vector3(u, v, t),
          new T.Quaternion().setFromEuler(
            new T.Euler(0, a * deg, b * deg, "YXZ"),
          ),
          new T.Vector3(W, H, D),
        ),
      );
      g.scale(w, h, d).translate(0, h / 2, 0);
      mesh(
        g,
        new T.Color(color).multiplyScalar(tone),
        finishes[kind] ?? surface?.finish,
      );
    }
  }
  const extents = bounds.isEmpty()
    ? null
    : [...bounds.min.toArray(), ...bounds.max.toArray()];
  audit.push({
    name,
    kind,
    group,
    recipe: selected?.name || "survey",
    triangles: count,
    extents,
    spans: [...spans.values()],
  });
  if (layer === "wall" || kind === "door") {
    group = "cut";
    box(0, 0.49, 0, w, 0.98, d, color);
  }
}
names.forEach((name, id) => build(name, site.objects[name], id));
build(
  "garden",
  ["garden", 0, 0, 0, 0, 0, 0, 0, 0, 0, "contents"],
  names.length,
);
// Estimated upper walls complete the pitched roof above the surveyed
// rectangular partitions. Keep these separate from measured object bounds.
function infill({ mesh, box }) {
  for (const [x, z, w, d, h] of [
    [-0.12, -11.8, 9.3, 0.16, 2.28],
    [17.45, -9.34, 4, 0.16, 2.03],
    [19.32, -4.7, 0.16, 9.2, 1.87],
    [19.32, 8.51, 0.16, 7.5, 1.87],
  ]) {
    mesh(
      new T.BoxGeometry(
        w,
        h,
        d,
        Math.ceil(w / 0.13),
        18,
        Math.ceil(d / 0.13),
      ).translate(x, h / 2 - 0.11, z),
      0xece9e4,
      "plaster",
    );
    box(x, h - 0.085, z, w + 0.08, 0.05, d + 0.08, 0xdedcd6, "tile");
  }
  for (let j = 0; j < 7; j++) {
    box(13.18 + j * 0.325, 2.92, 1.49, 0.068, 0.12, 3.15, 0xfefaf4, "paint");
  }

  for (const [x, z, len] of [
    [10.5, -5.6, 11.8],
    [10.25, 10.04, 3.92],
  ]) {
    const h = 1.28 - (x - 9.5) * 0.36;
    const g = new T.BoxGeometry(0.14, h, len, 2, 12, Math.ceil(len / 0.09));
    mesh(g.translate(x, 2.95 + h / 2, z), 0xf9f6ee, "plaster");
  }
  for (const [x, z, width] of [
    [10.5, -8.735, 0.93],
    [10.25, 9.13, 0.94],
    [10.5, -5.45, 1.04],
    [10.5, -1.155, 0.99],
  ]) {
    box(x, 2.685, z, 0.14, 0.53, width, 0xf9f6ee, "plaster");
  }
}
build(
  "infill",
  ["infill", 0, 0, 0, 0, 0, 0, 0, 0, 0, "contents"],
  names.length + 1,
);
const chunks = [],
  draws = [];
for (const { group, finish, vertices, indices, count } of batches.values()) {
  const size = indices.reduce((n, arr) => n + arr.length, 0);
  draws.push({ group, finish, count, size });
  for (const buffer of [vertices, indices])
    for (const arr of buffer) chunks.push(Buffer.from(arr.buffer));
}
writeFileSync(output + "/mesh.bin", Buffer.concat(chunks));
writeFileSync(output + "/mesh.json", JSON.stringify({ draws, audit }));
console.log(
  audit.length,
  "objects",
  draws.length,
  "draws",
  draws.reduce((n, r) => n + r.size / 3, 0),
  "triangles",
);
