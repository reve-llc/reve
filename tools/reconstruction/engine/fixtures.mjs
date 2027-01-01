// Surveyed proportions are in metres. The detached entrance and the hall
// share one leaf design. Both photographs show the pull at image left.
export function fixtures({ box, cyl, line, frame, mat, tag }) {
  const { PI } = Math;
  mat(
    "graphitePaint",
    "414551",
    0.43,
    0.08,
    0.12,
    "diffuseColor.rgb*=.985+.015*sin(1745.*world.y);",
  );
  mat("powderCoat", "272833", 0.49, 0.24, 0.12);
  mat("barStock", "babec2", 0.25, 0.7, 0.56);
  mat("windowFrame", "f1eee4", 0.53, 0.13, 0.24);
  mat("tintedPane", "737e80", 0.2, 0.15, 0.32);
  mat(
    "rollerWeave",
    "dbbf9f",
    0.89,
    0,
    0,
    "diffuseColor.rgb*=.95+.05*sin(world.y*1580.);",
    ["rough_linen", 0.13, 2.2],
  );
  mat(
    "maple",
    "f3bd78",
    0.43,
    0,
    0.13,
    "diffuseColor.rgb=mix(diffuseColor.rgb,vec3(.77,.419,.165),.61);",
    ["fine_grained_wood", 0.25, 2.56],
  );
  mat("drawCanvas", "c7b69e", 0.82, 0, 0, "", ["rough_linen", 0.29, 1.5]);
  function leaf(key, at, yaw, side) {
    const width = 1.62,
      height = 2.29;
    frame(at, yaw, () => {
      tag(key + ".slab", () =>
        box("graphitePaint", 0, height / 2, 0, width, height, 0.067, 0.005),
      );
      tag(key + ".panels", () => {
        for (let row = 0; row < 5; row++) {
          const y = 0.27 + row * 0.437;
          // Alternating wide and narrow fields have a black shadow groove.
          for (let sign of [-1, 1]) {
            const w = sign === (row % 2 ? -side : side) ? 0.396 : 0.886;
            const x = sign * (0.69 - w / 2);
            box("powderCoat", x, y, 0.035, w, 0.315, 0.008, 0.004, 0.46);
            box(
              "graphitePaint",
              x,
              y,
              0.041,
              w - 0.035,
              0.28,
              0.008,
              0.003,
              sign === side && row % 2 === 0 ? 0.55 : 1,
            );
          }
        }
      });
      tag(key + ".pull", () => {
        for (const h of [0.776, 1.563])
          cyl("barStock", -0.51 * side, h, 0.096, 0.022, 0.113, 1, [0, 0, 1]);
        cyl("barStock", -0.51 * side, 1.17, 0.151, 0.019, 1.02);
      });
      tag(key + ".lock", () => {
        cyl(
          "barStock",
          -0.719 * side,
          1.107,
          0.044,
          0.028,
          0.034,
          1,
          [0, 0, 1],
        );
      });
    });
  }
  function front() {
    leaf("entrance.door", [-1.744, 0, 0.767], PI / 2, 1);
    frame([-1.744, 0, 0.767], PI / 2, () => {
      tag("entrance.door.frame", () => {
        for (const s of [-1, 1])
          box("powderCoat", s * 0.837, 1.177, 0, 0.055, 2.354, 0.143);
        box("powderCoat", 0, 2.324, 0, 1.621, 0.059, 0.143);
      });
      tag("entrance.mat", () =>
        box("doormat", 0, 0.012, 0.445, 1.054, 0.021, 0.612, 0.004),
      );
    });
    for (const [i, z] of [-2.57, -4.075].entries()) {
      frame([0.69, 1.59, z], PI / 2, () => {
        const name = "entrance.windows." + (i ? "far" : "near");
        tag(name + ".pane", () =>
          box("tintedPane", 0, 0, 0.012, 1.02, 1.174, 0.035),
        );
        tag(name + ".frame", () => {
          for (let side of [-1, 1]) {
            box(
              "windowFrame",
              side * 0.524,
              0,
              0.048,
              0.046,
              1.247,
              0.085,
              0.003,
            );
            box(
              "windowFrame",
              0,
              side * 0.604,
              0.048,
              1.049,
              0.041,
              0.085,
              0.003,
            );
          }
          box("windowFrame", 0, 0, 0.043, 0.037, 1.17, 0.056);
        });
        tag(name + ".grille", () => {
          for (let k = -7; k <= 7; k++)
            box("windowFrame", k * 0.069, 0, 0.102, 0.012, 1.181, 0.014, 0.003);
          for (let side of [-1, 1])
            for (let j of [0, 0.5]) {
              const x = side * j;
              line(
                "windowFrame",
                [x, -0.58, 0.106],
                [side * (0.5 - j), 0.58, 0.106],
                0.006,
              );
            }
        });
      });
    }
  }
  function hall() {
    const yaw = -0.275;
    leaf(
      "living-room.door",
      [-0.079 + 0.81 * Math.cos(yaw), 0.215, 0.446 - 0.81 * Math.sin(yaw)],
      yaw,
      1,
    );
  }
  function bedroom() {
    // Two adjacent zebra blinds. The sill is above the floor and the
    // air conditioner sits above the head rail, as seen in photo 13.
    tag("bedroom.window.sill", () => {
      box("chalk", 6.177, 0.495, -9.24, 0.138, 0.775, 2.888, 0, 1.87);
      box("windowFrame", 6.214, 0.9, -9.24, 0.184, 0.056, 2.89);
      box("windowFrame", 6.232, 2.522, -9.24, 0.12, 0.079, 2.89, 0.005);
    });
    for (let s of [-1, 1])
      tag("bedroom.window.jamb", () => {
        box(
          "chalk",
          6.179,
          1.72,
          -9.24 + s * 1.271,
          0.132,
          1.61,
          0.401,
          0.001,
          1.62,
        );
        box("windowFrame", 6.248, 1.726, -9.24 + s * 1.071, 0.061, 1.65, 0.037);
      });
    for (let s of [-1, 1])
      tag("bedroom.blinds." + (s < 0 ? "left" : "right"), () => {
        const z = -9.24 + s * 0.535;
        box("dayglass", 6.214, 1.69, z, 0.015, 1.54, 1.063, 0.001, 0.49);
        for (let j = 0; j < 9; j++)
          box(
            "rollerWeave",
            6.249,
            0.998 + j * 0.18,
            z,
            0.013,
            0.099,
            1.063,
            0.002,
          );
        box("windowFrame", 6.248, 0.947, z, 0.023, 0.023, 1.063);
      });
    for (const [i, x] of [6.756, 9.472].entries()) {
      const key = "bedroom.nightstands." + (i ? "right" : "left");
      frame([x, 0.115, -11.002], 0, () => {
        tag(key + ".frame", () => {
          for (let a of [-1, 1])
            for (let b of [-1, 1]) {
              box(
                "powderCoat",
                a * 0.266,
                0.247,
                b * 0.219,
                0.02,
                0.493,
                0.021,
                0.003,
              );
              box(
                "powderCoat",
                0,
                b < 0 ? 0.026 : 0.475,
                a * 0.219,
                0.531,
                0.018,
                0.021,
              );
            }
          box("maple", 0, 0.506, 0, 0.567, 0.042, 0.493, 0.006);
        });
        tag(key + ".drawer", () => {
          box("drawCanvas", 0, 0.207, 0.005, 0.5, 0.349, 0.425, 0.017);
          box("powderCoat", 0, 0.34, 0.219, 0.117, 0.016, 0.008, 0.004);
        });
      });
    }
  }
  return { front, hall, bedroom };
}
