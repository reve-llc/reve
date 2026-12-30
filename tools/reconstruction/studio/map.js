// East is +X, south is +Z. Offset the unconnected survey spaces for display only.
const inset = (x) => (x > 46 ? 4 : x > 35 ? 3 : x > 26 ? 2 : x > 17.9 ? 1 : 0);
const position = (x, z) =>
  [
    [x, z],
    [x - 3, -9 + z],
    [x - 9.4, -9 + z],
    [x - 23, 1 + z],
    [x - 32, 6.55 + z],
  ][inset(x)];
const rect = (x, z, w, d, attrs) =>
  `<rect x="${x}" y="${z}" width="${w}" height="${d}" ${attrs}/>`;
const line = ([x, z, u, v], color, width) =>
  `<path d="M${position(x, z)} L${position(u, v)}" fill="none" stroke="${color}" stroke-width="${width}"/>`;
function cone(c, walls, active) {
  const [x, , z] = c.position;
  const origin = position(x, z),
    near = [],
    far = [];
  const length = [8, 1.85, 1.45, 3.9, 3.15][inset(x)];
  for (let j = 0; j <= 80; j++) {
    const a = c.yaw + (j / 80 - 0.5) * c.horizontal;
    const dx = Math.sin(a),
      dz = -Math.cos(a);
    let reach = length;
    for (const [l, t, r, b] of walls) {
      const dist = l === r ? (l - x) / dx : (t - z) / dz;
      const k =
        l === r ? (z + dist * dz - t) / (b - t) : (x + dist * dx - l) / (r - l);
      if (k >= 0 && k <= 1 && dist > 0.001) reach = Math.min(reach, dist);
    }
    const at = (d) => [origin[0] + dx * d, origin[1] + dz * d];
    near.push(at(reach));
    far.push(at(length));
  }

  const arrow = [
    origin[0] + 1.04 * Math.sin(c.yaw),
    origin[1] - 1.04 * Math.cos(c.yaw),
  ];
  return `<g pointer-events="none"><polygon points="${[origin, ...far].join(" ")}" fill="#879491" opacity="${active ? 0.23 : 0.025}"/><polygon points="${[origin, ...near].join(" ")}" fill="#37b696" stroke="#147b68" stroke-width=".045" opacity="${active ? 0.47 : 0.065}"/><path d="M${origin} L${arrow}" stroke="${active ? "#ce6028" : "#285e59"}" stroke-width=".1" marker-end="url(#arrow)"/></g>`;
}
export function drawMap(
  svg,
  data,
  views,
  shot,
  selection,
  layers,
  pick,
  select,
) {
  const { plan, state } = data;
  const registry = views === data.before ? data.base : data.registry;
  let html =
    '<defs><pattern id="grid" width="1" height="1" patternUnits="userSpaceOnUse"><path d="M1 0H0V1" stroke="#d2d6c9" stroke-width=".025" fill="none"/></pattern><marker id="arrow" viewBox="0 0 6 6" refX="5" refY="3" markerWidth="3" markerHeight="3" orient="auto"><path d="M0 0L6 3L0 6Z" fill="#245e58"/></marker></defs>' +
    rect(-5, -12.6, 27.4, 22.4, 'fill="url(#grid)"');
  const labels = [];
  if (layers.Architecture) {
    for (const [name, x, z, w, d] of plan.rooms) {
      const [a, b] = position(x, z);
      const id =
        {
          Pool: "terrace.pool",
          "En suite": "suite-bath",
          Living: "living-room",
          "Bath B": "guest-bath",
          "Bath C?": "window-bath",
          Hall: "living-room.door",
        }[name] || name.toLowerCase();
      html += rect(
        a,
        b,
        w,
        d,
        `fill="${id === selection ? "#f3c694" : name === "Pool" ? "#abdbdb" : name === "Terrace" ? "#e6e6d6" : "#fffef9"}" data-key="${id}"`,
      );
      labels.push(
        `<text x="${a + w / 2}" y="${b + d * 0.38}" style="paint-order:stroke;stroke:#fffdf7;stroke-width:.08">${name}<tspan x="${a + w / 2}" dy=".41" font-size=".29">${w.toFixed(1)} × ${d.toFixed(1)} m</tspan></text>`,
      );
    }
    for (const edge of plan.walls) html += line(edge, "#334b48", 0.145);
    for (const edge of plan.windows)
      html += line(edge, "#438f99", 0.13) + line(edge, "#f6fcfd", 0.045);
    for (const [x, z, d, a] of plan.doors)
      html += `<path transform="translate(${position(x, z)}) rotate(${a})" d="M0 0V${d} A${d} ${d} 0 0 0 ${d} 0" fill="none" stroke="#606d64" stroke-width=".045"/>`;
  }
  const openings = Object.keys(registry).filter(
    (k) => registry[k].profile && registry[k].category === "architecture",
  );
  for (const k of [
    ...(layers.Furniture ? plan.footprints : []),
    ...(layers.Architecture ? openings : []),
  ]) {
    const {
        center: [x, , z],
        profile,
        size,
      } = registry[k],
      [a, b] = position(x, z),
      [w, , d] = profile?.local_size ?? size;
    const active = selection === k || selection.startsWith(k + ".");
    const shade = openings.includes(k) ? "#6f9e9d" : "#ddd6c8";
    const attrs = `transform="rotate(${-(profile?.yaw ?? 0)} ${a} ${b})" rx=".06" stroke="${active ? "#b96226" : "#887b67"}" fill="${active ? "#edb775" : shade}" stroke-width=".05" data-key="${k}"`;
    if (k === "living-room.sectional")
      html += `<path d="M${a - w / 2} ${b - d / 2}h${w}v${d}h${-w * 0.535}v${-d * 0.7}h${-w * 0.465}Z" ${attrs}/>`;
    else
      html += rect(
        a - Math.max(0.14, w) / 2,
        b - Math.max(0.14, d) / 2,
        Math.max(0.14, w),
        Math.max(0.14, d),
        attrs,
      );
  }
  if (layers.Lighting)
    for (const [x, y] of state.lighting.lamps)
      html += `<circle cx="${x}" cy="${y}" r=".25" fill="#faca46" stroke="#b38d24" stroke-width=".04"/>`;
  if (layers.Issues)
    for (const [x, y, w, d] of plan.insets)
      html += rect(
        ...position(x, y),
        w,
        d,
        'stroke="#a66632" stroke-width=".09" stroke-dasharray=".26 .14" fill="none"',
      );
  if (layers.Issues)
    for (const flag of data.flags) {
      const record = registry[flag.object];
      if (!record) continue;
      const [x, , z] = record.center,
        [a, b] = position(x, z);
      html += `<circle data-key="${flag.object}" cx="${a}" cy="${b}" r=".25" fill="#e78232" stroke="#fff" stroke-width=".065"/>`;
    }
  html += labels.join("");
  if (layers.Cameras) {
    const sorted = Object.keys(views)
      .map(Number)
      .sort((a, b) => (a === shot) - (b === shot));
    for (const n of sorted)
      html += cone(views[n].camera, plan.walls, n === shot);
    for (const n of sorted) {
      const [x, , z] = views[n].camera.position;
      const offset = n === 3 ? [-0.14, -0.08] : [0, 0];
      const [a, b] = position(x, z);
      const match = Object.keys(views[n].visible).some(
        (k) => k === selection || k.startsWith(selection + "."),
      );
      html += `<g class="pin" tabindex="0" role="button" aria-label="Camera ${n}" data-shot="${n}" transform="translate(${a} ${b})"><path d="M0 0L${offset}" stroke="#284844" stroke-width=".06"/><g transform="translate(${offset})"><circle r="${n === shot ? 0.54 : 0.42}" fill="${n === shot ? "#c0531d" : match ? "#068172" : "#264845"}" stroke="white" stroke-width=".065"/><text y=".165">${n}</text></g></g>`;
    }
  }
  svg.innerHTML =
    html +
    '<path d="M-4 8.6h2" stroke="#193d3b" stroke-width=".12"/><text x="-3" y="9.15">2 m</text><text x="17.6" y="8.9">Estimated · insets displaced</text>';
  for (const node of svg.querySelectorAll("[data-shot],[data-key]")) {
    node.onclick = () =>
      node.dataset.shot ? pick(+node.dataset.shot) : select(node.dataset.key);
    node.onkeydown = (e) => {
      if (e.key === "Enter") node.onclick();
    };
  }
}
