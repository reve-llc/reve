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
  // Follow the actual corner radius. A fixed superellipse leaves a floating
  // cord along the narrow edge of the chaise cushion.
  const edge = [];
  const dy = h / 2 - radius * 0.5;
  for (let corner = 0; corner < 4; corner++) {
    const signX = corner === 0 || corner === 3 ? 1 : -1;
    const signZ = corner < 2 ? 1 : -1;
    for (let i = 0; i <= 4; i++) {
      const theta = ((corner + i / 4) * PI) / 2;
      edge.push([
        x + signX * (w / 2 - radius) + radius * 0.86 * cos(theta),
        y + dy,
        z +
          signZ * (d / 2 - radius) +
          radius * 0.86 * sin(theta) -
          lean * ((2 * dy) / h),
      ]);
    }
  }
  seam(ctx, edge, 0x48454b, ctx.reference?.geometry?.weltRadius ?? 0.0024);
}

function sofa(ctx) {
  const { name, w, h, d, box } = ctx;
  const { geometry, surface } = ctx.reference ?? {};
  const cover = surface?.cover ?? "linen";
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
          surface?.feet ?? "timber",
        );
    box(0, (h + gap) / 2, 0, w, h - gap, d, charcoal, cover, 0.036);
    // Folded edge of the slipcover along the outside of the arm.
    const alongZ = name === "living.arm";
    const at = (s) =>
      alongZ
        ? [-(w / 2 - 0.011), h - 0.011, s * (d / 2 - 0.038)]
        : [s * (w / 2 - 0.038), h - 0.011, d / 2 - 0.011];
    ctx.rod(at(-1), at(1), geometry?.weltRadius ?? 0.002, 0x4c484b, cover);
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
        surface?.feet ?? "timber",
      );
  box(
    side / 2,
    (plinth + 0.042) / 2,
    0,
    width,
    plinth - 0.042,
    d - 0.009,
    0x575455,
    cover,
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
    cover,
    0.028,
  );
  // The back cover is sewn at the junction of the chaise and loveseat.
  const jointX = side - w / 2 + (width - 0.19) / 3;
  const join = geometry?.rearJoin ?? 0.003;
  box(jointX, 0.39, -d / 2, join, 0.414, join, 0x383539, cover, 0.001);
  box(jointX, 0.63, -d / 2 + 0.072, join, join, 0.09, 0x383539, cover, 0.001);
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
  box(w / 2 - 0.094, 0.263, 0.02, 0.188, 0.15, d - 0.05, charcoal, cover, 0.02);
}

// A loose pillow is a pair of inflated fabric panels joined at the welt.
// The bottom edge flattens, keeping the fill in contact with the seat.
function pillow(ctx) {
  const { name, w, h, d } = ctx;
  const horizontal = name.startsWith("pillow");
  const { geometry, surface } = ctx.reference ?? {};
  const flange = geometry?.flange ?? 0;
  const printed =
    name === "living.northprint" ||
    name === "living.pillow1" ||
    name === "entry.pad1" ||
    name === "entry.pad3";
  const pitch = geometry?.ribPitch;
  const n = 16;
  const seed = name.charCodeAt(name.length - 1);
  function point(u, v, side) {
    const a = 1 - u * u,
      b = 1 - v * v;
    const folds =
      0.035 * cos(21 * u + 3 * v + seed) * v * v +
      0.046 * sin(17 * v + 4 * u) * u * u +
      0.025 * sin(11 * u + v * 4 + seed);
    const loft =
      Math.pow(Math.max(0, a * b), geometry?.loftExponent ?? 0.3) *
      (0.987 + folds);
    const x = 0.482 * w * u * (1 - 0.044 * b);
    const bottom = Math.max(-v, 0);
    const up =
      v * (1 - 0.08 * a * (1 - bottom) - 0.025 * u * u * bottom) +
      0.045 * a * b * sin(5 * u + seed);
    // Slightly offset the upper corners for the lean against the sofa back.
    const rib = pitch ? 0.0016 * side * loft * cos((2 * PI * x) / pitch) : 0;
    const depth =
      (side * loft - 0.38 * v + 0.048 * sin(8 * u + seed) * v) * 0.432 +
      rib / d;
    return horizontal
      ? [x, Math.max(-0.005, (0.46 + side * loft * 0.49) * h), -up * d * 0.49]
      : [x, h / 2 + up * (h / 2 - 0.003), depth * d];
  }
  const light =
    name.startsWith("entry") || name === "bedroom.accent" ? 0xe5d4bb : ivory;
  const palette = [
    0x383839, 0xb0aaa1, 0xf7f4e9, 0x777474, 0xd0b699, 0x24242a, 0xfffdf7,
    0xcecdc6, 0x575655,
  ].map((v) => new T.Color(v));
  for (const side of [-1, 1]) {
    const g = new T.PlaneGeometry(
      2,
      2,
      pitch ? Math.ceil((3 * w) / pitch) : n,
      n,
    );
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
      ctx.mesh(g, light, surface?.shell ?? "linen");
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
  const piping = printed ? 0xbdbcaf : 0xe6dccd;
  seam(ctx, edge, piping, geometry?.seamRadius ?? 0.0027);
  if (flange) {
    // Two layers meet in a narrow flange. Tuck the closure beneath its bottom lip.
    const rim = new T.PlaneGeometry(1, 1, edge.length, 1);
    const p = rim.attributes.position;
    edge.forEach(([x, y, z], i) => {
      for (const k of i ? [i] : [0, edge.length]) {
        p.setXYZ(k, x, y, z);
        p.setXYZ(
          k + edge.length + 1,
          x * (1 + (2 * flange) / w),
          y + ((2 * y) / h - 1) * flange,
          z,
        );
      }
    });
    rim.computeVertexNormals();
    ctx.mesh(rim, piping, surface.shell);
  }
  if (geometry?.zipLength) {
    const [x, y, z] = edge[1];
    ctx.box(
      x,
      y,
      z - 0.002,
      geometry.zipLength,
      0.003,
      0.005,
      0x807766,
      surface.slider,
      0.001,
    );
  }
}

function bed({ name, w, h, d, box, rod, reference, color }) {
  const main = name === "bedroom.bed";
  const top = main ? 0.67 : 0.575;
  const paint = color;
  const { geometry, surface } = reference ?? {};
  const rail = geometry?.railWidth ?? 0.068;
  const slats = geometry?.slatRows ?? 17;
  const span = d - 2 * rail;
  // The visible rails and foot of the main bed remain separate surveyed
  // panels. Complete the open underside with two banks of laminated slats.
  for (const side of [-1, 1]) {
    const x = side * (w / 2 - rail / 2);
    box(x, 0.209, 0, rail, 0.258, span, paint, surface?.rail ?? "paint", 0.004);
    box(
      0,
      0.209,
      (side * (d - rail)) / 2,
      w,
      0.258,
      rail,
      paint,
      surface?.rail ?? "paint",
      0.004,
    );
    const cleat = side * (w / 2 - rail - 0.018);
    box(cleat, 0.294, 0, 0.036, 0.044, span, 0xb49368, "timber");
    for (const end of [-1, 1]) {
      const z = end * (span / 2 - 0.042);
      box(cleat, 0.138, z, 0.072, 0.276, 0.084, 0x625042, "timber", 0.003);
      // Countersunk fixings face into the cavity.
      for (const dy of [0.17, 0.239])
        rod(
          [cleat - side * 0.036, dy, z],
          [cleat - side * 0.039, dy, z],
          0.006,
          0x989590,
          "steel",
        );
    }
    const width = w / 2 - rail - 0.009;
    for (let row = 0; row < slats; row++) {
      const z = ((row + 0.5) / slats - 0.5) * span;
      box(
        side * (width / 2 + 0.004),
        0.323,
        z,
        width,
        0.014,
        geometry?.slatWidth ?? 0.059,
        0xd8bc90,
        surface?.slats ?? "timber",
      );
    }
    for (const x of [0.095, width - 0.095])
      box(side * x, 0.315, 0, 0.021, 0.002, span, 0x8b8988, "linen");
  }
  box(
    0,
    0.284,
    0,
    0.074,
    0.064,
    span,
    0xaaaaa8,
    surface?.beam ?? "steel",
    0.003,
  );
  box(
    0,
    (h + 0.336) / 2,
    -d / 2 + 0.054,
    w - 0.01,
    h - 0.336,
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
    w - (main ? 0.142 : 0.111),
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

// A throw folded across the foot. Use the same crinkle scale on both
// layers and leave the short yarn ends exposed along the outer fold.
function runner({ w, h, d, color, mesh, rod, reference }) {
  const { fringe = 0.014, crinklePitch = 0.032 } = reference?.geometry ?? {};
  const cloth = reference?.surface?.cloth ?? "linen";
  const xEdge = w / 2 - fringe;
  for (let layer = 0; layer < 2; layer++) {
    const g = new T.BoxGeometry(2, 2, 2, 128, 3, 5);
    const p = g.attributes.position;
    for (let i = 0; i < p.count; i++) {
      const u = p.getX(i),
        v = p.getY(i),
        t = p.getZ(i);
      const x = xEdge * u;
      const wave =
        0.002 * cos((2 * PI * x) / crinklePitch + t) +
        0.004 * sin(21 * x + 4 * t);
      const level = (layer + 0.5 + 0.5 * v) / 2;
      p.setXYZ(
        i,
        x,
        h * level + wave * level,
        t * (d / 2 - 0.012 + 0.009 * (1 - v * v)) + 0.003 * sin(24 * x + layer),
      );
    }
    g.computeVertexNormals();
    mesh(g, color, cloth);
  }
  for (const sign of [-1, 1])
    for (let i = 0; i < 65; i++) {
      const z = (i / 65 - 0.5) * (d - 0.022);
      rod(
        [sign * xEdge, 0.043, z],
        [
          sign * (xEdge + fringe * (0.87 + 0.13 * cos(i))),
          0.031 + 0.004 * sin(i),
          z + 0.002 * sin(i * 5),
        ],
        0.0016,
        color,
        cloth,
        4,
      );
    }
}

// Loosely gathered ochre throw on the foot bench in photo 13.
function throwBlanket({ w, h, d, color, mesh, reference }) {
  // Three rumpled layers share the same crease field. Round each folded lip
  // inward so the silhouette reads as fabric even from the end of the bench.
  for (let layer = 0; layer < 3; layer++) {
    const g = new T.BoxGeometry(2, 2, 2, 48, 3, 36);
    const p = g.attributes.position;
    for (let i = 0; i < p.count; i++) {
      const u = p.getX(i),
        v = p.getY(i),
        s = p.getZ(i);
      const fold = cos(11 * u + 4 * s + 0.85 * sin(6 * s));
      const tuck = sin(14 * s + 3 * u);
      const pile =
        0.62 +
        0.2 * fold +
        0.1 * tuck +
        0.05 * cos(24 * u + 9 * s) +
        0.016 *
          cos((PI * w * u) / (reference?.geometry?.crinklePitch ?? 0.032));
      const edge = 0.017 * (1 - v * v);
      p.setXYZ(
        i,
        (0.442 + edge) * w * u * (1 + 0.058 * sin(11 * s + fold + layer * 0.3)),
        ((h * (layer + 0.5 + 0.5 * v)) / 3) * pile,
        (0.438 + edge) * d * s * (1 + 0.075 * cos(8 * u + tuck + layer * 0.4)),
      );
    }
    g.computeVertexNormals();
    mesh(g, color, reference?.surface?.cloth ?? "linen");
  }
}

function towel({ name, w, h, d, color, box, rod, tube, reference }) {
  const hem = reference?.geometry?.hemWidth ?? 0.009;
  const edging = new T.Color(color).multiplyScalar(0.86);
  if (name.startsWith("p11.")) {
    // Rolled cloths in the tray in 11. Expose the spiral at each end.
    rod(
      [-w / 2 + 0.002, h / 2, 0],
      [w / 2 - 0.002, h / 2, 0],
      h / 2,
      color,
      "linen",
      24,
    );
    for (const side of [-1, 1]) {
      tube(
        Array.from({ length: 33 }, (_, i) => {
          const angle = (i * PI) / 8;
          const r = h * (0.07 + 0.012 * i);
          return [
            side * (w / 2 - 0.002),
            h / 2 + r * cos(angle),
            r * sin(angle),
          ];
        }),
        hem * 0.18,
        edging,
        "linen",
        4,
      );
    }
    return;
  }
  const layers = h > 0.1 ? 4 : 3;
  const thickness = h / layers;
  for (let i = 0; i < layers; i++) {
    const inset = 0.003 * sin(i * 3.68 + w * 12);
    box(
      inset,
      (i + 0.5) * thickness,
      0,
      w - 0.006,
      thickness,
      d - abs(inset),
      color,
      "linen",
      thickness * 0.41,
    );
  }
  // The woven hem is flatter than the adjacent terry pile.
  for (const side of [-1, 1])
    box(
      side * (w / 2 - 0.028),
      h - 0.0005,
      0,
      hem,
      0.002,
      d - 0.034,
      edging,
      "linen",
    );
}

export function upholstery(ctx) {
  const { kind, name } = ctx;
  if (
    kind === "sofa" ||
    ["living.chaise", "living.arm", "living.southarm"].includes(name)
  )
    sofa(ctx);
  else if (kind === "bed") bed(ctx);
  else if (name === "bedroom.coverlet") duvet(ctx);
  else if (name === "bedroom.throw") throwBlanket(ctx);
  else if (name.startsWith("runner")) runner(ctx);
  else if (kind === "pillow") {
    if (name.startsWith("suite.fold") || name.includes("towel")) towel(ctx);
    else pillow(ctx);
  } else return false;
  return true;
}
