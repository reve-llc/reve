// Concealed faces use the same metre dimensions and finish as the visible side.
export function details(ctx) {
  const { name, w, h, d, box, color, rod, reference } = ctx;
  const black = 0x292b2c,
    silver = 0x9ca2a2;
  const p = reference?.geometry;
  if (name === "suite.brush") {
    const y = p?.cup ?? 0.134,
      r = w / 2;
    rod([0, 0, 0], [0, y, 0], r, color, "plastic", 32, r * 0.9);
    rod([0, y, 0], [0, y + 0.001, 0], r * 0.81, black, "matte", 32);
    rod([0, y, 0], [0, h, 0], 0.009, silver, "plastic", 16, 0.011);
    const rim = p?.rim ?? 0.005;
    rod([0, y - rim, 0], [0, y, 0], r * 0.91, color, "plastic", 32);
  } else if (name.startsWith("kitchen.jar")) {
    const r = w / 2,
      lid = p?.lid ?? 0.012,
      seal = p?.seal ?? 0.003;
    rod([0, 0, 0], [0, h - lid, 0], r * 0.96, 0xbfe7ee, "glass", 40);
    rod([0, 0.005, 0], [0, h * 0.69, 0], r * 0.903, color, "matte", 32);
    rod(
      [0, h - lid - seal, 0],
      [0, h - lid, 0],
      r * 0.956,
      0xd4c5a6,
      "plastic",
      32,
    );
    rod([0, h - lid, 0], [0, h, 0], r, 0xdbaf75, "timber", 40);
  } else if (name === "suite.soap" || name === "bathC.soap") {
    const top = h * (p?.shoulder ?? 0.68),
      collar = h * (p?.collar ?? 0.095);
    const r = Math.min(w, d) * 0.46;
    rod([0, 0, 0], [0, 0.006, 0], r * 0.92, color, "paint", 32, r);
    rod([0, 0.006, 0], [0, top, 0], r, color, "paint", 32);
    rod([0, top, 0], [0, top + 0.014, 0], r, color, "paint", 32, 0.014);
    rod(
      [0, top + 0.014, 0],
      [0, top + 0.014 + collar, 0],
      0.014,
      silver,
      "steel",
      24,
    );
    rod(
      [0, top + 0.014 + collar, 0],
      [0, h - 0.005, 0],
      0.005,
      silver,
      "steel",
      16,
    );
    rod([0, h - 0.005, 0], [0, h, 0], 0.013, silver, "steel", 24);
    ctx.tube(
      [
        [0, h - 0.005, 0],
        [r * 0.77, h - 0.01, 0],
        [r, h - 0.019, 0],
      ],
      0.003,
      silver,
      "steel",
    );
  } else if (name === "generator") {
    const base = p?.plinth ?? 0.058,
      lid = p?.lid ?? 0.074;
    box(0, base / 2, 0, w, base, d, black, "plastic", 0.014);
    box(
      0,
      (base + h - lid) / 2,
      0,
      w - 0.022,
      h - base - lid,
      d - 0.018,
      color,
      "paint",
      0.038,
    );
    box(0, h - lid, 0, w - 0.015, 0.009, d - 0.008, black, "plastic", 0.004);
    box(0, h - lid / 2 + 0.003, 0, w, lid - 0.006, d, color, "paint", 0.024);
    // The lower edge of the removable panel nests in a folded lip.
    const front = d / 2 - 0.008;
    box(
      0,
      (base + h - lid) / 2,
      front,
      w - 0.12,
      h - base - lid - 0.11,
      0.009,
      black,
      "metal",
      0.004,
    );
    box(
      0,
      (base + h - lid) / 2,
      front + 0.004,
      w - 0.126,
      h - base - lid - 0.116,
      0.009,
      color,
      "paint",
      0.004,
    );
    box(0, h - lid + 0.001, front, 0.38, 0.019, 0.025, black, "plastic", 0.005);
    for (const s of [-1, 1]) {
      const x = s * (w / 2 - 0.011);
      for (const t of [-1, 1]) {
        rod(
          [x, h - lid - 0.06, 0.27 * t],
          [x + s * 0.008, h - lid - 0.06, 0.27 * t],
          0.017,
          black,
          "plastic",
          16,
        );
        rod(
          [x + s * 0.008, h - lid - 0.06, 0.27 * t],
          [x + s * 0.01, h - lid - 0.06, 0.27 * t],
          0.008,
          silver,
          "steel",
          12,
        );
        box(
          0.37 * t,
          base / 2,
          s * (d / 2 - 0.002),
          0.075,
          0.029,
          0.006,
          silver,
          "metal",
          0.003,
        );
        const rows = p?.slots ?? 8;
        for (let j = 0; j < rows; j++) {
          const y = base + 0.11 + j * 0.056;
          box(x, y, 0.148 * t, 0.006, 0.017, 0.272, black, "metal", 0.002);
          box(
            x + s * 0.006,
            y + 0.01,
            0.148 * t,
            0.017,
            0.009,
            0.276,
            color,
            "paint",
            0.004,
          );
        }
      }
    }
  } else if (name === "inverter") {
    box(
      0,
      h * 0.52,
      -0.023,
      w - 0.014,
      h * 0.96,
      d - 0.052,
      color,
      "paint",
      0.017,
    );
    box(
      0,
      h * 0.676,
      d / 2 - 0.023,
      w,
      h * 0.638,
      0.044,
      color,
      "paint",
      0.012,
    );
    box(0, h * 0.351, d / 2 - 0.03, w - 0.02, 0.005, 0.02, black, "plastic");
    box(
      0,
      h * 0.67,
      d / 2 - 0.001,
      0.222,
      0.124,
      0.011,
      black,
      "plastic",
      0.005,
    );
    box(0, h * 0.68, d / 2 + 0.005, 0.13, 0.059, 0.003, 0x659497, "screen");
    for (let j = -2; j <= 2; j++) {
      rod(
        [j * 0.022, h * 0.604, d / 2],
        [j * 0.022, h * 0.604, d / 2 + 0.007],
        0.006,
        silver,
        "metal",
      );
      rod(
        [j * 0.091, 0, 0],
        [j * 0.091, 0.032, 0],
        0.016,
        black,
        "plastic",
        10,
      );
    }
    for (const s of [-1, 1])
      for (let j = 0; j < 14; j++)
        box(
          s * (w / 2 - 0.005),
          0.13 + j * 0.032,
          -0.031,
          0.009,
          0.008,
          0.153,
          black,
          "metal",
        );
  } else if (name === "porch.camera") {
    const r = w * 0.46;
    rod([0, h, 0], [0, h - 0.022, 0], w / 2, color, "metal", 32);
    rod([0, h - 0.022, 0], [0, h * 0.49, 0], r, color, "plastic", 32);
    ctx.ball(0, h * 0.37, 0, 2 * r, h * 0.74, 2 * r, black, "screen");
    rod([0, 0.051, 0.033], [0, 0.047, r], 0.024, silver, "metal", 24);
    rod([0, 0.047, r], [0, 0.047, r + 0.004], 0.018, 0x0e141a, "screen", 24);
  } else if (/^gate\d+$/.test(name)) {
    box(0, h / 2, 0, w, h, d - 0.008, color, "metal", 0.003);
    for (const s of [-1, 1])
      for (const x of [-w / 2 + 0.04, 0, w / 2 - 0.04])
        rod(
          [x, h / 2, s * (d / 2 - 0.005)],
          [x, h / 2, (s * d) / 2],
          0.006,
          silver,
          "steel",
          6,
        );
  } else if (/^post\d+$/.test(name)) {
    box(
      0,
      h / 2 - 0.008,
      0,
      w - 0.01,
      h - 0.016,
      d - 0.01,
      color,
      "metal",
      0.004,
    );
    box(0, h - 0.008, 0, w, 0.016, d, black, "plastic", 0.003);
    box(0, 0.009, 0, w, 0.018, d, color, "metal", 0.003);
  } else return false;
  return true;
}
