// Provisional third bathroom, disconnected until its doorway is observed.
// Local +Z points towards the frosted window, +X towards the double basin.
export function windowBath({
  box,
  cyl,
  turn,
  tag,
  tube,
  plant,
  ceilingArea,
  grainFloor,
}) {
  const part = (id, f) => tag("window-bath." + id, f);
  part("floor", () =>
    box("ash", 0, -0.035, 0, 2.4, 0.07, 3.38, 0, 0.86, [], grainFloor),
  );
  part("walls", () => {
    for (const s of [-1, 1]) {
      box("porch", s * 1.229, 1.54, 0, 0.058, 3.08, 3.4);
      box("chalk", s * 1.187, 0.067, 0, 0.026, 0.134, 3.4);
    }
    box("porch", 0, 1.54, -1.73, 2.47, 3.08, 0.08);
    for (let i = 0; i < 3; i++)
      for (let j = 0; j < 3; j++)
        box(
          "calacatta",
          -0.8 + i * 0.8,
          0.51 + j * 1.02,
          1.695,
          0.799,
          1.019,
          0.05,
          0.001,
        );
    ceilingArea(2.4, 3.38, 3.04);
  });
  part("window", () => {
    box("dayglass", 0.14, 1.68, 1.62, 0.71, 1.44, 0.03);
    for (const s of [-1, 1]) {
      box("windowFrame", 0.14 + 0.375 * s, 1.68, 1.587, 0.052, 1.52, 0.084);
      box("windowFrame", 0.14, 1.68 + 0.732 * s, 1.587, 0.714, 0.055, 0.085);
    }
    box("windowFrame", 0.14, 0.933, 1.57, 0.802, 0.044, 0.173);
    box("rollerWeave", 0.14, 2.405, 1.55, 0.812, 0.122, 0.077, 0.01, 1.61);
  });
  part("toilet.cistern", () => {
    box("chalk", -0.992, 0.695, 0.886, 0.41, 1.39, 1.565, 0.005);
    box("windowFrame", -0.982, 1.41, 0.886, 0.46, 0.045, 1.61, 0.005);
    box("barStock", -0.777, 1.062, 0.889, 0.019, 0.153, 0.234, 0.005);
    for (const s of [-1, 1])
      cyl(
        "chrome",
        -0.759,
        1.065,
        0.889 + s * 0.05,
        0.043,
        0.012,
        1,
        [1, 0, 0],
      );
    for (let j = 0; j < 3; j++)
      box(
        "maple",
        -0.781,
        0.524 + 0.262 * j,
        1.429,
        0.032,
        0.19,
        0.351,
        0.002,
        0.53,
      );
    plant(-1.026, 1.438, 0.88, 0.57);
  });
  part("toilet.bowl", () => {
    box("glaze", -0.53, 0.283, 0.887, 0.59, 0.33, 0.436, 0.15, 1, [], null, 5);
    box(
      "chalk",
      -0.526,
      0.463,
      0.887,
      0.599,
      0.046,
      0.44,
      0.022,
      1,
      [],
      null,
      4,
    );
  });
  part("vanity", () => {
    box("lacquer", 0.935, 0.526, 0.124, 0.52, 0.478, 1.866, 0.007);
    box("maple", 0.898, 0.792, 0.124, 0.595, 0.044, 1.903, 0.005);
    for (const z of [-0.36, 0.604]) {
      turn(
        "glaze",
        0.853,
        0.815,
        z,
        [
          [0, 0],
          [0.15, 0.012],
          [0.205, 0.067],
          [0.213, 0.131],
          [0.205, 0.139],
          [0.181, 0.078],
          [0.12, 0.032],
          [0, 0.022],
        ],
        1,
        64,
      );
      tube(
        "windowFrame",
        [
          [1.11, 0.811, z],
          [1.11, 1.14, z],
          [0.926, 1.14, z],
          [0.926, 1.072, z],
        ],
        0.012,
      );
    }
  });
  part("mirror", () =>
    box("nickel", 1.19, 1.605, 0.124, 0.016, 1.14, 1.837, 0.006),
  );
  part("screen", () => {
    box("mist", 0.342, 1.265, -0.93, 1.705, 2.53, 0.009);
    box("chrome", 0.342, 0.011, -0.93, 1.705, 0.022, 0.02);
  });
}
