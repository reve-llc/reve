import * as T from "three";
// Subdivide receiving surfaces in metres so indirect lighting can vary across a
// single wall or board. Thin and hidden faces need far fewer samples.
export function architecture(ctx) {
  const { name, kind, w, h, d, layer, box, mesh, rod, color, site } = ctx;
  const [, cx, , cz] = site.objects[name];
  function surface(
    width,
    height,
    x,
    y,
    z,
    rx,
    ry,
    tint,
    material,
    step = 0.085,
  ) {
    const g = new T.PlaneGeometry(
      width,
      height,
      Math.ceil(width / step),
      Math.ceil(height / step),
    );
    g.rotateX(rx).rotateY(ry).translate(x, y, z);
    mesh(g, tint, material);
  }
  const wall = 0xf9f6ee;
  if (layer === "floor" || ["terrace.deck", "terrace.lawn"].includes(name)) {
    const grass = name === "ground" || name === "terrace.lawn";
    const wood = ["house", "east"].includes(name) || name.startsWith("tile.");
    const tint = grass
      ? 0x8cdc93
      : wood
        ? name === "tile.second"
          ? 0xb8a298
          : 0xfff9f6
        : name === "service"
          ? 0x878583
          : 0xbfc1c1;
    const finish = grass ? "grass" : wood ? "floor" : "tile";
    surface(
      w,
      d,
      0,
      h,
      0,
      -Math.PI / 2,
      0,
      tint,
      finish,
      grass ? 0.28 : wood ? 0.041 : 0.09,
    );
    for (const sign of [-1, 1]) {
      box(
        (sign * (w - 0.008)) / 2,
        h / 2 - 0.002,
        0,
        0.016,
        h - 0.004,
        d,
        tint,
        finish,
      );
      box(
        0,
        h / 2 - 0.002,
        (sign * (d - 0.008)) / 2,
        w,
        h - 0.004,
        0.016,
        tint,
        finish,
      );
    }
    return true;
  }
  if (layer === "roof") {
    surface(w, d, 0, h, 0, -Math.PI / 2, 0, 0xcac8c2, "slate", 0.17);
    surface(w, d, 0, 0, 0, Math.PI / 2, 0, 0xfffdfa, "ceiling");
    for (const s of [-1, 1]) {
      box((s * (w - 0.06)) / 2, h / 2, 0, 0.06, h, d, wall, "paint");
      box(0, h / 2, (s * (d - 0.06)) / 2, w, h, 0.06, 0xebe6de, "paint");
    }
    return true;
  }
  if (kind === "gable") {
    // A single triangle interpolates the shadowed corners across the whole attic.
    for (const sign of [-1, 1]) {
      const n = Math.ceil(w / 0.09),
        m = Math.ceil(h / 0.08);
      const g = new T.PlaneGeometry(w, h, n, m),
        pos = g.attributes.position;
      for (let i = 0; i < pos.count; i++) {
        const x = sign * pos.getX(i);
        pos.setXYZ(
          i,
          pos.getX(i),
          (pos.getY(i) + h / 2) * (0.5 - x / w),
          d / 2,
        );
      }
      if (sign < 0) g.rotateY(Math.PI);

      mesh(g, wall, "plaster");
    }
    return true;
  }
  if (name.endsWith(".cistern")) {
    box(
      0,
      (h - 0.024) / 2,
      0,
      w - 0.006,
      h - 0.024,
      d - 0.012,
      0xeeeae4,
      "marble",
      0.006,
    );
    box(0, h - 0.012, 0, w, 0.024, d, 0xfffdf8, "stone", 0.004);
    return true;
  }
  if (layer === "wall") {
    // Room-facing tile, limewash and base trim. The reverse face may belong
    // to a different room even on a single continuous run.
    const vertical = name.startsWith("wall.z.");
    const bathWindow = name === "wall.x.-0.3.13" || name === "wall.x.12.6";
    const inset = name === "wall.x.-0.3.13" ? -0.37 : 2.31;
    const bottom = name === "wall.x.-0.3.13" ? 1.34 : 0.9;
    const span = 0.81,
      top = 2.42;
    for (const sign of [-1, 1]) {
      const ry = sign > 0 ? 0 : Math.PI;
      const z = (sign * d) / 2;
      const material = (x0, x1, low, high) => {
        const a = vertical ? cx + sign * 0.1 : cx + (x0 + x1) / 2,
          b = vertical ? cz - (x0 + x1) / 2 : cz + sign * 0.1;
        const bath =
          (a > 10.25 && a < 13 && b > 8.08 && b < 12) ||
          (a > 13 && a < 15.5 && b > -3.5 && b < -0.3) ||
          name === "bathB.leftwall";
        const suite = a > 10.5 && a < 13 && b < -7 && b > -11.5;
        const sage =
          a < 10.52 &&
          a > 6 &&
          (Math.abs(b + 11.4) < 0.08 || (vertical && b < -3.5 && b > -7));
        const finish = bath ? "marble" : suite ? "bathTile" : "plaster";
        const tint = sage ? 0xafb8a6 : bath ? 0xebe5dc : wall;
        const len = x1 - x0,
          mid = (x1 + x0) / 2;
        if (len < 0.001) return;
        surface(len, high - low, mid, (high + low) / 2, z, 0, ry, tint, finish);
        if (low === 0 && !bath && !suite)
          box(
            mid,
            0.041,
            z + sign * 0.007,
            len,
            0.082,
            0.013,
            0xf1ede3,
            "paint",
          );
      };
      const splits = vertical
        ? [-11.5, -7, -3.5, -0.3, 8.08, 12].map((v) => cz - v)
        : [6, 10.25, 10.5, 13, 15.5].map((v) => v - cx);
      const points = [
        -w / 2,
        ...splits.filter((v) => v > -w / 2 && v < w / 2),
        w / 2,
      ].sort((a, b) => a - b);
      for (let i = 1; i < points.length; i++) {
        const l = points[i - 1],
          r = points[i];
        if (bathWindow && inset >= l && inset <= r) {
          material(l, inset - span / 2, 0, h);
          material(inset + span / 2, r, 0, h);
          material(inset - span / 2, inset + span / 2, 0, bottom);
          material(inset - span / 2, inset + span / 2, top, h);
        } else material(l, r, 0, h);
      }
      box((sign * (w - 0.002)) / 2, h / 2, 0, 0.004, h, d, wall, "plaster");
    }
    if (bathWindow) {
      for (const s of [-1, 1]) {
        box(
          inset + (s * span) / 2,
          (bottom + top) / 2,
          0,
          0.058,
          top - bottom,
          d + 0.01,
          wall,
          "paint",
        );
        box(
          inset,
          s < 0 ? bottom : top,
          0,
          span,
          0.06,
          d + 0.06,
          wall,
          "paint",
        );
      }
      box(
        inset,
        (bottom + top) / 2,
        0,
        span,
        top - bottom,
        0.004,
        0xfffcf4,
        "frost",
      );
      for (let y = top - 0.05; y > top - 0.29; y -= 0.036)
        box(inset, y, -0.095, span, 0.026, 0.05, 0xf7efe2, "paint");
    }
    if (name === "wall.z.13.2.33") {
      surface(
        1.3,
        h,
        7.165 - 8.86,
        h / 2,
        -d / 2 - 0.005,
        0,
        Math.PI,
        0xf8d5bf,
        "floor",
      );
    }
    if (name === "wall.x.-11.5.6") {
      surface(1.2, h, 2.88, h / 2, d / 2 + 0.004, 0, 0, 0xf5d9c8, "floor");
    }
    box(0, h - 0.004, 0, w, 0.008, d, wall, "paint");
    return true;
  }
  if (name.startsWith("pool.")) {
    if (name === "pool.water") {
      surface(w, d, 0, h, 0, -Math.PI / 2, 0, 0x13819e, "water");
    } else if (name.startsWith("pool.step")) {
      mesh(
        new T.CylinderGeometry(0.5, 0.5, 1, 72)
          .scale(w, h, d)
          .translate(0, h / 2, 0),
        0xc7c1ba,
        "tile",
      );
    } else box(0, h / 2, 0, w, h, d, 0xc9c5bf, "tile", 0.005);
    return true;
  }
  if (kind === "mirror") {
    box(0, h / 2, 0, w, h, d, 0x725743, "timber", 0.005);
    box(0, h / 2, d / 2, w - 0.026, h - 0.026, 0.002, 0x929590, "steel");
    return true;
  }
  if (site.prints[name]) {
    box(0, h / 2, 0, w, h, d, 0x24221d, "timber");
    mesh(
      new T.PlaneGeometry(w - 0.018, h - 0.018).translate(
        0,
        h / 2,
        d / 2 + 0.001,
      ),
      0xffffff,
      "art" + name,
    );
    return true;
  }
  if (name === "entrance") {
    box(0, h / 2, 0, w, h, d * 0.76, 0x171a21, "paint", 0.005);
    for (const face of [-1, 1]) {
      const tone = face === 1 ? 0x363944 : 0x555654;
      for (const end of [-1, 1]) {
        box(
          (end * (w - 0.08)) / 2,
          h / 2,
          face * d * 0.432,
          0.08,
          h,
          d * 0.136,
          tone,
          "paint",
          0.004,
        );
        box(
          0,
          end === 1 ? h - 0.055 : 0.055,
          face * d * 0.432,
          w - 0.16,
          0.11,
          d * 0.136,
          tone,
          "paint",
          0.004,
        );
      }
      const row = (h - 0.22) / 5;
      for (let i = 0; i < 5; i++) {
        const y = 0.11 + (i + 0.5) * row;
        const split = (i % 2 ? 1 : -1) * w * 0.21;
        for (const sign of [-1, 1]) {
          const end = (sign * (w - 0.16)) / 2;
          box(
            (end + split) / 2,
            y,
            face * d * 0.432,
            Math.abs(end - split) - 0.012,
            row - 0.014,
            d * 0.136,
            tone,
            "paint",
            0.004,
          );
        }
      }
    }
    return true;
  }
  if (name === "pull") {
    for (const dx of [0, -0.18]) {
      rod([dx, 0, 0], [dx, h, 0], w / 2, 0x313333, "metal");
      for (const y of [0.07, h - 0.07])
        rod([dx, y, 0], [-0.09, y, 0], 0.014, 0x303231, "metal");
    }
    return true;
  }
  if (
    name.startsWith("laundry.") &&
    ["panel", "kneebrace", "doublecounter"].includes(kind)
  ) {
    if (kind === "kneebrace") {
      rod(
        [0, 0, -d * 0.41],
        [0, h, 0.41 * d],
        Math.min(w * 0.48, 0.015),
        0xf9f6ef,
        "paint",
      );
    } else box(0, h / 2, 0, w, h, d, 0xf5f5ef, "paint", 0.004);
    return true;
  }
  if (kind === "beam") {
    const n = Math.ceil(w / 0.085);
    mesh(
      new T.BoxGeometry(w, h, d, n, 2, 2).translate(0, h / 2, 0),
      0xfefcf8,
      "paint",
    );
    return true;
  }
  if (kind === "glass" && name.endsWith(".screen")) {
    box(0, h / 2, 0, w, h, d, 0xc4e4dd, "glass");
    for (const s of [-1, 1])
      box(
        (s * (w - 0.006)) / 2,
        h / 2,
        0,
        0.006,
        h,
        d + 0.001,
        0x82aaa5,
        "steel",
      );
    return true;
  }
  return false;
}
