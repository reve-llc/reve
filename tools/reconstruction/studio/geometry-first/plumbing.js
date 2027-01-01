// Metres, in the surveyed object's frame. The rim and drain are part of the
// basin surface, so walkers can see the actual cavity from either side.
import * as T from "three";

const porcelain = 0xfffdf7;
const chrome = 0xd8d9d8;
const seal = 0x484a4a;

// Sweep a cross section from the underside, up the outside and back down
// inside. Profile entries are fractions of height, width, depth and Z offset.
// Squaring the rear corners independently gives the WC its wall-facing edge.
function vessel(
  ctx,
  profile,
  color,
  power = 1,
  rear = power,
  finish = "ceramic",
) {
  const positions = [],
    uv = [],
    indices = [];
  const n = 64;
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
  ctx.mesh(g, color, finish);
}

function basin(ctx) {
  const { name, h, rod, reference } = ctx;
  const shape = reference?.geometry;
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
  // Use physical wall thickness at the lip. Keep the rolled outer profile in 06.
  const rim = shape?.rim ? (shape.rim * 2) / ctx.d : 0.055;
  const drain = shape?.drainDiameter ?? 0.044;
  const inside = laundry
    ? [
        [0.97, 0.863],
        [0.86, 0.84],
        [0.2, 0.74],
        [0.1, 0.62],
      ]
    : [
        [0.96, lip - rim],
        [0.8, lip - rim - 0.03],
        [0.51, shape?.wallAtHalf ?? 0.695],
        [0.28, 0.535],
        [0.19, 0.36],
      ];
  vessel(
    ctx,
    [
      [0, drain / ctx.w, drain / ctx.d],
      ...outer,
      [1, lip - rim * 0.23],
      [1, lip - rim * 0.72],
      ...inside,
      [0.14, 0.155],
      [0.103, drain / ctx.w, drain / ctx.d],
      [0, drain / ctx.w, drain / ctx.d],
    ],
    porcelain,
    laundry ? 0.21 : 1,
    undefined,
    reference?.surface.bowlFinish,
  );
  // Photo 06 has its own separate, slightly offset stopper. The sleeve sits
  // inside the bore beneath it. Do not draw a second cap at the same level.
  rod([0, 0.001, 0], [0, 0.105 * h, 0], drain / 2, seal, "plastic", 32);
  if (name === "bathC.basinNear") return;
  const cap = (shape?.capDiameter ?? 0.05) / 2;
  const steel = reference?.surface.drainFinish ?? "metal";
  rod(
    [0, 0.103 * h, 0],
    [0, 0.15 * h, 0],
    drain / 2,
    chrome,
    steel,
    32,
    cap + 0.006,
  );
  rod([0, 0.15 * h, 0], [0, 0.16 * h, 0], cap, seal, "plastic", 32);
  ctx.ball(0, 0.17 * h, 0, 2 * cap, 0.009, 2 * cap, chrome, steel);
}

function toilet(ctx) {
  const { d, h, reference, rod } = ctx;
  const shape = reference?.geometry;
  const lid = 1 - (shape?.lidFraction ?? 0.034);
  const deck = lid - 0.076;
  // Separate rolled ceramic, rubber gasket, seat and lid. Retain the
  // cantilevered WC and the gap above the floor shown in 02, 11 and 14.
  vessel(
    ctx,
    [
      [0, 0.001, 0.001, -0.22],
      [0, 0.44, 0.51, -0.22],
      [0.04, 0.58, 0.7, -0.147],
      [0.13, 0.75, 0.844, -0.076],
      [0.29, 0.88, 0.93, -0.035],
      [0.57, 0.976, 0.987, -0.006],
      [deck - 0.035, 1],
      [deck - 0.012, 0.999],
      [deck, 0.976],
      [deck, 0.001],
    ],
    porcelain,
    0.93,
    0.27,
    reference?.surface.bowlFinish,
  );
  // Concealed wall interface and two hinge barrels. The mount spacing is
  // independent of the width inferred for each ceramic shell.
  for (const [y, diameter] of [
    [0.36, shape?.outletDiameter ?? 0.1016],
    [0.68, shape?.inletDiameter ?? 0.0635],
  ]) {
    const z = -d / 2;
    rod(
      [0, h * y, z + 0.012],
      [0, h * y, z - 0.002],
      diameter / 2 + 0.006,
      seal,
      "plastic",
      32,
    );
    rod(
      [0, h * y, z - 0.002],
      [0, h * y, z - 0.003],
      diameter / 2,
      0x252424,
      "matte",
      32,
    );
  }
  for (const s of [-1, 1]) {
    const x = (s * (shape?.mountSpacing ?? 0.19)) / 2;
    rod(
      [x, h * 0.54, -d / 2 + 0.012],
      [x, h * 0.54, -d / 2 - 0.002],
      0.012,
      seal,
      "plastic",
      16,
    );
    rod(
      [x, h * deck, -0.41 * d],
      [x, h * lid, -0.41 * d],
      0.013,
      chrome,
      "steel",
      20,
    );
    rod(
      [x - 0.026, h * lid, -0.41 * d],
      [x + 0.026, h * lid, -0.41 * d],
      0.011,
      porcelain,
      "plastic",
      20,
    );
  }
  for (const [a, b, width] of [
    [deck, deck + 0.012, 0.9],
    [deck + 0.012, lid - 0.012, 0.966],
    [lid - 0.012, lid, 0.89],
    [lid, 1, 0.983],
  ]) {
    const gap = b - a < 0.03;
    vessel(
      ctx,
      [
        [a, 0.001, 0.001, 0.048],
        [a, width - 0.024, 0.86, 0.048],
        [a + 0.005, width, 0.892, 0.048],
        [b - 0.005, width, 0.892, 0.048],
        [b, width - 0.026, 0.86, 0.048],
        [b, 0.001, 0.001, 0.048],
      ],
      gap ? 0xaaa49a : 0xfaf9f6,
      0.96,
      0.34,
      gap ? "plastic" : reference?.surface.lidFinish,
    );
  }
}

function tap({ name, h, d, w, box, rod, tube, reference }) {
  const shape = reference?.geometry;
  const white = name.startsWith("bathC.");
  const finish = white ? "ceramic" : (reference?.surface.bodyFinish ?? "metal");
  const color = white ? porcelain : chrome;
  const z = -d * 0.365;
  const body = Math.min(w * 0.37, d * 0.12);
  const stem = (a, b, r, c = color) =>
    rod([0, a * h, z], [0, b * h, z], r, c, finish, 16);
  stem(0, 0.025, body * 1.12);
  stem(0.025, 0.042, body * 0.95, 0x8d8880);
  if (name.startsWith("suite.tap")) {
    // Photo 03 resolves a straight arm and a short downturn at its end.
    stem(0.04, 0.866, body);
    stem(0.866, 0.873, body * 0.93, seal);
    stem(0.873, 1, body);
    rod(
      [0, h * 0.93, z],
      [0, h * 0.93, z + (shape?.leverLength ?? 0.074)],
      0.005,
      color,
      finish,
      16,
    );
    const y = h * (shape?.outletFraction ?? 0.696),
      r = shape?.spoutRadius ?? 0.011;
    const tip = d * 0.42;
    tube(
      [
        [0, y + 0.031, z],
        [0, y + 0.031, tip - 0.061],
        [0, y + 0.03, tip - 0.026],
        [0, y + 0.021, tip - 0.01],
        [0, y, tip],
      ],
      r,
      color,
      finish,
      20,
    );
    rod([0, y, tip], [0, y - 0.002, tip + 0.001], r * 0.8, seal, "plastic", 20);
    return;
  }
  if (name === "bathB.tap") {
    // Square single-lever tap in 11.
    box(0, h * 0.45, z, 0.041, h * 0.865, 0.044, color, finish, 0.004);
    box(0, h * 0.79, d * 0.04, 0.042, 0.029, d * 0.92, color, finish, 0.003);
    const radius = shape?.pivotRadius ?? 0.015;
    const thickness = shape?.leverThickness ?? 0.005;
    stem(0.88, 0.913, radius);
    stem(0.913, 0.92, radius * 0.92, seal);
    box(0, h * 0.951, z, 0.038, h * 0.082, 0.041, color, finish, 0.005);
    box(
      0,
      h - thickness / 2,
      -0.013,
      0.038,
      thickness,
      0.122,
      color,
      finish,
      0.002,
    );
    const lower = h * 0.79 - 0.0145;
    rod(
      [0, lower, d * 0.397],
      [0, lower - 0.002, d * 0.397],
      0.011,
      seal,
      "plastic",
      20,
    );
    return;
  }
  stem(0.04, 0.49, body);
  stem(0.49, 0.54, body * 0.87);
  if (shape?.collarHeight)
    stem(0.54, 0.54 + shape.collarHeight / h, body * 0.78, seal);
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
    tubeRadius * (shape?.aeratorFraction ?? 1),
    seal,
    reference?.surface.aeratorFinish ?? "matte",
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
    [w * 0.39, h * 0.57, z + 0.033],
    0.0045,
    color,
    finish,
  );
}

function rainHead({ box, rod, w, h, d, reference }) {
  const {
    rows = 10,
    thickness = 0.002,
    jetHeight = 0.005,
    jetRadius = 0.003,
  } = reference?.geometry ?? {};
  const steel = reference?.surface.plateFinish ?? "steel";
  const top = jetHeight + thickness;
  box(0, jetHeight + thickness / 2, 0, w, thickness, d, chrome, steel, 0.0008);
  box(0, top + 0.001, 0, w - 0.018, 0.002, d - 0.018, chrome, steel, 0.0008);
  rod([0, top + 0.002, 0], [0, h - 0.004, 0], 0.023, chrome, steel, 24, 0.014);
  rod([0, h - 0.004, 0], [0, h, 0], 0.016, chrome, steel, 12);
  for (let i = 0; i < rows; i++)
    for (let j = 0; j < rows; j++) {
      const x = w * ((i + 0.5) / rows - 0.5),
        z = d * ((j + 0.5) / rows - 0.5);
      rod(
        [x, 0, z],
        [x, jetHeight, z],
        jetRadius * 0.65,
        seal,
        reference?.surface.jetFinish ?? "plastic",
        8,
        jetRadius,
      );
    }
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
