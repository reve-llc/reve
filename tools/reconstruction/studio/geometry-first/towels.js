import * as T from "three";

// Follow the pile over the rail in one strip, leaving the two loose ends
// at different heights. The front corner falls a little lower on one side.
export function hangingTowel(ctx) {
  const { w, h, d, color, name, mesh, tube, rod } = ctx;
  const hem = ctx.reference?.geometry.hemWidth ?? 0.009;
  const rack = name === "suite.whiteTowel" || name === "suite.yellowTowel";
  const radius = rack ? 0.021 : d * 0.38;
  // The measured rack towels sit slightly behind the ladder. Ease the
  // folded edge forward until the cloth meets the back of the rung.
  const offset = rack ? 0.007 : 0;
  const top = h - radius;
  if (!rack) {
    rod(
      [-w / 2, top, 0],
      [w / 2, top, 0],
      radius * 0.86,
      0xbcb9b4,
      "steel",
      16,
    );
    for (const s of [-1, 1])
      rod(
        [s * w * 0.47, top, 0],
        [s * w * 0.47, top, -d / 2],
        radius * 0.64,
        0xbcb9b4,
        "steel",
        12,
      );
  }
  const across = 32;
  const layers = [];
  for (const side of [-1, 1]) {
    const down = [0, 0.18, 0.39, 0.62, 0.8, 1 - hem / top, 1];
    if (side < 0) down.reverse();
    for (const t of down) {
      layers.push((u) => {
        const ripple = Math.sin(
          5 * Math.PI * u + 0.7 * t + 0.8 * Math.sin(8 * u),
        );
        const edge =
          0.002 + 0.004 * u + 0.002 * ripple + (side < 0 ? 0.065 * h : 0);
        const z =
          offset +
          side * radius +
          t * (d * 0.11 * ripple - side * 0.005 - offset);
        return [w * (u - 0.5) * (0.94 + 0.05 * t), top * (1 - t) + edge * t, z];
      });
    }
    if (side < 0) {
      for (let i = 1; i < 10; i++) {
        const a = (i * Math.PI) / 10;
        layers.push((u) => [
          w * (u - 0.5) * 0.94,
          top + radius * Math.sin(a),
          offset - radius * Math.cos(a),
        ]);
      }
    }
  }
  const g = new T.PlaneGeometry(1, 1, across, layers.length - 1);
  const p = g.attributes.position;
  const tint = [];
  const binding = new T.Color(color).multiplyScalar(0.89);
  for (const [j, row] of layers.entries()) {
    const seam = j === 1 || j === layers.length - 2;
    for (let i = 0; i <= across; i++) {
      p.setXYZ(j * (across + 1) + i, ...row(i / across));
      const value = seam ? 0.86 : 1;
      tint.push(value, value, value);
    }
    if (seam || j === 0 || j === layers.length - 1)
      tube(
        Array.from({ length: across + 1 }, (_, i) => row(i / across)),
        seam ? 0.00065 : 0.0017,
        binding,
        "linen",
        5,
      );
  }
  g.computeVertexNormals();
  g.setAttribute("color", new T.Float32BufferAttribute(tint, 3));
  mesh(g, color, "linen");
}
