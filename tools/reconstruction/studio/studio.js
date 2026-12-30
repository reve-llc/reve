import { partsPanel } from "./parts.js";
import { drawMap } from "./map.js";
const $ = (s) => document.getElementById(s);
const get = async (f) => (await fetch(f + ".json")).json();
const [data, registry, state, materials, records] = await Promise.all(
  ["survey", "registry", "state", "materials", "parts"].map(get),
);
Object.assign(data, { registry, state });
const storage = "jambo.1018.feedback";
const saved = JSON.parse(localStorage.getItem(storage) || "{}");
let config = saved.config || data.config,
  flags = saved.flags || [];
let shot = +new URLSearchParams(location.search).get("shot") || 4;
if (!data.after[shot]) shot = 4;
let showingParts =
    new URLSearchParams(location.search).get("view") !== "studio",
  marked = null;
let mode = "Split",
  version = "after",
  selection = "kitchen.island",
  drawing = false,
  drag,
  box,
  epoch = 0;
const percent = (x) => (100 * x).toFixed(1) + "%",
  fix = (x) => x.toFixed(2),
  list = (a) => a.map(fix).join(" · ");
const layers = {
  Architecture: true,
  Furniture: true,
  Cameras: true,
  Lighting: false,
  Issues: true,
};
const pad = (n) => String(n).padStart(2, "0");
const src = (i) => "photos/1018-" + pad(i) + ".webp";
const target = (i) => data[version][i];
const title = (i) => data.evidence[i][0];
const related = (k, id) =>
  k === id ||
  k.startsWith(id + ".") ||
  id.startsWith(k + ".") ||
  id === "villa";
const save = () =>
  localStorage.setItem(storage, JSON.stringify({ flags, config }));
const ids = document.createElement("canvas");
function buttons(id, values, active, fn) {
  $(id).replaceChildren(
    ...values.map((v) => {
      const b = document.createElement("button");
      b.textContent = v;
      b.ariaPressed = String(v === active);
      b.onclick = () => fn(v);
      return b;
    }),
  );
}
function map() {
  data.flags = flags;
  drawMap($("map"), data, data[version], shot, selection, layers, pick, select);
}
for (const name in layers) {
  const label = document.createElement("label");
  const check = document.createElement("input");
  check.type = "checkbox";
  check.checked = layers[name];
  check.onchange = () => {
    layers[name] = check.checked;
    map();
  };
  label.append(check, name);
  $("layers").append(label);
}
$("expand").onclick = () => {
  $("expand").textContent = $("plan").classList.toggle("big")
    ? "Close"
    : "Expand ↗";
};
for (let i = 1; i <= 14; i++) {
  const b = document.createElement("button");
  b.innerHTML = `<img src="${src(i)}" alt="${title(i)}"><b>${pad(i)}</b>`;
  b.onclick = () => pick(i);
  $("strip").append(b);
}
function resize() {
  const { width: w, imageHeight: h } = target(shot).camera;
  const parent = $("photo").parentElement;
  const k = Math.min(parent.clientWidth / w, parent.clientHeight / h);
  Object.assign($("photo").style, {
    width: w * k + "px",
    height: h * k + "px",
  });
}
new ResizeObserver(resize).observe($("photo").parentElement);
function paint() {
  const v = +$("blend").value;
  buttons(
    "modes",
    ["Original", "Render", "Split", "Overlay", "Difference"],
    mode,
    (x) => {
      mode = x;
      paint();
    },
  );
  buttons(
    "versions",
    ["Before", "After"],
    version === "after" ? "After" : "Before",
    (x) => {
      version = x.toLowerCase();
      pick(shot);
    },
  );
  $("original").style.clipPath =
    mode === "Split" ? `inset(0 ${100 - v}% 0 0)` : "none";
  $("original").style.opacity =
    mode === "Overlay" ? v / 100 : mode === "Render" ? 0 : 1;
  $("difference").hidden = mode !== "Difference";
  $("divider").hidden = mode !== "Split";
  $("divider").style.left = v + "%";
  $("blend").hidden = !["Split", "Overlay"].includes(mode);
  $("caption").textContent = drawing
    ? "Drag a rectangle"
    : {
        Split: "Photo   /   3D",
        Overlay: v + "% photo",
        Difference: "Absolute RGB error × 2",
        Original: "Listing photo",
        Render: "Frozen daylight",
      }[mode];
  $("draw").ariaPressed = String(drawing);
  regions();
}
function polygon(points) {
  if (points.length !== 4) return points;
  const [x, y, u, v] = points;
  return [x, y, u, y, u, v, x, v];
}
function regions() {
  const boundary = (p, color) =>
    `<polygon points="${polygon(p).join(" ")}" stroke="${color}" stroke-width="1.6" fill="${color}" fill-opacity=".09" vector-effect="non-scaling-stroke"/>`;
  const obj = marked?.outline ?? data.evidence[shot][2][selection];
  const view = target(shot),
    [w, h] = view.grid;
  const boxes = Object.entries(view.visible)
    .filter(([id]) => id === selection || id.startsWith(selection + "."))
    .map(([, v]) => v.box);
  let projected = "";
  if (boxes.length && ["Render", "Overlay", "Difference"].includes(mode)) {
    const left = Math.min(...boxes.map((b) => b[0])),
      top = Math.min(...boxes.map((b) => b[1]));
    const right = Math.max(...boxes.map((b) => b[0] + b[2])),
      bottom = Math.max(...boxes.map((b) => b[1] + b[3]));
    projected = boundary(
      [
        (left * 400) / w,
        (top * 300) / h,
        (right * 400) / w,
        (bottom * 300) / h,
      ],
      "#ffbd64",
    );
  }
  if (marked && version === "after") {
    projected =
      marked.render?.length && mode !== "Original"
        ? boundary(marked.render, "#ffbd64")
        : "";
  }
  $("regions").innerHTML =
    projected +
    (obj && mode !== "Render" ? boundary(obj, "#82ffcf") : "") +
    flags
      .filter((f) => f.photo === shot && f.region)
      .map((f) => boundary(f.region, "#ffad49"))
      .join("") +
    (box ? boundary(box, "#ffad49") : "");
}
function diff() {
  const canvas = $("difference"),
    a = $("original");
  canvas.width = a.naturalWidth;
  canvas.height = a.naturalHeight;
  const ctx = canvas.getContext("2d", { willReadFrequently: true });
  ctx.drawImage(a, 0, 0);
  const raw = ctx.getImageData(0, 0, canvas.width, canvas.height);
  ctx.drawImage($("render"), 0, 0);
  const model = ctx.getImageData(0, 0, canvas.width, canvas.height);
  for (let i = 0; i < raw.data.length; i++)
    if (i % 4 !== 3) raw.data[i] = 2 * Math.abs(raw.data[i] - model.data[i]);
  ctx.putImageData(raw, 0, 0);
}
async function pick(n) {
  const token = ++epoch;
  shot = n;
  marked = null;
  box = null;
  drawing = false;
  updateUrl();
  if (showingParts) showSheet(n, selection);
  $("walk").href = "walk.html?shot=" + n;
  $("title").textContent = title(n);
  $("number").textContent = "PHOTO " + pad(n) + " / 14";
  const view = target(n),
    c = view.camera,
    m = view.metrics;
  $("original").src = src(n);
  $("render").src = version + "/" + n + ".png";
  const mask = new Image();
  mask.src = version + "/" + n + "-pick.png";
  const btn = $("strip").children[n - 1];
  for (const item of $("strip").children)
    item.ariaPressed = String(item === btn);
  $("strip").scrollLeft =
    btn.offsetLeft -
    $("strip").firstChild.offsetLeft -
    $("strip").clientWidth / 2;
  $("summary").innerHTML =
    `<div class="metrics"><div>Structure<b>${percent(m.structural)}</b></div><div>Silhouette IoU<b>${percent(m.silhouette_iou)}</b></div><div>SSIM<b>${percent(m.ssim)}</b></div></div><p>${data.evidence[n][1]}</p><small>CALIBRATION · ${data.run.progress["photo." + pad(n)]?.reason ?? data.run.progress["camera." + pad(n)]?.reason ?? "unchanged"} · ${fix(c.equivalent_mm)} mm</small>`;
  const refinement = data.run.progress["refit/camera." + pad(n)];
  if (refinement)
    $("summary")
      .querySelector("small")
      .append(" · Refit " + refinement.reason);
  const degrees = (x) => fix((x * 180) / Math.PI) + "°";
  $("camera").innerHTML =
    `<p>XYZ ${list(c.position)} m · Height ${fix(c.height)} m</p><p>Yaw / pitch / roll &nbsp; ${[c.yaw, c.pitch, c.roll].map(degrees).join(" / ")}</p><p>Field ${degrees(c.horizontal)} × ${degrees(c.vertical)} · ${fix(c.equivalent_mm)} mm equivalent · ${c.confidence} confidence</p><p>Distortion ${c.distortion.status}. ${m.landmark_px ? fix(m.landmark_px) + " px RMS" : "No surveyed point correspondences"}.</p><p>${data.property.survey}</p>`;
  resize();
  paint();
  inspect();
  ids.width = 0;
  try {
    await Promise.all([
      mask.decode(),
      $("original").decode(),
      $("render").decode(),
    ]);
  } catch (e) {
    if (token === epoch)
      $("caption").textContent =
        "Image unavailable. Select this photo to retry.";
    return;
  }
  if (epoch !== token) return;
  ids.width = mask.width;
  ids.height = mask.height;
  ids.getContext("2d", { willReadFrequently: true }).drawImage(mask, 0, 0);
  diff();
}
function select(key, group = false) {
  if (group && $("granularity").value === "Room") key = registry[key].room;
  if (group && $("granularity").value === "Object")
    key =
      Object.keys(registry).find(
        (k) => registry[k].profile && (key === k || key.startsWith(k + ".")),
      ) ?? key.split(".").slice(0, 2).join(".");
  marked = null;
  selection = key;
  $("search").value = "";
  options();
  inspect();
  regions();
}
function options() {
  const query = $("search").value.trim().toLowerCase();
  $("objects").replaceChildren(
    ...Object.entries(registry)
      .filter(([id, v]) =>
        [id, v.profile?.finish ?? "", ...v.materials]
          .join(" ")
          .toLowerCase()
          .includes(query),
      )
      .map(([id]) => new Option(id, id, false, id === selection)),
  );
}
$("search").oninput = options;
$("search").onkeydown = (e) => {
  if (e.key === "Enter" && $("objects").value) select($("objects").value);
};
$("objects").onchange = () => select($("objects").value);
function inspect() {
  map();
  const r = registry[selection],
    view = target(shot);
  const matches = Object.entries(data[version]).filter(([n, v]) =>
    [...Object.keys(v.visible), ...Object.keys(data.evidence[n][2])].some((k) =>
      related(k, selection),
    ),
  );
  const history = data.run.history.filter((h) =>
    Object.keys(h.changes).some(
      (k) => related(k, selection) || r.materials.includes(k.split(".")[1]),
    ),
  );
  const seen = Object.entries(view.visible).filter(
    ([k]) => k === selection || k.startsWith(selection + "."),
  );
  const detail = view.metrics.objects[selection];
  const record = version === "after" ? r : data.base[selection];
  const profile = record.profile;
  const swatch = (rgb) =>
    `<span class="sample" style="background:rgb(${rgb.join(",")})"></span>${rgb.map(Math.round).join(" ")}`;
  const size = (box) => box.slice(-2).join(" × ");
  const change =
    detail?.position == null
      ? ""
      : ["Width", "height"]
          .map((label, j) => {
            const error =
              detail.render_box[j + 2] / detail.reference_box[j + 2] - 1;
            return label + " " + (error > 0 ? "+" : "") + percent(error);
          })
          .join(" · ");
  const tune = Object.entries(data.run.progress).filter(
    ([key]) => key.split("/")[1] === selection,
  );
  const palette = version === "after" ? state.materials : data.base_materials;
  $("object").innerHTML =
    `<h3>${selection}</h3><p>${r.category} · ${r.confidence} confidence</p>
 <p>${profile ? "Local W × H × D" : "World X × Y × Z"} · ${list(profile?.local_size ?? record.size)} m<br>Center &nbsp; ${list(record.center)} m${profile ? `<br>Yaw ${fix(profile.yaw)}° · estimated` : ""}</p>
 ${profile ? `<p>${profile.finish}</p><small>INFERRED FINISH · RGB GAIN ${list(profile.rgb_gain)}</small>` : ""}
 ${
   detail
     ? `<p><b>Photo → render</b> · ${percent(detail.score)} detail score<br>${size(detail.reference_box)} → ${size(detail.render_box)} px on ${view.grid.join(" × ")} grid<br>${change}</p>
 ${detail.reference_rgb ? `<p>Median RGB in overlap<br>${swatch(detail.reference_rgb)} → ${swatch(detail.render_rgb)}</p>` : "<p>Insufficient overlap for colour sampling</p>"}`
     : ""
 }
 <p>${r.materials.join(" · ")}</p>
 <p>${seen.reduce((a, [, b]) => a + b.pixels, 0)} visible ID pixels ${seen.length === 1 && seen[0][1].occluded != null ? " · " + percent(seen[0][1].occluded) + " occluded" : ""} ${detail ? " · " + percent(detail.iou) + " IoU" : ""}</p>
 ${detail ? `<p>Center error ${detail.position === null ? "unknown" : percent(detail.position) + " of diagonal"} · Area ratio error (log) ${fix(detail.size)} · Projected axis error ${detail.orientation === null ? "unknown" : fix((detail.orientation * 180) / Math.PI) + "°"}</p>` : ""}
 <small>PHOTO / RENDER MATCHES</small><div id="matches"></div>
 <details><summary>Evidence, constraints &amp; history</summary>
 ${profile ? `<p>${profile.locked ?? ""} Editable geometry · ${profile.fields.join(", ") || "fixed to structure"}</p>` : ""}
 ${tune.map(([key, v]) => `<p>${key.split("/")[0]} · ${v.cycles} cycles · ${v.reason}</p>`).join("")}
 <p>${r.source} · Related to ${r.related.join(", ") || r.parent || "survey"}</p>
 ${r.materials.map((m) => `<p>${m} · ${materials[m]?.[2] || "procedural"} · gain ${palette[m]?.gain || 1} · repeat ${palette[m]?.repeat || 1}</p>`).join("")}
 ${matches.map(([n]) => `<p>${pad(n)} · ${data.evidence[n][1]}</p>`).join("")}
 <p>Previous fit → ${history.length} accepted changes</p>${history.map((h) => `<p>${h.stage} · ${JSON.stringify(h.changes)}</p>`).join("")}</details>`;
  for (const [n, v] of matches) {
    const button = document.createElement("button");
    button.className = "chip";
    button.ariaPressed = String(+n === shot);
    const has = (o) => Object.keys(o).some((k) => related(k, selection));
    button.textContent =
      pad(n) +
      " " +
      (has(data.evidence[n][2]) ? "P" : "") +
      (has(v.visible) ? "R" : "");
    button.onclick = () => pick(+n);
    button.title =
      (has(data.evidence[n][2]) ? "Annotated in photo. " : "") +
      (has(v.visible) ? "Visible in 3D." : "");
    $("matches").append(button);
  }
  showFlags();
}
function coords(e) {
  const b = $("photo").getBoundingClientRect();
  return [
    Math.min(400, Math.max(0, Math.round(((e.clientX - b.x) * 400) / b.width))),
    Math.min(
      300,
      Math.max(0, Math.round(((e.clientY - b.y) * 300) / b.height)),
    ),
  ];
}
function hit([x, y]) {
  let key;
  const onPhoto =
    mode === "Original" || (mode === "Split" && x < 4 * $("blend").value);
  if (onPhoto || mode === "Difference" || mode === "Overlay") {
    const ctx = ids.getContext("2d");
    for (const [k, p] of Object.entries(data.evidence[shot][2]).reverse()) {
      const path = new Path2D("M" + polygon(p).join(" ") + "Z");
      if (ctx.isPointInPath(path, x, y)) {
        key = k;
        break;
      }
    }
  }
  if (!key && ids.width && !onPhoto) {
    const [r, g] = ids
      .getContext("2d")
      .getImageData(
        Math.floor((x * ids.width) / 400),
        Math.floor((y * ids.height) / 300),
        1,
        1,
      ).data;
    key = Object.keys(registry).find((k) => registry[k].number === r + 256 * g);
  }
  if (key) select(key, true);
  else $("caption").textContent = "Unresolved · draw a region";
}
$("photo").onpointerdown = (e) => {
  drag = coords(e);
  $("photo").setPointerCapture(e.pointerId);
};
$("photo").onpointermove = (e) => {
  if (!drag) return;
  const p = coords(e);
  if (drawing) {
    box = [...drag, ...p];
    regions();
  } else if (mode === "Split" && Math.abs(p[0] - drag[0]) > 3) {
    $("blend").value = p[0] / 4;
    paint();
  }
};
$("photo").onpointerup = (e) => {
  if (!drag) return;
  const p = coords(e);
  if (
    drawing &&
    box &&
    Math.abs(box[0] - box[2]) > 2 &&
    Math.abs(box[1] - box[3]) > 2
  )
    flag();
  else if (!drawing && Math.hypot(p[0] - drag[0], p[1] - drag[1]) < 5) hit(p);
  drag = null;
};
$("photo").onpointercancel = () => {
  drag = box = null;
  regions();
};
$("blend").oninput = paint;
$("draw").onclick = () => {
  box = null;
  drawing = !drawing;
  paint();
};
function flag() {
  $("text").value = "";
  $("flagTarget").textContent = title(shot) + " · " + selection;
  $("note").returnValue = "";
  $("note").showModal();
}
$("flag").onclick = flag;
$("note").onclose = () => {
  if ($("note").returnValue === "save") {
    flags.push({
      photo: shot,
      object: selection,
      region: box,
      note: $("text").value,
      version,
    });
    save();
  }
  drawing = false;
  box = null;
  paint();
  showFlags();
  map();
};
function showFlags() {
  $("flags").replaceChildren();
  flags.forEach((f, i) => {
    const p = document.createElement("p"),
      remove = document.createElement("button");
    p.textContent = pad(f.photo) + " · " + f.object + " · " + f.note + " ";
    remove.textContent = "Remove";
    remove.className = "chip";
    remove.onclick = () => {
      flags.splice(i, 1);
      save();
      showFlags();
      map();
      regions();
    };
    p.append(remove);
    $("flags").append(p);
  });
}
const fields = $("form").elements;
const stops = {
  structural: "Structure",
  silhouette_iou: "Silhouette IoU",
  ssim: "SSIM",
  minimum_improvement: "Minimum gain",
  patience: "Patience",
  maximum_cycles_per_stage: "Cycles per stage",
  maximum_agent_tokens: "Agent tokens",
};
for (const [key, label] of Object.entries(stops)) {
  const val =
    config.stop.similarity?.[key] ??
    config.stop.convergence?.[key] ??
    config.stop[key];
  const limit = [
    "patience",
    "maximum_cycles_per_stage",
    "maximum_agent_tokens",
  ].includes(key);
  $("stop").insertAdjacentHTML(
    "beforeend",
    `<label><input type="checkbox" name="enable_${key}" ${val != null ? "checked" : ""}> ${label}<input type="number" name="${key}" min="${limit ? 1 : 0}" ${limit ? "" : 'max="1"'} step="${limit ? 1 : 0.001}" value="${val ?? (limit ? 3 : 0.9)}"></label>`,
  );
}
for (const key of ["minimum_improvement", "patience"])
  fields["enable_" + key].onchange = (e) => {
    for (const k of ["minimum_improvement", "patience"])
      fields["enable_" + k].checked = e.target.checked;
  };
for (const key of ["photos", "rooms", "objects", "categories", "parameters"])
  fields[key].value = (config.targets[key] || []).join(", ");
fields.mode.value = config.scope.mode;
fields.locked.value = config.scope.locked.join(", ");
fields.include_children.checked = config.targets.include_children;
fields.protect_other_views.checked = config.scope.protect_other_views;
$("target").onclick = () => {
  fields.photos.value = shot;
  fields.objects.value = selection;
};
$("settings").onclick = () => {
  $("pending").textContent =
    flags.length + " local flags · Regions use the 400 × 300 photo grid.";
  $("options").showModal();
};
$("form").onsubmit = (e) => {
  e.preventDefault();
  const params = (k) =>
    fields[k].value
      .split(",")
      .map((s) => s.trim())
      .filter(Boolean);
  const mode = fields.mode.value;
  const targets = {
    photos: params("photos").map(Number),
    objects: params("objects"),
    rooms: params("rooms"),
    categories: params("categories"),
    parameters: params("parameters"),
    include_children: fields.include_children.checked,
    regions: {},
  };
  for (const f of flags) if (f.region) targets.regions[f.photo] = f.region;
  if (mode === "strict" && !targets.parameters.length)
    return alert("Enter at least one editable parameter for strict scope.");
  const stop = {};
  for (const k in stops)
    if (fields["enable_" + k].checked) {
      const dst = k.startsWith("maximum_")
        ? stop
        : ["minimum_improvement", "patience"].includes(k)
          ? (stop.convergence ??= {})
          : (stop.similarity ??= {});
      dst[k] = +fields[k].value;
    }
  if (!Object.keys(stop).length) return alert("Enable a stopping condition.");
  config = {
    property: 1018,
    targets,
    scope: {
      mode,
      allow_related_changes: mode === "related",
      locked: params("locked"),
      protect_other_views: fields.protect_other_views.checked,
    },
    stop,
  };
  save();
  const link = document.createElement("a");
  link.href = URL.createObjectURL(
    new Blob([JSON.stringify({ ...config, flags }, null, 2)], {
      type: "application/json",
    }),
  );
  link.download = "villa-jambo-review.json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
  $("options").close();
};
for (const b of document.querySelectorAll(".close"))
  b.onclick = () => b.closest("dialog").close();
$("results").onclick = () => {
  $("table").innerHTML =
    `<p>Photo / before / after · ${data.run.history.length} accepted changes · ${data.run.tokens} adapter tokens</p>
 <p>Before uses the previous fit on the corrected geometry. After shows this tuning run. In Overlay, green marks the photo and amber marks the rendered bounds.</p>
 <details><summary>Tuning rounds and stop reasons</summary>${Object.entries(
   data.run.progress,
 )
   .filter(([k]) => !k.startsWith("camera"))
   .map(([k, v]) => `<p>${k} · ${v.cycles} cycles · ${v.reason}</p>`)
   .join("")}</details>
 <p>Dimensions and finishes are estimates. Silhouettes use approximate annotated regions. Shadow and reflection scores are image proxies. Unannotated objects need confirmation.</p>`;
  for (const i of data.property.order) {
    const m = (key) =>
      [data.before[i].metrics[key], data.after[i].metrics[key]]
        .map(percent)
        .join(" → ");
    const a = data.after[i].metrics;
    const disjoint = Object.entries(a.objects)
      .filter(
        ([k, v]) => registry[k].profile && v.position !== null && v.iou === 0,
      )
      .map(([k]) => k);
    const photoRun = data.run.progress["photo." + pad(i)];
    const item = records[i];
    const article = document.createElement("article");
    article.innerHTML = `<button>${pad(i)} &nbsp; ${title(i)} ↗</button> &nbsp; ${data.run.progress["photo." + pad(i)]?.reason ?? data.run.progress["camera." + pad(i)]?.reason ?? "unchanged"}<p><img loading="lazy" src="${src(i)}" alt="Photo"><img loading="lazy" src="before/${i}.png" alt="Before"><img loading="lazy" src="after/${i}.png" alt="After"></p><p>SSIM ${m("ssim")} · IoU ${m("silhouette_iou")} · Structure ${m("structural")}</p><p>Priority details ${m("detail")} · Lowest score ${m("worst_detail")}</p><p>${data.evidence[i][1]}</p>${disjoint.length ? `<p><b>No silhouette overlap</b> · ${disjoint.join(", ")}</p>` : ""}<details><summary>Measurements</summary>${Object.entries(
      a.objects,
    )
      .filter(([k]) => registry[k].profile)
      .sort((a, b) => a[1].score - b[1].score)
      .map(
        ([k, v]) =>
          `<button class="chip" data-observation="${k}">${k} · ${percent(data.before[i].metrics.objects[k].score)} → ${percent(v.score)}</button>`,
      )
      .join(
        "",
      )}${["edge", "color", "luminance", "texture", "shadow"].map((k) => `<p>${k} ${m(k)}</p>`).join("")}<p>Reflection edges ${a.reflection == null ? "unmarked" : m("reflection")}</p><p>Missing · ${a.missing.join(", ") || "none detected"}<br>Unannotated · ${a.unexpected.join(", ") || "none"}</p></details>`;
    if (photoRun) {
      const summary = document.createElement("p");
      const absent = item.parts.filter((p) =>
        p.checks?.includes("missing"),
      ).length;
      summary.textContent =
        photoRun.cycles +
        " rounds · " +
        item.parts.length +
        " marks · " +
        (item.status === "reviewed"
          ? absent + " missing or hidden"
          : "Needs review");
      article.querySelector("details").before(summary);
    }
    article.querySelector("button").onclick = () => {
      $("report").close();
      pick(i);
    };
    for (const button of article.querySelectorAll("[data-observation]"))
      button.onclick = () => {
        $("report").close();
        setView(false);
        version = "after";
        mode = "Overlay";
        pick(i);
        select(button.dataset.observation);
      };
    $("table").append(article);
  }
  $("report").showModal();
};
function updateUrl() {
  history.replaceState(
    null,
    "",
    "?shot=" + shot + "&view=" + (showingParts ? "parts" : "studio"),
  );
}
function setView(parts) {
  showingParts = parts;
  $("parts").hidden = !parts;
  $("main").hidden = parts;
  $("partsTab").ariaPressed = String(parts);
  $("studioTab").ariaPressed = String(!parts);
  updateUrl();
  if (parts) showSheet(shot, selection);
  else resize();
}
const showSheet = partsPanel(data, records, pick, (p) => {
  setView(false);
  version = "after";
  mode = "Overlay";
  pick(shot);
  select(p.object ?? "villa");
  marked = p;
  regions();
  $("caption").textContent = p.name;
  $("viewer").scrollIntoView({ block: "start" });
});
$("partsTab").onclick = () => setView(true);
$("studioTab").onclick = () => setView(false);
setView(showingParts);
$("status").hidden = true;
options();
await pick(shot);
