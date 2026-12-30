// One-based marker numbers are stable across filters and both projections.
const $ = (id) => document.getElementById(id);
const pad = (n) => String(n).padStart(2, "0");
const node = (tag, text, cls = "") => {
  const el = document.createElement(tag);
  el.textContent = text;
  el.className = cls;
  return el;
};
const fields = ["Size", "Placement", "Angle", "Colour", "Material"];
const labels = {
  match: "Match",
  adjust: "Adjust",
  uncertain: "Uncertain",
  missing: "Missing",
  pending: "Recheck",
};
function status(part) {
  return (
    ["missing", "adjust", "uncertain", "match"].find((k) =>
      part.checks?.includes(k),
    ) ?? "pending"
  );
}
function points(p) {
  if (p.length !== 4) return p;
  const [x, y, u, v] = p;
  return [x, y, u, y, u, v, x, v];
}
function bounds(outline) {
  const p = points(outline),
    x = p.filter((_, j) => !(j % 2)),
    y = p.filter((_, j) => j % 2);
  return [Math.min(...x), Math.min(...y), Math.max(...x), Math.max(...y)];
}
function preview(src, outline, label, rgb) {
  const tile = node("div", "", "partPreview");
  if (outline?.length) {
    const [l, t, r, b] = bounds(outline);
    const x = (l + r) / 800,
      y = (t + b) / 600;
    const scale = Math.max(
      1,
      Math.min(7, 0.78 / Math.max((r - l) / 400, (b - t) / 300)),
    );
    const pos = (v) =>
      Math.max(
        0,
        Math.min(100, ((v * scale - 0.5) / Math.max(0.001, scale - 1)) * 100),
      );
    const image = node("div", "", "crop");
    image.style.backgroundImage = "url(" + src + ")";
    image.style.backgroundPosition = pos(x) + "% " + pos(y) + "%";
    image.style.backgroundSize = scale * 100 + "% auto";
    tile.append(image);
  } else tile.append(node("div", "No mark", "crop"));
  const caption = node("div", label, "cropCaption");
  if (rgb) {
    const sample = node(
      "span",
      "#" +
        rgb
          .map((n) => n.toString(16).padStart(2, "0"))
          .join("")
          .toUpperCase(),
    );
    const dot = node("i", "", "sample");
    dot.style.background = "rgb(" + rgb.join(",") + ")";
    sample.prepend(dot);
    sample.title = "Median RGB inside the marked area";
    caption.append(sample);
  }
  tile.append(caption);
  return tile;
}

export function partsPanel(data, records, openShot, inspect) {
  let n,
    active,
    render = false,
    show = true,
    rows = [],
    entries = [],
    source;
  const root = $("parts"),
    frame = $("frame"),
    image = $("sheetImage");
  const film = $("film"),
    list = $("partsList");
  const options = $("partFilter");
  const url = (after) =>
    after ? "after/" + n + ".png" : "photos/1018-" + pad(n) + ".webp";
  for (let j = 1; j <= 14; j++) {
    const b = node("button", ""),
      img = node("img", "");
    img.src = "photos/1018-" + pad(j) + ".webp";
    img.alt = data.evidence[j][0];
    b.append(img, node("b", pad(j)));
    b.onclick = () => openShot(j);
    film.append(b);
  }
  function draw() {
    if (root.hidden || !n) return;
    const { clientWidth: w, clientHeight: h } = frame;
    if (!w || !h) return;
    const field = render ? "render" : "outline";
    const outline = active?.[field];
    const tags = $("tags"),
      svg = $("traces");
    tags.replaceChildren();
    const placed = [];
    let shapes = "";
    if (outline?.length)
      shapes =
        '<polygon points="' +
        points(outline)
          .map((x, i) => x * (i % 2 ? h / 300 : w / 400))
          .join(" ") +
        '" stroke="#73ffe0" stroke-width="2.5" fill="#22d8bd" fill-opacity=".17"/>';
    // Place small features first. Leader lines keep displaced pins attached
    // to their targets when several parts share a small area.
    const pins = entries
      .filter((p) => p[field]?.length)
      .map((p) => {
        const [l, t, r, b] = bounds(p[field]);
        return {
          p,
          x: ((l + r) * w) / 800,
          y: ((t + b) * h) / 600,
          area: (r - l) * (b - t),
        };
      })
      .sort((a, b) => a.area - b.area);
    if (show)
      for (const { p, x, y } of pins) {
        let a, b;
        const step = w < 410 ? 23 : 27;
        for (let i = 0; i < 360; i++) {
          const radius = step * 0.54 * Math.sqrt(i);
          a = Math.max(13, Math.min(w - 13, x + radius * Math.cos(2.4 * i)));
          b = Math.max(13, Math.min(h - 13, y + radius * Math.sin(2.4 * i)));
          if (placed.every(([u, v]) => Math.hypot(u - a, v - b) > step)) break;
        }
        placed.push([a, b]);
        if (Math.hypot(x - a, y - b) > 15)
          shapes +=
            '<line x1="' +
            a +
            '" y1="' +
            b +
            '" x2="' +
            x +
            '" y2="' +
            y +
            '" stroke="white" stroke-width="1.4"/><circle cx="' +
            x +
            '" cy="' +
            y +
            '" r="2.5" fill="white"/>';
        const tag = node("button", p.index, "partPin");
        tag.style.left = a + "px";
        tag.style.top = b + "px";
        tag.title = p.name;
        tag.setAttribute("aria-label", p.index + " · " + p.name);
        tag.ariaPressed = String(active === p);
        tag.onclick = () => choose(p, true);
        tags.append(tag);
      }
    svg.innerHTML = shapes;
  }
  function choose(p, reveal = false) {
    active = p;
    const detail = $("piece");
    detail.replaceChildren();
    for (const b of list.children)
      b.ariaPressed = String(+b.dataset.part === p?.index);
    if (!p) {
      detail.append(
        node(
          "p",
          rows.length
            ? "No parts match this filter."
            : "Waiting for a photo review.",
        ),
      );
      draw();
      return;
    }
    if (reveal) {
      const item = list.querySelector('[aria-pressed="true"]');
      if (item)
        list.scrollTop =
          item.offsetTop -
          list.offsetTop -
          list.clientHeight / 2 +
          item.clientHeight / 2;
    }
    const title = node("h3", pad(p.index) + "  ·  " + p.name);
    const swatches = node("div", "", "samples");
    for (const [j, key] of ["outline", "render"].entries())
      swatches.append(
        preview(url(j), p[key], j ? "Render" : "Photo", p.measure?.colors[j]),
      );
    const checks = node("div", "", "partChecks");
    for (const [j, label] of fields.entries()) {
      const k = p.checks?.[j] ?? "pending";
      const cell = node("span", label, k);
      cell.append(node("b", labels[k]));
      checks.append(cell);
    }
    const info = node("p", p.color + " · " + p.material, "finish");
    detail.append(
      title,
      info,
      swatches,
      checks,
      node(
        "p",
        p.note ??
          "The render changed. The photo agent needs to check this part again.",
        "finding",
      ),
    );
    if (p.measure && p.render.length) {
      const m = p.measure;
      const dim = (b) => b[2] + " × " + b[3];
      const more = node("details", "");
      more.append(
        node("summary", "Projected measurements"),
        node("p", "Photo → render · " + m.boxes.map(dim).join(" → ") + " px"),
        node(
          "p",
          "Centre shift · " +
            m.offset.join(", ") +
            " px · Axis difference " +
            m.angle.toFixed(1) +
            "° · Outline overlap " +
            (m.overlap * 100).toFixed(1) +
            "%",
        ),
      );
      const r = data.registry[p.object];
      if (r?.profile)
        more.append(
          node(
            "p",
            "Model estimate · " +
              r.profile.local_size.map((x) => x.toFixed(2)).join(" × ") +
              " m · Yaw " +
              r.profile.yaw.toFixed(1) +
              "°",
          ),
        );
      more.append(
        node(
          "p",
          "Image axes and sampled colours depend on perspective and light. Material and physical size are estimates.",
        ),
      );
      detail.append(more);
    }
    const before = data.before[n].metrics.part_errors?.[p.name];
    const after = data.after[n].metrics.part_errors?.[p.name];
    if (before != null && after != null) {
      const extra = node(
        "p",
        "RGB error in photo outline · " +
          (100 * before).toFixed(1) +
          "% → " +
          (100 * after).toFixed(1) +
          "%",
        "errorChange",
      );
      extra.title =
        "Average absolute RGB difference from the original photo, before and after tuning.";
      detail.append(extra);
    }
    const inspectButton = node(
      "button",
      p.object ? "Inspect in studio ↗" : "Inspect photo region ↗",
      "inspectPart",
    );
    inspectButton.onclick = () => inspect(p);
    detail.append(inspectButton);
    draw();
  }
  function filter() {
    entries = rows.filter(
      (p) =>
        options.value === "all" ||
        (p.checks?.includes(options.value) &&
          (options.value !== "match" || status(p) === "match")),
    );
    list.replaceChildren();
    for (const p of entries) {
      const b = node("button", "");
      b.dataset.part = p.index;
      const key = status(p);
      b.append(
        node("b", pad(p.index)),
        node("span", p.name),
        node("em", labels[key], key),
      );
      b.onclick = () => choose(p);
      list.append(b);
    }
    list.scrollTop = 0;
    choose(entries.includes(active) ? active : entries[0], true);
  }
  options.onchange = filter;
  function resize() {
    if (!n || root.hidden) return;
    const { width, imageHeight } = data.after[n].camera;
    const scale = Math.min(
      $("sheet").clientWidth / width,
      $("sheet").clientHeight / imageHeight,
    );
    frame.style.width = width * scale + "px";
    frame.style.height = imageHeight * scale + "px";
    draw();
  }
  new ResizeObserver(resize).observe($("sheet"));
  function switchSource(after) {
    render = after;
    image.src = url(after);
    image.alt = (after ? "Render of " : "Photo of ") + data.evidence[n][0];
    for (const [j, b] of Array.from($("sources").children).entries()) {
      b.ariaPressed = String(Boolean(j) === render);
      b.onclick = () => switchSource(Boolean(j));
    }
    resize();
  }
  $("showPins").onclick = () => {
    show = !show;
    $("showPins").textContent = show ? "Hide numbers" : "Show numbers";
    draw();
  };
  frame.onclick = (e) => {
    if (e.target.closest("button")) return;
    const rect = frame.getBoundingClientRect();
    const field = render ? "render" : "outline";
    const ctx = document.createElement("canvas").getContext("2d");
    const found = entries.filter(
      (p) =>
        p[field]?.length &&
        ctx.isPointInPath(
          new Path2D("M" + points(p[field]).join(" ") + "Z"),
          ((e.clientX - rect.x) * 400) / rect.width,
          ((e.clientY - rect.y) * 300) / rect.height,
        ),
    );
    if (found.length)
      choose(found[(found.indexOf(active) + 1) % found.length], true);
  };
  return (id, selection) => {
    const changed = n !== id;
    n = id;
    source = records[n];
    rows = source.parts.map((p, j) => ({ ...p, index: j + 1 }));
    const run = data.run.progress["photo." + pad(n)];
    $("rounds").textContent = run
      ? run.cycles +
        " rounds · " +
        run.rounds.reduce((a, b) => a + b.accepted, 0) +
        " changes · " +
        run.reason
      : "Photo and render comparison";
    $("owner").textContent =
      "PHOTO " +
      pad(n) +
      " / 14   ·   " +
      (source.status === "reviewed" ? "AGENT REVIEWED" : "RECHECK NEEDED");
    $("partTitle").textContent = data.evidence[n][0];
    $("partsCount").textContent = rows.length + " parts";
    if (changed) options.value = "all";
    active = rows.find((p) => p.object === selection) ?? rows[0];
    for (const [j, b] of Array.from(film.children).entries())
      b.ariaPressed = String(j + 1 === n);
    film.scrollLeft =
      film.children[n - 1].offsetLeft -
      film.firstChild.offsetLeft -
      film.clientWidth / 2;
    filter();
    switchSource(render);
  };
}
