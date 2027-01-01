import * as T from "three";

const dark = 0x343337;
const rubber = 0x242224;
const sides = [-1, 1];
const { PI, sin, cos } = Math;

// Sweep a span across a path. The fabric winds over the frames and the UVs
// remain continuous through the bends. Faces can be seen from either side.
function sheet(ctx, across, along, sample, tint, finish) {
  const grid = new T.PlaneGeometry(1, 1, across, along);
  const vertices = grid.attributes.position;
  for (let j = 0; j <= along; j++)
    for (let i = 0; i <= across; i++)
      vertices.setXYZ(
        j * (across + 1) + i,
        ...sample((2 * i) / across - 1, j / along),
      );
  grid.computeVertexNormals();
  ctx.mesh(grid, tint, finish);
}

// The rear legs bow forward into the seat, then continue as reclining uprights.
// The middle of the tensioned back recedes slightly behind the uprights.
function sling(ctx, stool, terrace) {
  const { w, h, d, rod, tube, box } = ctx;
  const { geometry, surface } = ctx.reference ?? {};
  const x = w / 2 - 0.015;
  const seat = h * (stool ? 0.64 : 0.51);
  const height = h - 0.013 - seat;
  const front = 0.43 * d;
  const waist = -0.292 * d;
  const heel = -d / 2 + 0.016;
  const zBack = (t) => waist - d * (0.055 * t + 0.102 * t * t);
  const material = terrace ? 0x443e40 : 0x716d6d;
  for (const s of sides) {
    const u = x * s;
    const rearFoot = [u, 0.014, heel];
    const frontFoot = [u, 0.014, front + 0.04 * d];
    tube(
      [
        rearFoot,
        [u, seat * 0.48, heel + (waist - heel) * 0.72],
        [u, seat * 0.83, waist - 0.005],
        [u, seat, waist],
        [u, seat + height * 0.45, zBack(0.45)],
        [u, h - 0.011, zBack(1)],
      ],
      0.013,
      dark,
      "metal",
    );
    rod(frontFoot, [u, seat, front], 0.012, dark, "metal");
    rod(
      [u, seat - 0.012, waist],
      [u, seat - 0.012, front],
      0.014,
      dark,
      "metal",
    );
    for (const foot of [frontFoot, rearFoot]) {
      const [a, , b] = foot;
      rod([a, 0, b], foot, 0.014, rubber, "plastic");
    }
    // Black end cap at the top, and the smaller fabric retaining rod.
    rod([u, h - 0.017, zBack(1)], [u, h, zBack(1)], 0.0135, rubber, "plastic");
    tube(
      [0, 0.45, 1].map((t) => [u * 0.925, seat + height * t, zBack(t)]),
      0.009,
      0x4a4546,
      "metal",
    );
    rod(
      [u * 0.91, seat, waist],
      [u * 0.91, seat, front],
      0.008,
      0x555052,
      "metal",
    );
    // Black retaining collars around the socket heads.
    for (const [y, z] of [
      [seat, waist],
      [seat - 0.012, front],
      [seat + height * 0.83, zBack(0.83)],
    ]) {
      const radius = geometry?.socketRadius ?? 0.005;
      rod(
        [u + s * 0.011, y, z],
        [u + s * 0.014, y, z],
        1.5 * radius,
        rubber,
        surface?.socket ?? "metal",
        12,
      );
      rod(
        [u + s * 0.014, y, z],
        [u + s * 0.0155, y, z],
        radius,
        0x766e66,
        "steel",
        6,
      );
    }
    if (terrace) {
      tube(
        [
          [u, seat + 0.39 * height, zBack(0.39)],
          [u, seat + 0.4 * height, 0.16 * d],
          [u, seat + 0.36 * height, front],
          [u, seat, front],
        ],
        0.014,
        dark,
        "metal",
      );
    }
    if (stool)
      rod(
        [u, 0.22, heel + 0.052],
        [u, 0.22, front + 0.016],
        0.013,
        dark,
        "metal",
      );
  }
  // The foot rest and the upper stretcher curve backwards across the chairs.
  if (stool) {
    const under = seat - 0.021;
    tube(
      [
        [-x, under, front],
        [0, under - (geometry?.braceDrop ?? 0.024), front],
        [x, under, front],
      ],
      0.008,
      dark,
      "metal",
    );
    rod(
      [-x, 0.22, front + 0.016],
      [x, 0.22, front + 0.016],
      0.014,
      dark,
      "metal",
    );
    tube(
      [
        [-x, 0.22, heel + 0.052],
        [0, 0.22, heel + 0.016],
        [x, 0.22, heel + 0.052],
      ],
      0.013,
      dark,
      "metal",
    );
  }
  for (const z of [front, waist])
    box(0, seat - 0.018, z, x * 2, 0.028, 0.024, dark, "metal");
  const back = (u, t) => [
    u * x * 0.924,
    seat + height * (0.05 + 0.95 * t) - 0.007 * (1 - u * u),
    zBack(0.05 + 0.95 * t) - 0.019 * (1 - u * u),
  ];
  sheet(ctx, 10, 8, back, material, "linen");
  const pan = (u, t) => [
    u * x * 0.908,
    seat + 0.002 - 0.012 * (1 - u * u) * sin(PI * t),
    waist + t * (front - waist),
  ];
  sheet(ctx, 8, 6, pan, material, "linen");
  // The binding sits inside the retention channel, wrapping the free edge.
  const bind = (points) =>
    tube(
      points,
      geometry?.bindingRadius ?? 0.004,
      0x464244,
      surface?.binding ?? "linen",
    );
  for (const s of sides) {
    bind([0, 0.25, 0.5, 0.75, 1].map((t) => back(s * 0.977, t)));
    bind([0, 0.5, 1].map((t) => pan(s * 0.98, t)));
  }
  bind([-1, 0, 1].map((u) => pan(u, 1)));
  const top = [-1, 0, 1].map((u) => back(u, 1));
  tube(top, 0.005, 0x484344, "linen");
  tube(
    [-1, 0, 1].map((u) => back(u, 0)),
    0.005,
    0x484344,
    "linen",
  );
  tube(
    [-1, 0, 1].map((u) => {
      const [a, b, c] = back(u, 0.82);
      return [a / 0.924, b, c - 0.011];
    }),
    0.009,
    dark,
    "metal",
  );
}

// Low, wide, continuous sling with a rolled edge, seen across the rug in 10.
function lounge(ctx) {
  const { w, h, d, tube, rod, box } = ctx;
  const { geometry, surface } = ctx.reference ?? {};
  const half = w / 2 - 0.016;
  const fabric = half - 0.024;
  const floor = d / 2 - 0.016;
  const seat = h * 0.435;
  const front = d * 0.354;
  const bend = -d * 0.22;
  const rear = -d * 0.427;
  const railY = h * (geometry?.stretcherRatio ?? 0.293);
  const railH = geometry?.stretcherHeight ?? 0.038;
  for (const side of sides) {
    const x = half * side;
    // The arched base supports the seat from below. The sling back is
    // cantilevered from its internal frame, with no exposed rear posts.
    const path = new T.CatmullRomCurve3(
      [
        [x, 0.014, -floor],
        [x, railY, -d * 0.32],
        [x, seat - 0.049, bend],
        [x, seat - 0.057, 0],
        [x, seat - 0.052, front],
        [x, railY, d * 0.412],
        [x, 0.014, floor],
      ].map((p) => new T.Vector3(...p)),
    );
    const profile = new T.Shape();
    profile.moveTo(-0.013, -0.019);
    profile.lineTo(0.013, -0.019);
    profile.lineTo(0.013, 0.019);
    profile.lineTo(-0.013, 0.019);
    profile.closePath();
    ctx.mesh(
      new T.ExtrudeGeometry(profile, { extrudePath: path, steps: 36 }),
      dark,
      "metal",
    );
    for (const foot of [-floor, floor])
      rod([x, 0, foot], [x, 0.016, foot], 0.016, rubber, "plastic");
  }
  for (const z of [-d * 0.32, d * 0.412]) {
    box(0, railY, z, half * 2, railH, 0.021, dark, "metal", 0.002);
    for (const s of sides)
      rod(
        [s * half, railY, z],
        [s * (half + 0.019), railY, z],
        0.005,
        rubber,
        "metal",
      );
  }
  // Keep the rear stretcher under the fabric even at the deepest sag.
  for (const [y, z] of [
    [seat - 0.043, bend - 0.023],
    [seat - 0.055, front + 0.005],
  ])
    rod([-half, y, z], [half, y, z], 0.016, dark, "metal");
  const path = new T.CatmullRomCurve3(
    [
      [0, seat - 0.05, front + 0.009],
      [0, seat + 0.021, front],
      [0, seat, 0.06],
      [0, seat - 0.022, bend + 0.078],
      [0, seat + 0.023, bend],
      [0, seat + 0.155, bend - 0.054],
      [0, h - 0.047, rear],
      [0, h - 0.008, rear],
      [0, h - 0.03, rear - 0.025],
    ].map((p) => new T.Vector3(...p)),
  );
  const slingSurface = (u, t) => {
    const { y, z } = path.getPoint(t);
    const sag = (1 - u * u) * sin(PI * t);
    return [u * fabric, y - 0.02 * sag, z - 0.03 * sag];
  };
  sheet(ctx, 14, 32, slingSurface, 0x3c3637, surface?.seat ?? "linen");
  for (const side of sides) {
    tube(
      Array.from({ length: 33 }, (_, i) => slingSurface(side, i / 32)),
      0.011,
      0x2e292a,
      surface?.binding ?? "linen",
    );
    tube(
      Array.from({ length: 33 }, (_, i) => slingSurface(side * 0.952, i / 32)),
      geometry?.bindingRadius ?? 0.005,
      rubber,
      surface?.binding ?? "linen",
    );
  }
}

function diningTable(ctx, terrace) {
  const { w, h, d, box } = ctx;
  const width = terrace ? 0.041 : 0.049;
  const x = w / 2 - width / 2 - 0.004;
  const z = d / 2 - width / 2 - 0.004;
  const paint = terrace ? dark : 0xf4f1ec;
  const top = terrace ? 0.015 : 0.026;
  box(
    0,
    h - top / 2,
    0,
    w,
    top,
    d,
    terrace ? 0x9eafaf : 0xf9f7f4,
    terrace ? "glass" : "matte",
    0.003,
  );
  const under = h - top;
  for (const side of sides) {
    for (const end of sides) {
      box(
        side * x,
        under / 2 + 0.003,
        end * z,
        width,
        under - 0.006,
        width,
        paint,
        "metal",
        0.002,
      );
      box(
        side * x,
        0.003,
        end * z,
        width * 0.91,
        0.006,
        width * 0.91,
        rubber,
        "plastic",
      );
    }
    // Recess the apron slightly to reveal the top joint on each corner.
    box(side * x, under - 0.022, 0, width * 0.61, 0.043, z * 2, paint, "metal");
    box(0, under - 0.022, side * z, x * 2, 0.043, width * 0.61, paint, "metal");
    if (terrace) {
      box(0, 0.32, side * z, x * 2, 0.026, 0.026, dark, "metal");
      box(side * x, 0.32, 0, 0.026, 0.026, z * 2, dark, "metal");
    }
  }
}

// A single sheet of bent glass. The cut edges catch considerably more green
// than the broad faces in photos 07 and 10.
function coffee(ctx) {
  const { w, h, d, rod } = ctx;
  const side = w / 2 - 0.004;
  const radius = 0.035;
  const path = [[-side, 0]];
  for (const s of sides) {
    for (let j = 0; j <= 6; j++) {
      const angle = (PI / 2) * (s < 0 ? 1 - j / 6 : j / 6);
      path.push([
        s * (side - radius + radius * sin(angle)),
        h - radius + radius * cos(angle),
      ]);
    }
  }
  path.push([side, 0]);
  sheet(
    ctx,
    1,
    path.length - 1,
    (u, t) => {
      const [x, y] = path[Math.round(t * (path.length - 1))];
      return [x, y, u * (d / 2 - 0.003)];
    },
    0xd7eee5,
    "glass",
  );
  for (const s of sides) {
    const z = s * (d / 2 - 0.004);
    const edge = path.map(([x, y]) => [x, Math.min(y, h - 0.0038), z]);
    // Straight segments avoid spline overshoot on the tight corner.
    for (let i = 1; i < edge.length; i++)
      rod(edge[i - 1], edge[i], 0.0037, 0x73928e, "glass", 6);
    rod(
      [s * side, 0.004, -d / 2],
      [s * side, 0.004, d / 2],
      0.004,
      0x596f6b,
      "glass",
    );
  }
}

function runner(ctx) {
  const { w, h, d, box } = ctx;
  box(0, h * 0.46, 0, w, h * 0.92, d, 0x817b76, "linen");
  const rows = Math.floor(d / 0.065);
  for (let i = 0; i < rows; i++) {
    const z = d * ((i + 0.5) / rows - 0.5);
    box(0, h * 0.955, z, w, 0.09 * h, 0.023, 0xd5d2cb, "linen");
    for (const s of sides)
      box(0, h * 0.955, z + s * 0.017, w, 0.09 * h, 0.004, 0xcac4bc, "linen");
  }
}

function petalDish(ctx) {
  const { w, h, d, rod } = ctx;
  rod([0, 0, 0], [0, h * 0.24, 0], w * 0.174, 0xa8a5a2, "steel", 36, w * 0.22);
  // Overlapping concave leaves surround the central well.
  const count = 18;
  for (let i = 0; i < count; i++) {
    const a = (i * 2 * PI) / count;
    sheet(
      ctx,
      6,
      8,
      (u, t) => {
        const width = sin(PI * (0.065 + 0.9 * t)) ** 0.63;
        const r = 0.19 + 0.305 * t;
        const v = 0.095 * u * width;
        return [
          w * (r * cos(a) - v * sin(a)),
          h * (0.19 + 0.722 * t * t + 0.12 * u * u * width + 0.055 * (i % 2)),
          d * (r * sin(a) + v * cos(a)),
        ];
      },
      i % 2 ? 0xdcd9d1 : 0xf0ece5,
      "steel",
    );
  }
}

function lounger(ctx, back) {
  const { w, h, d, tube, rod } = ctx;
  const { geometry, surface } = ctx.reference ?? {};
  const half = d / 2 - 0.017;
  const end = w / 2 - 0.013;
  const height = (t) => (back ? h * 0.5 : h - 0.043 + 0.028 * sin(2 * PI * t));
  const sling = (u, t) => [
    2 * end * (t - 0.5),
    height(t) - (back ? 0.009 : 0.018) * (1 - u * u) * sin(PI * t),
    u * half,
  ];
  sheet(ctx, 8, 12, sling, 0x3d393e, "linen");
  for (const s of sides) {
    const z = s * half;
    const points = Array.from({ length: 9 }, (_, j) => sling(s, j / 8));
    tube(
      points,
      geometry?.railRadius ?? 0.012,
      dark,
      surface?.rails ?? "metal",
    );
    tube(
      Array.from({ length: 13 }, (_, i) => sling(s * 0.95, i / 12)),
      geometry?.bindingRadius ?? 0.004,
      rubber,
      surface?.binding ?? "linen",
    );
    rod(
      [end * s, height((s + 1) / 2), -half],
      [end * s, height((s + 1) / 2), half],
      0.011,
      dark,
      "metal",
    );
    // Allow the steel cheeks to lap by a few millimetres past the textile
    // edges. The back panel receives its 42 degree roll from the survey.
    if (back) {
      if (s === 1)
        tube(
          [
            [-half, 0],
            [0, -0.009],
            [half, 0],
          ].map(([v, drop]) => [0.39 * w, 0.012 + drop, v]),
          0.009,
          dark,
          "metal",
        );
      ctx.box(-w / 2 + 0.009, h / 2, z, 0.036, h, 0.027, dark, "metal", 0.002);
      rod(
        [-w / 2 + 0.013, h / 2, z],
        [-w / 2 + 0.013, h / 2, z + 0.017 * s],
        0.008,
        0x93887b,
        "steel",
      );
      continue;
    }
    ctx.box(
      w / 2 - 0.009,
      h - 0.029,
      z,
      0.038,
      0.058,
      0.027,
      dark,
      "metal",
      0.002,
    );
    rod(
      [end, h - 0.03, z],
      [end, h - 0.03, z + s * 0.017],
      0.008,
      0x93887b,
      "steel",
      12,
    );
    // Rubber skid pads sit flat even as the bent tubing rises off the deck.
    for (const pivot of [-0.31, 0.27])
      ctx.box(
        w * pivot,
        0.006,
        z,
        0.065,
        0.012,
        0.032,
        rubber,
        "plastic",
        0.003,
      );
    // The sun bed rests on two low arcs, with no rectangular pedestal.
    tube(
      [
        [-0.44 * w, height(0.06) - 0.009, z],
        [-0.334 * w, 0.025, z],
        [-0.285 * w, 0.025, z],
        [-0.14 * w, height(0.36) - 0.018, z],
        [0.08 * w, height(0.58) - 0.024, z],
        [0.24 * w, 0.025, z],
        [0.305 * w, 0.025, z],
        [0.463 * w, height(0.963) - 0.015, z],
      ],
      0.016,
      dark,
      "metal",
    );
  }
}

// The black task chair behind the desk in 04. The worktop hides the
// mechanism, so the gas lift and arm supports are estimates.
function deskChair(ctx) {
  const { w, h, d, rod, box, tube } = ctx;
  const { geometry, surface } = ctx.reference ?? {};
  const wheel = geometry?.wheelRadius ?? 0.027;
  const radius = Math.min(w, d) * 0.44;
  for (let i = 0; i < 5; i++) {
    const theta = (i * 2 * PI) / 5;
    const x = radius * cos(theta),
      z = radius * sin(theta);
    rod([0, 0.105, 0], [x, 0.068, z], 0.023, dark, "metal", 8, 0.015);
    rod([x, 0.074, z], [x, 0.03, z], 0.013, rubber, "plastic");
    const axle = (t) => [x - t * sin(theta), wheel, z + t * cos(theta)];
    rod(axle(-0.022), axle(0.022), 0.01, dark, "metal");
    for (const s of sides) {
      rod(
        axle(s * 0.005),
        axle(s * 0.021),
        wheel,
        rubber,
        surface?.caster ?? "plastic",
        16,
      );
      rod(axle(s * 0.021), axle(s * 0.023), wheel * 0.48, dark, "plastic", 12);
    }
  }
  const seat = h * 0.4;
  rod([0, 0.076, 0], [0, seat - 0.12, 0], 0.039, rubber, "metal", 12);
  rod([0, seat - 0.12, 0], [0, seat, 0], 0.026, 0xbebcb8, "steel", 12);
  box(0, seat - 0.055, 0, 0.25, 0.055, 0.22, rubber, "plastic", 0.009);
  const reach = geometry?.leverReach ?? 0.179;
  rod(
    [-0.053, seat - 0.064, 0.045],
    [-reach, seat - 0.12, 0.07],
    0.006,
    dark,
    "metal",
  );
  box(-reach, seat - 0.12, 0.07, 0.058, 0.018, 0.035, rubber, "plastic", 0.006);
  box(0, seat, 0.016, w * 0.84, 0.094, d * 0.81, 0x333237, "leather", 0.04);
  const shoulder = h * 0.81;
  const spine = -d * 0.375;
  box(0, seat + 0.106, spine, 0.24, 0.32, 0.066, dark, "plastic", 0.027);
  box(
    0,
    (shoulder + seat) / 2,
    spine + 0.026,
    0.395,
    shoulder - seat,
    0.086,
    0x323135,
    "leather",
    0.039,
  );
  box(
    0,
    shoulder + 0.033,
    spine,
    0.44,
    0.149,
    0.106,
    0x2c2b2f,
    "leather",
    0.042,
  );
  box(0, h - 0.091, spine, 0.306, 0.182, 0.124, 0x343337, "leather", 0.05);
  box(
    0,
    seat + 0.12,
    spine + 0.079,
    0.316,
    0.12,
    0.089,
    0x2b292c,
    surface?.bolster ?? "leather",
    0.038,
  );
  for (const s of sides) {
    tube(
      [
        [s * 0.199, seat + 0.025, spine + 0.05],
        [s * 0.217, seat + 0.056, -0.018],
        [s * 0.21, seat + 0.012, 0.197],
      ],
      0.034,
      0x302f31,
      surface?.bolster ?? "leather",
    );
    tube(
      [
        [s * 0.18, seat, spine],
        [s * 0.209, shoulder - 0.18, spine],
        [s * 0.23, shoulder, spine + 0.024],
        [s * 0.11, h - 0.048, spine],
      ],
      0.039,
      0x222225,
      "leather",
      10,
    );
    rod(
      [s * w * 0.437, seat - 0.015, 0.01],
      [s * w * 0.437, seat + 0.176, 0.01],
      0.03,
      dark,
      "metal",
    );
    box(
      s * w * 0.437,
      seat + 0.177,
      0.025,
      0.063,
      0.042,
      0.249,
      rubber,
      "plastic",
      0.016,
    );
  }
}

export function seats(ctx) {
  const { name, kind } = ctx;
  if (
    kind === "meshchair" ||
    kind === "meshstool" ||
    /^terrace\.chair\d+$/.test(name)
  )
    sling(ctx, kind === "meshstool", name.startsWith("terrace."));
  else if (name === "living.chair") lounge(ctx);
  else if (name === "office.chair") deskChair(ctx);
  else if (name === "dining.table" || name === "terrace.table")
    diningTable(ctx, name === "terrace.table");
  else if (name === "living.coffee") coffee(ctx);
  else if (name === "dining.runner") runner(ctx);
  else if (name === "dining.bowl") petalDish(ctx);
  else if (/^terrace\.(lounger|back)\d+$/.test(name))
    lounger(ctx, name.includes("back"));
  else return false;
  return true;
}
