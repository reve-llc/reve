// Soft furnishings in metres, fitted to the frozen assembly envelopes.
import * as T from "three";

const { abs, cos, sin, PI } = Math;
const charcoal = 0x615d5e;
const ivory = 0xfffbf4;

// Hand-drawn repeat for the pale block print visible at the foot of the bed
// in 12 and 13. Motifs crossing a tile edge are drawn again on the opposite side.
export function paisleyMap() {
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = 512;
  const pen = canvas.getContext("2d");
  pen.fillStyle = "#fffdf8";
  pen.fillRect(0, 0, 512, 512);
  pen.strokeStyle = "#8e8f8c";
  pen.fillStyle = "#a9a8a2";
  pen.lineWidth = 2;
  const drop = new Path2D(
    "M-37 55 C-92 13 -62 -99 56 -91 C-26 -66 88 -7 36 52 Q2 87 -37 55 Z",
  );
  function flower(x, y, scale) {
    pen.save();
    pen.translate(x, y);
    pen.scale(scale, scale);
    if (scale < 1) {
      for (const radius of [45, 49, 62]) {
        pen.beginPath();
        pen.arc(0, 0, radius, 0, PI * 2);
        pen.stroke();
      }
    }
    for (let i = 0; i < 12; i++) {
      pen.rotate(PI / 6);
      if (scale < 1) {
        pen.beginPath();
        pen.ellipse(55, 0, 5, 11, 0, 0, 2 * PI);
        pen.stroke();
      }
      pen.beginPath();
      pen.ellipse(23, 0, 14, 4.6, 0, 0, PI * 2);
      pen.fill();
      pen.stroke();
      pen.beginPath();
      pen.arc(40, 0, 1.8, 0, PI * 2);
      pen.fill();
    }
    pen.beginPath();
    pen.arc(0, 0, 8, 0, PI * 2);
    pen.stroke();
    pen.fill();
    pen.restore();
  }
  for (let i = -1; i <= 2; i++)
    for (let j = -1; j <= 2; j++) {
      pen.save();
      pen.translate(128 + i * 256, 142 + j * 256);
      pen.rotate((i + j) % 2 ? PI + 0.35 : 0.35);
      for (const scale of [1.24, 1.17, 1, 0.95]) {
        pen.save();
        pen.scale(scale, scale);
        pen.stroke(drop);
        pen.restore();
      }
      pen.setLineDash([3, 5]);
      pen.save();
      pen.scale(1.09, 1.09);
      pen.stroke(drop);
      pen.restore();
      pen.setLineDash([]);
      flower(-3, 18, 1);
      flower(-20, -38, 0.4);
      flower(116, 15, 0.8);
      flower(75, 90, 0.7);
      flower(-85, -73, 0.5);
      pen.restore();
    }
  const map = new T.CanvasTexture(canvas);
  map.wrapS = map.wrapT = T.RepeatWrapping;
  map.colorSpace = T.SRGBColorSpace;
  map.anisotropy = 4;
  return map;
}

function seam(ctx, points, color, radius = 0.002) {
  const curve = new T.CatmullRomCurve3(
    points.map((p) => new T.Vector3(...p)),
    true,
    "catmullrom",
    0.16,
  );
  const piping = new T.TubeGeometry(curve, points.length * 2, radius, 4, true);
  ctx.mesh(piping, color, "linen");
}

// Flat cushions have a compressed centre and softly rounded, corded rims.
// Subdivide more near the edges, where a change of curvature is visible.
function pad(ctx, x, y, z, w, h, d, color, lean = 0) {
  const radius = Math.min(w, h, d) * 0.28;
  const g = new T.BoxGeometry(2, 2, 2, 10, 6, 10);
  const p = g.attributes.position;
  const core = new T.Vector3(w / 2 - radius, h / 2 - radius, d / 2 - radius);
  const lower = core.clone().negate();
  const v = new T.Vector3(),
    n = new T.Vector3();
  for (let i = 0; i < p.count; i++) {
    const u = sin((p.getX(i) * PI) / 2),
      a = sin((p.getY(i) * PI) / 2),
      b = sin((p.getZ(i) * PI) / 2);
    v.set((u * w) / 2, (a * h) / 2, (b * d) / 2);
    const c = v.clone().clamp(lower, core);
    n.copy(v).sub(c).normalize();
    v.copy(c).addScaledVector(n, radius);
    // The side face and its neighbour share the analytic corner normal.
    const squash = (1 - u * u) * (1 - b * b);
    v.y -= Math.max(0, a) * squash * 0.009;
    v.z +=
      (1 - u * u) *
        (1 - a * a) *
        (0.003 * sin(9 * u + 4 * a) + 0.002 * sin(17 * u - a)) -
      a * lean;
    p.setXYZ(i, x + v.x, y + v.y, z + v.z);
    n.x += 0.045 * sin(9 * u + 4 * a) * n.z;
    n.z += 0.035 * sin(7 * b + u) * n.y;
    n.normalize();
    g.attributes.normal.setXYZ(i, n.x, n.y, n.z);
  }
  ctx.mesh(g, color, "linen");
  const edge = [];
  for (let i = 0; i < 24; i++) {
    const theta = (i * PI) / 12;
    const sx = cos(theta),
      sz = sin(theta);
    const r = (abs(sx) ** 12 + abs(sz) ** 12) ** (-1 / 12);
    edge.push([
      x + (w / 2 - radius * 0.14) * r * sx,
      y + h / 2 - radius * 0.5,
      z + (d / 2 - radius * 0.14) * r * sz - lean * 0.84,
    ]);
  }
  seam(ctx, edge, 0x625f66, 0.0024);
}

function sofa(ctx) {
  const { name, w, h, d, box } = ctx;
  // Raised black feet under the continuous fascia, visible from the hall.
  if (name === "living.arm" || name === "living.southarm") {
    const gap = name === "living.arm" ? 0.042 : 0;
    if (gap)
      for (const end of [-1, 1])
        box(
          0,
          gap / 2,
          end * (d / 2 - 0.075),
          0.096,
          gap,
          0.096,
          0x282329,
          "timber",
        );
    box(0, (h + gap) / 2, 0, w, h - gap, d, charcoal, "linen", 0.036);
    return;
  }
  const chaise = name === "living.chaise";
  const plinth = chaise ? 0.18 : 0.19;
  const side = chaise ? 0 : 0.21;
  const width = w - side;
  for (const i of [-1, 1])
    for (const j of [-1, 1])
      box(
        side / 2 + i * (width / 2 - 0.079),
        0.022,
        j * (d / 2 - 0.083),
        0.074,
        0.044,
        0.074,
        0x282329,
        "timber",
      );
  box(
    side / 2,
    (plinth + 0.042) / 2,
    0,
    width,
    plinth - 0.042,
    d - 0.009,
    0x575455,
    "linen",
    0.025,
  );
  if (chaise) {
    pad(
      ctx,
      0,
      (h + plinth) / 2,
      0,
      w - 0.004,
      h - plinth,
      d - 0.003,
      charcoal,
    );
    return;
  }
  box(
    side / 2,
    0.385,
    -d / 2 + 0.072,
    width,
    0.49,
    0.144,
    0x555253,
    "linen",
    0.028,
  );
  // Keep the return cushion in line with its matching extension.
  const seat = (width - 0.19) / 3;
  for (let i = 0; i < 3; i++) {
    const x = side - w / 2 + (i + 0.5) * seat;
    pad(
      ctx,
      x,
      plinth + 0.089,
      0.071,
      seat - 0.006,
      0.178,
      d - 0.147,
      charcoal,
    );
    pad(
      ctx,
      x,
      (h + 0.343) / 2,
      -d / 2 + 0.225,
      seat - 0.004,
      h - 0.343,
      0.229,
      0x56535a,
      0.049,
    );
  }
  box(
    w / 2 - 0.094,
    0.263,
    0.02,
    0.188,
    0.15,
    d - 0.05,
    charcoal,
    "linen",
    0.02,
  );
}

// A loose pillow is a pair of inflated fabric panels joined at the welt.
// The bottom edge flattens, keeping the fill in contact with the seat.
function pillow(ctx) {
  const { name, w, h, d } = ctx;
  const horizontal = name.startsWith("pillow");
  const printed =
    name === "living.northprint" ||
    name === "living.pillow1" ||
    name === "entry.pad1" ||
    name === "entry.pad3";
  const n = 16;
  const seed = name.charCodeAt(name.length - 1);
  function point(u, v, side) {
    const a = 1 - u * u,
      b = 1 - v * v;
    const folds =
      0.035 * cos(21 * u + 3 * v + seed) * v * v +
      0.046 * sin(17 * v + 4 * u) * u * u +
      0.025 * sin(11 * u + v * 4 + seed);
    const loft = Math.pow(Math.max(0, a * b), 0.3) * (0.987 + folds);
    const x = 0.482 * w * u * (1 - 0.044 * b);
    const bottom = Math.max(-v, 0);
    const up =
      v * (1 - 0.08 * a * (1 - bottom) - 0.025 * u * u * bottom) +
      0.045 * a * b * sin(5 * u + seed);
    // Slightly offset the upper corners for the lean against the sofa back.
    const depth =
      (side * loft - 0.38 * v + 0.048 * sin(8 * u + seed) * v) * 0.432;
    return horizontal
      ? [x, (0.5 + depth) * h, -up * d * 0.49]
      : [x, h / 2 + up * (h / 2 - 0.003), depth * d];
  }
  const light =
    name.startsWith("entry") || name === "bedroom.accent" ? 0xe5d4bb : ivory;
  const palette = [
    0x383839, 0xb0aaa1, 0xf7f4e9, 0x777474, 0xd0b699, 0x24242a, 0xfffdf7,
    0xcecdc6, 0x575655,
  ].map((v) => new T.Color(v));
  for (const side of [-1, 1]) {
    const g = new T.PlaneGeometry(2, 2, n, n);
    if (printed) {
      // Alternate the panel diagonal to keep each printed triangle sharp.
      for (let j = 0; j < n; j++)
        for (let i = 0; i < n; i++) {
          if ((Math.floor(i / 4) + Math.floor(j / 4)) % 2 === 0) continue;
          const k = j * (n + 1) + i;
          g.index.array.set(
            [k, k + n + 1, k + n + 2, k, k + n + 2, k + 1],
            6 * (j * n + i),
          );
        }
    }
    const p = g.attributes.position;
    for (let i = 0; i < p.count; i++) {
      p.setXYZ(i, ...point(side * p.getX(i), p.getY(i), side));
    }
    g.computeVertexNormals();
    if (!printed) {
      ctx.mesh(g, light, "linen");
      continue;
    }
    // Both sides of the geometric print have crisp diagonal divisions,
    // independent of the wrinkles passing through them.
    const print = g.toNonIndexed();
    const uv = print.attributes.uv;
    const colors = [];
    for (let i = 0; i < uv.count; i += 3) {
      const a = ((uv.getX(i) + uv.getX(i + 1) + uv.getX(i + 2)) * 4) / 3;
      const b = ((uv.getY(i) + uv.getY(i + 1) + uv.getY(i + 2)) * 4) / 3;
      const tile = Math.floor(a) * 11 + Math.floor(b) * 5 + seed;
      const alternate = (Math.floor(a) + Math.floor(b)) % 2 === 0;
      const diagonal = alternate ? 1 - (b % 1) : b % 1;
      const swatch =
        palette[(tile + (a % 1 > diagonal ? 3 : 0)) % palette.length];
      for (let j = 0; j < 3; j++) colors.push(swatch.r, swatch.g, swatch.b);
    }
    print.setAttribute("color", new T.Float32BufferAttribute(colors, 3));
    ctx.mesh(print, 0xffffff, "linen");
    g.dispose();
  }
  const edge = [];
  for (let i = 0; i < 4; i++)
    for (let j = 0; j < 6; j++) {
      const v = j / 3 - 1;
      edge.push(
        point(
          ...[
            [v, -1],
            [1, v],
            [-v, 1],
            [-1, -v],
          ][i],
          0,
        ),
      );
    }
  seam(ctx, edge, printed ? 0xbdbcaf : 0xe6dccd, 0.0027);
}

function bed({ name, w, h, d, box }) {
  const main = name === "bedroom.bed";
  const top = main ? 0.67 : 0.575;
  const paint = main ? 0xf5f1eb : 0xd7baa0;
  for (const i of [-1, 1])
    for (const j of [-1, 1])
      box(
        i * (w / 2 - 0.144),
        0.054,
        j * (d / 2 - 0.13),
        0.085,
        0.108,
        0.085,
        0x625042,
        "timber",
      );
  box(0, 0.209, 0, w, 0.258, d, paint, "timber", 0.012);
  box(
    0,
    (h + 0.23) / 2,
    -d / 2 + 0.054,
    w - 0.01,
    h - 0.23,
    0.108,
    0x625e60,
    "velvet",
    0.028,
  );
  const headInset = 0.11;
  const mattressTop = top - (main ? 0.05 : 0);
  box(
    0,
    (mattressTop + 0.33) / 2,
    (headInset - (main ? 0.081 : 0.041)) / 2,
    w - (main ? 0.202 : 0.111),
    mattressTop - 0.33,
    d - headInset - (main ? 0.081 : 0.041),
    ivory,
    "linen",
    0.035,
  );
  if (main)
    box(
      0,
      top - 0.029,
      -d / 2 + 0.384,
      w - 0.093,
      0.058,
      0.558,
      ivory,
      "linen",
      0.023,
    );
}

// Map a single continuous sheet over the top and down both sides and the foot.
// The centre has shallow waves, the hanging hem has deeper vertical folds.
function duvet(ctx) {
  const { w, h, d } = ctx;
  const side = 0.085;
  const edge = 0.885;
  const spanX = w / 2 - side;
  const g = new T.PlaneGeometry(2, 2, 64, 48);
  const p = g.attributes.position;
  const uv = g.attributes.uv;
  for (let i = 0; i < p.count; i++) {
    const u = p.getX(i),
      v = -p.getY(i);
    const a = Math.max(0, (abs(u) - edge) / (1 - edge));
    const b = Math.max(0, (v - edge) / (1 - edge));
    const drop = Math.max(a, b);
    const x = spanX * T.MathUtils.clamp(u / edge, -1, 1);
    const z = ((Math.min(v, edge) + 1) * (d - side)) / (edge + 1) - d / 2;
    const ripples =
      sin(25 * x + 5 * z) +
      0.45 * sin(39 * x - 12 * z + 1.3) +
      0.84 * cos(21 * z - 5 * x);
    const corner = a * b;
    const round = (t) => sin((Math.min(t * 2, 1) * PI) / 2);
    // Gather the two folds where the fabric changes direction at the corners.
    const crease =
      0.049 +
      0.014 * cos(25 * z + 4 * a) +
      0.008 * sin(39 * z + 1.5 * a) -
      0.021 * corner;
    const px = x + Math.sign(u) * round(a) * crease;
    const pz =
      z + round(b) * (0.065 + 0.009 * cos(21 * x + 2 * b) - 0.021 * corner);
    const py =
      h -
      0.004 -
      0.005 * abs(ripples) -
      drop * (h - 0.051) +
      0.012 * drop * sin(x * 23 - z * 26);
    p.setXYZ(i, px, py, pz);
    uv.setXY(i, (px + Math.sign(u) * a * h) / 0.68, (pz + b * h) / 0.68);
  }
  g.computeVertexNormals();
  ctx.mesh(g, ivory, "paisley");
}

// Loosely gathered ochre throw on the foot bench in photo 13.
function throwBlanket({ w, h, d, color, mesh }) {
  const g = new T.BoxGeometry(2, 2, 2, 24, 4, 20);
  const p = g.attributes.position;
  for (let i = 0; i < p.count; i++) {
    const u = p.getX(i),
      v = p.getY(i),
      s = p.getZ(i);
    const fold = cos(11 * u + 4 * s + 0.85 * sin(6 * s));
    const tuck = sin(14 * s + 3 * u);
    const pile =
      0.56 + 0.26 * fold + 0.105 * tuck + 0.055 * cos(24 * u + 9 * s);
    p.setXYZ(
      i,
      0.465 * w * u * (1 + 0.061 * sin(11 * s + fold)),
      h * (1 + v) * 0.5 * pile,
      0.46 * d * s * (1 + 0.082 * cos(8 * u + tuck)),
    );
  }
  g.computeVertexNormals();
  mesh(g, color, "linen");
}

export function upholstery(ctx) {
  const { kind, name, w, h, d, color, box } = ctx;
  if (
    kind === "sofa" ||
    ["living.chaise", "living.arm", "living.southarm"].includes(name)
  )
    sofa(ctx);
  else if (kind === "bed") bed(ctx);
  else if (name === "bedroom.coverlet") duvet(ctx);
  else if (name === "bedroom.throw") throwBlanket(ctx);
  else if (kind === "pillow") {
    if (
      name.startsWith("suite.fold") ||
      name.includes("towel") ||
      name.startsWith("runner")
    ) {
      const r = Math.min(0.023, h * 0.23);
      box(0, h * 0.25, 0, w, h * 0.5, d, color, "linen", r);
      box(0, h * 0.75, 0, w - 0.005, h * 0.5, d - 0.004, color, "linen", r);
    } else pillow(ctx);
  } else return false;
  return true;
}
