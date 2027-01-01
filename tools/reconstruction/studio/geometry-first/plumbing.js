// Metres, in the surveyed object's frame. The rim and drain are part of the
// basin surface, so walkers can see the actual cavity from either side.
import * as T from "three";

const porcelain = 0xfffdf7;
const chrome = 0xd8d9d8;
const seal = 0x484a4a;

// Sweep a cross section from the underside, up the outside and back down
// inside. Profile entries are fractions of height, width, depth and Z offset.
// Squaring the rear corners independently gives the WC its wall-facing edge.
function vessel(ctx, profile, color, power = 1, rear = power) {
  const positions = [],
    uv = [],
    indices = [];
  const n = 36;
  for (const [j, [y, width, depth = width, z = 0]] of profile.entries()) {
    for (let i = 0; i < n; i++) {
      const angle = (i * Math.PI * 2) / n;
      const curve = (v) =>
        Math.sign(v) * Math.abs(v) ** (i <= n / 2 ? power : rear);
      positions.push(
        (ctx.w * width * curve(Math.cos(angle))) / 2,
        ctx.h * y,
        ctx.d * (z + (depth * curve(Math.sin(angle))) / 2),
      );
      uv.push(i / n, j / (profile.length - 1));
      if (!j) continue;
      const a = (j - 1) * n + i,
        b = (j - 1) * n + ((i + 1) % n);
      indices.push(a, a + n, b, b, a + n, b + n);
    }
  }
  const g = new T.BufferGeometry();
  g.setAttribute("position", new T.Float32BufferAttribute(positions, 3));
  g.setAttribute("uv", new T.Float32BufferAttribute(uv, 2));
  g.setIndex(indices);
  g.computeVertexNormals();
  ctx.mesh(g, color, "ceramic");
}

function basin(ctx) {
  const { name, h, rod } = ctx;
  const laundry = name.startsWith("laundry.");
  // The asymmetric oval in 11 has a flared lip. In 06/14 the outside of
  // the vessel curls back on itself. The en suite has straight sides.
  const outer = laundry
    ? [
        [0, 0.74],
        [0.06, 0.84],
        [0.16, 0.87],
        [0.88, 0.92],
        [0.94, 0.99],
        [0.99, 1],
      ]
    : name === "bathB.basin"
      ? [
          [0, 0.46],
          [0.05, 0.47],
          [0.16, 0.57],
          [0.65, 0.9],
          [0.91, 0.991],
          [0.98, 1],
        ]
      : name.startsWith("bathC.")
        ? [
            [0, 0.54],
            [0.04, 0.65],
            [0.15, 0.79],
            [0.35, 0.92],
            [0.58, 0.99],
            [0.76, 1],
            [0.89, 0.97],
            [0.98, 0.89],
          ]
        : [
            [0, 0.82],
            [0.05, 0.88],
            [0.12, 0.9],
            [0.86, 0.987],
            [0.97, 1],
          ];
  const lip = outer.at(-1)[1];
  const inside = laundry
    ? [
        [0.97, 0.863],
        [0.86, 0.84],
        [0.2, 0.74],
        [0.1, 0.62],
      ]
    : [
        [0.96, lip - 0.055],
        [0.8, lip - 0.116],
        [0.51, 0.695],
        [0.28, 0.535],
        [0.19, 0.36],
      ];
  vessel(
    ctx,
    [
      [0, 0.001],
      ...outer,
      [1, lip - 0.012],
      [1, lip - 0.033],
      ...inside,
      [0.14, 0.155],
      [0.103, 0.08],
    ],
    porcelain,
    laundry ? 0.21 : 1,
  );
  if (name === "bathC.basinNear") return; // 06 has a separate drain.
  const column = (a, b, r, c) =>
    rod([0, a * h, 0], [0, b * h, 0], r, c, "metal", 20);
  column(0.07, 0.15, 0.033, chrome);
  column(0.15, 0.158, 0.029, seal);
  column(0.158, 0.17, 0.024, 0xc6c5c3);
}

function toilet(ctx) {
  // Separate rolled ceramic, rubber gasket, seat and lid. Retain the
  // cantilevered WC and the gap above the floor shown in 02, 11 and 14.
  vessel(
    ctx,
    [
      [0, 0.001, 0.001, -0.06],
      [0, 0.33, 0.42, -0.06],
      [0.04, 0.55, 0.68, -0.07],
      [0.13, 0.75, 0.858, -0.07],
      [0.29, 0.88, 0.93, -0.035],
      [0.57, 0.976, 0.987, -0.006],
      [0.79, 1],
      [0.82, 0.999],
      [0.834, 0.976],
      [0.834, 0.001],
    ],
    porcelain,
    0.93,
    0.27,
  );
  for (const [a, b, width] of [
    [0.835, 0.86, 0.91],
    [0.86, 0.907, 0.975],
    [0.907, 0.926, 0.936],
    [0.926, 1, 1],
  ]) {
    const gap = b - a < 0.03;
    vessel(
      ctx,
      [
        [a, 0.001],
        [a, width - 0.024],
        [a + 0.009, width],
        [b - 0.009, width],
        [b, width - 0.026],
        [b, 0.001],
      ],
      gap ? 0xaaa49a : 0xfaf9f6,
      0.96,
      0.34,
    );
  }
}

function tap({ name, h, d, w, box, rod, tube }) {
  const white = name.startsWith("bathC.");
  const finish = white ? "ceramic" : "metal";
  const color = white ? porcelain : chrome;
  const z = -d * 0.365;
  const body = Math.min(w * 0.37, d * 0.12);
  const stem = (a, b, r, c = color) =>
    rod([0, a * h, z], [0, b * h, z], r, c, finish, 16);
  stem(0, 0.025, body * 1.12);
  stem(0.025, 0.042, body * 0.95, 0x8d8880);
  if (name === "bathB.tap") {
    // Square single-lever tap in 11.
    box(0, h * 0.45, z, 0.041, h * 0.865, 0.044, color, finish, 0.004);
    box(0, h * 0.79, d * 0.04, 0.042, 0.029, d * 0.92, color, finish, 0.003);
    box(0, h * 0.939, z, 0.038, h * 0.113, 0.041, color, finish, 0.005);
    box(0, h * 0.98, -0.013, 0.028, 0.011, 0.122, color, finish, 0.003);
    rod([0, h * 0.74, d * 0.397], [0, h * 0.75, d * 0.397], 0.011, seal);
    return;
  }
  stem(0.04, 0.49, body);
  stem(0.49, 0.54, body * 0.87);
  const tubeRadius = body * 0.52;
  const center = h - tubeRadius - d * 0.36;
  const points = [[0, h * 0.46, z]];
  for (let i = 0; i <= 10; i++) {
    const a = (i * Math.PI) / 10;
    points.push([0, center + Math.sin(a) * d * 0.36, -Math.cos(a) * d * 0.365]);
  }
  points.push([0, center - 0.028, d * 0.365]);
  tube(points, tubeRadius, color, finish, 10);
  rod(
    [0, center - 0.044, d * 0.365],
    [0, center - 0.019, d * 0.365],
    tubeRadius * 1.28,
    color,
    finish,
    12,
  );
  rod(
    [0, center - 0.046, d * 0.365],
    [0, center - 0.044, d * 0.365],
    tubeRadius,
    seal,
    "matte",
    12,
  );
  rod(
    [0, h * 0.36, z],
    [w * 0.47, h * 0.36, z],
    body * 0.76,
    color,
    finish,
    12,
  );
  rod(
    [w * 0.39, h * 0.36, z],
    [w * 0.39, h * 0.57, z + 0.013],
    0.0045,
    color,
    finish,
  );
}

function rainHead({ box, w, h, d, mesh }) {
  box(0, h * 0.52, 0, w, h * 0.96, d, chrome, "steel", 0.004);
  // A single perforation grid beneath the plate, avoiding individual meshes.
  const jets = [];
  for (let i = -5; i <= 5; i++)
    for (let j = -5; j <= 5; j++) {
      const x = (i * w) / 12,
        z = (j * d) / 12,
        r = 0.004;
      jets.push(
        x - r,
        0,
        z - r,
        x + r,
        0,
        z - r,
        x + r,
        0,
        z + r,
        x - r,
        0,
        z - r,
        x + r,
        0,
        z + r,
        x - r,
        0,
        z + r,
      );
    }
  const g = new T.BufferGeometry();
  g.setAttribute("position", new T.Float32BufferAttribute(jets, 3));
  g.computeVertexNormals();
  mesh(g, seal, "matte");
}

function shower({ name, h, d, w, box, rod }) {
  if (name === "suite.shower.hand" || name === "p06.handset") {
    const radius = Math.min(w, d) / 2;
    rod([0, 0, 0], [0, h, 0], radius * 0.68, chrome, "metal", 12, radius);
    const side = name === "p06.handset";
    box(
      side ? -w * 0.42 : 0,
      h * 0.83,
      side ? 0 : d * 0.42,
      side ? w * 0.16 : w * 0.68,
      h * 0.26,
      side ? d * 0.68 : d * 0.16,
      seal,
      "plastic",
      0.003,
    );
  } else if (name.endsWith(".flush")) {
    box(0, h / 2, -d * 0.15, w, h, d * 0.7, 0xc4c2bd, "steel", 0.005);
    for (const [x, r] of [
      [-0.19, 0.235],
      [0.213, 0.153],
    ]) {
      rod(
        [x * w, h * 0.5, 0],
        [x * w, h * 0.5, d * 0.33],
        w * r,
        seal,
        "matte",
        24,
      );
      rod(
        [x * w, h * 0.5, d * 0.33],
        [x * w, h * 0.5, d * 0.5],
        w * r - 0.002,
        chrome,
        "metal",
        24,
      );
    }
  } else if (name === "suite.shower.mixer" || name === "suite.shower.fitting") {
    box(0, h / 2, -d * 0.36, w, h, d * 0.28, chrome, "steel", 0.007);
    const y = h * (name.endsWith("mixer") ? 0.36 : 0.5);
    rod([0, y, -d * 0.23], [0, y, d * 0.5], 0.026, chrome, "metal", 16);
    if (name.endsWith("mixer"))
      rod(
        [0, h * 0.74, -d * 0.23],
        [0, h * 0.74, d * 0.41],
        0.02,
        chrome,
        "metal",
        16,
      );
  } else if (name.startsWith("suite.hose.") || name === "p06.hose") {
    rod([0, 0, 0], [0, h, 0], 0.009, 0xb6b3ad, "steel", 8);
  } else if (name === "p06.arm") {
    rod(
      [-w / 2, h / 2, 0],
      [w / 2, h / 2, 0],
      Math.min(h, d) / 2,
      chrome,
      "metal",
      12,
    );
  } else if (
    name.startsWith("p06.arm") ||
    name === "suite.shower.arm" ||
    name === "suite.shower.dial" ||
    name === "p06.valve" ||
    name === "p06.mixer"
  ) {
    rod([0, 0, 0], [0, h, 0], Math.min(w, d) / 2 - 0.0005, chrome, "metal", 16);
    if (name.endsWith("valve") || name.endsWith("mixer")) {
      rod(
        [0, h * 0.2, 0],
        [0, h * 0.235, 0],
        Math.min(w, d) / 2,
        seal,
        "matte",
        16,
      );
    }
  } else return false;
  return true;
}

function laundry({ name, h, w, d, box, rod, mesh }) {
  if (name === "laundry.washer") {
    const enamel = 0xf6f6f9;
    box(0, h * 0.5, 0, w * 0.96, h, d * 0.96, 0x535459, "matte", 0.008);
    box(0, h * 0.5, 0, w, h * 0.949, d, enamel, "ceramic", 0.016);
    box(0, h * 0.99, 0, w, h * 0.02, d, 0xfafaff, "plastic", 0.006);
    for (const x of [-0.46, 0.46])
      box(x * w, h * 0.5, d / 2 - 0.001, 0.002, h * 0.91, 0.002, 0xb2b4b5);
    for (const x of [-0.5, 0.5]) {
      for (const offset of [-0.25, 0, 0.25]) {
        box(
          x * (w - 0.005),
          h * 0.5,
          d * offset,
          0.005,
          h * 0.74,
          d * 0.17,
          0xe2e1e6,
          "plastic",
          0.002,
        );
      }
    }
  } else if (name === "laundry.lid") {
    box(0, h * 0.41, 0, w, h * 0.82, d, porcelain, "plastic", 0.009);
    box(
      0,
      h * 0.8,
      d * 0.067,
      w * 0.92,
      h * 0.2,
      d * 0.675,
      0x93959a,
      "steel",
      0.003,
    );
    box(
      0,
      h * 0.91,
      d * 0.067,
      w * 0.904,
      h * 0.18,
      d * 0.654,
      0xfafafa,
      "ceramic",
      0.003,
    );
    box(
      0,
      h * 0.92,
      d * 0.42,
      w * 0.35,
      h * 0.16,
      0.021,
      0x85868a,
      "plastic",
      0.002,
    );
  } else if (name === "laundry.controls") {
    // Wedge-shaped control panel. Its three switches are separate objects
    // with their own compound rotations.
    const profile = new T.Shape();
    profile.moveTo(-d / 2, 0);
    profile.lineTo(d / 2, 0);
    profile.lineTo(d / 2, h * 0.32);
    profile.lineTo(d * 0.16, h);
    profile.lineTo(-d / 2, h);
    profile.closePath();
    const g = new T.ExtrudeGeometry(profile, { depth: w, bevelEnabled: false });
    g.translate(0, 0, -w / 2);
    g.rotateY(-Math.PI / 2);

    mesh(g, 0xd1cfd1, "steel");
  } else if (name.startsWith("laundry.dial")) {
    const r = Math.min(w, d) / 2;
    rod([0, 0, 0], [0, h * 0.16, 0], r, 0x413e3b, "matte", 18);
    rod([0, h * 0.16, 0], [0, h, 0], r, 0x575554, "plastic", 18, r * 0.87);
    box(0, h * 0.93, 0, w * 0.135, h * 0.14, d * 0.77, 0xadacac, "steel");
  } else return false;
  return true;
}

// Paired pierced pendant shades beside the window in 11.
function lantern({ mesh, w, h, d, rod }) {
  const r = Math.min(w, d) * 0.5;
  const sample = [
    [0.14, 0.04],
    [0.48, 0.09],
    [0.8, 0.18],
    [0.95, 0.28],
    [0.97, 0.6],
    [0.8, 0.67],
    [0.5, 0.73],
    [0.36, 0.78],
    [0.3, 0.87],
    [0.16, 0.92],
    [0.12, 1],
  ];
  const curve = sample.map(([radius, y]) => new T.Vector2(radius * r, y * h));
  mesh(new T.LatheGeometry(curve, 24), 0xbcb6a4, "steel");
  for (let i = 0; i < 16; i++) {
    const a = (2 * Math.PI * i) / 16;
    const dx = Math.cos(a) * r * 0.967,
      dz = Math.sin(a) * r * 0.967;
    rod([dx, h * 0.28, dz], [dx, h * 0.6, dz], r * 0.027, 0x78746e, "metal", 6);
  }
  rod([0, 0, 0], [0, h * 0.09, 0], r * 0.16, chrome, "metal", 10);
}

export function plumbing(ctx) {
  const { name, kind, w, h, d, box } = ctx;
  if (!/^(suite|p06|p11|bathB|bathC|laundry)\./.test(name)) return false;
  if (kind === "basin") basin(ctx);
  else if (kind === "toilet") toilet(ctx);
  else if (kind === "tap") tap(ctx);
  else if (name.startsWith("p11.lantern")) lantern(ctx);
  else if (name === "suite.shower.head" || name === "p06.rainHead")
    rainHead(ctx);
  else if (name.endsWith(".counter")) {
    const tone = name.startsWith("bathC.")
      ? 0xe6b579
      : name.startsWith("bathB.")
        ? 0xc19f79
        : 0xc5977d;
    box(0, h / 2, 0, w, h, d, tone, "timber", 0.003);
  } else if (name === "suite.binNear" || name === "suite.binFar") {
    box(0, h * 0.44, 0, w, h * 0.88, d, 0xf2ede6, "matte", 0.005);
    box(0, h * 0.94, -0.012, w, h * 0.12, d - 0.024, 0x625146);
    for (const x of [-1, 1])
      box((x * (w - 0.015)) / 2, h * 0.94, 0, 0.015, h * 0.12, d, 0xf1eee9);
  } else if (
    /^(suite\.(vanity|bottomShelf|\w+Panel)|bathC\.vanity|p06\.(shelf|endPanel|divider))$/.test(
      name,
    )
  ) {
    box(0, h / 2, 0, w, h, d, 0xfff9f1, "matte", 0.003);
  } else if (name === "bathC.greenCabinet") {
    box(0, h / 2, -0.012, w, h, d - 0.024, 0x7a8e83, "matte", 0.004);
    for (let j = 0; j < 3; j++) {
      const y = (h * (j + 0.5)) / 3;
      box(
        0,
        y,
        (d - 0.026) / 2,
        w - 0.008,
        h / 3 - 0.005,
        0.019,
        0x94ab9c,
        "matte",
        0.003,
      );
      box(
        0,
        y + 0.035,
        d / 2 - 0.004,
        w * 0.23,
        0.009,
        0.008,
        0xac8356,
        "metal",
        0.003,
      );
    }
  } else return shower(ctx) || laundry(ctx);
  return true;
}
