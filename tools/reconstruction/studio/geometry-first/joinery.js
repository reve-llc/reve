// Furniture and appliances in the frame of each frozen site object.
// All visible boards have thickness. Negative space between parts exposes
// the carcass, the toe recess or the wall rather than painted seam lines.
import * as T from "three";

const enamel = 0xf3efe9,
  oak = 0xe2bd95,
  walnut = 0xa57b52,
  iron = 0x302e2f,
  silver = 0xdad9d6,
  black = 0x191a1b;
const sides = [-1, 1];

function island({ name, w, h, d, box }) {
  if (name === "kitchen.island") {
    // Photo 08 shows a continuous pale panel behind the stools.
    box(0, 0.042, -0.012, w - 0.045, 0.084, d - 0.096, 0x96897e, "matte");
    box(0, (h + 0.084) / 2, 0, w, h - 0.084, d, enamel, "matte", 0.003);
  } else if (name === "kitchen.drawers") {
    box(0, h / 2, -d * 0.39, w, h, d * 0.22, 0x746961);
    const pitch = w / 3;
    for (let bay = -1; bay <= 1; bay++) {
      // The upper left front has its own surveyed key.
      for (const [lo, hi] of [
        [0, 0.467],
        [0.467, 0.728],
        [0.728, 1],
      ]) {
        if (bay === -1 && hi === 1) continue;
        box(
          bay * pitch,
          (h * (lo + hi)) / 2,
          0.002,
          pitch - 0.005,
          h * (hi - lo) - 0.005,
          d - 0.005,
          enamel,
          "matte",
          0.002,
        );
      }
    }
  } else if (name === "kitchen.drawerfront") {
    box(0, h / 2, 0, w, h, d, enamel, "matte", 0.002);
  } else {
    box(0, h / 2, 0, w, h, d, oak, "timber", 0.003);
  }
}

function hob({ w, h, d, box, rod }) {
  const plate = 0.18 * h;
  box(0, plate / 2, 0, w, plate, d, black, "screen", 0.004);
  const pitch = 0.3 * w;
  for (const i of [-1, 0, 1]) {
    const x = i * pitch;
    const end = i === 0 ? 0.28 : 0.33;
    for (const s of sides) {
      box(
        x + s * pitch * 0.465,
        0.69 * h,
        -0.056 * d,
        0.009,
        0.29 * h,
        d * 0.75,
        iron,
        "metal",
      );
      box(
        x,
        0.69 * h,
        d * (s * 0.37 - 0.056),
        pitch * 0.95,
        0.29 * h,
        0.009,
        iron,
        "metal",
      );
    }
    for (const j of i === 0 ? [0] : sides) {
      const z = d * (0.18 * j - 0.056);
      const r = d * (i === 0 ? 0.136 : i * j > 0 ? 0.078 : 0.094);
      rod([x, plate, z], [x, h * 0.53, z], r, silver, "steel", 20, r * 0.87);
      rod([x, 0.53 * h, z], [x, 0.67 * h, z], r * 0.88, iron, "metal", 20);
      for (const s of sides) {
        box(
          x + s * pitch * 0.442,
          0.5 * h,
          z,
          0.018,
          0.64 * h,
          0.023,
          iron,
          "metal",
        );
        box(
          x + s * pitch * end,
          0.875 * h,
          z,
          pitch * (0.91 - 2 * end),
          0.25 * h,
          0.016,
          iron,
          "metal",
        );
        box(
          x,
          h * 0.875,
          z + s * d * 0.128,
          0.015,
          h * 0.25,
          d * 0.093,
          iron,
          "metal",
        );
      }
    }
  }
  for (let i = -2; i <= 2; i++) {
    const x = i * w * 0.088,
      z = d * 0.411;
    rod([x, plate, z], [x, h * 0.75, z], 0.022, silver, "steel", 16, 0.019);
    box(x, h * 0.77, z + 0.009, 0.002, 0.002, 0.015, black);
  }
}

// The continuous highlight in 08 follows a shallow convex door skin.
// Roll the normals with the surface, even under a moving eye.
function fridge({ name, w, h, d, box, mesh }) {
  if (name === "kitchen.fridge") {
    box(0, h / 2, 0, w, h, d, 0xa6a39e, "steel", 0.01);
    box(0, 0.654 * h, d * 0.489, w * 0.95, 0.073, d * 0.02, black, "plastic");
    return;
  }
  const top = name.endsWith("upper");
  box(0, h / 2, -d * 0.12, w, h, d * 0.76, 0x9f9e9b, "steel", 0.009);
  // Leave a continuous recessed grip between the two convex doors.
  const gap = top ? 0.009 : 0.021;
  const skin = new T.PlaneGeometry(w - 0.012, h - gap - 0.004, 32, 1);
  const p = skin.getAttribute("position");
  for (let i = 0; i < p.count; i++) {
    const u = (2 * p.getX(i)) / (w - 0.012);
    p.setXYZ(
      i,
      p.getX(i),
      p.getY(i) + h / 2 + (top ? 1 : -1) * (gap - 0.004) * 0.5,
      d * (0.5 - 0.233 * u * u),
    );
  }
  skin.computeVertexNormals();
  mesh(skin, 0xd2ccc4, "steel");
  const y = top ? gap / 2 : h - gap / 2;
  box(0, y, d * 0.365, w * 0.8, gap, d * 0.22, 0x191819, "plastic", 0.002);
  if (!top) box(0, y, d * 0.48, 0.069, 0.006, 0.001, silver, "metal");
}

function oven({ w, h, d, box, rod }) {
  const z = d * 0.25;
  box(0, h / 2, -0.013, w, h, d * 0.31, black, "metal", 0.004);
  box(
    0,
    h * 0.388,
    -0.003,
    w - 0.012,
    h * 0.757,
    d * 0.24,
    0x222223,
    "screen",
    0.004,
  );
  box(
    0,
    h * 0.354,
    0.002,
    w * 0.794,
    h * 0.499,
    0.004,
    0x383739,
    "screen",
    0.002,
  );
  box(0, h * 0.886, -0.004, w, h * 0.228, 0.009, 0x535357, "metal");
  for (const s of sides) {
    box(w * s * 0.359, 0.723 * h, 0.005, 0.021, 0.024, 0.021, silver, "steel");
    rod(
      [w * s * 0.357, h * 0.893, 0],
      [w * s * 0.357, h * 0.893, z + 0.009],
      0.026,
      silver,
      "steel",
      20,
      0.024,
    );
    box(
      w * s * 0.357,
      h * 0.893 + 0.014,
      z + 0.0095,
      0.002,
      0.014,
      0.001,
      black,
    );
  }
  box(0, 0.723 * h, z + 0.003, w * 0.86, 0.023, 0.014, silver, "steel", 0.005);
  box(0, h * 0.893, 0.002, w * 0.28, 0.067, 0.003, black, "screen");
  for (let j = -1; j <= 1; j++)
    box(0.019 * j, h * 0.881, 0.004, 0.004, 0.004, 0.002, 0xd1bfb1);
  box(0, 0.009, 0.003, w - 0.002, 0.017, 0.006, 0x838380, "steel");
}

function counter({ name, w, h, d, site, box, rod }) {
  const back = name === "kitchen.counter";
  // The sink is a separate surveyed object. Cut the oak to its inside
  // edges and provide a recessed basin below that thin rim.
  const thickness = 0.032,
    top = h - thickness,
    half = w / 2,
    face = d / 2;
  const bays = back ? 5 : 2;
  box(0, 0.041, -0.022, w - 0.034, 0.082, d - 0.058, 0xaca59d);
  box(
    0,
    (top + 0.082) / 2 - 0.08,
    -0.018,
    w - 0.008,
    top - 0.242,
    d - 0.039,
    0xc8c2bb,
  );
  for (let i = 0; i < bays; i++) {
    box(
      ((i - (bays - 1) / 2) * w) / bays,
      (top + 0.082) / 2,
      face - 0.019,
      w / bays - 0.004,
      top - 0.087,
      0.021,
      enamel,
      "matte",
      0.002,
    );
  }
  for (const s of sides)
    box(
      s * (half - 0.008),
      top / 2 + 0.041,
      -0.015,
      0.016,
      top - 0.082,
      d - 0.03,
      enamel,
    );
  if (!back) {
    box(0, h - thickness / 2, 0, w, thickness, d, oak, "timber", 0.003);
    return;
  }
  const sink = site.objects["kitchen.sink"],
    unit = site.objects[name];
  const x = unit[1] - sink[1],
    z = unit[3] - sink[3],
    a = sink[4] / 2 - 0.026,
    b = sink[6] / 2 - 0.026;
  for (const s of sides) {
    const end = x + s * a;
    box(
      (s * half + end) / 2,
      h - thickness / 2,
      0,
      half - s * end,
      thickness,
      d,
      oak,
      "timber",
      0.001,
    );
    box(
      x,
      h - thickness / 2,
      (s * face + z + s * b) / 2,
      2 * a,
      thickness,
      face - s * z - b,
      oak,
      "timber",
      0.001,
    );
    box(x + s * a, h - 0.072, z, 0.005, 0.144, 2 * b, 0x928f87, "steel");
    box(x, h - 0.072, z + s * b, 2 * a, 0.144, 0.005, 0x928f87, "steel");
  }
  box(x, h - 0.145, z, 2 * a, 0.006, 2 * b, 0x6d6c67, "steel");
  rod([x, h - 0.142, z], [x, h - 0.137, z], 0.039, black, "metal", 16);
  rod([x, h - 0.137, z], [x, h - 0.136, z], 0.031, 0x898580, "steel", 16);
}

function sink({ name, w, h, d, box, rod, tube }) {
  if (name === "kitchen.sink") {
    for (const s of sides) {
      box(s * (w / 2 - 0.013), h / 2, 0, 0.026, h, d, silver, "steel", 0.004);
      box(
        0,
        h / 2,
        s * (d / 2 - 0.013),
        w - 0.052,
        h,
        0.026,
        silver,
        "steel",
        0.004,
      );
    }
  } else {
    const z = -d / 2 + 0.03;
    rod([0, 0, z], [0, 0.018, z], 0.028, silver, "steel", 16);
    rod([0, 0.018, z], [0, 0.14, z], 0.019, silver, "steel", 16);
    tube(
      [
        [0, 0.14, z],
        [0, h - 0.085, z],
        [0, h - 0.028, z + 0.021],
        [0, h - 0.014, 0.013],
        [0, h - 0.028, d / 2 - 0.04],
        [0, h - 0.088, d / 2 - 0.019],
      ],
      0.012,
      silver,
      "steel",
      10,
    );
    rod(
      [0, h - 0.085, d / 2 - 0.019],
      [0, h - 0.101, d / 2 - 0.019],
      0.015,
      0xbab7b6,
      "steel",
      12,
    );
    rod([0.012, 0.071, z], [0.036, 0.071, z], 0.014, silver, "steel", 10);
    rod([0.033, 0.071, z], [0.038, 0.153, z - 0.018], 0.004, silver, "steel");
  }
}

function pantry({ name, w, h, d, box, rod }) {
  if (name === "dining.hutch") {
    for (const x of sides)
      for (const z of sides)
        box(
          x * (w / 2 - 0.039),
          h * 0.49,
          z * (d / 2 - 0.038),
          0.051,
          h * 0.98,
          0.051,
          enamel,
        );
    box(0, h - 0.016, 0, w, 0.032, d, walnut, "timber", 0.004);
    box(0, h - 0.092, 0, w - 0.134, 0.113, d - 0.031, enamel, "matte", 0.002);
    rod(
      [0, h - 0.092, d / 2 - 0.018],
      [0, h - 0.092, d / 2],
      0.014,
      silver,
      "steel",
      12,
    );
    for (const val of [0.12, 0.47])
      box(0, val * h, 0, w - 0.044, 0.036, d - 0.033, enamel, "matte", 0.002);
    box(
      0,
      0.12 * h + 0.118,
      0,
      w * 0.59,
      0.2,
      d * 0.71,
      0xaf7748,
      "cane",
      0.009,
    );
    for (const val of [0.501, 0.524, 0.547])
      box(0.069, val * h, 0, 0.34, 0.02, 0.23, 0xb4b1a8, "ceramic", 0.008);
  } else if (name === "dining.microwave") {
    box(0, h / 2, -0.012, w, h, d - 0.024, enamel, "matte", 0.009);
    box(
      -w * 0.105,
      h / 2,
      d / 2 - 0.014,
      w * 0.77,
      h * 0.96,
      0.024,
      0xf8f5ee,
      "plastic",
      0.004,
    );
    box(
      -w * 0.105,
      h / 2,
      d / 2 - 0.002,
      w * 0.634,
      h * 0.67,
      0.004,
      0x75716f,
      "screen",
    );
    box(
      0.393 * w,
      h * 0.783,
      d / 2 - 0.012,
      0.084,
      0.039,
      0.012,
      iron,
      "screen",
    );
    for (let i = 0; i < 3; i++)
      for (let j = 0; j < 4; j++)
        box(
          (0.351 + i * 0.042) * w,
          (0.57 - j * 0.094) * h,
          d / 2 - 0.009,
          0.016,
          0.016,
          0.008,
          0xcbc6be,
          "plastic",
        );
    box(
      0.391 * w,
      h * 0.121,
      d / 2 - 0.011,
      0.085,
      0.046,
      0.012,
      0xdedcd7,
      "plastic",
    );
  } else if (name === "kitchen.tall") {
    box(0, h / 2, -0.018, w, h, d - 0.036, 0x474747, "metal", 0.004);
    for (let i = 0; i < 3; i++) {
      const y = ((i + 0.5) * h) / 3;
      box(
        0,
        y,
        d / 2 - 0.027,
        w - 0.008,
        h / 3 - 0.008,
        0.016,
        0x94959b,
        "steel",
        0.002,
      );
      box(
        -w * 0.31,
        y,
        d / 2 - 0.01,
        0.024,
        h * 0.076,
        0.02,
        iron,
        "metal",
        0.002,
      );
      for (let j = 0; j < 4; j++)
        box(
          0.074,
          y - 0.127 - j * 0.01,
          d / 2 - 0.019,
          0.089,
          0.005,
          0.002,
          0x56575a,
          "metal",
        );
    }
  } else {
    box(0, h / 2 - 0.035, -0.011, w, h - 0.07, d - 0.022, 0xc0bdb6);
    for (const [y, t] of [
      [0.15, 0.225],
      [0.791, 0.35],
    ])
      box(
        0,
        y * h,
        d / 2 - 0.012,
        w - 0.006,
        h * t,
        0.024,
        enamel,
        "matte",
        0.003,
      );
    box(0, h - 0.035, 0, w, 0.07, d, enamel, "matte", 0.003);
  }
}

function office({ name, w, h, d, box, rod, tube }) {
  if (name === "office.desk") {
    box(0, h - 0.018, 0, w, 0.036, d, 0xf9f8f6, "matte", 0.003);
    // Splayed wooden trestles support the white slab in photo 04.
    for (const s of sides) {
      const x = s * w * 0.373;
      for (const q of sides) {
        for (const p of sides) {
          box(
            x + 0.113 * p,
            0.006,
            q * (d / 2 - 0.056),
            0.041,
            0.012,
            0.041,
            iron,
            "plastic",
          );
          rod(
            [x + 0.113 * p, 0.014, q * (d / 2 - 0.056)],
            [x + p * 0.031, h - 0.06, q * 0.094],
            0.026,
            walnut,
            "timber",
            8,
          );
        }
        box(x, h - 0.056, q * 0.095, 0.33, 0.04, 0.05, oak, "timber");
      }
      box(x, 0.223, 0, 0.041, 0.041, d * 0.68, walnut, "timber");
    }
    return;
  }
  const unit = w / 3,
    pitch = (h - 0.1) / 4;
  const plank = (i) => 0.1 + i * pitch;
  for (const s of sides) {
    for (let j = 0; j <= 3; j++) {
      const x = (unit - 0.007) * (j - 1.5);
      box(x, h / 2, (d / 2 - 0.011) * s, 0.021, h, 0.021, iron, "metal");
      for (let n = 0; n < 5; n++)
        box(x, plank(n) - 0.011, 0, 0.021, 0.022, d - 0.028, iron, "metal");
    }
  }
  for (let n = 0; n < 5; n++) {
    const y = plank(n) - 0.011;
    box(0, y, 0, w - 0.02, 0.018, d - 0.03, 0x55473e, "timber");
    for (const s of sides)
      box(0, y, s * (d / 2 - 0.012), w, 0.022, 0.019, iron, "metal");
  }
  // Baskets, lanterns, office binders and stacks of books are visible
  // through the open bays from both the dining table and the entry.
  for (const [x, y] of [
    [0, plank(2)],
    [-unit, plank(1)],
    [unit, plank(1)],
  ]) {
    box(x, y + 0.113, 0, 0.433, 0.226, 0.283, 0xb47c42, "cane", 0.008);
    box(x, y + 0.226, 0, 0.443, 0.015, 0.295, 0x905a2e, "cane", 0.003);
    box(x, y + 0.234, 0, 0.397, 0.003, 0.252, 0x52311a);
    for (let i = -4; i <= 4; i++)
      box(x + i * 0.046, y + 0.114, 0, 0.005, 0.212, 0.286, 0xb38248, "cane");
  }
  for (const s of sides) {
    const x = s * unit,
      y = plank(2);
    rod([x, y, 0], [x, y + 0.019, 0], 0.09, iron, "metal", 12);
    rod([x, y + 0.019, 0], [x, y + 0.175, 0], 0.084, 0xb0c5c2, "glass", 8);
    rod([x, y + 0.02, 0], [x, y + 0.136, 0], 0.045, 0xf0e5ca, "matte", 12);
    rod([x, y + 0.175, 0], [x, y + 0.22, 0], 0.098, iron, "metal", 12, 0.034);
    tube(
      [
        [x - 0.029, y + 0.22, 0],
        [x - 0.031, y + 0.267, 0],
        [x, y + 0.281, 0],
        [x + 0.031, y + 0.267, 0],
        [x + 0.029, y + 0.22, 0],
      ],
      0.004,
      iron,
      "metal",
    );
    for (let i = 0; i < 3; i++) {
      const t = plank(3) + i * 0.033;
      const off = x + i * 0.014;
      box(
        off,
        t + 0.016,
        0,
        0.26,
        0.032,
        0.214,
        [0x494849, 0x302f2a, 0x715545][i],
        "matte",
      );
      box(off, t + 0.016, 0, 0.25, 0.023, 0.215, 0xded4bd, "matte");
    }
  }
  rod(
    [0, plank(3), 0],
    [0, plank(3) + 0.118, 0],
    0.063,
    0x355365,
    "ceramic",
    14,
    0.082,
  );
  rod(
    [0, plank(3) + 0.118, 0],
    [0, plank(3) + 0.129, 0],
    0.087,
    0x284859,
    "ceramic",
    14,
  );
  for (let j = 0; j < 5; j++) {
    const x = (j - 2) * 0.07;
    box(
      x,
      plank(1) + 0.154,
      0,
      0.065,
      0.308,
      0.253,
      j === 3 ? 0x4e4941 : 0x24282c,
    );
    box(x, plank(1) + 0.226, 0.127, 0.037, 0.052, 0.003, 0xe3ded0);
  }
}

function consoleShelves({ name, w, h, d, box, rod }) {
  if (name === "living.tv") {
    box(0, h / 2, -0.001, w, h, d - 0.002, black, "plastic", 0.007);
    box(
      0,
      h / 2 + 0.003,
      d / 2 - 0.0015,
      w - 0.022,
      h - 0.03,
      0.003,
      0x1c1f21,
      "screen",
      0.001,
    );
    box(0, 0.005, d / 2 - 0.001, 0.063, 0.004, 0.002, 0x777775, "steel");
    return;
  }
  if (name === "living.media") {
    for (const s of sides)
      for (const q of sides)
        box(
          s * (w / 2 - 0.032),
          h * 0.49,
          q * (d / 2 - 0.03),
          0.024,
          h * 0.98,
          0.024,
          iron,
          "metal",
        );
    for (const y of [0.078, h - 0.018])
      box(0, y, 0, w, 0.036, d, 0xa78262, "timber", 0.003);
    for (const s of sides) {
      box(
        s * w * 0.247,
        0.249,
        0,
        w * 0.43,
        0.304,
        d * 0.85,
        0x898587,
        "linen",
        0.01,
      );
      box(
        s * w * 0.247,
        0.339,
        d * 0.427,
        0.092,
        0.027,
        0.008,
        0x484644,
        "leather",
        0.003,
      );
    }
    return;
  }
  // The white console has four open bays, charcoal drawer inserts
  // above and two fabric storage bins below (photo 10).
  const t = 0.021,
    pitch = (w - t) / 4;
  for (let i = 0; i <= 4; i++)
    box((i - 2) * pitch, h / 2, 0, t, h, d, enamel, "matte", 0.002);
  for (const y of [t / 2, h / 2, h - t / 2])
    box(0, y, 0, w - 2 * t, t, d - 0.001, enamel, "matte", 0.002);
  box(0, h / 2, -d * 0.46, w - t, h - t, 0.019, 0xdbd5ce);
  for (const s of sides) {
    const x = (s * pitch) / 2;
    box(
      x,
      t + h * 0.2155,
      d * 0.21,
      pitch - 0.035,
      h * 0.431,
      d * 0.53,
      0xdbd6d0,
      "linen",
      0.006,
    );
    for (const row of [0.625, 0.872]) {
      const y = h * row;
      box(
        x,
        y,
        d * 0.25,
        pitch - 0.024,
        h * 0.221,
        d * 0.46,
        0x39383a,
        "matte",
        0.003,
      );
      rod([x, y, d * 0.48], [x, y, d * 0.5], 0.012, silver, "steel", 12);
    }
    // The two end bays have small ceramic ornaments.
    const px = x * 3,
      y = s < 0 ? h / 2 + t / 2 : t;
    rod(
      [px, y, d * 0.265],
      [px, y + 0.141, d * 0.265],
      0.073,
      s < 0 ? 0xf0e9db : 0x394b3f,
      "ceramic",
      16,
      0.083,
    );
    rod(
      [px, y + 0.141, d * 0.265],
      [px, y + 0.173, d * 0.265],
      0.083,
      s < 0 ? 0xf0e9db : 0x394b3f,
      "ceramic",
      16,
      0.054,
    );
  }
}

function chest({ w, h, d, box, tube }) {
  const face = d / 2;
  for (const s of sides) {
    for (const q of sides)
      box(
        s * (w / 2 - 0.011),
        h / 2,
        q * (face - 0.012),
        0.022,
        h,
        0.022,
        iron,
        "metal",
      );
    box(s * (w / 2 - 0.012), 0.015, 0, 0.022, 0.03, d, iron, "metal");
  }
  box(0, h - 0.013, 0, w, 0.026, d, 0x705340, "timber");
  box(0, h * 0.507, -0.022, w - 0.014, h * 0.912, d - 0.044, 0x39302c);
  const palette = [0xa38466, 0x553730, 0xe8e1d7, 0xf9f5e8];
  for (const [i, color] of palette.entries()) {
    const y = h * (0.168 + i * 0.229),
      cells = i === 3 ? 2 : 1;
    for (let j = 0; j < cells; j++) {
      const width = (w - 0.048) / cells;
      const x = (j - (cells - 1) / 2) * width;
      box(
        x,
        y,
        face - 0.035,
        width - 0.003,
        h * 0.223,
        0.026,
        color,
        i < 2 ? "timber" : "matte",
        0.003,
      );
      tube(
        [
          [x - 0.085, y, face - 0.024],
          [x - 0.072, y, face - 0.013],
          [x + 0.072, y, face - 0.013],
          [x + 0.085, y, face - 0.024],
        ],
        0.005,
        0xaf9067,
        "metal",
      );
    }
  }
}

function espresso({ w, h, d, box, rod }) {
  const front = d * 0.5;
  box(
    0,
    h * 0.484,
    -d * 0.146,
    w,
    h * 0.95,
    d * 0.688,
    0x262827,
    "plastic",
    0.019,
  );
  box(0, h * 0.04, 0, w, h * 0.08, d, black, "plastic", 0.01);
  box(0, h * 0.75, d * 0.255, w, h * 0.5, d * 0.484, 0xadaba4, "steel", 0.012);
  box(0, h * 0.794, d * 0.489, w * 0.946, h * 0.3, 0.006, 0x323435, "screen");
  for (const s of sides) {
    const x = s * w * 0.36;
    rod(
      [x, 0.78 * h, d * 0.482],
      [x, 0.78 * h, front],
      0.021,
      silver,
      "metal",
      16,
    );
    rod(
      [x * 0.33, h * 0.4, 0.122],
      [x * 0.33, h * 0.5, 0.122],
      0.014,
      0x777775,
      "steel",
      12,
    );
    rod(
      [x * 0.33, h * 0.081, 0.128],
      [x * 0.33, h * 0.236, 0.128],
      0.036,
      enamel,
      "ceramic",
      16,
      0.045,
    );
    rod(
      [x * 0.33, h * 0.236, 0.128],
      [x * 0.33, h * 0.241, 0.128],
      0.039,
      0x5a4a3c,
      "ceramic",
      16,
    );
  }
  for (let i = -5; i <= 5; i++)
    box(i * 0.031, 0.082 * h, 0.136, 0.013, 0.002, 0.092, silver, "steel");
}

// Pale, illustrated spread on the shelf above the sink in photo 08.
// The small motifs are made from geometry. There is no photo projection.
function book({ w, h, d, box, mesh }) {
  const edge = d / 2 - 0.005;
  box(0, h / 2, -0.004, w, h, d - 0.008, 0x91705f, "leather", 0.004);
  for (const side of sides) {
    box(
      w * side * 0.247,
      h / 2,
      edge - 0.003,
      w * 0.477,
      h - 0.01,
      0.006,
      0xf6eee5,
      "matte",
      0.002,
    );
    const x = side * w * 0.267;
    const motif = new T.CircleGeometry(0.5, 20);
    motif
      .scale(0.066, 0.128, 1)
      .rotateZ(-side * 0.29)
      .translate(x, h * 0.525, edge + 0.001);
    mesh(motif, side === 1 ? 0xbc7059 : 0x3c4141);
    for (let j = 0; j < 3; j++)
      box(
        x,
        h * (0.15 - 0.032 * j),
        edge + 0.001,
        0.111 - 0.016 * j,
        0.003,
        0.002,
        0xb59476,
      );
  }
}
function breakfast({ name, w, h, d, rod, tube, mesh }) {
  if (name === "kitchen.kettle") {
    const r = d * 0.34;
    const profile = [
      [0, 0],
      [1, 0],
      [1, 0.065],
      [0.973, 0.067],
      [1, 0.106],
      [0.987, 0.26],
      [0.916, 0.62],
      [0.865, 0.75],
      [0.834, 0.817],
      [0, 0.817],
    ];
    const body = new T.LatheGeometry(
      profile.map(([x, y]) => new T.Vector2(x * r, y * h)),
      24,
    );
    mesh(body.scale(1, 1, d / (2 * r)), silver, "steel");
    rod(
      [0, h * 0.814, 0],
      [0, h * 0.887, 0],
      r * 0.841,
      black,
      "plastic",
      24,
      r * 0.69,
    );
    rod([0, h * 0.887, 0], [0, h, 0], r * 0.29, iron, "plastic", 14);
    tube(
      [
        [0, h * 0.72, 0],
        [w * 0.27, h * 0.62, 0],
        [w * 0.416, h * 0.582, 0],
        [w * 0.416, h * 0.32, 0],
        [w * 0.26, h * 0.247, 0],
      ],
      0.011,
      iron,
      "plastic",
    );
    rod(
      [-r * 0.68, h * 0.49, 0],
      [-w * 0.43, h * 0.75, 0],
      0.021,
      silver,
      "steel",
      16,
      0.012,
    );
  } else {
    const r = Math.min(w, d) / 2;
    rod([0, 0, 0], [0, h * 0.39, 0], r, iron, "plastic", 24, r * 0.62);
    rod(
      [0, h * 0.39, 0],
      [0, h * 0.91, 0],
      r * 0.54,
      0xc1c1b9,
      "glass",
      20,
      r * 0.77,
    );
    rod([0, h * 0.904, 0], [0, h * 0.962, 0], r * 0.79, black, "plastic", 24);
    rod([0, h * 0.962, 0], [0, h, 0], r * 0.245, iron, "plastic", 14);
    rod(
      [0, h * 0.2, r * 0.769],
      [0, h * 0.2, r * 0.99],
      0.027,
      silver,
      "steel",
      14,
    );
    tube(
      [
        [r * 0.68, h * 0.81, 0],
        [r * 0.865, h * 0.786, 0],
        [r * 0.865, h * 0.556, 0],
        [r * 0.55, h * 0.507, 0],
      ],
      0.008,
      0x919395,
      "steel",
    );
  }
}

function jar({ name, w, h, rod, box }) {
  const r = w / 2;
  if (name === "kitchen.utensils") {
    rod([0, 0, 0], [0, h * 0.56, 0], r * 0.88, enamel, "ceramic", 16, r);
    rod([0, h * 0.56, 0], [0, h * 0.569, 0], r * 0.87, 0x91867a, "matte", 16);
    for (let j = 0; j < 5; j++) {
      const x = Math.cos(j * 2.55) * r * 0.73,
        z = Math.sin(j * 2.55) * r * 0.73;
      const y = h * (0.816 + j * 0.021);
      rod([x * 0.54, h * 0.49, z * 0.54], [x, y, z], 0.004, walnut, "timber");
      box(x, y, z, 0.023, 0.047, 0.007, j % 2 ? iron : walnut, "matte", 0.003);
    }
  } else {
    rod([0, 0, 0], [0, 0.86 * h, 0], r * 0.954, 0xbe9a6d, "ceramic", 20);
    rod([0, 0.86 * h, 0], [0, h, 0], r, walnut, "timber", 20);
    rod([0, 0.81 * h, 0], [0, 0.835 * h, 0], r * 0.97, 0x695339, "metal", 20);
  }
}

export function joinery(ctx) {
  switch (ctx.name) {
    case "kitchen.island":
    case "kitchen.island.end":
    case "kitchen.island.left":
    case "kitchen.top":
    case "kitchen.drawers":
    case "kitchen.drawerfront":
      island(ctx);
      break;
    case "kitchen.hob":
      hob(ctx);
      break;
    case "kitchen.fridge":
    case "kitchen.fridge.upper":
    case "kitchen.fridge.lower":
      fridge(ctx);
      break;
    case "kitchen.ovenface":
      oven(ctx);
      break;
    case "kitchen.counter":
    case "kitchen.return":
      counter(ctx);
      break;
    case "kitchen.sink":
    case "kitchen.tap":
      sink(ctx);
      break;
    case "dining.hutch":
    case "dining.microwave":
    case "kitchen.tall":
    case "kitchen.oven":
      pantry(ctx);
      break;
    case "office.shelves":
    case "office.desk":
      office(ctx);
      break;
    case "living.media":
    case "entry.console":
    case "living.tv":
      consoleShelves(ctx);
      break;
    case "entry.chest":
      chest(ctx);
      break;
    case "kitchen.jar1":
    case "kitchen.jar2":
    case "kitchen.jar3":
    case "kitchen.jar4":
    case "kitchen.utensils":
      jar(ctx);
      break;
    case "kitchen.book":
      book(ctx);
      break;
    case "dining.switch":
      ctx.box(
        0,
        ctx.h / 2,
        -0.004,
        ctx.w,
        ctx.h,
        ctx.d - 0.008,
        0xf9f6ef,
        "plastic",
        0.005,
      );
      ctx.box(
        0,
        ctx.h / 2,
        ctx.d / 2 - 0.006,
        ctx.w * 0.54,
        ctx.h * 0.67,
        0.012,
        enamel,
        "plastic",
        0.003,
      );
      break;
    case "kitchen.kettle":
    case "kitchen.mixer":
    case "kitchen.sidemixer":
      breakfast(ctx);
      break;
    case "kitchen.espresso":
      espresso(ctx);
      break;
    case "dining.plants":
    case "kitchen.shelf":
    case "kitchen.siderack":
      ctx.box(
        0,
        ctx.h * 0.5,
        0,
        ctx.w,
        ctx.h,
        ctx.d,
        ctx.name === "dining.plants" ? enamel : oak,
        "timber",
        0.003,
      );
      break;
    default:
      return false;
  }
  return true;
}
