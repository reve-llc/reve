// Local metres. Each continuous turned profile uses [radius, height] pairs.
import * as T from "three";

const tau = 2 * Math.PI;
const enamel = 0xf6f4ee;
const ebony = 0x353331;

function turn({ mesh }, points, color, finish, segments = 24) {
  const section = points.map(([x, y]) => new T.Vector2(x, y));
  mesh(new T.LatheGeometry(section, segments), color, finish);
}

function fan(ctx) {
  const { name, w, h, d, mesh, rod } = ctx;
  const { geometry, surface } = ctx.reference ?? {};
  const radius = Math.min(w, d) / 2;
  const hub = 0.23 * h;
  // The low opal globe, vent band and spun motor cover are visible in 04.
  turn(
    ctx,
    [
      [0, 0],
      [0.043, 0.009],
      [0.064, 0.025],
      [0.076, 0.045],
      [0.081, 0.07],
      [0.08, 0.096],
      [0, 0.099],
    ],
    0xfffdf6,
    "ceramic",
  );
  turn(
    ctx,
    [
      [0, 0.094],
      [0.084, 0.094],
      [0.086, 0.098],
      [0.086, 0.104],
      [0.076, 0.109],
      [0.076, 0.117],
      [0.095, 0.121],
      [0.109, 0.139],
      [0.117, 0.155],
      [0.117, 0.195],
      [0.108, 0.211],
      [0.091, 0.22],
      [0.091, hub + 0.031],
      [0.069, hub + 0.055],
      [0.024, hub + 0.067],
      [0, hub + 0.067],
    ],
    enamel,
    "plastic",
  );
  turn(
    ctx,
    [
      [0.1174, 0.17],
      [0.1174, 0.177],
    ],
    0xaaa9a5,
    "metal",
  );
  turn(
    ctx,
    [
      [0.0915, 0.225],
      [0.0915, 0.225 + (geometry?.revealHeight ?? 0.005)],
    ],
    0x545452,
    surface?.reveal ?? "metal",
  );
  rod([0, hub + 0.067, 0], [0, h - 0.044, 0], 0.012, enamel, "metal", 12);
  // Retaining cup around the spherical canopy joint, seen from below.
  const collar = geometry?.canopyCollarRadius ?? 0.032;
  turn(
    ctx,
    [
      [0.012, h - 0.122],
      [0.018, h - 0.122],
      [0.021, h - 0.119],
      [0.021, h - 0.113],
      [collar, h - 0.108],
      [collar, h - 0.102],
      [0.022, h - 0.102],
    ],
    enamel,
    "metal",
  );
  turn(
    ctx,
    [
      [0.012, h - 0.102],
      [0.025, h - 0.102],
      [0.025, h - 0.092],
      [0.05, h - 0.067],
      [0.076, h - 0.025],
      [0.08, h - 0.01],
      [0.08, h],
      [0, h],
    ],
    enamel,
    "plastic",
  );
  const outline = new T.Shape();
  outline.moveTo(0.08, -0.024);
  outline.lineTo(0.19, -0.048);
  outline.lineTo(radius - 0.05, -0.067);
  outline.quadraticCurveTo(radius - 0.012, -0.066, radius - 0.009, -0.035);
  outline.lineTo(radius - 0.009, 0.044);
  outline.quadraticCurveTo(radius - 0.011, 0.065, radius - 0.035, 0.066);
  outline.lineTo(0.19, 0.044);
  outline.lineTo(0.08, 0.023);
  outline.closePath();
  // Three individually pitched paddles. Offset the resting angle per room.
  for (let i = 0; i < 3; i++) {
    const azimuth =
      (tau * i) / 3 + (Number(name.split(".")[1]) || 0) * 0.81 + 0.23;
    const blade = new T.ExtrudeGeometry(outline, {
      depth: 0.008,
      curveSegments: 4,
      bevelSize: 0.002,
      bevelThickness: 0.002,
      bevelSegments: 1,
    });
    blade
      .rotateX(Math.PI / 2 + ((geometry?.pitchDegrees ?? 8) * tau) / 360)
      .rotateY(azimuth)
      .translate(0, hub, 0);
    mesh(blade, enamel, surface?.blade ?? "plastic");
    for (const r of [0.117, 0.148]) {
      const x = r * Math.cos(azimuth),
        z = -r * Math.sin(azimuth);
      rod([x, hub - 0.012, z], [x, hub, z], 0.005, 0xd6d3cc, "steel", 6);
    }
  }
}

function orbitFan({ w, h, d, rod, mesh, reference }) {
  const { geometry, surface } = reference ?? {};
  const radius = Math.min(w, d) * 0.47;
  const tilt = geometry?.tilt ?? 0.38;
  const hub = 0.142;
  const spokes = geometry?.spokes ?? 52;
  const guard = surface?.guard ?? "metal";
  // The motor and cage share a tilted axle. The ceiling plate stays level.
  function local(shape, tint, finish) {
    mesh(shape.rotateX(tilt).translate(0, hub, 0), tint, finish);
  }
  rod([0, h - 0.055, 0], [0, h, 0], 0.057, enamel, "plastic", 24);
  rod([0, hub + 0.08, 0.037], [0, h - 0.04, 0], 0.024, enamel, "metal", 16);
  local(
    new T.CylinderGeometry(0.058, 0.069, 0.142, 24).translate(0, 0.11, 0),
    enamel,
    "plastic",
  );
  local(new T.CylinderGeometry(0.035, 0.045, 0.126, 24), ebony, "plastic");
  const blades = geometry?.blades ?? 3;
  const reach = (geometry?.span ?? 0.405) / 2;
  for (let i = 0; i < blades; i++) {
    const paddle = new T.SphereGeometry(1, 18, 8)
      .scale(reach * 0.476, 0.004, 0.056)
      .rotateX(0.35)
      .translate(reach * 0.52, 0, 0)
      .rotateY((i * tau) / blades);
    local(paddle, 0x757878, surface?.paddle ?? "plastic");
  }
  for (const sign of [-1, 1]) {
    const profile = [
      [0.041, 0.061],
      [radius * 0.72, 0.048],
      [radius * 0.94, 0.035],
      [radius, 0.004],
    ];
    const curve = new T.CatmullRomCurve3(
      profile.map(([r, y]) => new T.Vector3(r, y * sign, 0)),
    );
    const wire = new T.TubeGeometry(curve, 7, 0.00125, 4);
    for (let i = 0; i < spokes; i++)
      local(wire.clone().rotateY((i * tau) / spokes), 0x77736c, guard);
    for (const [r, y] of profile)
      local(
        new T.TorusGeometry(r, r === radius ? 0.004 : 0.0018, 5, 64)
          .rotateX(tau / 4)
          .translate(0, y * sign, 0),
        0x726c66,
        guard,
      );
  }
}

function lamp(ctx) {
  const { name, w, h, d, rod } = ctx;
  const { geometry, surface } = ctx.reference ?? {};
  const r = Math.min(w, d) * 0.5;
  const standing = h > 1;
  const brass = name === "office.lamp" || name === "entry.lamp";
  const body = brass ? 0xab8454 : ebony;
  const stand = r * (standing ? 0.76 : 0.57);
  const stem = standing ? 0.011 : 0.0075;
  if (name === "office.lamp") {
    // Low brass dome behind the sofa in 07.
    const base = geometry?.baseRadius ?? 0.079;
    const rise = geometry?.baseHeight ?? 0.15;
    const collar = geometry?.collarRadius ?? 0.03;
    turn(
      ctx,
      [
        [0, 0],
        [base - 0.002, 0],
        [base, 0.002],
        [base, rise - 0.002],
        [base - 0.002, rise],
        [0, rise],
      ],
      0x343131,
      surface?.base ?? "marble",
      36,
    );
    turn(
      ctx,
      [
        [collar, rise],
        [collar, rise + 0.003],
        [stem + 0.001, rise + 0.006],
        [stem, rise + 0.012],
      ],
      body,
      surface?.collar ?? "metal",
    );
    rod([0, rise, 0], [0, h, 0], stem, body, "metal", 12);
    turn(
      ctx,
      [
        [r, h - 0.116],
        [r, h - 0.105],
        [r * 0.86, h - 0.068],
        [r * 0.51, h - 0.037],
        [0.032, h - 0.028],
        [0.028, h - 0.009],
        [0.011, h - 0.008],
      ],
      0xca9c58,
      "metal",
    );
    turn(
      ctx,
      [
        [0, h - 0.148],
        [0.032, h - 0.132],
        [0.04, h - 0.116],
        [0.04, h - 0.092],
        [0, h - 0.09],
      ],
      0xffecc4,
      "ceramic",
      16,
    );
    return;
  }
  if (standing) {
    turn(
      ctx,
      [
        [0, 0],
        [stand - 0.005, 0],
        [stand, 0.006],
        [stand, 0.015],
        [stand - 0.002, 0.02],
        [stand - 0.009, 0.025],
        [stand * 0.78, 0.028],
        [stand * 0.76, 0.031],
        [stand * 0.76, 0.035],
        [stand * 0.63, 0.044],
        [stand * 0.44, 0.048],
        [0.023, 0.067],
        [0.02, 0.074],
        [stem, 0.079],
      ],
      body,
      "metal",
      36,
    );
  } else {
    const lip = geometry?.footLip ?? 0.003;
    turn(
      ctx,
      [
        [0, 0],
        [stand - lip, 0],
        [stand - lip, 0.009],
        [0, 0.009],
      ],
      ebony,
      surface?.foot ?? "plastic",
    );
    turn(
      ctx,
      [
        [stand - lip, 0.009],
        [stand, 0.01],
        [stand, 0.014],
        [stand - 0.002, 0.015],
        [stem, 0.015],
      ],
      body,
      "metal",
      36,
    );
  }
  const shadeBottom = h - Math.min(0.26, h * 0.38, r * 1.46);
  const shadeTop = r * (standing ? 0.66 : 0.86);
  const socket = geometry?.socketRadius ?? 0.019;
  rod(
    [0, standing ? 0.078 : 0.015, 0],
    [0, shadeBottom + 0.024, 0],
    stem,
    body,
    "metal",
    12,
  );
  turn(
    ctx,
    [
      [stem, shadeBottom - 0.026],
      [0.014, shadeBottom - 0.021],
      [0.014, shadeBottom - 0.009],
      [socket, shadeBottom],
      [socket, shadeBottom + 0.034],
      [0, shadeBottom + 0.034],
    ],
    body,
    surface?.socket ?? "metal",
    16,
  );
  turn(
    ctx,
    [
      [0.012, shadeBottom + 0.034],
      [0.024, shadeBottom + 0.046],
      [0.03, shadeBottom + 0.061],
      [0.028, shadeBottom + 0.077],
      [0.02, shadeBottom + 0.087],
      [0, shadeBottom + 0.092],
    ],
    0xffebc4,
    "ceramic",
    16,
  );
  // Open linen shade, with a rolled binding at each end and three wire spokes.
  const fabric =
    name === "bedroom.lampR"
      ? 0xffedc0
      : name === "entry.chestlamp"
        ? 0xb1a496
        : 0xfff7e7;
  if (standing) {
    // Accordion pleats terminate inside smooth bias binding. Flat normals
    // retain the fold lines even with the camera below the shade.
    const folds = geometry?.pleats ?? 96;
    const cloth = new T.PlaneGeometry(1, 1, 2 * folds, 1);
    for (let i = 0; i <= 2 * folds; i++) {
      const angle = (tau * i) / (2 * folds);
      const inset = i % 2 ? 0.0036 : 0.0005;
      for (const [index, radius, y] of [
        [i, shadeTop, h - 0.002],
        [i + 2 * folds + 1, r, shadeBottom + 0.002],
      ])
        cloth.attributes.position.setXYZ(
          index,
          (radius - inset) * Math.cos(angle),
          y,
          (radius - inset) * Math.sin(angle),
        );
    }
    const pleated = cloth.toNonIndexed();
    pleated.computeVertexNormals();
    ctx.mesh(pleated, fabric, surface?.shade ?? "linen");
    const x = geometry?.chainOffset ?? 0.038;
    const end = shadeBottom - (geometry?.chainLength ?? 0.159);
    const metal = surface?.chain ?? "metal";
    rod(
      [socket, shadeBottom + 0.025, 0],
      [x, shadeBottom + 0.025, 0],
      0.002,
      body,
      metal,
    );
    rod([x, shadeBottom + 0.025, 0], [x, end, 0], 0.0009, body, metal);
    ctx.ball(x, end, 0, 0.011, 0.014, 0.011, body, metal);
  } else {
    const button = geometry?.switchRadius ?? 0.0046;
    const y = shadeBottom - 0.04;
    rod([0, y, 0], [0, y, stem + 0.002], button + 0.001, body, "metal", 12);
    rod([0, y, stem], [0, y, stem + 0.005], button, ebony, "plastic", 12);
    turn(
      ctx,
      [
        [r - 0.002, shadeBottom],
        [shadeTop - 0.002, h],
      ],
      fabric,
      "linen",
      32,
    );
  }
  for (const [rad, y] of [
    [r, shadeBottom],
    [shadeTop, h - 0.005],
  ])
    turn(
      ctx,
      [
        [rad - 0.004, y],
        [rad, y],
        [rad, y + 0.005],
        [rad - 0.004, y + 0.005],
      ],
      0xe1d4bb,
      "linen",
      32,
    );
  for (let i = 0; i < 3; i++) {
    const a = (tau * i) / 3;
    rod(
      [0, shadeBottom + 0.009, 0],
      [
        (r - 0.002) * Math.cos(a),
        shadeBottom + 0.002,
        (r - 0.002) * Math.sin(a),
      ],
      0.0016,
      body,
      "metal",
      5,
    );
  }
}

// Windows and glass have distinct survey keys. Keep their heights and
// parked panel edges in agreement, including from the terrace side.
function opening({ name, kind, w, h, d, box, mesh, rod }) {
  const station = Number(name.slice(name.indexOf(".") + 1));
  const slider = station === 2.52 || station === 6.42;
  const bedroom = station === -9.475;
  const narrow = station === -0.115;
  const sill = slider || narrow ? 0.019 : station === -10.42 ? 1.04 : 0.79;
  const top = h - (slider || narrow ? 0.27 : 0.51);
  const side = 0.044;
  const low = sill + side,
    high = top - side;
  const clear = w - 2 * side;
  const ctr = (low + high) / 2;
  const leaves = slider ? 2 : clear > 1.04 ? 2 : 1;
  const span = slider ? w * 0.18 : clear / leaves;
  const offset = slider ? (clear - span) / 2 : span / 2;
  const rail = 0.029;
  const frame = 0xf4f1e9;
  if (kind === "window") {
    if (sill > 0.1) {
      box(
        0,
        (sill - 0.028) / 2,
        0,
        w,
        sill - 0.028,
        d,
        station === -10.42 ? 0xeee7df : enamel,
      );
      box(0, sill - 0.014, 0, w, 0.028, d, 0xe4dfd4, "stone");
    }
    box(
      0,
      (h + top) / 2,
      0,
      w,
      h - top,
      d,
      station === -10.42 ? 0xeee7df : enamel,
    );
    box(0, sill + side / 2, 0, w, side, d, frame, "plastic");
    box(0, top - side / 2, 0, w, side, d, frame, "plastic");
    for (const sign of [-1, 1]) {
      box(
        (sign * (w - side)) / 2,
        ctr,
        0,
        side,
        high - low,
        d,
        frame,
        "plastic",
      );
      box(0, low + 0.002, sign * 0.018, clear, 0.004, 0.006, 0x888984, "steel");
    }
    if (slider || narrow) box(0, sill / 2, 0, w, sill, d, 0xbabbb7, "metal");
    if (bedroom) {
      // Alternating light-filtering and opaque bands in photo 13.
      const diffusion = new T.PlaneGeometry(clear - 0.015, high - low);
      diffusion.translate(0, ctr, 0.025);
      mesh(diffusion, 0xfff9ed, "sheer");
      box(0, high - 0.031, 0.031, clear, 0.062, 0.027, frame, "plastic");
      const n = 8,
        spacing = (high - low - 0.061) / n;
      for (let i = 0; i < n; i++)
        box(
          0,
          low + (i + 0.5) * spacing,
          0.034,
          clear - 0.015,
          spacing * 0.56,
          0.003,
          0xe6d3b3,
          "linen",
        );
      box(
        0,
        low + 0.012,
        0.033,
        clear - 0.015,
        0.024,
        0.012,
        0xc3ac8a,
        "plastic",
      );
    }
  }
  for (let i = 0; i < leaves; i++) {
    const sign = i === 0 ? -1 : 1;
    const x = leaves === 1 ? 0 : sign * offset;
    if (kind === "glass") {
      const pane = new T.PlaneGeometry(span - 2 * rail, high - low - 2 * rail);
      pane.translate(x, ctr, 0);
      mesh(pane, 0xb7d9dd, station === -10.42 ? "frost" : "glass");
      continue;
    }
    for (const edge of [-1, 1]) {
      const stile = x + (edge * (span - rail)) / 2;
      box(stile, ctr, 0, rail, high - low, 0.044, frame, "plastic");
      box(
        stile - (edge * rail) / 2,
        ctr,
        0,
        0.004,
        high - low - 0.01,
        0.028,
        0x6c7572,
        "matte",
      );
      box(
        x,
        ctr + (edge * (high - low - rail)) / 2,
        0,
        span - 2 * rail,
        rail,
        0.044,
        frame,
        "plastic",
      );
    }
    if (slider) {
      const handle = x - (sign * (span - rail)) / 2;
      rod(
        [handle, 0.94, 0.039],
        [handle, 1.13, 0.039],
        0.005,
        0x8a8b8b,
        "steel",
      );
      for (const y of [0.94, 1.13])
        box(handle, y, 0.03, 0.012, 0.012, 0.019, 0x8a8b8b, "steel");
    }
  }
}

function curtain({ name, w, h, d, mesh, rod, reference }) {
  const towel = name === "p11.towel";
  const folds = towel
    ? 3
    : Math.max(4, Math.round(w / (reference?.geometry.pitch ?? 0.081)));
  const across = folds * 9,
    down = towel ? 7 : 15;
  const top = h - (towel ? 0.01 : 0.026);
  const positions = [],
    colors = [],
    faces = [];
  // The fabric gathers at its hooks and flares at the hem. Taper the
  // vertical drift towards the rail to keep the eyelets aligned.
  const seed = name.charCodeAt(name.length - 1);
  for (let j = 0; j <= down; j++) {
    const v =
      j === 0
        ? 0
        : j === down
          ? 1
          : (towel ? 0.021 : (reference?.geometry.heading ?? 0.055) / h) +
            ((j - 1) / (down - 2)) * 0.947;
    const hem = j === 0 || j === down ? 0.86 : 1;
    for (let i = 0; i <= across; i++) {
      const u = i / across;
      const phase =
        u * folds * tau +
        0.3 * Math.sin(u * 10 + seed) +
        v * 0.71 * Math.sin(u * 8 + seed + v * 2);
      const wave = Math.cos(phase);
      const x =
        (u - 0.5) * w * (0.86 + 0.1 * v) + 0.004 * Math.sin(v * 6 + seed) * v;
      const y =
        top * (1 - v) +
        Math.pow(v, 8) * (towel ? 0.004 : 0.012) * (1 + 0.6 * wave);
      const z =
        d *
        (0.35 * wave +
          0.07 * Math.sin(2 * phase) +
          0.055 * Math.sin(v * 6 + seed) * v);
      positions.push(x, y, z);
      const shade = 0.94 + 0.04 * wave + 0.016 * Math.sin(phase * 2);
      colors.push(hem * shade, hem * shade, hem * shade);
      if (i && j) {
        const b = j * (across + 1) + i,
          a = b - across - 1;
        faces.push(a - 1, b - 1, a, a, b - 1, b);
      }
    }
  }
  const cloth = new T.BufferGeometry();
  cloth.setIndex(faces);
  cloth.setAttribute("position", new T.Float32BufferAttribute(positions, 3));
  cloth.setAttribute("color", new T.Float32BufferAttribute(colors, 3));
  cloth.computeVertexNormals();
  mesh(cloth, towel ? 0xf2efe8 : 0xfffeff, towel ? "linen" : "sheer");
  if (towel) {
    rod([-w / 2, h - 0.01, 0], [w / 2, h - 0.01, 0], 0.009, 0xbcb8b4, "steel");
  } else {
    rod(
      [-w / 2, h - 0.012, 0],
      [w / 2, h - 0.012, 0],
      0.011,
      0xdedbd4,
      "metal",
      12,
    );
    for (let i = 0; i < folds; i++) {
      const x = ((i + 0.5) / folds - 0.5) * w * 0.86;
      rod(
        [x, h - 0.012, 0],
        [x, top - 0.012, -d * 0.29],
        0.004,
        0xb6b4ab,
        "steel",
        6,
      );
    }
  }
}

function rug({ name, w, h, d, box, mesh }) {
  const jute = name === "porch.mat" || name === "entry.mat";
  const pile =
    {
      "living.rug": 0xe4d7be,
      "entry.mat": 0xefbc88,
      "porch.mat": 0xb89063,
      "p11.mat": 0xa07957,
    }[name] ?? 0xe0ccac;
  const finish = jute ? "cane" : "linen";
  const edging = new T.Color(pile).multiplyScalar(0.75);
  box(0, h * 0.33, 0, w, h * 0.66, d, edging, finish);
  // Woven top and a narrow contrast binding. Avoid a flat decal floating
  // over the floor where the mat meets the dining or bath side of a room.
  const nx = Math.ceil(w * 26),
    nz = Math.ceil(d * 26);
  const weave = new T.PlaneGeometry(w - 0.014, d - 0.014, nx, nz).rotateX(
    -Math.PI / 2,
  );
  const positions = weave.attributes.position;
  const colors = [];
  for (let i = 0; i < positions.count; i++) {
    const u = i % (nx + 1),
      v = Math.floor(i / (nx + 1));
    const rib =
      Math.sin(u * 17.98 + v * 8.45) * 0.06 + Math.sin(u * 1.16) * 0.025;
    positions.setY(i, h * (0.91 + rib));
    colors.push(0.91 + rib, 0.91 + rib, 0.91 + rib);
  }
  weave.setAttribute("color", new T.Float32BufferAttribute(colors, 3));
  weave.computeVertexNormals();
  mesh(weave, pile, finish);
  for (const sign of [-1, 1]) {
    box(
      (sign * (w - 0.007)) / 2,
      h * 0.81,
      0,
      0.007,
      h * 0.34,
      d,
      edging,
      finish,
    );
    box(
      0,
      h * 0.81,
      (sign * (d - 0.007)) / 2,
      w - 0.014,
      h * 0.34,
      0.007,
      edging,
      finish,
    );
  }
}

function airConditioner({ name, w, h, d, box, mesh, site, reference }) {
  const ivory = 0xf4f3eb;
  const { geometry, surface } = reference ?? {};
  function intake(y) {
    // Two filter banks stop short of the electronics behind the right cap.
    const width = w * (geometry?.intakeFraction ?? 0.76);
    const rows = geometry?.intakeRows ?? 7;
    const columns = geometry?.intakeColumns ?? 8;
    const x = -w * 0.049,
      z = -0.048 * d;
    const depth = d * 0.71;
    const grill = surface?.grille ?? "plastic";
    box(
      x,
      y + 0.001,
      z,
      width,
      0.002,
      depth,
      0x646766,
      surface?.intake ?? "matte",
    );
    for (let i = 0; i <= rows; i++)
      box(
        x,
        y + 0.004,
        z + depth * (i / rows - 0.5),
        width,
        0.004,
        0.006,
        ivory,
        grill,
      );
    for (let i = 0; i <= columns; i++)
      box(
        x + width * (i / columns - 0.5),
        y + 0.004,
        z,
        i === columns / 2 ? 0.018 : 0.008,
        0.005,
        depth,
        ivory,
        grill,
      );
  }
  // The tour unit and the camera-13 housing share a wall and overlap.
  // Retain one unit, using the overlapping survey to detail its upper intake.
  if (name === "p13.ac" && site.objects["ac.1"]) {
    const unit = site.objects["ac.1"];
    const upper = unit[2] + unit[5] - site.objects[name][2];
    const y = Math.min(h - 0.018, Math.max(0, upper));
    intake(y);
    return;
  }
  if (name === "p13.vent") {
    box(0, h * 0.5, -d * 0.27, w, h, d * 0.44, 0x999b97, "matte");
    for (let i = 1; i <= 4; i++)
      box(0, (h * i) / 5, 0, w, h * 0.11, d * 0.86, ivory, "plastic");
    return;
  }
  // Rounded two-piece housing separated by a dark reveal and louvre slot.
  if (name !== "ac.1" || !site.objects["p13.ac"]) intake(h);
  box(0, h * 0.5, -d * 0.19, w, h, d * 0.62, ivory, "plastic", 0.024);
  box(
    0,
    h * 0.51,
    d * 0.255,
    w * 0.982,
    h * 0.965,
    d * 0.36,
    0xb9b9b4,
    "matte",
    0.022,
  );
  box(
    0,
    h * 0.617,
    d * 0.303,
    w * 0.99,
    h * 0.762,
    d * 0.386,
    ivory,
    "plastic",
    0.021,
  );
  box(
    0,
    h * 0.109,
    d * 0.32,
    w * 0.958,
    h * 0.199,
    d * 0.26,
    ivory,
    "plastic",
    0.014,
  );
  box(
    0,
    h * 0.141,
    d * 0.45,
    w * 0.882,
    h * 0.115,
    d * 0.045,
    0x646966,
    "matte",
  );
  const flap = new T.BoxGeometry(0.879 * w, 0.006, 0.125 * d);
  flap.rotateX(0.37).translate(0, h * 0.136, d * 0.436);
  mesh(flap, ivory, "plastic");
  for (const x of [-0.438 * w, 0, 0.438 * w])
    box(
      x,
      h * 0.14,
      d * 0.454,
      geometry?.pivotWidth ?? 0.02,
      h * 0.095,
      d * 0.082,
      ivory,
      "plastic",
      0.002,
    );
  box(
    w * 0.385,
    h * 0.364,
    d * 0.498,
    w * 0.038,
    0.005,
    d * 0.004,
    0x8aa9a2,
    "metal",
  );
}

export function fixtures(ctx) {
  if (
    ctx.name.startsWith("ac.") ||
    ctx.name === "p13.ac" ||
    ctx.name === "p13.vent"
  ) {
    airConditioner(ctx);
    return true;
  }
  switch (ctx.kind) {
    case "cagefan":
      orbitFan(ctx);
      break;
    case "fan":
      fan(ctx);
      break;
    case "lamp":
      lamp(ctx);
      break;
    case "curtain":
      curtain(ctx);
      break;
    case "rug":
      rug(ctx);
      break;
    case "glass":
      if (!ctx.name.startsWith("pane.")) return false;
      opening(ctx);
      break;
    case "window":
      opening(ctx);
      break;
    default:
      return false;
  }
  return true;
}
