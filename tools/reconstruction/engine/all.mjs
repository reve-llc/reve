import { instrument } from "./adapter.mjs";
import { windowBath } from "./window-bath.mjs";
import { fixtures } from "./fixtures.mjs";
import fs from "node:fs";
import z from "node:zlib";
import { execFileSync } from "node:child_process";
import * as T from "three";
import { RoundedBoxGeometry } from "three/examples/jsm/geometries/RoundedBoxGeometry.js";
import { mergeVertices } from "three/examples/jsm/utils/BufferGeometryUtils.js";
import { data, raw } from "./read.cjs";
import { get } from "./parts.cjs";
const phase = 5;
const { PI, cos, sin, abs, hypot, min, max, sqrt, round } = Math,
  tau = PI * 2;
let seed = 799;
const rand = () =>
  (seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0) / 4294967296;
const v = (a) => new T.Vector3(...a),
  Y = [0, 1, 0],
  X = [1, 0, 0],
  Z = [0, 0, 1];
const mats = {},
  met = {},
  effects = {},
  env = {},
  group = {},
  changes = [];
function mat(
  name,
  col,
  rough = 0.5,
  metal = 0,
  reflect = 0,
  shader = "",
  texture,
) {
  mats[name] = [col, rough, ...(texture || [])];
  if (metal) met[name] = metal;
  if (reflect) env[name] = reflect;
  if (shader) effects[name] = shader;
}
const out = [],
  layout = [],
  sizes = [2, 2, 2, 1, 1, 1, 2, 2, ...Array(12).fill(1)];
let extra = 0,
  wing = 0;
function save(name, bytes, n, index) {
  const s = n < 65536 ? 2 : 4;
  const idx = Buffer.alloc(s * index.length);
  let last = 0;
  for (let j = 0; j < index.length; j++) {
    let k = index[j];
    if (s === 2) idx.writeUInt16LE((k - last) & 65535, j * s);
    else idx.writeInt32LE(k - last, j * s);
    last = k;
  }
  layout.push([name, n, index.length]);
  out.push(bytes, idx);
}
const clamp = (a, b, c) => max(b, min(c, a));
const rgb = (c) =>
  typeof c === "number"
    ? [c, c, c]
    : typeof c === "string"
      ? new T.Color("#" + c).toArray()
      : c;
let origin = new T.Matrix4();
function frame(pos, angle, make) {
  let old = origin;
  origin = old
    .clone()
    .multiply(new T.Matrix4().makeRotationY(angle).setPosition(...pos));
  make();
  origin = old;
}
// Store vertex ranges before batching so adjoining surfaces can have
// independent identities even when they share a finish and welded seams.
let assembly = null;
function tag(id, build) {
  const prev = assembly;
  assembly = id;
  try {
    build();
  } finally {
    assembly = prev;
  }
}
function add(m, g, at, rot = [], tint = 1, uvfn) {
  if (!g.index) {
    g.deleteAttribute("uv");
    g = mergeVertices(g, 1e-5);
  }
  if (rot instanceof T.Quaternion) g.applyQuaternion(rot);
  else if (rot.length)
    g.applyQuaternion(new T.Quaternion().setFromEuler(new T.Euler(...rot)));
  g.translate(...at).applyMatrix4(origin);
  const center = v(at).applyMatrix4(origin);
  if (work === "prebuilt" && !wing) {
    g.computeBoundingBox();
    g.boundingBox.getCenter(center);
    if (center.z < -3.35 && center.x > 5.8) g.translate(0, 0, -extension);
    if (stage > 1 && moveExtra(m, g, center)) return;
  }
  const { position: p, normal: no, uv } = g.attributes;
  let key =
    wing +
    ":" +
    m +
    ":" +
    (at[1] > 3 ? 1 : 0) +
    ":" +
    Math.floor((center.z + 4) / 6);
  let a = (group[key] ??= { m, wing, pos: [], index: [], ranges: [] });
  const off = a.pos.length;
  if (assembly) a.ranges.push([off, p.count, assembly]);
  for (let i = 0; i < p.count; i++) {
    const xyz = [p.getX(i), p.getY(i), p.getZ(i)],
      nor = [no.getX(i), no.getY(i), no.getZ(i)];
    const tex = uvfn
      ? uvfn(xyz, nor, i)
      : uv
        ? [uv.getX(i), uv.getY(i)]
        : [xyz[0] + xyz[2], xyz[1]];
    const col = rgb(typeof tint === "function" ? tint(xyz, nor, i) : tint);
    a.pos.push([...xyz, ...nor, ...tex, ...col]);
  }
  for (const j of g.index.array) a.index.push(off + j);
  g.dispose();
}
function box(m, x, y, z, w, h, d, r = 0, tint = 1, rot = [], uvfn, sub = 1) {
  if (!Number.isFinite(w + h + d + x + y + z) || min(w, h, d) <= 0)
    throw Error([m, x, y, z, w, h, d].join());
  add(
    m,
    r
      ? new RoundedBoxGeometry(w, h, d, sub, r)
      : new T.BoxGeometry(
          w,
          h,
          d,
          ...[w, h, d].map((l) => (wing ? Math.ceil(l / 0.126) : 1)),
        ),
    [x, y, z],
    rot,
    tint,
    uvfn,
  );
}
function cyl(m, x, y, z, r, h, c = 1, dir = Y, n = 24, r2 = r) {
  add(
    m,
    new T.CylinderGeometry(r2, r, h, n),
    [x, y, z],
    new T.Quaternion().setFromUnitVectors(v(Y), v(dir).normalize()),
    c,
  );
}
function line(m, a, b, r, c = 1, n = 12, r2 = r) {
  const point = v(a).lerp(v(b), 0.5);
  cyl(
    m,
    ...point.toArray(),
    r,
    v(a).distanceTo(v(b)),
    c,
    v(b).sub(v(a)).normalize().toArray(),
    n,
    r2,
  );
}
function turn(m, x, y, z, profile, c = 1, n = 36, dir = Y, uvfn) {
  const g = new T.LatheGeometry(
    profile.map((p) => new T.Vector2(...p)),
    n,
  );
  add(
    m,
    g,
    [x, y, z],
    new T.Quaternion().setFromUnitVectors(v(Y), v(dir).normalize()),
    c,
    uvfn,
  );
}
function ring(m, x, y, z, r, t, c = 1, dir = Y, n = 40) {
  add(
    m,
    new T.TorusGeometry(r, t, 8, n),
    [x, y, z],
    new T.Quaternion().setFromUnitVectors(v(Z), v(dir).normalize()),
    c,
  );
}
function tube(m, pts, r, c = 1, n = 40, k = 12) {
  add(
    m,
    new T.TubeGeometry(new T.CatmullRomCurve3(pts.map(v)), n, r, k),
    [0, 0, 0],
    [],
    c,
  );
}
function ball(m, x, y, z, w, h = w, d = w, tint = 1, rot = [], n = 20) {
  add(
    m,
    new T.SphereGeometry(1, n, Math.ceil(n * 0.65)).scale(w, h, d),
    [x, y, z],
    rot,
    tint,
  );
}
function old() {
  for (const d of data) {
    const { begin, n, bytes, name, id } = d;
    if ([76, 138, 143].includes(id)) continue;
    if ([147, 148, 152, 245, 246, 247].includes(id)) continue;
    if (id === 226) {
      const buf = Buffer.from(raw.subarray(begin, begin + bytes));
      for (let j = 0; j < n; j++)
        for (let k = 0; k < 3; k++) {
          const pos =
            [7.815, 0.358, -7.914][k] +
            0.84 * (d.axis[k][j] / 2350 - [7.432, 0.545, 7.232][k]);
          buf.writeInt16LE(round(pos * 2350), (j + k * n) * 2);
        }
      layout.push([name, n, d.l]);
      out.push(buf);
      continue;
    }
    function keep() {
      layout.push([name, n, d.l]);
      out.push(raw.subarray(begin, begin + bytes));
    }
    if (
      !d.axis[0].some((x) => x > 5.1 * 2350) ||
      /^(?:fronds|shrub|banana|fern|trunk|blades)/.test(name)
    ) {
      keep();
      continue;
    }
    const { parts, idx } = get(d);
    const tags = new Array(n).fill(name);
    let touched = false;
    for (const part of parts) {
      const tag = shellPart(part);
      if (tag === name) continue;
      touched = true;
      for (const i of part.ids) tags[i] = tag;
    }
    if (!touched) {
      keep();
      continue;
    }
    const subsets = {},
      remap = new Int32Array(n);
    for (let i = 0; i < n; i++) {
      let tag = tags[i];
      if (tag) {
        let g = (subsets[tag] ??= { ids: [], indices: [] });
        remap[i] = g.ids.length;
        g.ids.push(i);
      }
    }
    for (let i of idx) if (tags[i]) subsets[tags[i]].indices.push(remap[i]);
    for (const [tag, { ids, indices }] of Object.entries(subsets)) {
      let b = Buffer.alloc(ids.length * 25),
        src = begin,
        dst = 0;
      for (const k of sizes) {
        for (const j of ids) {
          raw.copy(b, dst, src + j * k, src + (j + 1) * k);
          dst += k;
        }
        src += n * k;
      }
      if (tag === "milled")
        for (let k = 0; k < ids.length; k++) {
          const uv = grain(
            d.xyz(ids[k]),
            [0, 1, 2].map((j) => b.readInt8((6 + j) * ids.length + k) / 127),
          );
          for (let s = 0; s < 2; s++)
            b.writeInt16LE(
              round(uv[s] * 2048),
              (9 + 2 * s) * ids.length + k * 2,
            );
        }
      save(tag, b, ids.length, indices);
    }
  }
}
function write() {
  old();
  let before = layout.length;
  const labels = {};
  for (const { m, wing: delta, pos, index, ranges } of Object.values(group)) {
    const n = pos.length,
      b = Buffer.alloc(n * 25);
    let start = 0;
    for (let ch = 0; ch < 11; ch++) {
      const k = sizes[ch],
        scale = ch < 3 ? 2350 : ch < 6 ? 127 : ch < 8 ? 2048 : 123;
      for (let i = 0; i < n; i++) {
        let x = round(pos[i][ch] * scale);
        if (!Number.isFinite(x)) throw Error(m + " " + ch);
        if (k === 2) b.writeInt16LE(clamp(x, -32767, 32767), start + i * 2);
        else if (ch < 6) b.writeInt8(clamp(x, -127, 127), start + i);
        else b[start + i] = clamp(x, 0, 255);
      }
      start += k * n;
    }
    if (ranges.length) labels[layout.length] = ranges;
    save(m, b, n, index);
    if (delta) layout.at(-1).push(delta);
    extra += n;
  }
  fs.writeFileSync("../.work/labels.json", JSON.stringify(labels));
  const base = "./source/";
  fs.writeFileSync("../.work/staging.bin", Buffer.concat(out));
  fs.writeFileSync("../.work/staging.json", JSON.stringify(layout));
  execFileSync("../.venv/bin/python", ["bake.py", before], {
    stdio: "inherit",
  });
  fs.writeFileSync(
    "../dist/geo.dat",
    z.gzipSync(fs.readFileSync("../.work/staging.bin"), { level: 3 }),
  );
  fs.copyFileSync("../.work/staging.json", "../dist/layout.json");
  let js = fs
    .readFileSync(base + "view.js", "utf8")
    .replace(
      "i.map(([s,r,a])=>{let o=new Wt",
      "i.map(([s,r,a,dx=0])=>{let o=new Wt",
    )
    .replace(",[s,o]})}var mg=", ",dx&&o.translate(dx,0,0),[s,o]})}var mg=");
  function sub(a, b) {
    if (js.split(a).length !== 2) throw Error(a);
    js = js.replace(a, () => b);
  }
  sub("var hl={", "var hl={" + JSON.stringify(mats).slice(1, -1) + ",");
  sub(
    "e.setValues(c),e.shadowSide",
    "c.metalness=(" +
      JSON.stringify(met) +
      ")[i]??c.metalness,e.setValues(c),e.shadowSide",
  );
  sub(
    'let m="";i==="banana"',
    "let m=(" + JSON.stringify(effects) + ')[i]||"";i==="banana"',
  );
  sub(
    'let ct=["brushed"',
    "let ct=[" +
      Object.keys(env)
        .map((x) => '"' + x + '"')
        .join(",") +
      ',"brushed"',
  );
  sub(
    'envMapIntensity=W==="steel"?',
    "envMapIntensity=(" + JSON.stringify(env) + ')[W]??(W==="steel"?',
  );
  sub("?.42:.74,a[W].needsUpdate", "?.42:.74),a[W].needsUpdate");
  for (const fn of changes) js = fn(js, sub) || js;
  fs.writeFileSync("../dist/view.js", instrument(js));
  console.log(extra, "new vertices", layout.length, "batches");
}
mat(
  "rafters",
  "f6eddd",
  0.61,
  0,
  0,
  `
 diffuseColor.rgb=mix(vec3(.88,.83,.76),diffuseColor.rgb,.16); float along=world.x+world.y*.28;
 float stripe=fract(world.z*1.65563+.257);
 float fine=sin(along*7.3+world.z*3.);
 diffuseColor.rgb*=1.045+.038*sin(world.z*821.+fine*3.)+.015*sin(world.z*4083.+23.*fine);`,
  ["fine_grained_wood", 0.24, 1.76],
);
mat(
  "boards",
  "fffaf1",
  0.72,
  0,
  0,
  `
 diffuseColor.rgb=mix(vec3(.93,.884,.822),diffuseColor.rgb,.154); float cx=abs(world.x-9.47)/.154;
 float seam=min(fract(cx),1.-fract(cx));
 float shade=.89+.09*fract(sin(floor(cx)*76.68)*285.744);
 float nearbeam=min(fract((world.z+7.704)/.604),1.-fract((world.z+7.704)/.604));
 diffuseColor.rgb*=shade*mix(.67,1.,smoothstep(.01,.054,seam))*mix(.74,1.,smoothstep(.06,.22,nearbeam));
 `,
  ["fine_grained_wood", 0.23, 2.1],
);
mat("satin", "e2be88", 0.304, 0.81, 0.81);
mat("darkMetal", "48392f", 0.32, 0.66, 0.68);
mat("chalk", "efe8da", 0.43, 0, 0.38);
mat("teak", "ffdda9", 0.412, 0, 0.48, "", ["fine_grained_wood", 0.43, 2.56]);
mat("paint", "ece0d0", 0.58);
function classify(p) {
  const {
    d: { id },
    name,
    key,
    mid: [x, y, z],
    size: [w, h, d],
  } = p;
  if (name === "white" && y > 3.2 && x > 5.8) {
    if (abs(x - 9.47) < 0.48 && y < 4.1 && [62, 63, 64].includes(id))
      return null;
    if (d > 2 && w > 1.5) return "boards";
    if ((d < 0.1 && w > 0.06) || (d > 1 && w < 0.25)) return "rafters";
  }
  if (phase > 1) return kitchenPart(p);
  return name;
}
function ceiling() {
  for (const [x, z, bottom] of [
    [8.21, -9.37, 2.864],
    [8.27, -5.29, 2.873],
    [8.439, -1.542, 2.962],
    [8.303, 4.993, 2.785],
  ]) {
    const top = roofY(x) - 0.012;
    frame([0, bottom - 3.375, 0], 0, () => {
      // bell, suspension tube, flanged motor housing, vented cap
      turn("chalk", x, top - bottom + 3.375, z, [
        [0.001, -0.083],
        [0.044, -0.082],
        [0.076, -0.065],
        [0.095, -0.025],
        [0.095, 0],
        [0.092, 0.009],
        [0, 0.01],
      ]);
      cyl("satin", x, top - bottom + 3.293, z, 0.051, 0.013);
      cyl(
        "chalk",
        x,
        3.375 + (top - bottom) / 2,
        z,
        0.014,
        top - bottom - 0.06,
      );
      turn(
        "chalk",
        x,
        3.375,
        z,
        [
          [0, -0.082],
          [0.052, -0.082],
          [0.099, -0.068],
          [0.123, -0.031],
          [0.126, -0.023],
          [0.126, 0.057],
          [0.113, 0.074],
          [0.064, 0.085],
          [0.055, 0.108],
          [0.034, 0.119],
          [0.032, 0.139],
          [0, 0.139],
        ],
        1,
        60,
      );
      for (const [r, y, h] of [
        [0.034, 0.142, 0.014],
        [0.126, 0.032, 0.015],
        [0.117, -0.04, 0.006],
        [0.064, -0.083, 0.011],
      ])
        cyl("chalk", x, 3.375 + y, z, r, h, 1, Y, 48);
      for (let i = 0; i < 32; i++)
        frame([x, 3.375, z], (i * tau) / 32, () =>
          box(
            "darkMetal",
            0.087,
            -0.07,
            0,
            0.024,
            0.012,
            0.006,
            0,
            0.3,
            [0, 0, 0.25],
          ),
        );
      for (let i = 0; i < 3; i++)
        frame([x, 3.375, z], 0.367 + (i * tau) / 3, () => {
          const p = [],
            uv = [],
            idx = [];
          for (let l = 0; l < 30; l++) {
            const t = l / 29,
              r = 0.087 + 0.788 * t,
              curve = 0.098 * t * t;
            const w =
              (0.035 + 0.061 * sin(t * 2.38)) * sqrt(min(1, (1.001 - t) * 9));
            for (let a = 0; a < 16; a++) {
              let f = cos((a * tau) / 16),
                dz = w * f;
              p.push(
                r,
                0.026 * t * t +
                  0.012 * sin((a * tau) / 16) +
                  dz * (0.42 - 0.33 * t),
                curve + dz,
              );
              uv.push(t * 1.4, 0.32 + dz * 1.86 + i * 0.26);
              if (l) {
                let b = l * 16 + a,
                  c = l * 16 + ((a + 1) % 16);
                idx.push(b - 16, c, b, b - 16, c - 16, c);
              }
            }
          }
          for (let j = 1; j < 15; j++) idx.push(464, 464 + j, 465 + j);
          const g = new T.BufferGeometry();
          g.setAttribute("position", new T.Float32BufferAttribute(p, 3));
          g.setAttribute("uv", new T.Float32BufferAttribute(uv, 2));
          g.setIndex(idx);
          g.computeVertexNormals();
          add("chalk", g, [0, 0, 0], [], 0.91);
          box("chalk", 0.15, -0.017, 0, 0.127, 0.015, 0.045, 0.006);
          for (const r of [0.147, 0.191])
            cyl("satin", r, -0.027, 0, 0.007, 0.006, 1, Y, 12);
        });
    });
  }
}
const floorY = 0.114,
  extension = 3.59,
  ridge = 10.65,
  peak = 4.24;
const roofY = (x) => peak - abs(x - ridge) * 0.3;
let work = "shell",
  stage = +4;
const structure = [];
function beam(m, x, y, z, w, h, d, tilt = 0, c = 1) {
  const g = new T.BoxGeometry(
    w,
    h,
    d,
    ...[w, h, d].map((q) =>
      Math.min(145, Math.ceil(q / (m === "rafters" ? 0.179 : 0.132))),
    ),
  );
  add(m, g, [x, y, z], [0, 0, tilt], c, ([a, b, f], n) =>
    m === "oak"
      ? [a * 0.38, f * 0.38]
      : m === "roof"
        ? [a * 0.298, f * 0.298]
        : [a * 0.61 + f * 0.2, b * 0.65 + f * 0.437],
  );
}
function panel(m, x1, x2, z1, z2, y0 = 0.11, high = 4.62) {
  const dim = [x2 - x1, high - y0, z2 - z1],
    g = new T.BoxGeometry(...dim, ...dim.map((q) => Math.ceil(q / 0.139)));
  g.translate((x1 + x2) / 2, (high + y0) / 2, (z1 + z2) / 2);
  const p = g.attributes.position;
  for (let j = 0; j < p.count; j++)
    p.setY(j, min(p.getY(j), roofY(p.getX(j)) + 0.026));
  add(m, g, [0, 0, 0], [], 1, ([a, b, f]) => [a * 0.8 + f * 0.8, b * 0.77]);
}
function architecture() {
  for (let [a, b, t] of [
    [5.365, ridge, 0.291457],
    [ridge, 13.322, -0.291457],
  ]) {
    const x = (a + b) / 2,
      w = (b - a) * 1.044,
      z = -1.648;
    beam("boards", x, roofY(x) + 0.049, z, w + 0.038, 0.103, 20.25, t);
    let e = a === ridge ? b : 4.543,
      center = (ridge + e) / 2;
    beam(
      "roof",
      center,
      roofY(center) + 0.154,
      z,
      abs(e - ridge) * 1.044 + 0.14,
      0.12,
      20.61,
      t,
    );
    for (let k = 0; k < 36; k++) {
      const f = -11.56 + k * 0.564;
      beam("rafters", x, roofY(x) - 0.096, f, w, 0.206, 0.079, t);
    }
    for (let k of [-11.371, -7.06, -6.818, 8.092])
      beam("paint", x, roofY(x) - 0.129, k, w, 0.231, 0.123, t);
  }
  beam("rafters", ridge, 4.093, -1.66, 0.163, 0.303, 20.18);
  beam("paint", 5.371, 2.721, -1.625, 0.138, 0.195, 20.33);
  beam("paint", 4.515, 2.522, -1.63, 0.122, 0.187, 20.68);
  beam("paint", 5.008, 2.645, -1.63, 1.073, 0.074, 20.6, 0.291457);
  beam("paint", 6.033, 2.753, -1.637, 0.126, 0.154, 20.07);
  beam("paint", 12.906, 3.395, -1.637, 0.143, 0.17, 20);
  // Enclose the longer return behind the floating shelves.
  beam("oak", 9.495, 0.083, -6.107, 7.144, 0.058, 3.604);
  panel("wall", 5.845, 6.008, -11.62, -10.67);
  panel("wall", 5.845, 6.008, -7.806, -7.7);
  panel("wall", 5.845, 6.008, -10.67, -7.806, 2.534);
  beam("dayglass", 6.018, 1.674, -9.24, 0.027, 1.735, 2.86);
  panel("wall", 5.918, 13.113, -11.55, -11.376, 2.669);
  panel("wall", 5.923, 13.102, -7.015, -6.871, 2.674);
  panel("wall", 12.966, 13.171, -11.55, -2.921);
  panel("sage", 10.402, 10.551, -6.86, -2.403);
  panel("wall", 10.413, 12.997, -2.581, -2.416);
  panel("wall", 10.361, 10.515, -2.55, -1.627);
  panel("wall", 10.361, 10.515, -1.627, -0.684, 2.376);
  panel("wall", 10.361, 10.515, -0.684, 0.214);
  panel("wall", 10.361, 13.057, 0.184, 0.341);
  // True shallow vestibule and a deep kitchen opening
  panel("wall", 11.208, 11.369, 2.61, 3.735);
  panel("wall", 11.208, 13.08, 2.595, 2.752);
  panel("wall", 10.369, 12.98, 0.195, 2.71, 3.205);
  panel("sage", 12.94, 13.155, -2.6, 0.34);
  panel("wall", 12.94, 13.155, 2.155, 5.124);
  panel("wall", 12.94, 13.155, 0.215, 2.181, 2.495);
  panel("wall", 11.203, 12.99, 3.56, 3.725);
  // Garden-side masonry return between the glazed bays
  panel("wall", 5.514, 6.049, 3.022, 5.31, 0.085, 2.798);
  panel("wall", 5.53, 6.09, 1.599, 2.225, 0.085, 2.823);
  beam("chalk", 6.066, 0.173, 4.161, 0.037, 0.126, 2.276);
  panel("plaster", 6.002, 7.826, 7.975, 8.2);
  panel("plaster", 8.63, 13.041, 8.176, 8.344);
  panel("plaster", 8.606, 8.726, 7.352, 8.34);
  panel("plaster", 7.732, 7.83, 7.854, 8.763);
  panel("wall", 7.745, 8.74, 8.71, 8.802);
  panel("wall", 8.593, 8.737, 8.259, 8.753);
  beam("oak", 8.215, 0.085, 8.346, 1.007, 0.056, 0.791);
  beam("boards", 8.204, 3.332, 8.571, 1.077, 0.1, 0.718);
  // Entry dimensions
  for (let z of [0.369, 2.14])
    beam("chalk", 12.951, 1.286, z, 0.214, 2.405, 0.073);
  beam("chalk", 12.951, 2.477, 1.257, 0.228, 0.077, 1.854);
  beam("oak", 12.861, 0.161, 1.27, 0.68, 0.104, 1.789);
  for (let z of [-1.636, -0.686])
    beam("chalk", 10.439, 1.253, z, 0.19, 2.285, 0.064);
  beam("chalk", 10.439, 2.378, -1.166, 0.19, 0.065, 1.03);
  // High workroom opening
  panel("wall", 6, 6.683, -7.015, -6.871, 0.114, 2.69);
  panel("wall", 7.722, 10.38, -7.015, -6.871, 0.114, 2.69);
  panel("wall", 6.68, 7.73, -7.015, -6.871, 2.343, 2.711);
  for (let x of [6.683, 7.722])
    beam("chalk", x, 1.226, -6.943, 0.074, 2.239, 0.217);
  beam("chalk", 7.202, 2.348, -6.943, 1.107, 0.072, 0.22);
  for (let x of [8.601]) {
    beam("dayglass", x, 1.772, -6.841, 0.625, 1.402, 0.019);
    for (let s of [-1, 1])
      beam("chalk", x + s * 0.327, 1.773, -6.81, 0.04, 1.477, 0.048);
    beam("chalk", x, 1.054, -6.77, 0.704, 0.058, 0.205);
  }
}
function alter(p, fn) {
  let {
    d: { axis, n, begin },
    ids,
  } = p;
  for (let i of ids) {
    const coord = p.d.xyz(i),
      normal = [0, 1, 2].map(
        (k) => raw.readInt8(begin + (6 + k) * n + i) / 127,
      );
    const [pos, no] = fn(coord, normal);
    for (let k = 0; k < 3; k++) {
      raw.writeInt16LE(round(pos[k] * 2350), begin + (k * n + i) * 2);
      if (no)
        raw.writeInt8(
          clamp(round(no[k] * 127), -127, 127),
          begin + (6 + k) * n + i,
        );
    }
  }
}
function shellPart(p) {
  const {
    name,
    key,
    mid: [x, y, z],
    size: [w, h, d],
    d: { id },
  } = p;
  if (
    ["50.3026", "50.7980", "63.1585", "63.2349", "63.3037", "63.3725"].includes(
      key,
    )
  )
    return null;
  if (id === 242 || key === "62.25698") return null;
  // Remove only the old stand carcasses. Keep the lamps and the bed.
  if (
    z < -7.04 &&
    z > -7.74 &&
    y < 0.675 &&
    w < 0.68 &&
    d < 0.65 &&
    (abs(x - 6.756) < 0.32 || abs(x - 9.472) < 0.32) &&
    !["wall", "white"].includes(name)
  )
    return null;
  if (
    x > 1.97 &&
    x < 4.45 &&
    z > 1.695 &&
    z < 4.17 &&
    y > 0.2 &&
    y < 1.2 &&
    [23, 142].includes(id)
  )
    return null;
  if (id === 211) {
    if (y > 0.565) return null;
    alter(p, ([a, b, c]) => [[a, b, c - extension]]);
    return "lacquer";
  }
  if (key === "62.21016") {
    alter(p, ([a, b, c]) => [[a, b, c - extension]]);
    return "lacquer";
  }
  if (id === 78 && w > 2.1) {
    alter(p, ([a, b, c]) => [[a, 0.11 + (b - 0.11) * 0.721, c - extension]]);
    return "woven";
  }
  if (id === 140 && z < -6.97 && y > 1.05) return null;
  if (
    x > 6.25 &&
    x < 6.77 &&
    z < -3.5 &&
    z > -4.55 &&
    ["clay", "soil", "fig"].includes(name)
  )
    return null;
  if (
    name === "roof" ||
    (name === "seam" && y > 3) ||
    (name === "white" && y >= 3.018 && x > 5.1)
  )
    return null;
  if (name === "wall") {
    if (
      ["50.9338", "54.9576", "51.2888", "55.6670", "54.0", "55.0"].includes(
        key,
      ) ||
      (x > 6 && z > 8.1) ||
      (z < -3.29 && x > 6 && y > 2.83)
    )
      return null;
    if (x > 5.15 && x < 6.04 && h > 3) {
      alter(p, ([a, b, c]) => [[a, Math.min(b, roofY(a) + 0.05), c]]);
      return name;
    }
  }
  if (
    x > 5 &&
    x < 5.95 &&
    y > 2.776 &&
    y < 3.16 &&
    z > -8.1 &&
    name !== "steel"
  )
    return null;
  if (x > 5.12 && x < 6.36 && y > 2.75 && y < 2.95 && name !== "wall")
    return null;
  if (x > 6.0 && x < 6.38 && name === "curtain" && z > 2.6 && z < 4.73)
    return null;
  if (
    x >= 5.17 &&
    x < 6.16 &&
    z > 2.952 &&
    z < 3.16 &&
    y > 1 &&
    y < 1.6 &&
    d < 0.32
  )
    return null;
  if (
    x > 5.975 &&
    z < -3.336 &&
    name !== "curtain" &&
    !["fern_02", "shrub_02"].includes(name) &&
    w < 8 &&
    x < 13.25 &&
    !(x < 6.13 && name === "steel") &&
    !(x < 6.12 && name === "white" && z > -6.9 && h > 1.6)
  ) {
    if (name === "wall" && x > 12.945) return null;
    alter(p, ([a, b, c]) => [
      [a, b > 2.77 ? min(b, roofY(a) + 0.035) : b, c - extension],
    ]);
    return revised(p);
  }
  if (x > 6.05 && abs(z + 3.357) < 0.025 && name === "white") {
    alter(p, ([a, b, c]) => [[a, b, c - extension]]);
    return name;
  }
  if (stage > 1) return furnishing(p);
  return revised(p);
}
architecture();
changes.push((js) =>
  js
    .replace(
      /if\(W.z<-3\.37.*?return!1\}function T\(W,Pe\)/,
      "return!1}function T(W,Pe)",
    )
    .replace(
      "N.position.set(12.885,1.737,-4.988)",
      "N.position.set(12.885,1.737,-8.578)",
    )
    .replace("point.z+4.987", "point.z+8.577")
    .replace("ve<-2.82", "ve<-6.41")
    .replace("world.z,-3.35", "world.z,-6.94")
    .replace("world.z,-3.35", "world.z,-6.94")
    .replace("11.87,2.63,-5.21", "11.87,2.63,-8.8")
    .replaceAll("1.245,-7.41", "1.245,-11.00"),
);

ceiling();
work = "prebuilt";
mat(
  "lacquer",
  "f6f3ef",
  0.37,
  0,
  0.54,
  `
 float trim=sin(world.y*1178.+world.z*19.+world.x*9.);
 diffuseColor.rgb*=.983+.008*trim;`,
);
mat(
  "milled",
  "fff2d7",
  0.39,
  0,
  0.52,
  `
 float grain=dot(diffuseColor.rgb,vec3(.21,.72,.07));
 diffuseColor.rgb=vec3(1.,.716,.428)*(.085+.86*pow(max(grain,.01),.55));
 `,
  ["wood_floor", 0.23, 1.45],
);
mat("reveal", "55463a", 0.49, 0.11, 0.35);
mat("nickel", "909090", 0.252, 0.88, 0.38);
mat("charcoal", "242326", 0.335, 0.53, 0.51);
mat(
  "meshback",
  "6f6b63",
  0.76,
  0,
  0.23,
  `
 vec2 th=tc*409.;
 vec2 aa=1.-smoothstep(vec2(.08),vec2(.7),fwidth(th));
 vec2 fil=cos(th*6.283)*aa;
 diffuseColor.rgb*=.89+.23*fil.x+.29*fil.y;
 `,
);
mat("plaster", "c6c8b9", 0.88, 0, 0, "", ["white_stucco", 0.32, 1.18]);
function kitchenPart(p) {
  const {
    d: { id },
    name,
    key,
    mid: [x, y, z],
    size: [w, h, d],
  } = p;
  if ((id === 52 || id === 56) && z > 8.15 && name === "wall" && z < 8.3)
    return "plaster";
  if (z < 3.15 || x < 8.1) return name;
  if (
    name === "oak" &&
    y > 0.25 &&
    (abs(y - 1.04) < 0.04 ||
      abs(y - 1.78) < 0.03 ||
      (x < 11.5 && z < 6.2 && y < 1))
  )
    return "milled";
  if (name === "white") {
    if (y > 1.09 && y < 1.74 && (x > 12.91 || z > 8.14)) return null;
    if (y < 1.04 || (x > 12 && x < 12.8 && y > 1.8 && z < 4.65))
      return "lacquer";
  }
  if (
    name === "iron" &&
    ((x > 12.21 && x < 12.3 && y < 0.99 && y > 0.28) ||
      (z > 7.53 && z < 7.595 && y < 0.99) ||
      (z > 5.91 && z < 5.94 && x < 11.2 && y < 1) ||
      (y > 2.8 && z > 5.1))
  )
    return null;
  if (
    ["wood", "chairpad", "reed", "shade"].includes(name) &&
    x < 11.6 &&
    x > 8.8 &&
    z < 5.8
  )
    return null;
  if (name === "gold" && z < 5.6) return null;
  if (name === "glow") return null;
  if (phase > 2) return devicePart(p);
  return name;
}
// Keep the oak grain continuous over the full return and top. Sample a single board.
function grain([x, y, z], n) {
  const edge = abs(n[1]) < 0.6;
  if (x > 12.28)
    return [
      0.675 + (edge ? y - 0.8 : x - 12.28) * 0.112,
      0.04 + (z - 4.56) * 0.241,
    ];
  if (z > 7.36)
    return [
      0.675 + (edge ? y - 0.8 : z - 7.51) * 0.116,
      0.04 + (x - 9.31) * 0.25,
    ];
  if (edge && abs(n[0]) > 0.5)
    return [0.675 + (z - 4.61) * 0.078, 0.12 + y * 0.66];
  return [0.675 + (edge ? y - 0.8 : z - 4.61) * 0.078, 0.05 + (x - 8.8) * 0.33];
}
function joinery() {
  // Deep edge reveal, blade pulls, toe kicks, vertical end caps and support brackets.
  function lip(x, y, w) {
    box("reveal", x, y, -0.001, w, 0.009, 0.013, 0.001);
    box("nickel", x, y - 0.006, 0.002, w - 0.009, 0.004, 0.019, 0.001, 0.63);
    box("nickel", x, y, 0.01, w - 0.011, 0.006, 0.003, 0.001, 0.69);
  }
  frame([12.296, 0, 0], -PI / 2, () => {
    for (const [x, w] of [
      [5.143, 0.835],
      [5.994, 0.835],
      [6.845, 0.835],
      [7.696, 0.835],
    ])
      for (const y of [0.327, 0.585, 0.843]) lip(x, y + 0.121, w);
    box("milled", 6.42, 1.11, -0.633, 3.403, 0.114, 0.026, 0.003, 1, [], grain);
    box("nickel", 6.42, 1.058, -0.619, 3.399, 0.004, 0.005, 0.001);
  });
  frame([0, 0, 7.587], PI, () => {
    for (let i = 0; i < 5; i++) {
      let x = -9.635 - i * 0.59;
      lip(x, 0.961, 0.576);
      box("lacquer", x, 0.508, 0.005, 0.579, 0.692, 0.016, 0.003, 0.985);
      box("reveal", x, 0.148, -0.001, 0.57, 0.049, 0.011);
    }
    box(
      "milled",
      -11.115,
      1.11,
      -0.562,
      3.56,
      0.114,
      0.025,
      0.003,
      1,
      [],
      grain,
    );
    box("nickel", -11.115, 1.058, -0.548, 3.56, 0.005, 0.005, 0.001);
  });
  frame([0, 0, 5.906], 0, () => {
    for (let i = 0; i < 4; i++)
      for (const y of [0.333, 0.583, 0.833])
        lip(9.208 + i * 0.603, y + 0.117, 0.587);
  });
  frame([11.521, 0, 0.339], -PI / 2, () => {
    for (const x of [3.757, 4.278])
      for (const y of [0.299, 0.65]) lip(x, y + 0.168, 0.508);
    box("reveal", 4.018, 0.139, -0.003, 1.05, 0.024, 0.02);
    box(
      "milled",
      4.018,
      2.394,
      -0.38,
      1.133,
      0.016,
      0.757,
      0.003,
      1,
      [],
      grain,
    );
  });
  for (const x of [8.845, 11.375]) {
    box("nickel", x, 0.122, 5.297, 0.074, 0.014, 1.212, 0.002, 0.57);
    box("reveal", x, 1.006, 5.296, 0.074, 0.004, 1.22);
    box("milled", x, 0.563, 4.685, 0.074, 0.884, 0.009, 0.001, 1, [], grain);
  }
  box("lacquer", 10.11, 0.566, 5.14, 2.44, 0.816, 0.02, 0.005);
  for (let x of [9.508, 10.112, 10.716])
    box("reveal", x, 0.563, 5.129, 0.003, 0.815, 0.002);
  box("reveal", 10.117, 0.985, 5.134, 2.456, 0.014, 0.019, 0.003);
  for (let i = 0; i < 3; i++)
    tag("kitchen.stools.seat-" + (i + 1), () =>
      stool(9.245 + 0.806 * i, 4.446, [0.037, -0.013, -0.044][i]),
    );
}
function stool(x, z, a) {
  frame([x, 0.114, z], a, () => {
    origin = origin.clone().scale(new T.Vector3(1.156, 1.019, 1.035));
    for (let k of [-1, 1]) {
      const x = 0.226 * k;
      for (let side of [-1, 1]) {
        line(
          "charcoal",
          [x, 0.008, side * 0.257],
          [x, 0.674, side * 0.184],
          0.014,
        );
        cyl("charcoal", x, 0.012, side * 0.257, 0.016, 0.017);
      }
      line("charcoal", [x, 0.67, -0.182], [x, 1.052, -0.247], 0.016);
      line("charcoal", [x, 0.657, -0.19], [x, 0.657, 0.211], 0.013);
      line("charcoal", [x, 0.281, -0.225], [x, 0.281, 0.225], 0.009);
      for (let y of [0.661, 1.024])
        cyl(
          "nickel",
          x + k * 0.016,
          y,
          -0.183 - (y - 0.661) * 0.17,
          0.0045,
          0.004,
          0.72,
          X,
          10,
        );
    }
    for (let [y, z] of [
      [0.285, 0.225],
      [0.666, 0.191],
      [0.664, -0.182],
      [1.035, -0.245],
    ]) {
      tube(
        "charcoal",
        [
          [-0.226, y, z],
          [0, y, z - (z < 0 ? 0.042 : 0)],
          [0.226, y, z],
        ],
        0.014,
        1,
        20,
        10,
      );
    }
    for (const back of [0, 1]) {
      let g = new T.PlaneGeometry(0.428, back ? 0.366 : 0.373, 28, 12),
        p = g.attributes.position;
      for (let j = 0; j < p.count; j++) {
        const x = p.getX(j),
          y = p.getY(j),
          q = 1 - (x / 0.214) ** 2;
        if (back)
          p.setXYZ(
            j,
            x,
            0.848 + y,
            -0.215 - y * 0.168 - q * (0.036 + 0.018 * (1 - (y / 0.184) ** 2)),
          );
        else p.setXYZ(j, x, 0.674 - 0.021 * q, y);
      }
      g.computeVertexNormals();
      add("meshback", g, [0, 0, 0], [], 1, ([x, y, z]) => [x, back ? y : z]);
    }
  });
}
if (phase >= 2) joinery();
mat(
  "inox",
  "a39e98",
  0.214,
  0.9,
  0.295,
  `
 float mark=sin(9380.*world.y+sin(world.x*88.+world.z*84.));
 float aa=1.-smoothstep(.0002,.0013,fwidth(world.y));
 diffuseColor.rgb*=.76+.12*mark*aa+.018*cos(877.*world.y)*clamp(aa+.16,0.,1.);
 `,
);
mat("glass", "131820", 0.108, 0.47, 0.97);
mat("enamel", "151417", 0.27, 0.38, 0.61);
mat("digits", "bcecf3", 0.24);
mat("chrome", "a5a5a5", 0.145, 0.91, 0.38);
mat("backsplash", "d7d5c4", 0.57, 0, 0.42, "", ["white_stucco", 0.18, 1.2]);
mat("bowl", "868583", 0.37, 0.78, 0.38);
function devicePart(p) {
  const {
    d: { id },
    name,
    key,
    mid: [x, y, z],
    size: [w, h, d],
  } = p;
  if (name === "brushed") return z > 6 ? "inox" : "nickel";
  if (name === "steel" && x > 8.4 && x < 8.6 && z > 7 && y > 0.3) return null;
  if (name === "steel" && x > 10.1 && x < 11.1 && z > 7)
    return y > 1.13 ? "chrome" : "bowl";
  if (name === "iron" && key === "32.0") return "glass";
  if (name === "iron" && x > 12 && x < 12.19 && y > 0.84 && z < 4.5)
    return "enamel";
  if (name === "smoke" && x > 12) return "glass";
  if (name === "steel" && x > 12 && z < 4.5) return "nickel";
  if (phase > 3) return detailPart(p);
  return name;
}
function timer(x, y, z, scale = 1) {
  box("glass", x, y, z, 0.142 * scale, 0.049 * scale, 0.005, 0.002);
  for (let [k, code] of ["bc", "abdeg", "abcdef", "acdfg"].entries()) {
    let cx = x + ((k - 1.5) * 0.025 + (k < 2 ? -0.005 : 0.005)) * scale;
    for (let [i, [dx, dy]] of [
      [0, 13],
      [8, 6.5],
      [8, -6.5],
      [0, -13],
      [-8, -6.5],
      [-8, 6.5],
      [0, 0],
    ].entries()) {
      if (!code.includes("abcdefg"[i])) continue;
      box(
        "digits",
        cx + dx * 0.001 * scale,
        y + dy * 0.001 * scale,
        z + 0.0035,
        (dx ? 0.002 : 0.014) * scale,
        (dx ? 0.012 : 0.002) * scale,
        0.002,
      );
    }
  }
  for (let dy of [-1, 1])
    box("digits", x, y + 0.006 * dy, z + 0.0035, 0.002, 0.002, 0.002);
}
function appliances() {
  // Profiled continuous wall linings
  box("backsplash", 11.116, 1.416, 8.175, 3.597, 0.693, 0.04, 0.004);
  box("backsplash", 12.936, 1.416, 6.417, 0.04, 0.693, 3.49, 0.004);
  frame([9.162, 0, 7.303], PI, () => {
    for (let [y, h] of [
      [0.824, 1.38],
      [1.85, 0.564],
    ]) {
      box("enamel", 0, y, -0.086, 0.829, h + 0.004, 0.034, 0.014);
      for (let s of [-1, 1])
        box(
          "nickel",
          s * 0.401,
          y,
          -0.012,
          0.004,
          h - 0.053,
          0.006,
          0.001,
          0.66,
        );
    }
    // Smooth integrated dark finger channel with two rolled steel edges
    for (let y of [1.515, 1.568]) {
      box("charcoal", 0, y, -0.024, 0.811, 0.018, 0.054, 0.006);
      box("nickel", 0, y, -0.001, 0.802, 0.004, 0.006, 0.001);
    }
    box("enamel", 0, 1.541, -0.047, 0.81, 0.038, 0.027, 0.009);
    for (let y of [1.548, 2.135])
      box("inox", -0.35, y, -0.09, 0.088, 0.013, 0.085, 0.005);
    for (let s of [-1, 1])
      cyl("charcoal", 0.322 * s, 0.13, -0.112, 0.029, 0.034);
    // Inset thermostat and status indicators
    box("glass", 0.252, 1.957, 0.002, 0.139, 0.051, 0.005, 0.002);
    for (let i = 0; i < 5; i++)
      box(
        i < 3 ? "digits" : "nickel",
        0.217 + 0.013 * i,
        1.956,
        0.006,
        0.006,
        0.011,
        0.001,
      );
    for (let i = 0; i < 6; i++)
      frame([0.288, 1.956, 0.006], 0, () =>
        box("nickel", 0, 0, 0, 0.018, 0.0018, 0.001, 0, 1, [
          0,
          0,
          (i * PI) / 3,
        ]),
      );
    for (let i = 0; i < 4; i++)
      box("charcoal", 0, 0.219 + 0.0075 * i, 0.001, 0.69, 0.004, 0.004, 0.001);
  });
  frame([11.44, 0, 4.357], -PI / 2, () => {
    // black porcelain door, layered perimeter frit, trim, vent and dial graduations
    box("glass", 0, 1.097, 0.006, 0.868, 0.416, 0.01, 0.004, 0.46);
    box("glass", 0, 1.097, 0.014, 0.681, 0.289, 0.007, 0.003, 0.93);
    for (let j = 0; j < 12; j++) {
      for (let k of [-1, 1]) {
        box(
          "enamel",
          0,
          1.097 + k * (0.136 + j * 0.0025),
          0.018,
          0.7,
          0.0012,
          0.001,
        );
        box(
          "enamel",
          k * (0.33 + j * 0.0026),
          1.097,
          0.018,
          0.0012,
          0.274,
          0.001,
        );
      }
    }
    for (let y of [0.856, 1.488])
      box("nickel", 0, y, -0.008, 0.903, 0.008, 0.033, 0.003);
    for (let k of [-1, 1])
      box("chrome", k * 0.378, 1.333, 0.013, 0.033, 0.036, 0.051, 0.007);
    timer(0, 1.412, 0.002, 1.08);
    for (let k of [-0.298, -0.158, 0.158, 0.301]) {
      cyl("charcoal", k, 1.414, -0.003, 0.046, 0.009, 1, Z, 40);
      cyl("inox", k, 1.414, 0.017, 0.033, 0.021, 1, Z, 44);
      cyl("nickel", k, 1.414, 0.029, 0.029, 0.004, 1, Z, 44);
      box("enamel", k, 1.434, 0.032, 0.0028, 0.015, 0.002);
      for (let i = -7; i <= 7; i++) {
        let a = i * 0.351;
        box(
          "chalk",
          k + 0.042 * sin(a),
          1.414 + 0.042 * cos(a),
          0.003,
          0.0017,
          i % 3 ? 0.003 : 0.006,
          0.002,
          0,
          1,
          [0, 0, -a],
        );
      }
    }
    for (let i = 0; i < 8; i++)
      box(
        "nickel",
        (i - 3.5) * 0.009,
        0.951,
        0.018,
        0.006,
        0.008,
        0.001,
        0,
        0.26,
      );
  });
  // Mixer, swivelling cartridge, separate flow lever and strainer
  for (let [y, r, h] of [
    [1.06, 0.034, 0.011],
    [1.069, 0.029, 0.01],
    [1.117, 0.022, 0.096],
    [1.167, 0.023, 0.008],
    [1.178, 0.019, 0.015],
  ])
    cyl("chrome", 10.623, y, 8.118, r, h);
  cyl("chrome", 10.65, 1.132, 8.118, 0.019, 0.059, 1, X);
  cyl("bowl", 10.68, 1.132, 8.118, 0.02, 0.005, 1, X);
  line("chrome", [10.679, 1.132, 8.118], [10.679, 1.23, 8.09], 0.005);
  for (let [r, y] of [
    [0.05, 0.9],
    [0.038, 0.901],
    [0.024, 0.902],
  ])
    ring("nickel", 10.64, y, 7.833, r, 0.003);
  for (let j = 0; j < 13; j++)
    cyl(
      "charcoal",
      10.64 + 0.029 * sin((j * tau) / 13),
      0.902,
      7.833 + 0.029 * cos((j * tau) / 13),
      0.004,
      0.002,
      1,
      Y,
      8,
    );
  for (let z of [5.312, 5.55])
    for (let x of [10.012, 10.47]) {
      const r = x > 10.3 ? 0.06 : 0.05;
      for (let j = 0; j < 30; j++)
        cyl(
          "nickel",
          x + cos((j * tau) / 30) * r,
          1.119,
          z + sin((j * tau) / 30) * r,
          0.003,
          0.012,
          0.82,
          Y,
          6,
        );
      ring("nickel", x, 1.101, z, r + 0.019, 0.002, 0.9);
    }
  for (let i = 0; i < 4; i++) {
    let z = 5.266 + 0.104 * i;
    ring("nickel", 10.637, 1.1, z, 0.031, 0.002);
    for (let j = -3; j <= 3; j++)
      box(
        "chalk",
        10.637 - 0.038 * cos(j * 0.417),
        1.101,
        z + 0.038 * sin(j * 0.417),
        0.004,
        0.0015,
        0.0017,
        0,
        1,
        [0, j * 0.417, 0],
      );
  }
}
if (phase >= 3) {
  appliances();
  changes.push((js) =>
    js
      .replace(
        'let ct=["satin"',
        'let probe=new di(256,{type:Rt}),roomCam=new Wn(.05,52,probe);roomCam.position.set(10.41,1.57,6.64);let ct=["satin"',
      )
      .replace(
        "nt.update(n,r);for(let W of ct)a[W].envMap=Ne.texture",
        "nt.update(n,r);roomCam.update(n,r);for(let W of ct)a[W].envMap=" +
          JSON.stringify(Object.keys(env)) +
          ".includes(W)?probe.texture:Ne.texture",
      )
      .replace(
        "let g=`varying vec2 tc;",
        `if(["inox","chrome","glass","bowl","nickel"].includes(i))u.fragmentShader=u.fragmentShader.replace("#include <envmap_physical_pars_fragment>",Xe.envmap_physical_pars_fragment.replace("vec4 envMapColor = textureLod( envMap, envMapRotation * reflectVec", "vec3 roomDist=(mix(vec3(5.96,.106,1.23),vec3(12.95,3.92,8.17),step(vec3(0.),reflectVec))-world)/(reflectVec+vec3(1e-6)); reflectVec=normalize(world+max(.01,min(roomDist.x,min(roomDist.y,roomDist.z)))*reflectVec-vec3(10.41,1.57,6.64)); vec4 envMapColor = textureLod( envMap, envMapRotation * reflectVec"));let g=\`varying vec2 tc;`,
      )
      .replace(
        'i==="glow"&&(c.emissive',
        'i==="digits"&&(c.emissive=new Ve(.35,.67,.72)),i==="glow"&&(c.emissive',
      ),
  );
}
mat("glaze", "efebe5", 0.212, 0, 0.76);
mat(
  "leaves",
  "68943c",
  0.52,
  0,
  0.38,
  `
 float line=abs(tc.x-.5);
 diffuseColor.rgb*=.83+.16*tc.y+.13*smoothstep(.47,.49,.5-line)+.07*sin((tc.y-line*.75)*64.);
 `,
);
mat("jar", "b0a890", 0.175, 0.1, 0.9);
mat("linen", "e8dfcf", 0.78, 0, 0.18, "", ["rough_linen", 0.64, 2.87]);
function detailPart(p) {
  const {
    d: { id },
    name,
    key,
    mid: [x, y, z],
    size: [w, h, d],
  } = p;
  if (
    (name === "clay" ||
      name === "door" ||
      name === "oat" ||
      name === "white" ||
      name === "oak") &&
    y > 1.81 &&
    x > 9.34 &&
    (z > 7.8 || x > 12.42)
  )
    return null;
  if (
    (name === "door" || name === "gold" || name === "oat") &&
    x < 10 &&
    z > 7.88 &&
    y > 1.1 &&
    y < 1.42
  )
    return null;
  if (name === "fruit") return "citrus";
  return name;
}
function plant(x, y, z, scale = 1, hanging = false) {
  const s = scale;
  turn(
    "glaze",
    x,
    y,
    z,
    [
      [0, 0],
      [0.073, 0.002],
      [0.077, 0.006],
      [0.093, 0.143],
      [0.095, 0.146],
      [0.095, 0.155],
      [0.087, 0.158],
      [0.083, 0.137],
      [0, 0.137],
    ].map((a) => a.map((e) => e * s)),
    1,
    28,
  );
  cyl("reveal", x, y + 0.143 * s, z, 0.084 * s, 0.004);
  for (let i = 0; i < (hanging ? 6 : 14); i++) {
    const a = i * 2.4,
      r = (0.089 + rand() * 0.095) * s,
      h = (0.095 + rand() * 0.19) * s;
    let trail = hanging && i < 4;
    let points = trail
      ? [
          [x, y + 0.14 * s, z],
          [x + 0.055 * i - 0.09, y + 0.201 * s, z - 0.09 * s],
          [x + 0.04 * i - 0.062, y + 0.119 * s, z - 0.189 * s],
          [
            x + 0.036 * i - 0.063,
            y - (0.15 + 0.38 * rand()) * s,
            z - 0.228 * s,
          ],
        ]
      : [
          [x, y + 0.136 * s, z],
          [
            x + cos(a) * r * 0.36,
            y + 0.14 * s + h * 0.77,
            z + sin(a) * r * 0.36,
          ],
          [x + cos(a) * r, y + 0.14 * s + h, z + sin(a) * r],
        ];
    const path = new T.CatmullRomCurve3(points.map(v));
    add(
      "leaves",
      new T.TubeGeometry(path, 12, 0.0021 * s, 5),
      [0, 0, 0],
      [],
      0.75,
    );
    for (let j = 0; j < (trail ? 13 : 3); j++) {
      const pos = path.getPoint(trail ? 0.24 + j * 0.06 : 0.54 + 0.21 * j),
        ang = a + j * 2.37;
      let g = new T.PlaneGeometry(1, 1, 4, 7),
        p = g.attributes.position;
      const l = (0.072 + rand() * 0.051) * s * (trail ? 0.74 : 1);
      for (let k = 0; k < p.count; k++) {
        let u = p.getX(k) * 2,
          t = p.getY(k) + 0.5;
        let width = 0.258 * sin(t * PI) ** 0.68 * (1.36 - 0.8 * t);
        p.setXYZ(k, l * width * u, l * t, l * (0.088 * abs(u) - 0.314 * t * t));
      }
      g.computeVertexNormals();
      add(
        "leaves",
        g,
        pos.toArray(),
        [-(trail ? 2.23 : 0.63) - rand() * 0.9, ang, 0.33, "YXZ"],
        [0.53 + rand() * 0.51, 0.53 + rand() * 0.66, 0.54 + rand() * 0.54],
      );
    }
  }
}
function mug(x, y, z, c, a = 0) {
  frame([x, y, z], a, () => {
    turn(
      "glaze",
      0,
      0,
      0,
      [
        [0, 0],
        [0.03, 0.001],
        [0.037, 0.007],
        [0.042, 0.029],
        [0.042, 0.092],
        [0.041, 0.096],
        [0.038, 0.096],
        [0.037, 0.092],
        [0.036, 0.026],
        [0.029, 0.014],
        [0, 0.012],
      ],
      c,
      24,
    );
    tube(
      "glaze",
      [
        [0.039, 0.077, 0],
        [0.064, 0.076, 0],
        [0.069, 0.05, 0],
        [0.057, 0.029, 0],
        [0.036, 0.026, 0],
      ],
      0.005,
      c,
      16,
      8,
    );
  });
}
function plate(x, y, z, r = 0.12, c = 1) {
  turn(
    "glaze",
    x,
    y,
    z,
    [
      [0, 0],
      [0.62, 0.001],
      [0.68, 0.041],
      [0.97, 0.141],
      [1, 0.175],
      [0.99, 0.193],
      [0.94, 0.194],
      [0.67, 0.099],
      [0.51, 0.061],
      [0, 0.061],
    ].map((a) => a.map((e) => e * r)),
    c,
    36,
  );
}
function stock(x, y, z, h, r, c) {
  turn(
    "jar",
    x,
    y,
    z,
    [
      [0, 0],
      [r * 0.95, 0.001],
      [r, 0.008],
      [r, h - 0.027],
      [r * 0.86, h - 0.019],
      [r * 0.86, h - 0.01],
      [0, h - 0.01],
    ],
    c,
    28,
  );
  for (let h0 of [0.008, h - 0.024])
    ring("glaze", x, y + h0, z, r, 0.0016, 0.66, Y, 24);
  cyl("teak", x, y + h - 0.007, z, r * 0.96, 0.016, 1, Y, 28);
  ring("reveal", x, y + h - 0.014, z, r * 0.91, 0.0016);
}
function outlet(x, y, z, angle) {
  frame([x, y, z], angle, () => {
    box("lacquer", 0, 0, 0, 0.133, 0.09, 0.009, 0.004, 0.96);
    for (let j of [-1, 1]) {
      box("chalk", j * 0.03, 0, 0.006, 0.055, 0.059, 0.005, 0.004, 0.87);
      for (let i of [-1, 1])
        box("reveal", j * 0.03 + i * 0.008, 0.007, 0.01, 0.003, 0.009, 0.003);
      cyl("reveal", j * 0.03, -0.009, 0.01, 0.003, 0.002, 1, Z, 10);
    }
  });
}
mat(
  "citrus",
  "ffde53",
  0.46,
  0,
  0.29,
  `
 float speckle=sin(1160.*world.x+sin(world.z*1112.))*sin(1441.*world.y+cos(1231.*world.z));
 diffuseColor.rgb*=vec3(.93,.81,.57)*(.97+.058*speckle);
 `,
);
function details() {
  outlet(11.235, 1.346, 8.152, PI);
  outlet(12.912, 1.337, 6.026, -PI / 2);
  outlet(9.677, 1.34, 8.152, PI);
  // shelves
  plant(9.514, 1.804, 7.998, 0.85, true);
  plant(10.324, 1.804, 8, 0.94);
  for (let [i, h] of [0.19, 0.165, 0.215, 0.182, 0.166, 0.204].entries())
    stock(
      10.552 + i * 0.144,
      1.804,
      7.991,
      h,
      0.058,
      ["b0794c", "d4be86", "dbc68c", "844f2a", "73482a", "dab06d"][i],
    );
  for (let i = 0; i < 4; i++)
    mug(
      9.77 + 0.127 * i,
      1.804,
      7.994,
      ["cec2aa", "777e78", "bbbabb", "f3f1ec"][i],
      i * 0.721,
    );
  for (let j = 0; j < 3; j++) {
    const x = 11.44 + j * 0.237;
    for (let i = 0; i < [3, 6, 4][j]; i++)
      plate(x, 1.804 + i * 0.019, 8, 0.113, j === 1 ? 0.74 : 1);
  }
  for (let i = 0; i < 7; i++) plate(12.77, 1.806 + 0.018 * i, 5.1, 0.131);
  for (let j = 0; j < 4; j++)
    stock(
      12.77,
      1.805,
      5.456 + 0.193 * j,
      0.258 - 0.03 * j,
      0.081,
      ["bb8857", "675c50", "e8d4b9", "bdaf94"][j],
    );
  for (let j = 0; j < 3; j++) {
    for (let i = 0; i <= 2 - j; i++)
      turn(
        "glaze",
        12.772,
        1.805 + 0.044 * i,
        6.383 + 0.275 * j,
        [
          [0, 0],
          [0.061, 0.003],
          [0.084, 0.019],
          [0.106, 0.046],
          [0.119, 0.082],
          [0.117, 0.091],
          [0.106, 0.089],
          [0.094, 0.055],
          [0.06, 0.017],
          [0, 0.01],
        ],
        ["b8c2b0", "e1ddd3", "e9dcd0"][j],
      );
  }
  plant(12.757, 1.805, 7.36, 0.84);
  // Espresso maker, pressure gauge and drip tray
  frame([12.641, 1.056, 7.053], -1.74, () => {
    box("enamel", 0, 0.16, -0.08, 0.334, 0.315, 0.207, 0.025);
    box("inox", 0, 0.318, 0.017, 0.345, 0.128, 0.363, 0.021);
    box("nickel", 0, 0.026, 0.008, 0.338, 0.049, 0.379, 0.012);
    box("enamel", 0, 0.049, 0.106, 0.317, 0.009, 0.15, 0.004);
    for (let i = 0; i < 18; i++)
      box("nickel", -0.144 + 0.017 * i, 0.056, 0.104, 0.008, 0.003, 0.142);
    for (let i of [-1, 1]) {
      cyl("charcoal", 0.122 * i, 0.32, 0.206, 0.025, 0.025, 1, Z);
      ring("chrome", 0.122 * i, 0.32, 0.216, 0.024, 0.0015, 1, Z);
    }
    cyl("chalk", 0, 0.32, 0.201, 0.042, 0.008, 1, Z);
    ring("chrome", 0, 0.32, 0.208, 0.043, 0.004, 1, Z);
    line("enamel", [0, 0.32, 0.208], [-0.014, 0.343, 0.208], 0.002);
    cyl("nickel", 0, 0.237, 0.112, 0.062, 0.04);
    cyl("charcoal", 0, 0.214, 0.112, 0.051, 0.019);
    line(
      "charcoal",
      [0, 0.213, 0.122],
      [0.088, 0.205, 0.289],
      0.012,
      1,
      18,
      0.018,
    );
    cyl("chrome", 0, 0.192, 0.115, 0.012, 0.038);
    tube(
      "chrome",
      [
        [-0.13, 0.266, 0.107],
        [-0.16, 0.195, 0.131],
        [-0.139, 0.081, 0.14],
      ],
      0.006,
    );
    mug(0, 0.057, 0.113, "ede1cf", 0.12);
    for (let i of [-1, 1])
      mug(i * 0.077, 0.383, 0.043, "f7f2df", i > 0 ? 0 : PI);
  });
  // Caddy with wooden spoons and steel whisk
  turn(
    "glaze",
    10.021,
    1.056,
    7.971,
    [
      [0, 0],
      [0.072, 0.002],
      [0.075, 0.156],
      [0.065, 0.156],
      [0.065, 0.012],
      [0, 0.012],
    ],
    "999781",
  );
  for (let i = 0; i < 6; i++) {
    let x = 10.021 + 0.12 * cos(i * 2.4),
      z = 7.971 + 0.102 * sin(i * 2.4),
      y = 1.366 + 0.039 * rand();
    line(i < 4 ? "teak" : "nickel", [10.021, 1.099, 7.971], [x, y, z], 0.007);
    if (i < 4)
      ball("teak", x, y, z, 0.027, 0.052, 0.009, 1, [
        0,
        i,
        -0.32 * cos(i * 2.4),
      ]);
    else
      for (let j = 0; j < 4; j++)
        ring(
          "chrome",
          x,
          y,
          z,
          0.021 + j * 0.003,
          0.0012,
          0.6,
          [sin(j), 0, cos(j)],
          18,
        );
  }
  stock(9.718, 1.056, 7.939, 0.192, 0.056, "cdbe96");
  stock(9.553, 1.056, 7.921, 0.136, 0.05, "70624e");
  cyl("glaze", 10.162, 1.12, 8.013, 0.034, 0.129, "d0c29d");
  cyl("nickel", 10.162, 1.197, 8.013, 0.014, 0.036);
  line("charcoal", [10.162, 1.217, 8.013], [10.162, 1.217, 7.962], 0.005);
}
if (phase >= 4) details();
// A room reflection on the brushed doors. Project the visible surfaces only.
const finish = `void main(){
 vec2 uv=projected.xy/projected.w;
 float dist=length(cameraPosition-point);
 float facing=abs(dot(normalize(cameraPosition-point),vec3(0.,0.,1.)));
 float grain=fract(sin(floor(point.y*2349.))*4319.163)-.5;
 float phase=fract(sin(dot(floor(point.xy*1701.),vec2(32.341,57.721)))*1213.87);
 vec3 sum=vec3(0.);
 for(int j=0;j<24;j++){
   float theta=float(j)*2.4+phase*6.28;
   vec2 shift=vec2(.005,.022)*vec2(sin(theta),cos(theta))*sqrt((float(j)+.5)/24.);
   sum+=min(texture2D(tDiffuse,uv+shift).rgb,vec3(2.2));
 }
 vec3 r=sum/24.;
 float u=(point.x-9.162)*1.22;
 float v=point.y<1.54?(point.y-.824)/1.38:(point.y-1.85)/.564;
 float edge=min(.5-abs(u),.5-abs(v));
 float highlight=pow(max(0.,cos(9.*u+.21*cameraPosition.x+.13*cameraPosition.z)),16.);
 vec3 col=mix(vec3(.052,.048,.045),vec3(.036,.028,.022),night)+(.349+.2*pow(1.-facing,3.))*r;
 col*=.84+.22*smoothstep(-.47,.41,v)+.094*grain+.036*phase;
 col+=vec3(.087*highlight+.11*exp(-abs(u+.455)*60.))*(1.-.63*night);
 gl_FragColor=vec4(col,smoothstep(.004,.035,edge)* .874);
 #include <tonemapping_fragment>
 #include <colorspace_fragment>
}`;
if (phase >= 5)
  changes.push((js) =>
    js
      .replace(
        "let O=[L,A,U,N,D];",
        "let cooler=Bs(.817,1.997," +
          JSON.stringify(finish) +
          ",t?320:640);cooler.material.uniforms.night=Ji;cooler.rotation.y=Math.PI;cooler.position.set(9.162,1.134,7.3018);cooler.material.transparent=true;cooler.material.depthWrite=false;let O=[L,A,U,N,D,cooler];",
      )
      .replace("Ze=new Map([[L", "Ze=new Map([[cooler,[.02,.05]],[L")
      .replace(
        "D.visible=W>6.43",
        "cooler.visible=W>5.6&&ve>-.92&&ve<7.301,D.visible=W>6.43",
      )
      .replace(
        "balanced+=night*vec3",
        `balanced*=mix(vec3(1.),vec3(1.18,1.24,1.29),indoors*(1.-.81*night));
 balanced+=vec3(.048,.048,.052)*indoors*(1.-night)*smoothstep(.015,.21,lum);
 balanced*=1.+.55*smoothstep(2.63,3.76,world.y)*indoors*(1.-night);
 balanced+=night*vec3`,
      )
      .replace("new di(128,{type:Rt})", "new di(192,{type:Rt})")
      .replace(
        "reflectedLight.directSpecular*=.57+.43*visibility;",
        `reflectedLight.directSpecular*=.57+.43*visibility;
 \${['chrome','nickel','bowl','inox'].includes(i)?\`
 vec3 wr=reflect(normalize(world-cameraPosition),transformDirectionByInverseViewMatrix(normal,viewMatrix));
 vec3 k=abs(wr);
 float dark=mix(.09,.8,smoothstep(.1,.64,k.y))+.15*k.x;
 float tell=.23+.67*pow(abs(sin(wr.x*6.1+wr.z*2.7+world.y*.08)),3.);
 reflectedLight.indirectSpecular*=dark*tell;
 \`:""}`,
      )
      .replace(
        "(.96+Ji.value*1.51+(2.35-1.73",
        "(.96+Ji.value*1.51+(2.47-1.85",
      ),
  );
// The supplemental rooms are independent survey spaces. Their link to the main floor is unknown.
mat("slate", "c4c8cf", 0.6, 0, 0.3, "", ["concrete_tiles", 0.36, 2.4]);
mat("utility", "606469", 0.72, 0, 0.21, "", ["white_stucco", 0.6, 1.56]);
mat(
  "calacatta",
  "f9f8f4",
  0.289,
  0,
  0.51,
  `
 float seam=sin(world.z*3.+world.y*4.+world.x*2.6+1.3*sin(4.8*world.z+world.y*1.8)+.18*sin(19.*world.x+world.y*21.+18.*world.z)+.062*sin(39.*world.z+70.*world.y));
 diffuseColor.rgb*=.92-.149*exp(-abs(seam)*19.)-.066*exp(-abs(seam)*3.);`,
  ["white_stucco", 0.08, 1.51],
);
mat("ash", "ffe9d3", 0.44, 0, 0.34, "", ["wood_floor", 0.29, 2.6]);
mat("doormat", "c3a481", 0.821, 0, 0, "", ["ribbed_corduroy", 0.38, 1.85]);
mat("porch", "efece5", 0.81, 0, 0, "", ["white_stucco", 0.29, 1.58]);
mat("aluminium", "f2f3f6", 0.334, 0.32, 0.47);
mat("dayglass", "edf8ff", 0.16);
mat("mist", "96b6bf", 0.21, 0, 1.31);
changes.push((js) =>
  js
    .replace(
      'i==="digits"&&(c.emissive',
      'i==="dayglass"&&(c.emissive=new Ve(1.2,1.33,1.5)),i==="mist"&&(c.opacity=.14,c.transparent=true,c.depthWrite=false),i==="digits"&&(c.emissive',
    )
    .replace("ve.castShadow=!0),zs(W)", 've.castShadow=W!=="mist"),zs(W)')
    .replace(
      "a.light.emissive.setRGB",
      "a.dayglass.emissive.setRGB(...(ve?[.013,.02,.041]:[1.2,1.33,1.5])),a.light.emissive.setRGB",
    ),
);
function ceilingArea(w, d, h) {
  box("chalk", 0, h + 0.03, 0, w, 0.06, d);
  for (let i = -w / 2 + 0.09; i < w / 2; i += 0.14)
    box("paint", i, h - 0.002, 0, 0.003, 0.006, d, 0, 0.51);
  for (let z = -d / 2 + 0.14; z <= d / 2; z += 0.57)
    box("chalk", 0, h - 0.086, z, w, 0.173, 0.078, 0.004);
}
const grainWall = ([x, y, z], n) => [0.46 * (x + z), y * 0.41];
const grainFloor = ([x, y, z]) => [x * 0.433, z * 0.419];
function service() {
  wing = 20;
  box("porch", 0, 1.41, -1.78, 4.1, 2.82, 0.109);
  for (let sign of [-1, 1])
    box("porch", sign * 2.02, 1.41, 0, 0.09, 2.82, 3.59);
  box("chalk", 0, 1.41, 1.76, 4, 2.82, 0.09);
  for (let i = 0; i < 6; i++)
    for (let j = 0; j < 5; j++)
      box(
        "utility",
        -1.69 + 0.676 * i,
        -0.025,
        -1.42 + 0.71 * j,
        0.674,
        0.05,
        0.708,
        0.001,
        0.91 + rand() * 0.16,
      );
  ceilingArea(4.03, 3.54, 2.82);
  for (let z of [-1.172, -0.651, 1.024])
    box("paint", 0, 2.696, z, 4, 0.25, 0.096);
  for (let i of [1.36, 1.904]) {
    box("chalk", -1.789, i, -0.306, 0.383, 0.04, 2.81, 0.003);
    box("chalk", -0.935, i, -1.554, 1.267, 0.041, 0.34, 0.003);
    for (let z of [-1.28, -0.013, 0.842])
      box(
        "chalk",
        -1.838,
        i - 0.132,
        z,
        0.046,
        0.353,
        0.046,
        0.003,
        1,
        [0, 0, -0.692],
      );
    for (let x of [-1.32, -0.511])
      box(
        "chalk",
        x,
        i - 0.132,
        -1.607,
        0.042,
        0.29,
        0.042,
        0.003,
        1,
        [0.724, 0, 0],
      );
    box("chalk", 1.354, i, -1.562, 0.998, 0.043, 0.324, 0.004);
  }
  box("paint", 0.13, 0.45, -1.45, 0.106, 0.9, 0.583, 0.003);
  box("lacquer", 1.011, 0.904, -1.453, 1.96, 0.044, 0.574, 0.004, "fffbec");
  for (let s of [0, 1])
    box("chalk", 0.483 + s * 0.508, 0.8, -1.447, 0.47, 0.226, 0.415, 0.056);
  tube(
    "bowl",
    [
      [0.5, 0.75, -1.46],
      [0.5, 0.609, -1.46],
      [0.664, 0.6, -1.46],
      [0.713, 0.599, -1.71],
    ],
    0.024,
  );
  tube(
    "chrome",
    [
      [0.74, 0.922, -1.644],
      [0.74, 1.208, -1.644],
      [0.74, 1.22, -1.461],
      [0.74, 1.145, -1.461],
    ],
    0.011,
  );
  for (let i = 0; i < 2; i++)
    box(
      "bowl",
      0.486 + 0.51 * i,
      0.926,
      -1.438,
      0.443,
      0.006,
      0.35,
      0.003,
      0.413,
    );
  frame([-0.552, 0.006, -1.242], -0.13, () => {
    box("lacquer", 0, 0.496, 0, 0.728, 0.977, 0.724, 0.027, 1.46);
    box("lacquer", 0, 0.967, 0, 0.733, 0.083, 0.732, 0.014);
    box("paint", 0, 1.009, 0.045, 0.648, 0.019, 0.51, 0.009, 0.79);
    box("lacquer", 0, 1.072, -0.284, 0.717, 0.19, 0.158, 0.037);
    box(
      "inox",
      0,
      1.075,
      -0.189,
      0.656,
      0.14,
      0.04,
      0.018,
      0.85,
      [-0.38, 0, 0],
    );
    for (let i = -1; i < 2; i++) {
      cyl("charcoal", 0.182 * i, 1.084, -0.152, 0.041, 0.041, 1, [0, 0.36, 1]);
      cyl("bowl", 0.182 * i, 1.084, -0.134, 0.034, 0.02, 1, [0, 0.36, 1]);
    }
    for (let k of [-1, 1])
      box("paint", k * 0.364, 0.446, 0, 0.007, 0.694, 0.518, 0.003);
  });
  frame([-1.513, 0.008, -1.381], 0.4, () => {
    for (let x of [-0.208, 0.208]) {
      box("bowl", x, 0.932, 0, 0.053, 1.864, 0.067, 0.006, 1, [0.051, 0, 0]);
      box(
        "bowl",
        x,
        0.928,
        -0.107,
        0.038,
        1.846,
        0.062,
        0.004,
        1,
        [0.184, 0, 0],
      );
    }
    for (let j = 0; j < 5; j++)
      box(
        "bowl",
        0,
        0.24 + j * 0.296,
        0.029 - (0.24 + j * 0.296) * 0.05,
        0.405,
        0.035,
        0.101,
        0.003,
      );
    box("glaze", 0, 1.86, 0.042, 0.5, 0.066, 0.15, 0.015, "8c2526");
  });
  for (let i = 0; i < 4; i++) {
    box(
      "aluminium",
      -1.744,
      0.036 + i * 0.209,
      -0.436,
      0.405,
      0.06,
      0.658,
      0.03,
    );
    for (let k of [-1, 1])
      cyl("aluminium", -1.61, 0.363, -0.436 + 0.249 * k, 0.011, 0.646);
  }
  frame([-0.922, 2.289, -0.594], 0.44, () => {
    cyl("aluminium", 0, 0.193, 0, 0.061, 0.343);
    cyl("chalk", 0, 0, 0, 0.112, 0.209, 1, Z);
    for (let a = 0; a < 3; a++)
      ball(
        "utility",
        0.107 * sin(a * 2.094),
        0.107 * cos(a * 2.094),
        0.098,
        0.069,
        0.127,
        0.02,
        0.7,
        [0, 0.2, -a * 2.094],
      );
    for (let i = 0; i < 8; i++)
      ring("nickel", 0, 0, 0.201 - i * 0.006, 0.042 + 0.03 * i, 0.002, 1, Z);
    for (let i = 0; i < 36; i++)
      line(
        "nickel",
        [0, 0, 0.206],
        [0.252 * sin((i * tau) / 36), 0.252 * cos((i * tau) / 36), 0.147],
        0.0019,
        0.6,
        6,
      );
  });
  wing = 0;
}
function bathAnnex() {
  wing = 30;
  box("ash", 0, -0.03, 0, 2.146, 0.06, 3.072, 0, 0.67, [], grainFloor);
  for (let i = 0; i < 2; i++)
    for (let j = 0; j < 3; j++)
      box(
        "calacatta",
        -0.54 + i * 1.08,
        0.534 + j * 1.071,
        -1.532,
        1.078,
        1.068,
        0.072,
        0.002,
      );
  for (let k of [-1, 1]) {
    box("calacatta", k * 1.103, 1.58, 0, 0.065, 3.16, 3.04);
    box(
      "ash",
      k * 1.061,
      1.201,
      -1.013,
      0.02,
      2.4,
      0.999,
      0,
      0.914,
      [],
      grainWall,
    );
  }
  box("porch", 0, 1.55, 1.553, 2.209, 3.1, 0.072);
  box("chalk", -0.26, 0.594, 1.365, 1.551, 1.188, 0.361);
  box("chrome", -0.391, 0.926, 1.155, 0.266, 0.144, 0.011, 0.003);
  for (let i of [-1, 1])
    cyl("bowl", -0.386 + 0.057 * i, 0.926, 1.142, 0.047, 0.021, 1, Z);
  box("glaze", -0.385, 0.288, 0.906, 0.445, 0.336, 0.598, 0.15, 1, [], null, 5);
  box(
    "chalk",
    -0.385,
    0.464,
    0.901,
    0.443,
    0.049,
    0.592,
    0.024,
    1,
    [],
    null,
    4,
  );
  box("dayglass", -0.173, 1.907, 1.499, 0.968, 1.27, 0.051);
  box("chalk", -0.173, 1.27, 1.459, 1.059, 0.043, 0.133);
  for (let i of [-1, 1])
    box("chalk", -0.173 + i * 0.497, 1.914, 1.455, 0.057, 1.34, 0.059);
  box("milled", 0.778, 0.852, 0.431, 0.576, 0.093, 1.849, 0.006);
  box("chalk", 0.799, 0.386, 0.165, 0.494, 0.042, 1.073, 0.005);
  box("chalk", 0.799, 0.609, -0.35, 0.494, 0.421, 0.029);
  box("doormat", 0.781, 0.571, 0.166, 0.405, 0.314, 0.384, 0.02);
  turn(
    "glaze",
    0.749,
    0.897,
    0.415,
    [
      [0, 0],
      [0.099, 0.001],
      [0.166, 0.041],
      [0.208, 0.099],
      [0.216, 0.13],
      [0.203, 0.135],
      [0.185, 0.09],
      [0.095, 0.031],
      [0, 0.027],
    ],
    1,
    56,
  );
  tube(
    "chrome",
    [
      [0.98, 0.902, 0.414],
      [0.98, 1.211, 0.414],
      [0.822, 1.22, 0.414],
      [0.822, 1.134, 0.414],
    ],
    0.012,
  );
  box("nickel", 1.042, 1.643, 0.421, 0.019, 1.207, 0.619, 0.008);
  box("mist", 0.533, 1.259, -0.456, 1.027, 2.514, 0.008);
  box("chrome", 0.533, 0.008, -0.456, 1.027, 0.016, 0.016);
  line("chrome", [1.065, 2.243, -1.06], [0.544, 2.243, -1.059], 0.017);
  box("nickel", 0.542, 2.22, -1.059, 0.396, 0.014, 0.394, 0.006);
  cyl("chrome", 1.016, 1.182, -1.064, 0.094, 0.089, 1, X);
  tube(
    "chrome",
    [
      [0.99, 1.18, -1.04],
      [0.931, 0.549, -1.176],
      [0.915, 1.42, -1.28],
    ],
    0.008,
  );
  plant(0.31, 1.188, 1.334, 0.667);
  for (let i = 0; i < 4; i++) plate(0.781, 0.902 + 0.023 * i, 1.006, 0.135);
  box("doormat", -0.09, 0.011, 0.007, 0.784, 0.019, 0.702, 0.004);
  ceilingArea(2.152, 3.061, 3.039);
  wing = 0;
}
mat("storm", "363943", 0.41, 0.14, 0.39);
const detail = fixtures({ box, cyl, line, frame, mat, tag });
function arrival() {
  wing = 40;
  box("porch", -1.884, 1.409, 0.614, 0.179, 2.818, 4.104);
  box("porch", -0.561, 1.4, -1.329, 2.576, 2.8, 0.151);
  box("porch", 0.616, 1.401, -3.345, 0.145, 2.802, 4.143);
  box("porch", -0.635, 1.417, -5.403, 2.627, 2.844, 0.155);
  box("utility", -0.381, -0.089, 0.752, 2.91, 0.176, 4.1, 0, 1, [], grainFloor);
  box("slate", 0.177, 0.047, -1.24, 0.988, 0.103, 0.041);
  box("slate", -0.924, 0.047, -1.24, 1.306, 0.103, 0.041);
  box("slate", 1.362, -0.107, -0.779, 0.626, 0.131, 1.119);
  box("stone", 3.034, -0.219, 1.205, 3.995, 0.255, 3.829);
  box("doormat", 3.045, -0.236, -3.418, 4.86, 0.229, 4.233);
  box("porch", 3.371, 0.74, -5.451, 5.675, 1.976, 0.216);
  box("porch", 5.318, 0.741, -2.264, 0.18, 2.201, 6.244);
  detail.front();
  for (let j = 0; j < 3; j++)
    plant(-1.382 + 0.179 * j, 0.001, -0.634 - j * 0.209, 1.31 - j * 0.123);
  box("charcoal", -1.712, 2.108, -0.702, 0.182, 0.184, 0.147, 0.014);
  for (let k of [-1, 1])
    box("porch", -1.615, 2.049 + k * 0.021, -0.702, 0.004, 0.009, 0.139);
  box("paint", -1.526, 2.729, 0.387, 1.224, 0.091, 4.57);
  box("paint", -0.912, 2.783, 0.384, 0.098, 0.157, 4.57);
  for (let i = 0; i < 11; i++)
    box("paint", -1.366, 2.641, -0.995 + 0.358 * i, 0.858, 0.128, 0.074);
  for (let side of [-1, 1]) {
    let r = side * 0.344;
    box("roof", -0.353 + side * 0.88, 3.075, -3.259, 1.934, 0.107, 5, 0, 1, [
      0,
      0,
      -r,
    ]);
    box("chalk", -0.353 + side * 0.88, 3.049, -0.759, 1.92, 0.18, 0.145, 0, 1, [
      0,
      0,
      -r,
    ]);
  }
  for (let i = 0; i < 35; i++)
    box(
      "paint",
      -0.353 + (i - 17) * 0.082,
      3.04 - 0.014 * abs(i - 17),
      -1.303,
      0.084,
      0.627 - 0.024 * abs(i - 17),
      0.081,
    );
  box("chalk", 1.413, 2.738, -3.265, 0.116, 0.16, 5.022);
  for (let i = 0; i < 14; i++)
    box(
      "chalk",
      1.072,
      2.712,
      -0.812 - 0.369 * i,
      0.781,
      0.117,
      0.076,
      0.003,
      1,
      [0, 0, -0.321],
    );
  for (let j = 0; j < 63; j++)
    box("enamel", 0.972, 0.002, -1.191 + j * 0.063, 0.091, 0.009, 0.019);
  for (let j = 0; j < 5; j++) plant(1.213 + j * 0.791, -0.193, -5.05, 2.14);
  wing = 0;
}
service();
bathAnnex();
arrival();
wing = 30;
box("milled", -0.779, 0.835, 0.547, 0.584, 0.079, 1.124, 0.005);
turn(
  "glaze",
  -0.747,
  0.876,
  0.451,
  [
    [0, 0],
    [0.092, 0.001],
    [0.174, 0.055],
    [0.198, 0.112],
    [0.193, 0.123],
    [0.186, 0.121],
    [0.156, 0.071],
    [0.101, 0.03],
    [0, 0.022],
  ],
  1,
  54,
);
tube(
  "chrome",
  [
    [-0.993, 0.867, 0.457],
    [-0.993, 1.162, 0.457],
    [-0.85, 1.167, 0.457],
    [-0.85, 1.087, 0.457],
  ],
  0.011,
);
for (let k of [-1, 1])
  box("nickel", -1.044, 1.636, 0.451 + 0.272 * k, 0.027, 1.189, 0.021);
for (let k of [-1, 1])
  box("nickel", -1.044, 1.636 + k * 0.592, 0.451, 0.027, 0.021, 0.547);
plant(-0.819, 0.879, 0.948, 0.563);
ring("nickel", -0.921, 1.65, 0.977, 0.091, 0.005, 1, X);
box("linen", -0.873, 1.53, 0.971, 0.072, 0.305, 0.144, 0.025);
for (let j = 0; j < 4; j++)
  box("linen", -0.732, 0.886 + j * 0.028, 0.744, 0.139, 0.032, 0.135, 0.012);
wing = 0;
const mshader =
  "void main(){vec3 c=texture2D(tDiffuse,projected.xy/projected.w).rgb;gl_FragColor=vec4(c*.91,1.);\n #include <tonemapping_fragment>\n #include <colorspace_fragment>\n}";
changes.push((js) =>
  js
    .replace(
      "let O=[L,A,U,N,D,cooler];",
      "let silver=Bs(.542,1.179," +
        JSON.stringify(mshader) +
        ",t?320:640);silver.position.set(28.957,1.636,.451);silver.rotation.y=Math.PI/2;let wide=Bs(1.837,1.14," +
        JSON.stringify(mshader) +
        ",t?320:640);wide.position.set(51.177,1.605,.124);wide.rotation.y=-Math.PI/2;let O=[L,A,U,N,D,cooler,silver,wide];",
    )
    .replace(
      "Ze=new Map([[cooler",
      "Ze=new Map([[wide,[.01,.01]],[silver,[.01,.01]],[cooler",
    )
    .replace(
      "cooler.visible=W>5.6",
      "wide.visible=W>46,silver.visible=W>28.96&&W<32,cooler.visible=W>5.6&&W<14",
    )
    .replace("U.visible=W>2", "U.visible=W>2&&W<14")
    .replace("N.visible=W>9.61", "N.visible=W>9.61&&W<14")
    .replace("A.visible=Math.abs", "A.visible=W<14&&Math.abs")
    .replace(
      "float visibility=smoothstep",
      `if(world.x>15.){reflectedLight.directDiffuse=vec3(.0);reflectedLight.directSpecular*=.12;balanced=flux*.88;}
 float visibility=smoothstep`,
    )
    .replace(
      "n.toneMappingExposure=(.96",
      "n.toneMappingExposure=W>46.?1.99:W>35.?1.42:W>15.?1.86:(.96",
    ),
);
mat("sage", "c5ccc0", 0.78, 0, 0, "", ["white_stucco", 0.23, 1.47]);
mat("blind", "f1e6d4", 0.721, 0, 0, "", ["rough_linen", 0.45, 2.6]);
mat(
  "bathWall",
  "d6d3c7",
  0.57,
  0,
  0.32,
  `
 float gap=abs(fract(world.y*29.6)-.5);
 diffuseColor.rgb*=.94-.23*smoothstep(.37,.49,gap)+.084*sin(world.y*186.);
 `,
);
mat("bathDeck", "eadbca", 0.432, 0, 0.39, "", ["wood_floor", 0.29, 1.73]);
function revised(p) {
  const {
    d: { id },
    name,
    key,
    mid: [x, y, z],
    size: [w, h, d],
  } = p;
  if (name === "stem" && x > 6.5 && z > 4.3 && z < 5.36) return null;
  if (key === "83.4272") return null;
  if (key === "55.0") return null;
  if (
    x > 11.52 &&
    z > 1.151 &&
    z < 1.65 &&
    y < 2.03 &&
    y > 0.19 &&
    name !== "wall"
  )
    return null;
  if (key === "68.8619") return null;
  if (
    x > 10.2 &&
    x < 11.2 &&
    z < -1.85 &&
    z > -2.55 &&
    ["steel", "shade", "diffuser", "reed", "gold"].includes(name)
  )
    return null;
  if (x > 6.5 && x < 7.9 && z > 4.62 && z < 5.01 && y > 1.2 && y < 1.73)
    return null;
  if (
    name === "sprig" ||
    key === "156.10802" ||
    key === "156.7865" ||
    key === "83.3276"
  )
    return null;
  if (id === 201) return null;
  if (name === "stone" && x > 10.58 && z < -3.4) {
    if (y < 0.2) return "bathDeck";
    return "bathWall";
  }
  if (name === "stone" && x > 6.7 && x < 7.9 && z > 3.2) return "lacquer";
  if (
    x > 6.21 &&
    x < 7.98 &&
    z > 3.32 &&
    z < 6.35 &&
    y < 1.4 &&
    name === "wood"
  )
    return "lacquer";
  if (name === "dining") return "meshback";
  if (["49.2018", "49.8740"].includes(key)) return "sage";
  if (x > 10.56 && z < -6.3) {
    if (
      (name === "white" && y > 1.12 && x < 11.63 && z < -7.63) ||
      name === "frost" ||
      (name === "wood" && y < 0.176)
    )
      return null;
    if ((name === "steel" || name === "seal") && x > 12.02 && y > 1.01)
      return null;
  }
  if (
    x > 12.22 &&
    z < -3.9 &&
    z > -6.1 &&
    y > 0.25 &&
    y < 0.86 &&
    name === "wood"
  )
    return "lacquer";
  if (
    x > 10.59 &&
    z < -3.4 &&
    z > -3.79 &&
    (name === "fabric" || name === "oak" || name === "oat")
  )
    return null;
  if (name === "sofa" && id !== 211) return "woven";
  if (name === "rug" && x > 11) return "doormat";
  if (name === "wall" && x > 12 && abs(z) < 1.3) return "sage";
  return classify(p);
}
mat(
  "woven",
  "736a65",
  0.865,
  0,
  0,
  `diffuseColor.rgb*=.76+.035*sin(1624.*world.y+world.x*34.)*(1.-smoothstep(.00025,.0017,fwidth(world.y)));`,
  ["rough_linen", 0.74, 2.7],
);
function mainDetail() {
  tag("dining.hutch", () =>
    frame([7.162, 0.114, 7.841], PI, () => {
      for (let i of [-1, 1])
        for (let k of [-1, 1])
          box("chalk", 0.45 * i, 0.441, k * 0.213, 0.041, 0.88, 0.048, 0.004);
      for (let y of [0.134, 0.466, 0.86])
        box("milled", 0, y, 0, 1.032, 0.036, 0.544, 0.003);
      box("chalk", 0, 0.748, 0, 0.902, 0.173, 0.403, 0.004);
      cyl("nickel", 0, 0.747, 0.216, 0.019, 0.04, 1, Z);
      box("lacquer", -0.035, 1.039, 0, 0.692, 0.322, 0.388, 0.015);
      box("glass", 0.021, 1.039, 0.194, 0.519, 0.247, 0.012, 0.005);
      box("chalk", -0.255, 1.043, 0.204, 0.019, 0.25, 0.023, 0.003);
      for (let y of [0.992, 1.099])
        cyl("chalk", -0.327, y, 0.205, 0.033, 0.026, 1, Z);
      for (let i = 0; i < 6; i++) plate(0.081, 1.206 + 0.02 * i, 0, 0.137);
      box("doormat", 0.184, 0.277, -0.02, 0.377, 0.236, 0.369, 0.022);
      box("milled", 0, 1.715, -0.183, 1.344, 0.038, 0.293, 0.003);
      for (let j = 0; j < 3; j++)
        plant(-0.432 + j * 0.403, 1.735, -0.16, 0.674 + j * 0.098);
    }),
  );
  // Plantation shade and air conditioner above the bedroom's garden opening
  box("lacquer", 6.254, 2.766, -5.65, 0.222, 0.29, 1.15, 0.032);
  box("reveal", 6.368, 2.69, -5.65, 0.006, 0.044, 0.992);
  box("chalk", 6.378, 2.693, -5.65, 0.026, 0.017, 1.004, 0.006);
  plant(7.51, 1.789, -7.678, 0.76, true);
  tag("bedroom.shelves", () => {
    // the opening beside the bedside table
    box("paint", 10.434, 1.443, -7.17, 0.076, 2.623, 1.197, 0.004);
    for (let i = 0; i < 6; i++)
      box(
        "milled",
        10.237,
        0.358 + i * 0.336,
        -7.146,
        0.446,
        0.028,
        0.676,
        0.003,
      );
  });
  // shower screen, mixer, handheld hose and rectangular head
  box(
    "ash",
    12.291,
    1.495,
    -7.771,
    1.272,
    2.727,
    0.047,
    0.002,
    1,
    [],
    grainWall,
  );
  box("mist", 11.667, 1.396, -7.122, 0.008, 2.519, 1.259);
  for (let y of [0.146, 2.648])
    box("nickel", 11.667, y, -7.122, 0.013, 0.012, 1.259);
  box("chrome", 11.666, 1.404, -6.491, 0.011, 2.523, 0.011);
  box("lacquer", 11.125, 0.737, -7.753, 1.036, 1.209, 0.092, 0.004);
  box("chrome", 11.127, 1.058, -7.694, 0.233, 0.148, 0.024, 0.004);
  for (let i of [-1, 1])
    cyl("nickel", 11.127 + i * 0.051, 1.058, -7.681, 0.043, 0.012, 1, Z);
  plant(11.106, 1.35, -7.674, 0.609);
  cyl("chrome", 12.241, 2.45, -7.547, 0.016, 0.471, 1, Z);
  box("nickel", 12.241, 2.423, -7.312, 0.418, 0.016, 0.321, 0.006);
  box("chrome", 12.241, 1.31, -7.733, 0.186, 0.331, 0.027, 0.013);
  for (let y of [1.22, 1.383])
    cyl("nickel", 12.241, y, -7.692, 0.037, 0.076, 1, Z);
  tube(
    "chrome",
    [
      [12.241, 1.211, -7.627],
      [12.148, 0.681, -7.478],
      [12.331, 0.59, -7.502],
      [12.412, 1.671, -7.542],
    ],
    0.008,
  );
  line("nickel", [12.412, 1.586, -7.542], [12.412, 1.845, -7.462], 0.016);
  box("dayglass", 12.921, 1.912, -6.674, 0.026, 1.421, 0.786);
  box("chalk", 12.877, 1.179, -6.674, 0.122, 0.042, 0.901);
  box("dayglass", 11.928, 1.795, -3.477, 0.715, 1.441, 0.027);
  box("paint", 11.928, 1.062, -3.539, 0.827, 0.044, 0.147);
  for (let k of [-1, 1]) {
    box("chalk", 12.891, 1.9, -6.674 + k * 0.416, 0.04, 1.489, 0.045);
    box("chalk", 11.928 + 0.387 * k, 1.785, -3.514, 0.057, 1.496, 0.057);
  }
  tag("living-room.chair", () =>
    frame([7.645, 0.123, -0.706], 0.19, () => {
      for (let x of [-0.332, 0.332]) {
        line("charcoal", [x, 0.01, -0.298], [x, 0.798, 0.299], 0.014);
        line("charcoal", [x, 0.01, 0.244], [x, 0.354, -0.263], 0.014);
        line("charcoal", [x, 0.329, -0.185], [x, 0.332, 0.302], 0.019);
      }
      box("meshback", 0, 0.348, 0.07, 0.651, 0.06, 0.529, 0.022, 0.36);
      box(
        "meshback",
        0,
        0.591,
        0.264,
        0.657,
        0.491,
        0.056,
        0.023,
        0.4,
        [0.235, 0, 0],
      );
    }),
  );
}
mainDetail();
mat("sunDoor", "e3edf3", 0.72);
mat("sill", "f5eee7", 0.6);
mat("plum", "a29890", 0.61);
mat("matte", "777a72", 0.661);
function touchups() {
  // small foyer, its open door and the first section of the sunlit landing
  wing = 13;
  detail.hall();
  wing = 15;
  box("sill", 0.651, 0.073, 1.202, 5.01, 0.098, 4.379);
  box("sunDoor", 2.6, 1.827, 1.048, 0.191, 3.817, 7.69);
  box("sage", 0.23, 1.309, 2.469, 4.471, 2.636, 0.192);
  box("storm", 1.475, 0.873, 2.371, 1.442, 1.464, 0.104);
  box("slate", 0.264, 0.173, 2.241, 3.669, 0.1, 0.366);
  wing = 0;
  // Faceted wood sun hat above the headboard
  turn(
    "doormat",
    8.115,
    2.268,
    -7.699,
    [
      [0, 0],
      [0.242, 0.002],
      [0.245, 0.009],
      [0.128, 0.016],
      [0.11, 0.069],
      [0.097, 0.088],
      [0.054, 0.09],
      [0, 0.082],
    ],
    1,
    52,
    Z,
  );
  ring("teak", 8.115, 2.268, -7.65, 0.118, 0.009, 1, Z);
  box("sill", 6.49, 0.388, -3.716, 0.686, 0.548, 0.54, 0.012);
  for (let i = 0; i < 12; i++)
    ball(
      "linen",
      6.31 + rand() * 0.362,
      0.659 + rand() * 0.064,
      -3.714 + rand() * 0.198,
      0.183,
      0.1,
      0.123,
      0.68 + rand() * 0.224,
      [0, rand(), rand() * 0.3],
    );
  // add a low potted tropical behind the suite threshold
  turn("doormat", 7.815, 0.113, -4.324, [
    [0, 0],
    [0.14, 0],
    [0.204, 0.074],
    [0.215, 0.216],
    [0.187, 0.271],
    [0.18, 0.285],
    [0.169, 0.266],
    [0.17, 0.225],
    [0, 0.218],
  ]);
  cyl("reveal", 7.815, 0.35, -4.324, 0.177, 0.019);

  box("chalk", 11.61, 0.544, -3.478, 1.201, 0.91, 0.034, 0.004);
  box("linen", 11.653, 0.137, -5.996, 1.903, 0.012, 0.016);
  plant(12.152, 1.091, -3.6, 0.46);
  box("chalk", 10.666, 0.764, -4.07, 0.113, 1.281, 1.145);
  box("chalk", 10.733, 1.406, -4.048, 0.226, 0.034, 1.012);
  plant(10.731, 1.42, -3.903, 0.644);
}
touchups();
changes.push((js) =>
  js
    .replace(
      'i==="dayglass"&&(c.emissive',
      'i==="sunDoor"&&(c.emissive=new Ve(2.51,2.72,2.944)),i==="dayglass"&&(c.emissive',
    )
    .replace(
      "a.dayglass.emissive.setRGB",
      "a.sunDoor.emissive.setRGB(...(ve?[.02,.03,.06]:[2.51,2.72,2.944])),a.dayglass.emissive.setRGB",
    )
    .replace(
      "if(world.x>15.)",
      `if(world.x>5.8&&world.x<13.96){
 float room=smoothstep(2.9,4.1,world.z);
 if(world.z>2.3&&world.x<8.1)balanced+=vec3(.044,.043,.046)*(1.-night);
 if(world.z>4.6&&world.x>8.64&&world.x<11.51&&world.y<1.1)balanced+=vec3(.044,.042,.041)*(1.-night);
 float bath=step(10.48,world.x)*step(world.z,-3.35);
 float suite=step(world.z,-3.35)*(1.-bath);
 float portal=exp(-.41*length(world.xz-vec2(12.77,.91)));
 balanced+=vec3(.17,.184,.207)*portal*(1.-night);
 balanced+=vec3(.08,.103,.126)*(1.-night)*room*smoothstep(1.52,2.41,world.y);
 balanced+=vec3(.029,.024,.022)*smoothstep(6.4,8.4,world.x)*(1.-night);
 balanced+=vec3(.047,.044,.039)*(1.-night)*suite;
 balanced+=vec3(.092,.087,.086)*(1.-night)*bath;
 }
 if(world.x>15.)`,
    )
    .replace(
      "cooler.visible=W>5.6&&W<14&&ve>-.92",
      "cooler.visible=W>5.6&&W<14&&ve>-3.4",
    ),
);

box("matte", 10.623, 1.05, -4.247, 0.084, 0.061, 0.121, 0.004);

for (let k = 0; k < 3; k++)
  stock(
    12.651,
    1.054,
    5.139 + 0.162 * k,
    0.148 + 0.027 * k,
    0.059,
    ["bdb3a6", "755945", "c6b38b"][k],
  );
// better lip finish on the stone shelf, replace glass glints with porcelain
for (let [x, z] of [
  [10.986, 7.95],
  [12.891, 7.546],
])
  box("chalk", x, 1.055, z, 0.032, 0.003, 0.022);
changes.push((js) =>
  js
    .replace(
      "let O=[L,A,U,N,D,cooler,silver,wide];",
      "let hall=Bs(.648,.648," +
        JSON.stringify(
          mshader.replace(
            "void main(){",
            "void main(){if(length(point.xy-vec2(11.877,1.552))>.312)discard;",
          ),
        ) +
        ",t?220:448);hall.position.set(11.877,1.552,2.537);hall.rotation.y=Math.PI;let O=[L,A,U,N,D,cooler,silver,wide,hall];",
    )
    .replace("Ze=new Map([[wide", "Ze=new Map([[hall,[.01,.01]],[wide")
    .replace(
      "silver.visible=W>",
      "hall.visible=W>5.6&&W<13.1&&ve<2.53&&ve>-6.86,silver.visible=W>",
    ),
);
box("linen", 11.681, 0.134, -6.891, 0.016, 0.003, 1.39);
box("porch", 12.843, 0.869, -6.661, 0.152, 0.078, 0.771, 0.007);
turn(
  "doormat",
  12.554,
  0.137,
  -6.263,
  [
    [0, 0],
    [0.135, 0.001],
    [0.161, 0.127],
    [0.131, 0.239],
    [0.135, 0.267],
    [0.122, 0.267],
    [0.109, 0.159],
    [0, 0.146],
  ],
  1,
  32,
);
plant(12.555, 0.276, -6.261, 0.974);
wing = 30;
tube(
  "nickel",
  [
    [0.97, 1.183, -1.047],
    [0.822, 0.777, -1.094],
    [0.866, 0.547, -1.146],
    [0.944, 0.81, -1.22],
    [0.915, 1.444, -1.288],
  ],
  0.009,
);
box("chrome", 0.031, 1.256, -0.456, 0.008, 2.5, 0.009);
box("nickel", 0.528, 2.507, -0.456, 0.999, 0.009, 0.009);
turn(
  "glaze",
  0.858,
  0.912,
  -0.116,
  [
    [0, 0],
    [0.041, 0.002],
    [0.041, 0.145],
    [0.016, 0.162],
    [0.016, 0.187],
    [0, 0.187],
  ],
  0.86,
  20,
);
cyl("chrome", 0.86, 1.11, -0.116, 0.018, 0.038);
for (let i = 0; i < 3; i++)
  box(
    "linen",
    0.691,
    0.465 + i * 0.079,
    -0.225,
    0.407,
    0.079,
    0.204,
    0.026,
    i === 1 ? 0.13 : 0.85,
  );
box("linen", -0.857, 0.661, 1.103, 0.05, 0.026, 0.143, 0.008);
ring("chrome", -0.843, 0.661, 1.055, 0.067, 0.006, 1, X);
cyl("linen", -0.825, 0.589, 1.056, 0.063, 0.119, 1, X);
wing = 0;
work = "custom";
function island(x, y, z) {
  return [
    8.878 + (x - 8.805) * 0.835,
    0.114 + (y - 0.114) * 0.972,
    4.388 + (z - 4.675) * 0.851,
  ];
}
function moveExtra(m, g, { x, y, z }) {
  if (x > 8.66 && x < 11.64 && z > 3.99 && z < 6.17 && y < 1.7)
    g.scale(0.835, 0.972, 0.851).translate(...island(0, 0, 0));
}
function furnishing(p) {
  const {
    d: { id },
    name,
    key,
    mid: [x, y, z],
    size: [w, h, d],
  } = p;
  if (key === "32.2200") return null;
  if (
    x > 11.982 &&
    x < 12.89 &&
    z > 3.44 &&
    z < 4.601 &&
    y > 0.124 &&
    y < 2.421 &&
    d < 1.252
  ) {
    const t = revised(p);
    alter(p, ([a, b, c]) => [[a - 0.66, b, c + 0.339]]);
    return t;
  }
  if (id === 214 || (name === "pillow" && x > 8.4 && x < 10.2 && z < 2))
    return null;
  if ((id === 213 && z > 1.25) || (id === 212 && z < -2.276)) return null;
  if (id === 237 && z > 7.268 && x < 9.335) {
    alter(p, ([a, b, c]) => [[a + 0.285, b, c]]);
    return revised(p);
  }
  if (key === "83.4272") return null;
  if (
    x > 10.377 &&
    x < 12.91 &&
    z > -3.34 &&
    z < -2.748 &&
    y > 0.121 &&
    y < 2.08 &&
    d < 0.875
  )
    return null;
  if (
    x > 7.3 &&
    x < 8.75 &&
    y > 1.3 &&
    y < 2.24 &&
    z > -3.3 &&
    z < -3.167 &&
    ["oat", "door", "iron", "printInk"].includes(name)
  ) {
    alter(p, ([a, b, c], [u, v, t]) => [
      [6.075 + (c + 3.27), b, 4.15 - (a - 8.015) * 1.32],
      [t, v, -u],
    ]);
    return name;
  }
  if (
    x > 12.39 &&
    x < 12.925 &&
    y > 0.12 &&
    y < 3.332 &&
    z > -1.898 &&
    z < 0.844 &&
    d < 2.4 &&
    (h < 2.61 || name === "fig") &&
    !(name === "white" && y < 0.2)
  ) {
    alter(p, ([a, b, c], [u, v, t]) => [
      [
        9.489 - (c + 0.606) * 0.752,
        0.113 + (b - 0.113) * 0.873,
        -4.719 + (a - 12.69),
      ],
      [-t, v, u],
    ]);
    return name;
  }
  if (
    x > 10.32 &&
    x < 12.925 &&
    y > 0.145 &&
    y < 2.6 &&
    z > 1.115 &&
    z < 1.731 &&
    d < 0.68
  )
    return null;
  if (
    x > 6.266 &&
    x < 8.105 &&
    z > 3.1 &&
    z < 6.447 &&
    y > 0.118 &&
    y < 1.758 &&
    name !== "curtain"
  )
    return null;
  if (
    x > 8.656 &&
    x < 11.572 &&
    z > 3.982 &&
    z < 6.18 &&
    y > 0.118 &&
    y < 1.72
  ) {
    if (id === 249 || id === 240 || name === "stone" || name === "clay")
      return null;
    alter(p, (xyz) => [island(...xyz)]);
    return revised(p);
  }
  if (
    id === 242 ||
    (x > 9.22 && x < 9.84 && y > 0.62 && name === "oat" && z > 0 && z < 1.41)
  )
    return null;
  if (
    [212, 213, 214].includes(id) ||
    (x > 8.18 &&
      x < 10.299 &&
      z > -2.426 &&
      z < 1.75 &&
      ["pillow", "wood", "ochre"].includes(name))
  ) {
    alter(p, ([a, b, c]) => [
      [
        10.038 + (a - 10.277) * 0.96,
        0.114 + (b - 0.114) * 0.827,
        -3.314 + (c + 2.44) * 0.878,
      ],
    ]);
    return revised(p);
  }
  if (
    [202, 203].includes(id) ||
    (name === "oat" && x > 6.745 && x < 9.33 && y < 0.144 && z < 1.25)
  ) {
    alter(p, ([a, b, c]) => [[a - 0.132, b, -0.329 + (c - 1.08) * 0.933]]);
    return name;
  }
  if (x > 7.29 && x < 8.546 && z > -1.196 && z < 0.329 && y > 0.146 && y < 0.99)
    return null;
  return revised(p);
}
function dining() {
  frame([7.074, 0.114, 4.27], 0, () => {
    box("lacquer", 0, 0.728, 0, 0.808, 0.041, 1.558, 0.005);
    for (let i of [-1, 1]) {
      for (let j of [-1, 1])
        box("lacquer", i * 0.373, 0.355, j * 0.748, 0.055, 0.71, 0.055, 0.004);
      box("lacquer", i * 0.37, 0.686, 0, 0.026, 0.064, 1.47, 0.003);
      box("lacquer", 0, 0.686, i * 0.746, 0.731, 0.064, 0.026, 0.003);
    }
    for (let [x, z, a] of [
      [0, -0.829, 0],
      [0, 0.826, PI],
      [-0.49, -0.095, PI / 2 + 0.11],
      [0.49, 0.105, -PI / 2 - 0.08],
    ])
      tag(
        "dining.chairs." +
          (x < 0 ? "west" : x > 0 ? "east" : z < 0 ? "north" : "south"),
        () =>
          frame([x, 0, z], a, () => {
            for (let s of [-0.232, 0.232]) {
              line("charcoal", [s, 0, 0.244], [s, 0.482, 0.178], 0.013);
              tube(
                "charcoal",
                [
                  [s, 0, -0.303],
                  [s, 0.446, -0.18],
                  [s, 0.938, -0.264],
                ],
                0.014,
              );
              line("charcoal", [s, 0.466, -0.185], [s, 0.466, 0.196], 0.014);
            }
            box("meshback", 0, 0.473, 0.013, 0.456, 0.031, 0.384, 0.013);
            curvedBack();
            for (let y of [0.493, 0.906])
              tube(
                "charcoal",
                [
                  [-0.236, y, -0.187 - (y - 0.48) * 0.177],
                  [0, y, -0.217 - (y - 0.48) * 0.177],
                  [0.236, y, -0.187 - (y - 0.48) * 0.177],
                ],
                0.014,
              );
          }),
      );
  });
}
function hall() {
  tag("living-room.mat", () =>
    box("doormat", 11.78, 0.125, 1.47, 2.32, 0.016, 1.018, 0.005, 1.7),
  );
  tag("living-room.bench.seat", () =>
    box("maple", 11.387, 0.536, 0.559, 1.626, 0.062, 0.434, 0.01),
  );
  for (let x of [10.781, 12.009])
    tag("living-room.bench.legs", () =>
      box("maple", x, 0.325, 0.557, 0.091, 0.42, 0.376, 0.006),
    );
  tag("living-room.console", () =>
    frame([11.877, 0.122, 2.186], PI, () => {
      ring("charcoal", 0, 1.43, -0.363, 0.322, 0.013, 1, Z, 64);
      cyl("aluminium", 0, 1.43, -0.367, 0.32, 0.009, 0.62, Z, 64);
      for (let i = 0; i <= 5; i++)
        box(
          "lacquer",
          -0.85 + i * 0.34,
          0.47,
          -0.157,
          0.021,
          0.712,
          0.334,
          0.003,
        );
      for (let i = 0; i < 3; i++)
        box("lacquer", 0, 0.115 + i * 0.355, -0.157, 1.72, 0.02, 0.345, 0.003);
      for (let i = 0; i < 5; i++) {
        box(
          i === 2 ? "white" : "lacquer",
          -0.68 + i * 0.34,
          0.293,
          -0.012,
          0.329,
          0.331,
          0.026,
          0.005,
        );
        if (i !== 1 && i !== 4)
          box(
            "charcoal",
            -0.68 + i * 0.34,
            0.646,
            -0.162,
            0.319,
            0.318,
            0.305,
            0.008,
          );
        cyl("nickel", -0.68 + i * 0.34, 0.374, 0.004, 0.011, 0.016, 1, Z, 12);
      }
      for (let x of [-0.789, 0.789])
        for (let z of [-0.279, -0.056])
          cyl("nickel", x, 0.055, z, 0.019, 0.114);
      plant(0.671, 0.83, -0.178, 0.638);
    }),
  );
}
function office() {
  box("milled", 8.376, 0.86, -6.386, 1.612, 0.054, 0.733, 0.008);
  for (let x of [7.724, 9.095])
    for (let s of [-1, 1])
      line(
        "teak",
        [x, 0.116, -6.379 + s * 0.323],
        [x, 0.835, -6.379 + s * 0.069],
        0.037,
      );
  cyl("charcoal", 8.054, 0.403, -5.547, 0.049, 0.542);
  box("charcoal", 8.054, 0.594, -5.547, 0.454, 0.085, 0.458, 0.04);
  box(
    "charcoal",
    8.054,
    0.838,
    -5.31,
    0.473,
    0.517,
    0.058,
    0.028,
    1,
    [0.166, 0, 0],
  );
  for (let i = 0; i < 5; i++)
    frame([8.054, 0.165, -5.547], (i * tau) / 5, () =>
      line("charcoal", [0, 0.03, 0], [0.325, 0, 0], 0.025),
    );
}
if (stage >= 2) {
  dining();
  hall();
  office();
  box("mist", 7.987, 0.486, -1.933, 0.695, 0.025, 1.308, 0.009);
  for (let s of [-1, 1])
    box("mist", 7.987, 0.301, -1.933 + 0.644 * s, 0.695, 0.351, 0.021, 0.007);
  plant(7.901, 0.498, -1.973, 0.478);
}
function curvedBack() {
  const g = new T.BoxGeometry(0.46, 0.442, 0.012, 22, 14, 1),
    p = g.attributes.position;
  for (let i = 0; i < p.count; i++) {
    let x = p.getX(i),
      y = p.getY(i);
    p.setZ(i, p.getZ(i) - 0.177 * y - (1 - (x / 0.23) ** 2) * 0.043);
  }
  g.computeVertexNormals();
  add("meshback", g, [0, 0.689, -0.219], [], 1, ([x, y, z]) => [x + z, y]);
}
function cushion(m, x, y, z, w, h, a, r = 0.04) {
  frame([x, y, z], a, () => {
    const squish = (x, y, q) => [
      x * (1 - 0.195 * y * y + 0.023 * sin(6 * x + 4 * y)) * w * 0.5,
      y * (1 - 0.131 * x * x + 0.035 * cos(5 * x + 3 * y)) * h * 0.5,
      q * 0.106 * (1 - 0.62 * x * x) * (1 - 0.64 * y * y) +
        0.063 * y +
        0.006 * cos(13 * x + 6 * y) * y * y,
    ];
    const g = new RoundedBoxGeometry(2, 2, 2, 9, 0.351),
      p = g.attributes.position;
    for (let j = 0; j < p.count; j++)
      p.setXYZ(j, ...squish(p.getX(j), p.getY(j), p.getZ(j)));
    g.computeVertexNormals();
    add(m, g, [0, 0, 0], [0, 0, r]);
    const seam = [];
    for (let i = 0; i <= 96; i++) {
      const t = (i * tau) / 96,
        f = (v) => Math.sign(v) * abs(v) ** 0.209;
      const [a, b, c] = squish(f(cos(t)), f(sin(t)), 0);
      seam.push([a * cos(r) - b * sin(r), a * sin(r) + b * cos(r), c]);
    }
    tube(m, seam, 0.003, 0.8, 94, 6);
  });
}
function detailsRoom() {
  for (let [z, s] of [
    [0.091, -1],
    [-3.184, 1],
  ]) {
    box("woven", 9.468, 0.321, z, 1.157, 0.288, 0.439, 0.043);
    box(
      "woven",
      9.464,
      0.588,
      z + 0.121 * s,
      1.014,
      0.348,
      0.273,
      0.058,
      1,
      [],
      undefined,
      3,
    );
    for (let x of [9.046, 9.883]) cyl("charcoal", x, 0.154, z, 0.043, 0.079);
  }
  cushion("linen", 9.264, 0.771, -2.689, 0.487, 0.463, -1.31, -0.096);
  cushion("facet", 9.224, 0.774, -2.451, 0.492, 0.472, -1.12, 0.189);
  cushion("linen", 9.244, 0.76, -0.461, 0.462, 0.453, -1.82, -0.076);
  cushion("facet", 9.19, 0.77, -0.739, 0.463, 0.479, -1.982, 0.187);
  tag("living-room.bench.cushions", () => {
    for (let i = 0; i < 4; i++)
      cushion(
        i % 2 ? "linen" : "frondPrint",
        10.786 + 0.368 * i,
        0.763,
        0.477,
        0.439,
        0.416,
        0.053 - i * 0.079,
        0.104 * cos(i * 12.4),
      );
  });
  tag("living-room.bench.bins", () => {
    for (let x of [11.18, 11.613])
      box("blind", x, 0.321, 0.574, 0.413, 0.407, 0.343, 0.009);
  });
  for (let i = 0; i < 3; i++)
    box("chalk", 10.598 + i * 0.106, 1.176, 0.354, 0.091, 0.091, 0.024, 0.006);
  for (let [x, z, s] of [
    [8.862, -4.739, 1.242],
    [9.549, -4.712, 0.928],
    [10.08, -4.711, 1.085],
  ])
    plant(x, 2.102, z, s);
  for (let [x, z, s] of [
    [12.349, 0.615, 1.372],
    [12.555, 0.758, 0.767],
    [12.471, 0.459, 1.155],
  ])
    plant(x, 0.118, z, s);
  cyl("nickel", 12.492, 0.882, 0.44, 0.012, 1.527);
  cyl("charcoal", 12.492, 0.131, 0.44, 0.159, 0.032);
  cyl("blind", 12.492, 1.663, 0.44, 0.135, 0.292, 1, Y, 52, 0.214);
  for (let x of [11.578, 12.437])
    cyl("charcoal", x, 0.619, -0.138, 0.016, 1.004);
  box("teak", 12.012, 1.068, -0.142, 0.88, 0.041, 0.412, 0.008);
  for (let i = 0; i < 4; i++)
    box(
      i < 2 ? "teak" : "ash",
      12.012,
      0.289 + i * 0.217,
      -0.142,
      0.826,
      0.21,
      0.379,
      0.005,
    );
  plant(11.763, 1.089, -0.147, 0.722);
  // the leaf-shaped cutouts on the openwork dining bowl
  ring("nickel", 7.076, 0.872, 4.23, 0.081, 0.008, 1, Y, 40);
  for (let j = 0; j < 17; j++)
    frame([7.076, 0.867, 4.23], (tau * j) / 17, () => {
      ball("nickel", 0.143, 0.055, 0, 0.093, 0.008, 0.028, 1, [0, 0, 0.465]);
      line("nickel", [0.06, 0.004, 0], [0.174, 0.061, 0], 0.003);
    });
  for (let z of [3.581, 4.175, 4.741])
    box("blind", 7.076, 0.865, z, 0.344, 0.005, 0.569, 0.002);
  for (let x of [8.923, 9.51])
    box("ash", x, 0.187, -4.735, 0.448, 0.107, 0.36, 0.009);
  // Reveals, an inset door and exposed timber over the entry
  tag("living-room.side-door", () =>
    frame([10.47, 0.115, -1.617], -0.68, () => {
      box("lacquer", 0.427, 1.106, 0, 0.855, 2.211, 0.053, 0.007);
      cyl("nickel", 0.748, 1.011, 0.066, 0.021, 0.101, 1, Z);
      cyl("nickel", 0.68, 1.011, 0.112, 0.014, 0.148, 1, X);
    }),
  );
  beam("paint", 11.727, 2.988, 1.252, 2.547, 0.184, 0.122);
  for (let z of [0.52, 0.982, 1.45, 1.925])
    beam("paint", 11.694, 3.166, z, 2.69, 0.154, 0.065);
  for (let z of [-2.562, -0.055, 1.854, 5.363, 7.442]) {
    for (let j = 0; j < 8; j++)
      cyl(
        "curtain",
        6.181 + 0.031 * cos(j * 3.14),
        1.454,
        z - 0.177 + j * 0.05,
        0.058,
        2.669,
        0.944,
        Y,
        16,
        0.068,
      );
  }
  box("teak", 7.987, 0.523, -1.933, 0.331, 0.026, 0.304, 0.012);
  for (let z of [-2.315, -1.59]) plate(7.991, 0.503, z, 0.077, 1);
}
function poolLoungers() {
  for (let z of [2.704, 3.923]) {
    frame([3.314, 0.089, z], 0, () => {
      for (let s of [-1, 1]) {
        const a = s * 0.359;
        tube(
          "charcoal",
          [
            [-1.049, 0.282, a],
            [-0.873, 0.245, a],
            [-0.558, 0.024, a],
            [-0.352, 0.182, a],
            [0.089, 0.264, a],
            [0.606, 0.028, a],
            [0.993, 0.183, a],
          ],
          0.023,
          1,
          52,
          10,
        );
        tube(
          "charcoal",
          [
            [-1.061, 0.295, a],
            [-0.59, 0.335, a],
            [-0.07, 0.269, a],
            [0.287, 0.315, a],
            [0.555, 0.604, a],
            [0.881, 0.851, a],
          ],
          0.018,
          1,
          48,
          10,
        );
        tube(
          "charcoal",
          [
            [-0.47, 0.316, a],
            [-0.279, 0.477, a],
            [0.086, 0.533, a],
            [0.408, 0.434, a],
          ],
          0.014,
        );
      }
      const path = new T.CatmullRomCurve3(
        [
          [-1.061, 0.295],
          [-0.59, 0.335],
          [-0.07, 0.269],
          [0.287, 0.315],
          [0.555, 0.604],
          [0.881, 0.851],
        ].map((q) => v([...q, 0])),
      );
      const g = new T.BoxGeometry(1, 0.013, 0.719, 42, 1, 7),
        p = g.attributes.position;
      for (let j = 0; j < p.count; j++) {
        const pt = path.getPoint(p.getX(j) + 0.5),
          z = p.getZ(j);
        p.setXYZ(j, pt.x, pt.y + p.getY(j) - 0.038 * (1 - (z / 0.36) ** 2), z);
      }
      g.computeVertexNormals();
      add("meshback", g, [0, 0, 0], [], 0.38);
    });
  }
}
if (stage >= 3) {
  detailsRoom();
  poolLoungers();
}
mat(
  "facet",
  "eae5dc",
  0.82,
  0,
  0,
  `
 vec2 q=vec2(world.z+world.x*.41,world.y)*8.8;
 vec2 f=fract(q);
 float a=step(f.x,f.y);
 float u=fract(sin(dot(floor(q)+vec2(0.,a*.37),vec2(71.883,39.326)))*2112.);
 diffuseColor.rgb*=mix(vec3(.036,.035,.041),vec3(.994,.94,.871),smoothstep(.12,.95,u));
`,
  ["rough_linen", 0.36, 2.21],
);
mat(
  "frondPrint",
  "eee6d9",
  0.87,
  0,
  0,
  `
 vec2 uv=world.xy*5.6;
 vec2 q=fract(uv)-.5; float v=sin(dot(floor(uv),vec2(9.471,67.81)))*4.;
 q=mat2(cos(v),-sin(v),sin(v),cos(v))*q;
 float w=abs(q.x)+.48*abs(q.y);
 float f=sin(61.*(q.y-abs(q.x)*.63));
 diffuseColor.rgb*=1.-.718*max(1.-smoothstep(.008,.019,abs(q.x)),step(w,.297)*smoothstep(-.53,.41,f));
`,
  ["rough_linen", 0.57, 2.03],
);
if (stage >= 3) {
  // entry reveal and the side of the appliance column
  beam("lacquer", 11.49, 1.233, 3.818, 0.149, 2.247, 0.05);
  beam("wall", 11.214, 1.711, 3.633, 0.156, 3.201, 0.244);
  beam("wall", 11.482, 1.683, 3.743, 0.481, 3.14, 0.144);
  beam("chalk", 11.278, 0.178, 3.752, 0.343, 0.131, 0.049);
  // Baskets in the built-in beside the bed
  tag("bedroom.shelves.baskets", () => {
    for (let i = 0; i < 5; i++)
      box(
        i === 3 ? "charcoal" : "doormat",
        10.204,
        0.488 + i * 0.336,
        -10.733,
        0.315,
        0.222,
        0.376,
        0.014,
        0.75,
      );
    for (let s of [-1, 1])
      box(
        "chalk",
        10.216,
        1.097,
        -10.731 + s * 0.355,
        0.504,
        1.92,
        0.053,
        0.003,
      );
    box("chalk", 10.212, 2.05, -10.731, 0.532, 0.12, 0.76, 0.002);
  });
  beam("lacquer", 8.114, 0.293, -9.09, 2.017, 0.237, 0.073);
  // The slim glass table's polished edge catches the window
  for (let s of [-1, 1]) {
    box("mist", 7.987 + s * 0.345, 0.487, -1.933, 0.011, 0.031, 1.291, 0.004);
    for (let t of [-1, 1])
      box(
        "mist",
        7.987 + s * 0.345,
        0.308,
        -1.933 + 0.642 * t,
        0.011,
        0.353,
        0.028,
        0.004,
      );
  }
  // storage by the lounge and the books under the television
  frame([10.161, 0.114, -3.334], -PI / 2, () => {
    for (let s of [-1, 1])
      for (let j of [-1, 1])
        box("charcoal", 0.45 * s, 0.478, 0.17 * j, 0.019, 0.952, 0.02);
    for (let k = 0; k < 4; k++) {
      box(
        k < 2 ? "teak" : "ash",
        0,
        0.196 + 0.217 * k,
        0,
        0.88,
        0.213,
        0.323,
        0.009,
      );
      box("charcoal", 0, 0.227 + 0.217 * k, 0.171, 0.107, 0.016, 0.015, 0.004);
    }
    plant(0, 0.962, 0, 0.782);
  });
  detail.bedroom();
}
if (stage >= 3) {
  // Low white storage bench in the near corner of the bedroom.
  tag("bedroom.storage-bench", () => {
    box("lacquer", 8.865, 0.383, -7.465, 1.07, 0.46, 0.766, 0.009);
    for (let j = 0; j < 4; j++)
      box(
        "drawCanvas",
        8.52 + j * 0.224,
        0.635 + j * 0.007,
        -7.465,
        0.27,
        0.095,
        0.63,
        0.039,
        1,
        [j * 0.05, j * 0.02, 0.03],
      );
  });
  // Linen return at the bedroom, and the break in the veranda fascia
  box("wall", 6.656, 1.301, -7.276, 0.128, 2.37, 0.617, 0.004);
  box("chalk", 6.656, 0.185, -7.285, 0.161, 0.14, 0.642, 0.005);
  box("wall", 10.273, 1.248, -7.301, 0.158, 2.33, 0.571);
  box("paint", 10.207, 0.187, -7.35, 0.131, 0.134, 0.561);
  // Basket on the guest side
  for (let i = 0; i < 9; i++)
    ring(
      "doormat",
      12.565,
      0.145 + i * 0.029,
      -9.839,
      0.139 + i * 0.004,
      0.017,
      1,
      Y,
      34,
    );
  for (let i = 0; i < 3; i++)
    box("linen", 12.537, 0.417 + i * 0.058, -9.812, 0.233, 0.063, 0.163, 0.018);

  // Downturned lamp and shade
  cyl("blind", 12.491, 1.657, 0.44, 0.148, 0.278, 1, Y, 44, 0.209);
  plant(7.678, 1.784, -11.228, 0.872, true);
}
if (stage >= 4) {
  changes.push((js) =>
    js
      .replace("ve?11.3:12.87", "ve?11.3:7.873")
      .replace("ve?6.28:5.62", "ve?6.28:-4.15")
      .replace("Pe?4.95:4.81", "Pe?4.95:4.21")
      .replace("Pe?1.178:1.396", "Pe?1.178:1.176")
      .replace("1.18,1.24,1.29", "1.11,1.043,.973")
      .replace("1.03,1.102,1.22", "1.038,1.026,1.021")
      .replace("1.+.55*smoothstep", "1.+.23*smoothstep")
      .replace("vec3(.048,.048,.052)", "vec3(.019,.018,.017)")
      .replace("step(world.z,-3.35)", "step(world.z,-6.94)")
      .replace("step(world.z,-3.35)", "step(world.z,-6.94)")
      .replace("vec3(.044,.042,.041)", "vec3(.021,.019,.017)")
      .replace("vec3(.08,.103,.126)", "vec3(.057,.063,.067)")
      .replace("vec3(.17,.184,.207)", "vec3(.112,.104,.097)")
      .replace("vec3(.092,.087,.086)", "vec3(.028,.027,.024)")
      .replace("world.xz-vec2(8.046,-.628)", "world.xz-vec2(7.914,-1.91)")
      .replace("vec3(.052,.048,.045)", "vec3(.139,.131,.127)")
      .replace(
        "if(world.x>15.){reflectedLight.directDiffuse",
        `
  if(world.x>5.65&&world.x<13.5){
   reflectedLight.directDiffuse*=mix(.58,1.,max(dusk,night));
   reflectedLight.directSpecular*=mix(.72,1.,max(dusk,night));
   balanced*=mix(vec3(1.),vec3(1.037,.975,.913),1.-night);
   if(world.y>2.35)balanced+=vec3(.043,.037,.033)*(1.-night)*smoothstep(2.35,3.25,world.y);
  }
  if(world.x>15.){reflectedLight.directDiffuse`,
      ),
  );
  effects.woven = `diffuseColor.rgb=mix(vec3(.071,.061,.062),diffuseColor.rgb*.79,.205);
 float fine=sin(world.x*1323.+world.y*983.)*sin(world.y*663.+world.z*1603.);
 diffuseColor.rgb*=.99+.061*fine*(1.-smoothstep(.0003,.002,fwidth(world.y)));`;
  effects.oak = `if(world.x>5.9){diffuseColor.rgb*=vec3(.936,.776,.607);}`;
  effects.meshback += `diffuseColor.rgb*=vec3(.94,.912,.89);`;
  effects.sage = `diffuseColor.rgb*=world.z< -6.91?vec3(.77,.84,.76):vec3(.54,.602,.502);`;
  effects.blind = `diffuseColor.rgb*=vec3(1.03,.952,.823);`;
}
if (stage >= 4) {
  changes.push((js) =>
    js
      .replace(
        "(.96+Ji.value*1.51+(2.47-1.85*Ji.value)*Ca.smoothstep(W,5.12,7.295)",
        "(1.09+Ji.value*1.37+(1.026-.498*Ji.value)*Ca.smoothstep(W,5.104,6.62)",
      )
      .replace(
        ".56*Math.pow(Math.max(0,-Math.sin(R)),3)",
        ".419*Math.pow(Math.max(0,-Math.sin(R)),3)",
      )
      .replace("vec3(.139,.131,.127)", "vec3(.084,.077,.073)")
      .replace("(.349+.2*pow", "(.289+.201*pow")
      .replace(
        "vec3(.77,.84,.76):vec3(.54,.602,.502)",
        "vec3(.82,.91,.85):vec3(.323,.412,.392)",
      )
      .replace("vec3(.044,.043,.046)", "vec3(.02,.021,.022)")
      .replace("vec3(.047,.044,.039)", "vec3(.021,.021,.019)")
      .replace("1.037,.975,.913", "1.026,.998,.987")
      .replace("vec3(.088,.144,.146)", "vec3(.115,.166,.162)")
      .replace(
        "diffuseColor.rgb*=vec3(.78,1.35,.56)",
        "diffuseColor.rgb*=vec3(1.06,1.58,.89)",
      )
      .replace("(.58,1.,max(dusk,night))", "(.756,1.,max(dusk,night))")
      .replace(
        "float visibility=smoothstep(.0,.115,lum);",
        `
  float visibility=smoothstep(.0,.115,lum);
  if(world.x>5.8 && world.x<13.4){
   float distal=1.-smoothstep(6.45,9.53,world.x);
   balanced*=.762+.213*distal+.153*smoothstep(1.61,3.6,world.y);
   if(world.y<.174){
    float contact=1.;
    ${[
      [9.48, -1.59, 0.53, 1.78],
      [8.594, -2.805, 0.514, 0.423],
      [9.964, 4.989, 1.044, 0.512],
      [7.074, 4.27, 0.591, 0.842],
      [8.134, -10.241, 0.991, 1.122],
      [7.645, -0.707, 0.319, 0.266],
      [11.32, 0.561, 0.793, 0.236],
      [11.877, 2.363, 0.874, 0.199],
      [9.432, -4.716, 0.961, 0.173],
      [8.274, -6.533, 0.843, 0.235],
      [7.167, 7.792, 0.517, 0.284],
      [10.748, 7.862, 1.944, 0.345],
      [12.581, 5.431, 0.391, 1.808],
    ]
      .map(
        ([a, b, c, d]) =>
          "contact*=.39+.61*smoothstep(-.032,.227,max(abs(world.x-" +
          a +
          ")-" +
          c +
          ",abs(world.z-(" +
          b +
          "))-" +
          d +
          "));",
      )
      .join("\n")}
    balanced*=contact;
    reflectedLight.directDiffuse*=contact;
    reflectedLight.indirectSpecular*=contact;
   }
  }
  `,
      )
      .replace("vec3(.88,.81,.692)", "vec3(.714,.652,.594)")
      .replace("vec3(.16,.226,.207)", "vec3(.127,.174,.174)")
      .replace("vec2(4.12,3.7)", "vec2(6.13,5.91)")
      .replace(
        "float flower=.35+.103*cos(7.*a)+.052*sin(14.*a);",
        "float flower=.398+.09*cos(7.*a)+.041*sin(14.*a)+.022*cos(21.*a);",
      )
      .replace("painted+.23*petal+.064", "painted+.374*petal+.157"),
  );
  effects.oak = `if(world.x>5.83){diffuseColor.rgb*=vec3(.727,.689,.539);}`;
  effects.meshback += "diffuseColor.rgb*=vec3(.608,.653,.719);";
  effects.woven += ` diffuseColor.rgb*=vec3(.954,.983,1.069)*(.96+.036*sin(world.x*657.+world.y*82.)+.03*sin(world.z*648.));`;
  effects.rafters += `diffuseColor.rgb*=vec3(.964,.989,1.026);`;
  effects.boards += `diffuseColor.rgb*=vec3(.953,.983,1.035);`;
}
if (stage >= 4) {
  changes.push((js) =>
    js
      .replace("U=Bs(6.92,16.011", "U=Bs(6.92,19.6")
      .replace(
        "U.position.set(9.48,.115,.203)",
        "U.position.set(9.48,.115,-1.592)",
      )
      .replace("ve>-3.4&&ve<7.301", "ve>-6.8&&ve<7.301")
      .replace("vec3(.714,.652,.594)", "vec3(.622,.587,.536)")
      .replace("balanced*=.762+", "balanced*=.738+")
      .replace("vec3(.057,.063,.067)", "vec3(.056,.061,.073)")
      .replace(
        "float visibility=smoothstep(.0,.115,lum);",
        `float visibility=smoothstep(.0,.115,lum);
   if(world.y<.76 && world.x>5.76 && world.x<13.1)balanced*=.861+.139*smoothstep(.06,.76,world.y);
   if(world.x>6.&&world.x<10.4&&world.z< -7.1){
    float bounce=exp(-1.6*length(world.xyz-vec3(9.5,1.13,-10.98)))+exp(-1.6*length(world.xyz-vec3(6.75,1.13,-10.98)));
    balanced+=vec3(.391,.264,.146)*bounce;
   }
  `,
      )
      .replace("vec3(.875,.94,.92)", "vec3(.941,.975,.954)"),
  );
  effects.frondPrint +=
    "diffuseColor.rgb=mix(diffuseColor.rgb,vec3(.794,.666,.511),.361);";
  effects.doormat = `diffuseColor.rgb*=vec3(1.021,1.029,1.033);`;
  effects.woven += `diffuseColor.rgb*=.959+.089*fract(sin(dot(floor(world.xz*180.+world.y*150.),vec2(117.6,26.7)))*3258.);`;
}
if (stage >= 4) {
  changes.push((js) =>
    js
      .replace(
        "return!1}function T(W,Pe){let ve=W.geometry;",
        `
 // Bound all four rays through the box at the solid bedroom partition.
 const cut=-6.94;
 if((W.z>cut+.06&&R.z<cut-.06)||(W.z<cut-.06&&ve.z>cut+.06)){
  const t0=(cut-W.z)/(ve.z-W.z),t1=(cut-W.z)/(R.z-W.z)
  const edge=(low,high,camera)=>{
   const v=(low-camera)*t0,w=(low-camera)*t1,a=(high-camera)*t0,b=(high-camera)*t1
   return [camera+Math.min(v,w,a,b),camera+Math.max(v,w,a,b)]
  }
  const [left,right]=edge(ve.x,R.x,W.x)
  if(left>6.025&&right<12.919&&(right<6.665||left>7.752)){
   const [bottom,top]=edge(ve.y,R.y,W.y)
   if(bottom>.127&&top<2.658)return true
  }
 }
 return!1}function T(W,Pe){let ve=W.geometry;`,
      )
      .replace(
        "if(world.y<.174){\n    float contact=1.;",
        '${["oak","rug","oat","bathDeck","doormat"].includes(i)?`if(world.y<.174){\n    float contact=1.;',
      )
      .replace(
        "reflectedLight.indirectSpecular*=contact;\n   }",
        'reflectedLight.indirectSpecular*=contact;\n   }`:""}',
      ),
  );
}
wing = 50;
windowBath({ box, cyl, turn, tag, tube, plant, ceilingArea, grainFloor });
wing = 0;
write();
