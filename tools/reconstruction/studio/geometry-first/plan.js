const el = (id) => document.getElementById(id);
const plan = await (await fetch("layout.json")).json();
const map = el("map");
const photos = Object.keys(plan.cameras);
const names = [
  "Pool & terrace",
  "En suite",
  "En suite · reverse",
  "Dining",
  "Laundry",
  "Shower",
  "Hall",
  "Kitchen",
  "Entrance",
  "Living room",
  "Bathroom 2",
  "Main bedroom",
  "Main bedroom · reverse",
  "Bathroom 3",
];
const pad = (i) => String(i).padStart(2, "0");
const fmt = (n) => Number(n.toFixed(2));
const size = (w, d) => fmt(w) + " × " + fmt(d) + " m";
function svg(tag, attrs, parent = map) {
  const elem = document.createElementNS(map.namespaceURI, tag);
  for (const [k, v] of Object.entries(attrs)) elem.setAttribute(k, v);
  parent.append(elem);
  return elem;
}
function caption(x, y, s, style = "", parent = map) {
  svg("text", { x, y, class: style }, parent).textContent = s;
}
const parts = Object.entries(plan.footprints);
const isEstimate = (room) => plan.estimated.includes(room);
function title(key) {
  const [room] = plan.footprints[key];
  const item = key.split(".").slice(1).join(" ") || key;
  const label = key.startsWith("night")
    ? "bedside table " + (item === "-1" ? "L" : "R")
    : item
        .replace(/(bed|wardrobe)\d/, "$1")
        .replace(/([a-z])(\d|[A-Z])/g, "$1 $2");
  return room + " · " + label;
}
function draw() {
  const id = el("photo").value,
    key = el("item").value;
  const [room, x, z, w, d, yaw] = plan.footprints[key];
  const [cx, cy, cz, angle, , fov] = plan.cameras[id].site;
  const zoom = el("zoom").getAttribute("aria-pressed") === "true";
  const [l, t, r, b] = plan.rooms[room];
  let frame = [-3.9, -12.4, 24.25, 25.4];
  if (zoom) {
    const left = Math.min(x - 3.4, cx - 1),
      top = Math.min(z - 3.4, cz - 1);
    frame = [
      left,
      top,
      Math.max(x + 3.4, cx + 1) - left,
      Math.max(z + 3.4, cz + 1) - top,
    ];
  }
  map.setAttribute("viewBox", frame.join(" "));
  map.replaceChildren();
  for (const [name, [a, c, e, f]] of Object.entries(plan.rooms)) {
    const inferred = isEstimate(name);
    svg("rect", {
      x: a,
      y: c,
      width: e - a,
      height: f - c,
      fill: inferred
        ? "#f1e7ce"
        : name === "Pool"
          ? "#c6e3e1"
          : name === room
            ? "#fff9e9"
            : "#fffefa",
      stroke: inferred ? "#917440" : "#c9d3c8",
      "stroke-width": 0.04,
      "stroke-dasharray": inferred ? ".16 .1" : "none",
    });
  }
  for (const [axis, at, runs] of plan.walls) {
    for (const [start, end] of runs) {
      const a = axis === "x";
      svg("line", {
        x1: a ? start : at,
        x2: a ? end : at,
        y1: a ? at : start,
        y2: a ? at : end,
        stroke: "#344d42",
        "stroke-width": 0.14,
      });
    }
  }
  for (const [a, c, len] of plan.windows)
    svg("rect", {
      x: a - 0.05,
      y: c - len / 2,
      width: 0.1,
      height: len,
      fill: "#7ba9b0",
    });
  const rays = plan.cameras[id].edges.map((offset) => [
    cx + 3.4 * Math.sin(angle + offset),
    cz - 3.4 * Math.cos(angle + offset),
  ]);
  svg("path", {
    d: "M" + [cx, cz] + " L" + rays[0] + " A3.4 3.4 0 0 1 " + rays[1] + "Z",
    fill: "#eab886",
    opacity: 0.36,
  });
  // Draw rugs first so chairs, planters and tables remain selectable.
  const mats = plan.mats;
  const ordered = parts
    .slice()
    .sort(([a], [b]) => Number(mats.includes(b)) - Number(mats.includes(a)));
  for (const [k, [, a, c, u, v, turn]] of ordered) {
    const piece = svg("rect", {
      transform: "translate(" + a + " " + c + ") rotate(" + -turn + ")",
      x: -u / 2,
      y: -v / 2,
      width: u,
      height: v,
      rx: Math.min(0.05, u / 8, v / 8),
      class:
        "piece " + (k === key ? "chosen" : plan.evidence[k][id] ? "seen" : ""),
    });
    svg("title", {}, piece).textContent = title(k) + " · " + size(u, v);
    piece.onclick = () => {
      el("item").value = k;
      draw();
    };
  }
  for (const [name, [a, c, e, f]] of Object.entries(plan.rooms)) {
    const mid = (a + e) / 2,
      y = (c + f) / 2;
    const label =
      name === "Bathroom 2"
        ? "Bath 2"
        : name === "Bathroom 3"
          ? "Bath 3"
          : name;
    const line =
      {
        Dining: 6.04,
        Kitchen: 6.3,
        Living: -1.9,
        Office: -5.8,
        "Bedroom 2": -4.13,
        "Bedroom 3": 9.05,
        "Bathroom 3": 9.97,
        "Main bedroom": -8.34,
        Terrace: 1.4,
      }[name] ?? y;
    if (name === "Link") continue;
    caption(mid, line, label);
    if (el("sizes").checked)
      caption(mid, line + 0.48, size(e - a, f - c), "dim");
  }
  for (const n of [...photos.filter((n) => n !== id), id]) {
    if (n !== id && !el("all").checked) continue;
    const [a, , c, turn] = plan.cameras[n].site;
    const pin = svg("g", {
      class: "pin",
      transform: "translate(" + a + " " + c + ")",
    });
    const color = n === id ? "#a43c19" : "#254d41";
    svg(
      "path",
      {
        d: "M-.24 -.31 L0 -.76 L.24 -.31Z",
        fill: color,
        transform: "rotate(" + (turn * 180) / Math.PI + ")",
      },
      pin,
    );
    svg(
      "circle",
      { r: 0.39, fill: color, stroke: "white", "stroke-width": 0.045 },
      pin,
    );
    caption(0, 0.14, n, "", pin);
    pin.onclick = () => select(n);
  }
  const sx = frame[0] + 0.3,
    sy = frame[1] + frame[3] - 0.42;
  const unit = zoom ? 1 : 2;
  svg("path", {
    d: "M" + sx + " " + (sy - 0.18) + "v.18h" + unit + "v-.18",
    stroke: "#324e42",
    "stroke-width": 0.06,
    fill: "none",
  });
  caption(sx + unit / 2, sy - 0.3, unit + " m", "dim");
  el("camera").textContent =
    "Camera " +
    pad(id) +
    " · " +
    fmt(cy) +
    " m elevation · " +
    Math.round((fov * 180) / Math.PI) +
    "° vertical field";
  el("measure").textContent =
    size(w, d) + " · " + yaw + "° · Room " + size(r - l, b - t);
  const sources = Object.keys(plan.evidence[key]);
  el("outline").setAttribute(
    "points",
    (plan.outlines[key]?.[id] || []).join(" "),
  );
  const finding = plan.corrections?.[id]?.[key];
  el("correction").hidden = !finding;
  el("reason").textContent = finding || "";
  el("compare").href =
    (plan.realism
      ? "walk-review.html?photo="
      : "index.html?variant=assembled&photo=") + id;
  const info = el("placement");
  info.replaceChildren();
  const line = (value) => {
    const row = document.createElement("p");
    row.textContent = value;
    info.append(row);
  };
  line("Camera X / Z · " + fmt(cx) + " / " + fmt(cz) + " m");
  line("Plan centre X / Z · " + fmt(x) + " / " + fmt(z) + " m");
  for (const n of sources) {
    const {
      marks,
      survey: [a, c, u, v],
    } = plan.evidence[key][n];
    line(
      "Photo " +
        pad(n) +
        " · marks " +
        marks.join(", ") +
        " · initial estimate " +
        size(u, v) +
        " at " +
        fmt(a) +
        " / " +
        fmt(c) +
        " m",
    );
  }
  if (plan.attachments[key])
    line(
      "Moves with this object · " +
        plan.attachments[key].map((child) => child.split(".").pop()).join(", "),
    );
  el("refs").replaceChildren(
    sources.length ? "Seen in " : "Estimated contents · No direct photo",
  );
  for (const n of sources) {
    const btn = document.createElement("button");
    btn.textContent = pad(n);
    btn.setAttribute("aria-pressed", n === id);
    btn.onclick = () => select(n, key);
    el("refs").append(btn);
  }
  document.body.dataset.ready = id;
}
function select(id, key) {
  const [focus, note] = plan.reviews[id];
  el("photo").value = id;
  el("count").textContent = pad(id) + " / " + photos.length;
  el("note").textContent = note;
  el("image").alt = names[id - 1] + " · listing photo " + id;
  el("image").src = el("original").href = "1018-" + pad(id) + ".webp";
  el("tour").hidden = !plan.tour;
  el("tour").href = "tour.html?photo=" + id;
  el("item").replaceChildren();
  const seen = parts.map(([k]) => k).filter((k) => plan.evidence[k][id]);
  const keys = [...new Set([...focus, ...seen])];
  for (const [label, items] of [
    ["In this photo", keys],
    ["Other objects", parts.map(([k]) => k).filter((k) => !keys.includes(k))],
  ]) {
    const group = document.createElement("optgroup");
    group.label = label;
    for (const k of items) group.append(new Option(title(k), k));
    el("item").append(group);
  }
  el("item").value = key || focus[0];
  draw();
}
for (const id of photos)
  el("photo").append(new Option(pad(id) + " · " + names[id - 1], id));
el("photo").onchange = (e) => select(e.target.value);
for (const [name, step] of [
  ["next", 1],
  ["prev", -1],
])
  el(name).onclick = () =>
    select(
      photos[
        (el("photo").selectedIndex + step + photos.length) % photos.length
      ],
    );
for (const name of ["item", "all", "sizes"]) el(name).onchange = draw;
el("zoom").onclick = () => {
  el("zoom").setAttribute(
    "aria-pressed",
    el("zoom").getAttribute("aria-pressed") !== "true",
  );
  draw();
};
const requested = new URLSearchParams(location.search).get("photo");
select(photos.includes(requested) ? requested : "4");
