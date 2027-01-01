import * as T from "three";
import { hangingTowel } from "./towels.js";

const { sin, cos, PI } = Math;
const GOLDEN = PI * (3 - Math.sqrt(5));

// Keep the same branching and colour variation in every camera and every bake.
function randomFor(key) {
  let seed = 31;
  for (const c of key) seed = Math.imul(seed, 31) + c.charCodeAt(0);
  return () =>
    (seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0) / 4294967296;
}

// Indexed strips keep the long, folded leaves smooth without a draw per blade.
function foliage(ctx) {
  const vertices = [],
    indices = [],
    tones = [],
    uv = [];
  function strip(width, rows, sample) {
    for (let j = 0; j <= rows; j++) {
      for (let k = 0; k <= width; k++) {
        const [x, y, z, c] = sample(j / rows, k / width);
        const i = vertices.length / 3;
        vertices.push(x, y, z);
        tones.push(c.r, c.g, c.b);
        uv.push(k / width, j / rows);
        if (j && k) {
          const a = i - width - 2;
          indices.push(a, a + 1, i, a, i, i - 1);
        }
      }
    }
  }

  // Arch along a central rib. Bring the side edges down and twist them
  // asymmetrically so the two faces catch different amounts of daylight.
  function leaf(
    origin,
    angle,
    reach,
    rise,
    arch,
    width,
    color,
    rows = 5,
    veins = false,
  ) {
    const [x, y, z] = origin;
    const c = cos(angle),
      s = sin(angle);
    const base = new T.Color(color);
    const point = (t, u) => {
      const a = t * PI,
        span = width * Math.pow(Math.max(0.001, sin(a)), veins ? 0.43 : 0.64);
      const along =
        reach * t + span * 0.09 * sin(a * 2) - span * 0.12 * u * u * sin(2 * a);
      return [
        x + along * c - s * u * span,
        y +
          rise * t +
          arch * sin(a) +
          span * (0.22 * u * cos(a + angle) - 0.38 * Math.abs(u)),
        z + along * s + c * u * span,
      ];
    };
    strip(2, rows, (t, v) => [
      ...point(t, 2 * v - 1),
      base
        .clone()
        .multiplyScalar((0.48 + 0.64 * t) * (v === 0.5 ? 1.18 : 0.96)),
    ]);
    if (veins) {
      const pale = new T.Color(0xbad2bc);
      strip(1, rows, (t, v) => {
        const [X, Y, Z] = point(t, (v - 0.5) * 0.076);
        return [X, Y + 0.0015, Z, pale];
      });
      for (const side of [-1, 1])
        for (let j = 1; j < rows - 2; j++) {
          strip(1, 2, (t, v) => {
            const p = point(
              (j + 1.3 * t + (v - 0.5) * 0.085 * (1 - 0.92 * t)) / rows,
              side * 0.81 * t,
            );
            p[1] += 0.002;
            return [...p, pale];
          });
        }
    }
  }

  function finish() {
    const g = new T.BufferGeometry();
    g.setIndex(indices);
    g.setAttribute("position", new T.Float32BufferAttribute(vertices, 3));
    g.setAttribute("color", new T.Float32BufferAttribute(tones, 3));
    g.setAttribute("uv", new T.Float32BufferAttribute(uv, 2));
    g.computeVertexNormals();
    ctx.mesh(g, 0xffffff, "leaf");
  }
  return { strip, leaf, finish };
}

function turn(ctx, profile, color, finish = "ceramic", sides = 20) {
  const p = profile.map(([r, y]) => new T.Vector2(r, y));
  ctx.mesh(new T.LatheGeometry(p, sides), color, finish);
}

// A revolved shell with a return lip and a separate, recessed interior.
function pot(ctx, r, h, color, empty = false) {
  const shape = ctx.reference?.geometry ?? {};
  const base = shape.footRatio ?? 0.68;
  const lip = shape.lipRatio ?? 0.09;
  const step = shape.plinthHeight ?? 0;
  const tray = shape.saucerHeight ?? 0;
  const dark = empty ? 0.25 : 0.895;
  const profile = [
    [0, 0],
    [base - 0.03, 0],
    [base, 0.022],
    [base, step + 0.025],
    [base + (step ? 0.09 : 0.03), step + 0.105],
    [0.985, 0.967],
    [1, 0.983],
    [0.99, 1],
    [1 - lip, 1],
    [0.99 - lip, 0.975],
    [0.96 - lip, dark],
    [0, dark],
  ];
  if (tray) {
    turn(
      ctx,
      [
        [0, 0],
        [0.78, 0],
        [0.89, 0.25],
        [0.91, 1],
        [0.86, 1],
        [0.83, 0.32],
        [0, 0.32],
      ].map(([x, y]) => [x * r, y * tray * h]),
      0x91502e,
      "matte",
      32,
    );
  }
  const foot = 0.31 * tray;
  const points = profile.map(
    ([x, y]) => new T.Vector2(x * r, h * (foot + y * (1 - foot))),
  );
  const { flutes, depthRatio } = shape;
  const g = new T.LatheGeometry(points, flutes ? flutes * 4 : 32);
  if (flutes) {
    // Preserve the smooth inner wall of the slip-cast vessel.
    const pos = g.attributes.position;
    for (let i = 0; i < pos.count; i++) {
      const ring = i % points.length;
      if (ring < 2 || ring > 5) continue;
      const k = 1 + depthRatio * cos(0.5 * PI * Math.floor(i / points.length));
      pos.setXYZ(i, pos.getX(i) * k, pos.getY(i), pos.getZ(i) * k);
    }
    g.computeVertexNormals();
  }
  ctx.mesh(g, color, tray ? "matte" : step ? "metal" : "ceramic");
  if (!empty)
    ctx.rod(
      [0, h * 0.885, 0],
      [0, h * 0.9, 0],
      r * (0.96 - lip),
      0x37261d,
      "matte",
      20,
    );
}

function basket(ctx, r, h, handles = false) {
  const rim = handles ? 0.72 * h : 0.991 * h;
  r *= 0.98;
  const profile = [
    [0, 0],
    [0.56, 0],
    [0.63, 0.025],
    [0.985, 0.47],
    [1, 0.51],
    [0.97, 0.55],
    [0.815, 0.87],
    [0.815, 0.975],
    [0.79, 1],
    [0.73, 1],
    [0.715, 0.97],
    [0.72, 0.9],
    [0.89, 0.5],
    [0.54, 0.09],
    [0, 0.09],
  ];
  turn(
    ctx,
    profile.map(([x, y]) => [r * x, rim * y]),
    0xc69862,
    "cane",
    32,
  );
  if (handles) {
    // Two opposite loops slant outward from the woven rim.
    for (const side of [-1, 1]) {
      const path = [];
      for (let i = 0; i <= 8; i++) {
        const a = (i * PI) / 8;
        path.push([
          r * 0.32 * cos(a),
          rim * 0.97 + sin(a) * (h - 0.97 * rim - 0.006),
          r * side * (0.71 + 0.24 * sin(a)),
        ]);
      }
      ctx.tube(
        path,
        ctx.reference?.geometry.handleRadius ?? 0.005,
        0xe6c28d,
        "cane",
        5,
      );
    }
    turn(
      ctx,
      [
        [0, 0.08],
        [0.47, 0.08],
        [0.67, 0.98],
        [0.65, 1],
        [0.6, 1],
        [0.59, 0.93],
        [0, 0.93],
      ].map(([x, y]) => [r * x, rim * y]),
      0x44362a,
      "matte",
      24,
    );
  }
  // Coiled horizontal courses along the outside silhouette.
  const n = Math.max(
    5,
    Math.round(rim * (ctx.reference?.geometry.coursesPerMetre ?? 52)),
  );
  for (let i = 1; i <= n; i++) {
    const t = (0.99 * i) / n;
    const scale =
      t < 0.51 ? 0.62 + t * 0.75 : Math.max(0.815, 1 - (t - 0.51) * 0.53);
    const y = t * rim;
    turn(
      ctx,
      [
        [scale * r, y - rim * 0.016],
        [(scale + 0.018) * r, y],
        [scale * r, y + rim * 0.016],
      ],
      i % 3 === 0 ? 0xa67a46 : 0xdaa974,
      "cane",
      24,
    );
  }
}

const bins = new Set([
  "entry.bin1",
  "entry.bin2",
  "bedroom.left.bin",
  "bedroom.binR",
  "bedroom.cubby.bin",
  "p06.basket",
  "suite.underBasket",
  "suite.shelfBasket",
]);
function storage(ctx) {
  const { name, w, h, d, color, box } = ctx;
  const fabric =
    name.startsWith("entry.") ||
    name === "bedroom.left.bin" ||
    name === "bedroom.binR";
  const finish = fabric ? "linen" : "cane";
  const shape = ctx.reference?.geometry ?? {};
  const rim = shape.binding ?? 0.012;
  const body = new T.Color(color).multiplyScalar(1.16);
  const edge = body.clone().multiplyScalar(1.1);
  // The base and four panels leave an open cavity even from above.
  box(0, rim / 2, 0, w - 0.002, rim, d - 0.002, body, finish, 0.002);
  for (const side of [-1, 1]) {
    const x = (side * (w - rim)) / 2;
    const z = (side * (d - rim)) / 2;
    box(x, h / 2, 0, rim, h, d - 2 * rim, body, finish, 0.002);
    box(x, h - rim / 2, 0, rim * 1.22, rim, d - 2 * rim, edge, finish, 0.003);
    if (!fabric && side < 0) {
      // Carry a finger slot through the rear panel.
      const gap = w * 0.245;
      const top = h - rim * 1.6;
      const slot = Math.min(h * 0.15, 0.043);
      box(0, (top - slot) / 2, z, w, top - slot, rim, body, finish, 0.002);
      for (const s of [-1, 1])
        box(
          (s * (w + gap)) / 4,
          top - slot / 2,
          z,
          (w - gap) / 2,
          slot,
          rim,
          body,
          finish,
          0.002,
        );
      box(0, (top + h) / 2, z, w, h - top, rim, edge, finish, 0.003);
    } else {
      box(0, h / 2, z, w, h, rim, body, finish, 0.002);
    }
    box(0, h - rim / 2, z, w, rim, rim * 1.23, edge, finish, 0.003);
    if (fabric) {
      // Fold a full-width pull over each long edge.
      const grip = h * (shape.gripFraction ?? 0.145);
      box(
        0,
        h - grip / 2,
        z + side * rim * 0.73,
        w - 0.004,
        grip,
        rim,
        edge,
        finish,
        0.003,
      );
      box(
        0,
        h - grip,
        z + side * rim * 1.13,
        w - 0.004,
        0.003,
        rim * 0.52,
        body,
        finish,
        0.001,
      );
    } else {
      const pitch = shape.coursePitch ?? 0.011;
      for (let i = 1; i * pitch < h - rim; i++) {
        const y = i * pitch;
        const tint = body.clone().multiplyScalar(i % 2 ? 0.88 : 1.16);
        box(
          x + (side * rim) / 2,
          y,
          0,
          0.003,
          0.005,
          d - rim * 2,
          tint,
          finish,
        );
        if (side > 0 || y < h - rim * 1.6 - Math.min(0.15 * h, 0.043) - 0.003)
          box(
            0,
            y,
            z + (side * rim) / 2,
            w - 0.004,
            0.005,
            0.003,
            tint,
            finish,
          );
      }
    }
  }
}

// The wall clip is hidden under several drooping sprays. The surveyed
// half-turn around Z puts the clip at the top and sends +Y down the wall.
function trailingVine(ctx, leaf, random) {
  const { w, h, d, box, tube, rod } = ctx;
  const sprays = ctx.reference?.geometry.sprays ?? 3;
  const mount = ctx.reference?.geometry.mountWidth ?? 0.074;
  box(0, 0.049, 0.009 - d / 2, mount, 0.098, 0.018, 0xefece3, "plastic", 0.004);
  rod([0, 0.037, 0.01 - d / 2], [0, 0.037, 0], 0.007, 0x63664a, "metal");
  for (let j = 0; j < sprays; j++) {
    const angle = (2 * PI * j) / sprays;
    const stem = (t) => [
      0.19 * w * t * Math.sin(angle + 2 * t) + 0.02 * Math.sin(12 * t),
      0.037 + t * (h - 0.075) * (1 - 0.15 * j),
      0.14 * d * Math.sin(6 * t + angle) * t,
    ];
    tube(
      Array.from({ length: 17 }, (_, i) => stem(i / 16)),
      0.0021,
      0x445a2e,
      "matte",
      5,
    );
    for (let k = 0; k < 18; k++) {
      const t = k / 18;
      const tilt = (k % 2 ? 0 : PI) + (random() - 0.5) * 0.72;
      leaf(
        stem(t),
        tilt,
        (0.083 + 0.034 * random()) * (1 - 0.48 * t),
        0.074,
        0.019,
        0.027,
        k % 3 ? 0x466427 : 0x83a551,
        6,
      );
    }
  }
}

function towelTray(ctx, r, h) {
  const n = ctx.reference?.geometry.courses ?? 10;
  const pitch = h / n;
  const profile = [
    [0, 0],
    [r * 0.88, 0],
  ];
  for (let j = 0; j < n; j++) {
    const edge = r * (0.88 + (0.11 * j) / n);
    profile.push(
      [edge + pitch * 0.28, pitch * (j + 0.5)],
      [edge, pitch * (j + 1)],
    );
  }
  profile.push([r * 0.92, h], [r * 0.81, pitch], [0, pitch]);
  turn(ctx, profile, 0xe5d5c2, "cane", 40);
  for (const side of [-1, 1])
    ctx.box(
      side * r * 0.96,
      h * 0.78,
      0,
      0.011,
      h * 0.32,
      0.051,
      0x966340,
      "leather",
      0.004,
    );
}

function trough(ctx, h, color) {
  const { box, w, d } = ctx;
  const rim = ctx.reference?.geometry.rim ?? 0.006;
  const span = ctx.reference?.geometry.span ?? 0.76;
  const width = w * span;
  const depth = d * span;
  box(0, rim / 2, 0, width, rim, depth, color, "ceramic", 0.003);
  for (const s of [-1, 1]) {
    box(
      (s * (width - rim)) / 2,
      h / 2,
      0,
      rim,
      h,
      depth,
      color,
      "ceramic",
      0.003,
    );
    box(
      0,
      h / 2,
      (s * (depth - rim)) / 2,
      width - rim * 2,
      h,
      rim,
      color,
      "ceramic",
      0.003,
    );
  }
  box(
    0,
    h * 0.47,
    0,
    width - 2 * rim,
    h * 0.89,
    depth - 2 * rim,
    0x37261d,
    "matte",
  );
}

export function plants(ctx) {
  if (ctx.kind === "panel" && ctx.name.endsWith("Towel")) {
    hangingTowel(ctx);
    return true;
  }
  const { name, kind, w, h, d, rod } = ctx;
  const r = Math.min(w, d) / 2;
  if (name === "p11.basket") {
    towelTray(ctx, r, h);
    return true;
  }
  if (bins.has(name)) {
    storage(ctx);
    return true;
  }
  if (["suite.basket", "dining.basket", "bedroom.woven"].includes(name)) {
    basket(ctx, r, h, name === "suite.basket");
    return true;
  }
  if (name === "porch.planter") {
    pot(ctx, r, h, 0x918477, true);
    return true;
  }
  if (kind !== "plant") return false;

  const random = randomFor(
    name === "kitchen.herb" ? String(ctx.reference?.seed ?? 18631) : name,
  );
  const { leaf, strip, finish } = foliage(ctx);
  const orchid = name === "suite.orchid" || name === "entry.chestplant";
  const fronds = name === "office.palm";
  const sword = name.startsWith("porch.") || name === "dining.pot1";
  const large = name === "bedroom.foliage";
  if (name === "bedroom.plant") {
    trailingVine(ctx, leaf, random);
    finish();
    return true;
  }
  const stand = name === "office.topiary";
  const inner = name === "suite.foliage";
  const height = inner
    ? 0
    : Math.min(r * 1.58, h * (sword ? 0.5 : orchid ? 0.24 : 0.36));
  const radius = Math.min(r * (sword ? 0.95 : 0.68), height * 0.82);
  const amber = name.startsWith("office.") || name === "terrace.pot";
  const color =
    name === "p11.plant"
      ? 0xbbbdba
      : name === "porch.darkplant" ||
          name === "entry.plant3" ||
          ctx.reference?.id === "dark-planter"
        ? 0x483b35
        : amber
          ? 0xac6845
          : 0xf3ede1;
  if (
    name === "living.tableplant" ||
    (name.startsWith("entry.plant") && name !== "entry.plant3") ||
    large
  ) {
    basket(ctx, radius, height);
    rod(
      [0, height * 0.8, 0],
      [0, height * 0.88, 0],
      radius * 0.71,
      0x362b21,
      "matte",
      16,
    );
  } else if (name === "kitchen.herb") trough(ctx, height, color);
  else if (height) pot(ctx, radius, height, color);
  const base = height * 0.86 + (inner ? 0.005 : 0);
  const span = h - base;
  const offset = random() * PI * 2;
  if (stand) {
    rod([0, base, 0], [0, h * 0.79, 0], 0.006, 0x724b2c, "timber");
  }
  if (orchid) {
    // Arched sprays of five-lobed moth orchid flowers.
    for (const side of [-1, 1]) {
      const bloom = side === 1 ? 0.92 : 0.78;
      const stem = (t) => [
        side * w * 0.32 * t * t,
        base + span * bloom * Math.sin(t * 1.78),
        d * 0.1 * t,
      ];
      ctx.tube(
        [stem(0), stem(0.33), stem(0.67), stem(1)],
        0.0025,
        0x526233,
        "matte",
        5,
      );
      const size = Math.min(r * 0.32, h * 0.07);
      const profile = ctx.reference?.geometry;
      if (profile?.stakeRadius) {
        const tip = stem(0.42);
        rod(
          [tip[0], height * 0.78, tip[2]],
          tip,
          profile.stakeRadius,
          0x463b2c,
          "timber",
        );
        ctx.ball(...tip, 0.01, 0.007, 0.01, 0x4c5633, "plastic");
        for (let k = 0; k < profile.budsPerStem; k++) {
          const bud = size * (0.36 - 0.085 * k);
          ctx.ball(
            ...stem(0.84 - k * 0.055),
            bud,
            bud * 1.23,
            bud,
            0xacb56a,
            "leaf",
          );
        }
      }
      for (let j = 0; j < 4; j++) {
        const centre = stem(0.51 + j * 0.15);
        for (let p = 0; p < 5; p++) {
          const a = (2 * PI * p) / 5;
          const petal = new T.Color(
            name === "suite.orchid" ? 0xfff9ea : 0xbe4886,
          );
          strip(2, 3, (t, v) => {
            const u = (2 * v - 1) * Math.sqrt(0.002 + sin(t * PI)) * 0.46;
            return [
              centre[0] + size * (t * cos(a) + u * sin(a)),
              centre[1] + size * (t * sin(a) - u * cos(a)),
              centre[2] +
                size * (0.25 * sin(t * PI) + 0.45 * side * t * cos(a)),
              petal.clone().multiplyScalar(0.65 + 0.45 * t),
            ];
          });
        }
        ctx.ball(...centre, size * 0.41, size * 0.39, size * 0.4, 0xf4ab53);
      }
    }
  }

  const broad = large || name === "office.broadleaf" || name === "entry.plant1";
  const spider =
    name === "living.tableplant" ||
    name === "terrace.pot" ||
    name === "suite.cistern.plant";
  const tones = large
    ? [0x204e43, 0x295d4c, 0x274f4d]
    : inner
      ? [0x86a867, 0x9ab867, 0xb5c482]
      : sword || broad
        ? [0x254628, 0x324d25, 0x1f3d17]
        : [0x386126, 0x4a792e, 0x679338, 0x2d5629, 0x7b993d];
  // Alternate drooping leaves along upright stems and along the hanging
  // bedroom vine. The survey's 180 degree roll supplies gravity for the vine.
  const count = stand
    ? 46
    : sword
      ? 7
      : fronds
        ? 28
        : broad
          ? 12
          : orchid
            ? 7
            : spider
              ? 21
              : 16;
  for (let i = 0; i < count; i++) {
    const a = offset + i * GOLDEN + random() * 0.32;
    const c = cos(a),
      s = sin(a);
    const t = i / (count - 1);
    const color = tones[i % tones.length];
    const radial = 1 / (2 * Math.hypot(c / w, s / d));
    const length = 0.88 + 0.09 * random();
    const start = (up, away) => [
      radial * c * away,
      base + span * up,
      radial * s * away,
    ];
    const sprout = (up, away, reach, rise, bend, width, sections = 4) => {
      const root = start(up, away);
      if (!stand) rod([0, base, 0], root, r * 0.015, 0x526631, "matte", 4);
      leaf(
        root,
        a,
        radial * (reach - away),
        span * rise,
        span * bend,
        r * width,
        color,
        sections,
        large,
      );
    };
    if (stand) {
      sprout(
        0.69,
        0,
        0.1 + 0.86 * Math.sqrt(1 - (2 * t - 1) ** 2),
        0.296 - 0.635 * t,
        0.035,
        0.22,
      );
    } else if (broad) {
      const up = 0.77 - 0.44 * t;
      const edge = 0.43 + 0.54 * Math.sqrt(t);
      sprout(
        up,
        0.3 * edge,
        edge * length,
        0.15 - 0.38 * Math.sqrt(t),
        0.145,
        large ? 0.39 : 0.3,
        large ? 9 : 6,
      );
    } else if (orchid) {
      sprout(0.03, 0.06, length, 0.15 - 0.14 * t, 0.093, 0.16);
    } else if (sword) {
      sprout(0.05, 0.13, 0.22 + 0.64 * t, 0.91 - 0.45 * t, 0.06, 0.095, 6);
    } else if (spider || fronds) {
      sprout(
        fronds ? 0.27 : 0.075,
        0.09,
        0.3 + 0.66 * Math.sqrt(t),
        (0.91 - 0.99 * t) * (fronds ? 0.76 : 1),
        0.36 * t,
        0.057,
        6,
      );
    } else {
      // Taller shoots break up the canopy. Keep shorter stems trailing over the rim.
      const up = 0.54 - 0.33 * t;
      sprout(
        up,
        0.13 + 0.23 * t,
        0.44 + 0.5 * Math.sqrt(t),
        0.43 - 0.63 * t,
        0.12,
        0.16,
      );
    }
  }
  finish();
  return true;
}

// Keep the six landscape anchors and the vehicle opening from the site study.
const trees = [
  [-3.68, -7.86, 4.1],
  [-3.63, 4.9, 3.4],
  [3.9, -11.45, 4.5],
  [3.7, 10.85, 3.3],
  [17.8, -8.4, 4.9],
  [17.8, 10.57, 4.1],
  [-2.72, -9.13, 3.15],
  [-1.84, -9.75, 2.8],
  [0.45, -10, 3.6],
  [2.74, -10.92, 4.45],
  [18.45, -3.21, 4.25],
  [17.48, -4.52, 3.3],
];

function palm(ctx, crown, random, [x, z, h], banana) {
  // Pairs of close rings represent the scar left where a leaf has fallen.
  const stem = foliage(ctx);
  const lean = (random() - 0.5) * 0.42;
  const bark = new T.Color(banana ? 0x89814c : 0x876c4e);
  stem.strip(8, 34, (t, v) => {
    const scar = Math.round(t * 34) % 2;
    const angle = -v * 2 * PI;
    const r =
      (banana ? 0.13 : 0.11) *
      (1 -
        0.4 * t +
        0.12 * scar +
        0.026 * sin(4 * angle) +
        0.24 * Math.exp(-t * 20));
    return [
      x + lean * t * t + r * cos(angle),
      t * h - 0.105,
      z + 0.05 * sin(t * PI) + r * sin(angle),
      bark.clone().multiplyScalar((scar ? 0.63 : 1.15) + 0.09 * cos(3 * angle)),
    ];
  });
  stem.finish();
  const offset = random() * PI * 2;
  for (let i = 0; i < 13; i++) {
    const t = i / 12;
    const angle = offset + GOLDEN * i;
    const length = (0.72 + Math.sqrt(t)) * (0.88 + 0.14 * random());
    const rise = 1.12 - 2.35 * t;
    const bend = 0.23 + t * 0.46;
    const at = (u) => [
      x + lean + length * u * cos(angle),
      h - 0.12 + u * rise + bend * sin(PI * u),
      z + length * u * sin(angle),
    ];
    const tint = new T.Color([0x547b27, 0x496d24, 0x6a892d, 0x355723][i % 4]);
    // Spine and narrow central strip are continuous even when the leaf tears.
    crown.strip(2, 8, (u, v) => {
      const p = at(u);
      const side = (2 * v - 1) * (0.019 + 0.067 * sin(u * PI));
      p[0] -= sin(angle) * side;
      p[1] -= 0.21 * Math.abs(side);
      p[2] += cos(angle) * side;
      return [...p, v === 0.5 ? new T.Color(0x8c9e49) : tint];
    });
    for (const side of [-1, 1]) {
      const count = banana ? 12 : 10;
      for (let k = 0; k < count; k++) {
        const start = 0.19 + (0.795 * k) / count;
        const spread =
          (0.96 + 0.06 * random()) * Math.pow(sin(start * PI), 0.52);
        const width = spread * (banana ? 0.28 : 0.38);
        const drop = spread * (0.14 + 0.14 * random());
        const gap = banana && random() < 0.77 ? 1.02 : 0.54 + 0.3 * random();
        const blade = tint.clone().multiplyScalar(0.78 + random() * 0.41);
        crown.strip(1, 3, (u, v) => {
          const along =
            start +
            (0.795 / count) * v * gap * (1 - (banana ? 0.09 : 0.8) * u * u);
          const s = side * width * u;
          const p = at(along);
          p[0] +=
            -sin(angle) * s + spread * u * (banana ? 0.09 : 0.32) * cos(angle);
          p[1] += 0.02 * sin(u * PI) - drop * u * u;
          p[2] +=
            cos(angle) * s + spread * u * (banana ? 0.09 : 0.32) * sin(angle);
          return [...p, blade.clone().multiplyScalar(0.78 + 0.33 * u)];
        });
      }
    }
  }
}

// The hedge is deliberately denser on top and along the inward-facing edges.
// Layer irregular sprays over a dark, low-poly interior to avoid gaps at eye level.
export function garden(ctx) {
  const random = randomFor("villa-border");
  const green = foliage(ctx);
  trees.forEach((p, i) =>
    palm(ctx, green, random, p, i < 2 || i === 6 || i === 7),
  );
  for (let j = 0; j < 100; j++) {
    const side = j % 4;
    const along = Math.floor(j / 4);
    if (side === 1 && along >= 11 && along <= 17) continue;
    const x = side === 0 ? -4.52 : side === 1 ? 19.05 : -4 + along * 0.95;
    const z = side === 2 ? -12.26 : side === 3 ? 12.48 : -12 + along;
    const height = 0.42 + 0.12 * sin(j * 5);
    const radius = 0.54 + 0.05 * random();
    const tint = new T.Color(
      [0x627c38, 0x4f6d28, 0x688138, 0x426429, 0x517034][j % 5],
    );
    const surface = (a, y) => {
      const radial = Math.pow(Math.max(0.0001, 1 - y * y), 0.33) * radius;
      const horizontal =
        radial * (1 + 0.065 * cos(7 * a) + 0.037 * sin(13 * a + 9 * y));
      return [
        x + cos(a) * horizontal,
        0.22 + y * height,
        z + sin(a) * horizontal,
      ];
    };
    green.strip(9, 5, (t, v) => {
      const a = -v * PI * 2;
      const y = 2 * t - 1;
      return [
        ...surface(a, y),
        tint.clone().multiplyScalar(0.16 + t * 0.52 + 0.1 * cos(7 * a)),
      ];
    });
    const front = [0, PI, PI / 2, -PI / 2][side];
    for (let k = 0; k < 36; k++) {
      const elevation = 1 - 1.55 * random() ** 2;
      const angle = front + GOLDEN * k + random() * 0.2;
      const color = tint
        .clone()
        .multiplyScalar(0.42 + 0.56 * random() + 0.41 * elevation);
      green.strip(1, 2, (t, v) => {
        const p = surface(angle, elevation);
        const reach = 0.24 * t - 0.09;
        const cross = (2 * v - 1) * (0.012 + 0.075 * sin(PI * t));
        p[0] += reach * cos(angle) - cross * sin(angle);
        p[1] += (0.21 * t - 0.09) * elevation + 0.06 * sin(PI * t) - 0.04 * v;
        p[2] += reach * sin(angle) + cross * cos(angle);
        return [...p, color];
      });
    }
  }
  green.finish();
}
