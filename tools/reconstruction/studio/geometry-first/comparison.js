import { Viewer } from "./renderer.js";
const $ = (s) => document.querySelector(s);
const labels = {
  photo: "Original",
  existing: "Existing · 8001003",
  independent: "Independent geometry",
  reconciled: "Reconciled geometry",
  final: "Final reconstruction",
};
const stages = Object.keys(labels);
const num = (n, d = 2) => (n == null ? "—" : Number(n.toFixed(d)).toString());
const xyz = (a) => a.map((x) => num(x)).join(" × ");
const select = (el, items) =>
  el.replaceChildren(...items.map(([key, label]) => new Option(label, key)));
const options = Object.entries(labels);
let data,
  view,
  viewer,
  touring = false;
const mode = $("#mode"),
  amount = $("#amount"),
  left = document.createElement("select"),
  right = left.cloneNode();
for (const [el, label] of [
  [left, "First image"],
  [right, "Second image"],
]) {
  el.ariaLabel = label;
  select(el, options);
  $("#stages").append(el);
}
right.value = "final";
const mark = () => view.marks[$("#objects").selectedIndex];
const dimension = () => view.survey[$("#measure").selectedIndex];
function coords(outline) {
  if (outline.length !== 4) return outline;
  const [x, y, u, v] = outline;
  return [x, y, u, y, u, v, x, v];
}
function trace() {
  const m = mark(),
    s = dimension();
  const outline = coords(m.outline).map(
    (v, i) => (v / (i % 2 ? 300 : 400)) * 1000,
  );
  let drawing = "";
  if ($("#marks").checked && outline.length)
    drawing +=
      '<polygon points="' +
      outline.join(" ") +
      '" fill="#01d3a529" stroke="#00ffb7" stroke-width="4"/>';
  if ($("#dims").checked && s.line) {
    const [[x, y], [u, v]] = s.line.map((pair) => pair.map((t) => t * 1000));
    const line = "M" + x + " " + y + " L" + u + " " + v;
    drawing +=
      '<path d="' +
      line +
      '" stroke="#1d3029" stroke-width="8"/><path d="' +
      line +
      '" stroke="#ffda85" stroke-width="5" stroke-dasharray="14 6"/>';
  }
  for (const svg of document.querySelectorAll("figure svg")) {
    const fig = svg.parentElement;
    const stage =
      mode.value === "Side by side" ? fig.dataset.stage : right.value;
    const outlines = $("#marks").checked ? m[stage]?.contours || [] : [];
    svg.innerHTML =
      drawing +
      outlines
        .map(
          (line) =>
            '<polygon points="' +
            line.map((v, i) => (v * 1000) / (i % 2 ? 300 : 400)).join(" ") +
            '" fill="#ff976629" stroke="#ff7234" stroke-width="3"/>',
        )
        .join("");

    fig.querySelector(".measureLabel")?.remove();
    if (!$("#dims").checked) continue;
    const tag = document.createElement("span");
    tag.className = "measureLabel";
    const [[x, y], [u, v]] = s.line || [
      [0.5, 0.94],
      [0.5, 0.94],
    ];
    tag.textContent = s.label + " · " + s.value + " " + s.unit;
    tag.style.left = Math.min(72, Math.max(28, 50 * (x + u))) + "%";
    tag.style.top = Math.min(93, Math.max(16, 50 * (y + v) - 6)) + "%";
    fig.append(tag);
  }
}
function sharedKeys(key) {
  return data.lock.bindings?.[view.photo]?.[key] ?? [key];
}
function inspect() {
  const m = mark(),
    s = dimension();
  const model =
    view.photo === 7
      ? { ...data.lock.objects, ...data.lock.open }
      : data.lock.objects;
  const describe = (row) => {
    const [kind, x, y, z, w, h, d, yaw, roll] = row;
    return (
      kind +
      " · " +
      xyz([w, h, d]) +
      " m<br>Base XYZ " +
      xyz([x, y, z]) +
      " m · yaw " +
      num(yaw) +
      "° · roll " +
      num(roll) +
      "°"
    );
  };
  const r = m.final;
  $("#object").innerHTML =
    "<strong>" +
    (m.flags.join(" · ") || m.finding) +
    "</strong><p>" +
    m.agent +
    "<br>Reference · " +
    m.reference +
    "</p>" +
    (r
      ? "<p>Silhouette IoU " +
        num(r.iou) +
        " · " +
        (r.iou > 0.55 ? "medium" : "low") +
        " confidence<br>Size error " +
        r.width +
        " × " +
        r.height +
        " px · centre " +
        num(r.position) +
        " px · angle " +
        num(r.angle) +
        "°</p>"
      : "<p>Low confidence · no visible reference</p>") +
    (m.previous
      ? "<p>Previous IoU " +
        num(m.previous.iou, 3) +
        " → " +
        num(r.iou, 3) +
        "</p>"
      : "") +
    m.keys
      .map(
        (k) =>
          "<p><b>" +
          k +
          "</b><br>" +
          sharedKeys(k)
            .map((id) => (k === id ? "" : id + "<br>") + describe(model[id]))
            .join("<br>") +
          "</p><details><summary>Independent estimate</summary><p>" +
          describe(view.objects[k]) +
          "</p></details>",
      )
      .join("") +
    "<p>" +
    m.color +
    " · " +
    m.material +
    "</p><details><summary>Iteration history</summary>" +
    m.history
      .map(
        (h) =>
          "<p>Round " +
          h.round +
          " · " +
          h.decision +
          " · IoU " +
          num(h.iou) +
          "</p>",
      )
      .join("") +
    "<p>8 · Shared fit · " +
    num(m.reconciled?.iou) +
    "</p><p>9 · " +
    (m.keys
      .flatMap(sharedKeys)
      .map((k) => data.finishes[k][1] || "solid colour")
      .join(", ") || "Unresolved") +
    "</p><p>10 · RGB error " +
    num(r?.color) +
    " · exposure ×" +
    num(view.exposure) +
    "</p></details>";
  const evidence = document.createElement("p");
  evidence.textContent =
    "Visual review · " + m.visual + (m.evidence ? " · " + m.evidence : "");
  $("#object").prepend(evidence);
  $("#survey").innerHTML =
    "<strong>" +
    s.value +
    " " +
    s.unit +
    "</strong><p>" +
    s.range.join(" – ") +
    " " +
    s.unit +
    " · " +
    s.confidence +
    " confidence</p><p>" +
    s.source +
    "</p><p>Gold lines show the independent estimate on each image. Green shows the photo mark. Orange shows the visible projection on the render. Composite modes use the second image for orange.</p>";
  trace();
}
function pick(e) {
  const box = e.currentTarget.getBoundingClientRect();
  const x = ((e.clientX - box.left) * 400) / box.width,
    y = ((e.clientY - box.top) * 300) / box.height;
  const ctx = document.createElement("canvas").getContext("2d");
  const hits = view.marks.filter((m) => {
    const pts = coords(m.outline);
    ctx.beginPath();
    for (let j = 0; j < pts.length; j += 2) ctx.lineTo(pts[j], pts[j + 1]);
    return ctx.isPointInPath(x, y);
  });
  if (hits.length) {
    const next = hits[(hits.indexOf(mark()) + 1) % hits.length];
    $("#objects").value = next.number;
    inspect();
  }
}
function show() {
  const both = mode.value === "Side by side";
  amount.hidden = both || mode.value === "Difference";
  const panes = $("#panes");
  panes.replaceChildren();
  function figure(key) {
    const fig = document.createElement("figure");
    fig.dataset.stage = key;
    fig.style.aspectRatio = view.width + "/" + view.height;
    fig.style.width = "min(100%, " + (61 * view.width) / view.height + "vh)";
    fig.innerHTML =
      '<img alt="' +
      labels[key] +
      '" src="' +
      key +
      "-" +
      view.photo +
      '.webp"><svg viewBox="0 0 1000 1000" preserveAspectRatio="none"></svg><figcaption>' +
      labels[key] +
      "</figcaption>";
    fig.onclick = pick;
    panes.append(fig);
    return fig;
  }
  const first = figure(left.value);
  if (both) figure(right.value);
  else {
    const layer = new Image();
    layer.alt = labels[right.value];
    layer.src = right.value + "-" + view.photo + ".webp";
    first.querySelector("img").after(layer);
    if (mode.value === "Split")
      layer.style.clipPath = "inset(0 0 0 " + amount.value + "%)";
    if (mode.value === "Overlay") layer.style.opacity = amount.value / 100;
    if (mode.value === "Difference") layer.style.mixBlendMode = "difference";
    first.querySelector("figcaption").textContent = mode.value;
  }
  inspect();
}
function choose(i) {
  stop();
  view = data.views[i];
  const { pose: p, width: w, height: h } = view;
  $("#heading").textContent = String(i).padStart(2, "0") + "  /  " + view.room;
  $("#film")
    .querySelectorAll("button")
    .forEach((b) => b.setAttribute("aria-pressed", b.value == i));
  select(
    $("#objects"),
    view.marks.map((m) => [
      m.number,
      (m.flags.length ? "! " : "") + m.number + " · " + m.name,
    ]),
  );
  select(
    $("#measure"),
    view.survey.map((s, j) => [j, s.label + " · " + s.value + s.unit]),
  );
  const info = view.review;
  $("#status").textContent = [
    data.quality.status === "verified" ? "Verified" : "Review blocked",
    ...(view.deferred
      ? [Object.keys(view.deferred).length + " provisional layers"]
      : []),
    info.flagged + " flagged here",
    view.marks.filter((m) => m.original && !m.final.iou).length +
      " original marks without overlap",
    info.decision === "pending"
      ? "Visual review pending"
      : info.decision === "revise"
        ? "Visual changes requested"
        : "Visually reviewed",
  ].join(" · ");
  $("#sceneNote").textContent = info.evidence || "";
  const issues = view.marks
    .filter((m) => m.flags.length)
    .sort(
      (a, b) =>
        Number(b.original) - Number(a.original) ||
        (a.final?.iou ?? 1) - (b.final?.iou ?? 1),
    );
  $("#next").disabled = !info.flagged;
  $("#next").onclick = () => {
    const next = issues[(issues.indexOf(mark()) + 1) % issues.length];
    $("#objects").value = next.number;
    $("#marks").checked = true;
    inspect();
  };
  const inside = ([x, y]) => x > 0.03 && x < 0.97 && y > 0.07 && y < 0.97;
  const best = view.survey.findIndex(
    (s) =>
      s.line?.every(inside) &&
      Math.hypot(...s.line[0].map((t, j) => t - s.line[1][j])) > 0.12,
  );
  $("#measure").selectedIndex = Math.max(0, best);
  $("#camera").innerHTML =
    "<p>Independent XYZ " +
    xyz(p.slice(0, 3)) +
    " m<br>Yaw " +
    num((p[3] * 180) / Math.PI) +
    "° · pitch " +
    num((p[4] * 180) / Math.PI) +
    "° · roll " +
    num((p[6] * 180) / Math.PI) +
    "°<br>" +
    num((43.267 * h) / (2 * Math.tan(p[5] / 2) * Math.hypot(w, h)), 1) +
    " mm equivalent · vertical field " +
    num((p[5] * 180) / Math.PI) +
    "°</p><p>" +
    view.evidence +
    "</p><p>" +
    view.marks.length +
    " observations · " +
    Object.keys(view.objects).length +
    " objects</p>";
  if (info.unexpected.length) {
    const warning = document.createElement("p");
    warning.textContent = "Unmarked foreground · " + info.unexpected.join(", ");
    $("#camera").prepend(warning);
  }
  if (info.regressions.length) {
    const warning = document.createElement("p");
    warning.textContent = "Merge checks · " + info.regressions.join(" · ");
    $("#camera").prepend(warning);
  }
  show();
}
function results() {
  const views = Object.values(data.views);
  const metrics = {
    iou: "Silhouette IoU ↑",
    paired: "Paired depth IoU ↑",
    architecture: "Architecture edges ↑",
    landmark: "Landmark error · px ↓",
    edges: "Outline edges ↑",
    width: "Width error · px ↓",
    height: "Height error · px ↓",
    position: "Centre error · px ↓",
    angle: "Axis error · ° ↓",
    missing: "Missing ↓",
    occluded: "Possible occlusion ↓",
    ssim: "SSIM ↑",
    texture: "Texture similarity ↑",
    color: "RGB error ↓",
    luminance: "Luminance error ↓",
    shadow: "Dark-region IoU ↑",
  };
  const table = (heads, rows) =>
    '<div class="scroll"><table><tr>' +
    heads.map((k) => "<th>" + k + "</th>").join("") +
    "</tr>" +
    rows
      .map(
        (row) =>
          "<tr>" + row.map((k) => "<td>" + k + "</td>").join("") + "</tr>",
      )
      .join("") +
    "</table></div>";
  const columns = stages.slice(1);
  const summary = Object.entries(metrics).map(([k, label]) => [
    label,
    ...columns.map((key) => {
      const vals = views.map((v) => v.scores[key][k]).filter((v) => v != null);
      return num(vals.reduce((a, b) => a + b, 0) / vals.length, 3);
    }),
  ]);
  const worst = columns.map(
    (key) =>
      views.reduce((a, b) => (a.scores[key].iou < b.scores[key].iou ? a : b))
        .photo,
  );
  $("#scores").innerHTML =
    "<p>Review " +
    data.quality.status +
    " · " +
    data.quality.flagged +
    " flagged observations · " +
    data.quality.pending +
    " visual checks pending · " +
    data.quality.regressed +
    " views with merge regressions · " +
    data.quality.physical +
    " physical conflicts · " +
    data.quality.foreground +
    " unexpected foreground objects</p>" +
    "<p>Mean per photo · 421 original marks · 400 × 300 grid. Landmark distances use native pixels. Missing masks have no centre or angle. Occlusion flags indicate less than 35% of the expected area.</p>" +
    table(
      ["Measure", "Existing", "Independent", "Shared", "Final"],
      [...summary, ["Lowest IoU · photo", ...worst]],
    ) +
    "<p>Existing silhouettes use the saved review outlines. New silhouettes use visible 3D surfaces. Glass has a separate visibility pass. Mask precision and object grouping differ. Paired depth uses visible surfaces from both workflows, grouped by the shared registry links. Texture, shadows and RGB are image estimates.</p>" +
    (data.previous
      ? "<p>Previous attempt uses its archived construction and the current photo marks and visibility tests.</p>"
      : "") +
    "<h2>Silhouette overlap by photograph</h2>" +
    table(
      [
        "Photo",
        "Existing",
        "Independent",
        "Shared",
        "Final",
        ...(data.previous ? ["Previous"] : []),
        "Flags",
      ],
      views.map((v) => [
        v.photo + " · " + v.room,
        ...columns.map((k) => num(v.scores[k].iou, 3)),
        ...(data.previous ? [num(v.scores.previous.iou, 3)] : []),
        v.review.flagged,
      ]),
    ) +
    "<p>" +
    data.lock.strategy +
    " · " +
    Object.keys(data.lock.objects).length +
    " shared objects. Schematic interior " +
    num(data.area) +
    " m² against 150 m² listed. Includes detached room estimates. Connections are uncertain. Photos 6 and 11 suggest opposing vanity locations. The door is open in 7 and closed in 9.</p>";
  $("dialog").showModal();
}
function stop() {
  touring = false;
  $("#tour").hidden = true;
  $("#panes").hidden = $("#stages").hidden = $(".tools").hidden = false;
  $("#walk").textContent = "Walk in 3D ↗";
}
function move(x, z) {
  if (!touring) return;
  const c = viewer.camera,
    y = c.position.y;
  c.translateX(x * 0.2);
  c.translateZ(z * 0.2);
  c.position.y = y;
  viewer.draw();
}
async function tour() {
  if (touring) {
    stop();
    return;
  }
  $("#walk").disabled = true;
  try {
    viewer ??= new Viewer($("#tour canvas"));
    await viewer.load(data, view, "final");
    touring = true;
    $("#tour").hidden = false;
    $("#panes").hidden = $("#stages").hidden = $(".tools").hidden = true;
    $("#walk").textContent = "Back to comparison";
  } catch (e) {
    $("#loading").hidden = false;
    $("#loading").textContent = "Unable to start WebGL. " + e.message;
  } finally {
    $("#walk").disabled = false;
  }
}
const canvas = $("#tour canvas");
let drag;
canvas.onpointerdown = (e) => {
  drag = [e.clientX, e.clientY, false];
  canvas.setPointerCapture(e.pointerId);
};
canvas.onpointermove = (e) => {
  if (!drag) return;
  const [x, y] = drag;
  if (Math.abs(e.clientX - x) + Math.abs(e.clientY - y) < 2) return;
  const r = viewer.camera.rotation;
  r.y -= (e.clientX - x) * 0.005;
  r.x = Math.min(1.5, Math.max(-1.5, r.x - (e.clientY - y) * 0.005));
  drag = [e.clientX, e.clientY, true];
  viewer.draw();
};
canvas.onpointercancel = () => (drag = null);
canvas.onpointerup = (e) => {
  if (drag && !drag[2]) {
    const key = viewer.pick(
      e.offsetX / canvas.clientWidth,
      e.offsetY / canvas.clientHeight,
    );
    const m = view.marks.find((m) => m.id && sharedKeys(m.id).includes(key));
    if (m) {
      $("#objects").value = m.number;
      inspect();
    }
  }
  drag = null;
};
document.onkeydown = (e) => {
  const step = { w: [0, -1], s: [0, 1], a: [-1, 0], d: [1, 0] }[e.key];
  if (step && touring && !$("dialog").open) move(...step);
};
document
  .querySelectorAll("[data-step]")
  .forEach(
    (b) => (b.onclick = () => move(...b.dataset.step.split(",").map(Number))),
  );
try {
  data = await (await fetch("comparison.json")).json();
  if (data.previous) {
    labels.previous = "Previous attempt";
    for (const el of [left, right])
      el.add(new Option(labels.previous, "previous"));
  }
  for (const v of Object.values(data.views)) {
    const b = document.createElement("button");
    b.value = v.photo;
    b.ariaLabel = "Photo " + v.photo;
    b.style.backgroundImage = "url(photo-" + v.photo + ".webp)";
    b.innerHTML = "<span>" + String(v.photo).padStart(2, "0") + "</span>";
    b.onclick = () => choose(v.photo);
    $("#film").append(b);
  }
  [mode, left, right, amount].forEach((el) => (el.oninput = show));
  ["#objects", "#measure", "#marks", "#dims"].forEach(
    (s) => ($(s).onchange = inspect),
  );
  $("#results").onclick = results;
  $("#close").onclick = () => $("dialog").close();
  $("#walk").onclick = tour;
  choose(4);
  $("#loading").hidden = true;
  $("#content").hidden = false;
} catch (e) {
  $("#loading").textContent = "Survey unavailable. " + e.message;
  throw e;
}
