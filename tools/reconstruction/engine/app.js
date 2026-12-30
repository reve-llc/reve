import { make } from "./view.js";
const $ = (s) => document.querySelector(s),
  all = (s) => [...document.querySelectorAll(s)];
const canvas = $("canvas"),
  joy = $("#joy"),
  tour = $("#tour"),
  light = $("#light"),
  hint = $("#hint"),
  nav = all("nav button");
const { sin, cos, max, min, hypot, PI } = Math;
const clamp = (a, b, c) => max(b, min(a, c));
let engine,
  loaded = false,
  lost = false,
  restoreTimeout;
function message(t) {
  $("#veil span").textContent = t;
}
function showError(t) {
  document.body.classList.add("loading");
  message(t);
  $("#retry").hidden = false;
}
$("#retry").onclick = $("#checkGL").onclick = () => location.reload();
function setup() {
  showError("The 3D view needs WebGL 2.");
  $("#setupReason").textContent =
    "The browser couldn’t start the 3D view. WebGL 2 is built into Chrome.";
  if (!$("#setup").open) $("#setup").showModal();
}
for (const b of all(".close")) b.onclick = () => b.parentElement.close();
for (const b of all(".address button"))
  b.onclick = () => {
    const input = b.previousElementSibling;
    input.select();
    try {
      b.innerText = document.execCommand("copy") ? "Copied" : "Select";
    } catch {}
  };
canvas.addEventListener("webglcontextlost", (e) => {
  e.preventDefault();
  lost = true;
  document.body.classList.add("loading");
  message("Restoring 3D view…");
  restoreTimeout = setTimeout(
    () => showError("The browser lost the 3D view."),
    7000,
  );
});
canvas.addEventListener("webglcontextrestored", () => {
  lost = false;
  clearTimeout(restoreTimeout);
  $("#retry").hidden = true;
  if (loaded) document.body.classList.remove("loading");
});
const link = new URLSearchParams(location.search);
const cameraId = Number(link.get("shot"));
const listed = Number.isInteger(cameraId) && cameraId >= 1 && cameraId <= 14;
const match = listed
  ? (await (await fetch("poses.json")).json())[cameraId - 1]
  : null;
let matched = false;
if (match) $("#compare").href = "index.html?shot=" + cameraId;
const hours = $("#light select"),
  times = ["day", "late", "night"];
let mode = max(0, times.indexOf(link.get("light"))),
  hidden = false;
hours.selectedIndex = mode;
function sync() {
  const url = new URL(location.href);
  url.searchParams.delete("tech");
  url.searchParams.set("light", times[mode]);
  history.replaceState(null, "", url);
  $("#light span").textContent = hours.selectedOptions[0].text;
  $("#light svg").innerHTML = [
    '<circle cx="12" cy="12" r="4.5"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M19 19l-1.5-1.5M19 5l-1.5 1.5M5 19l1.5-1.5"/>',
    '<path d="M2 16h20M5 20h14M6 16a6 6 0 0 1 12 0M12 3v3M4 7l2 2M20 7l-2 2"/>',
    '<path d="M20.9 14a9 9 0 0 1-11-11 9.2 9.2 0 1 0 11 11Z"/>',
  ][mode];
  light.title = hours.selectedOptions[0].text + " · Choose time of day";
}
hours.onchange = () => {
  mode = hours.selectedIndex;
  hours.blur();
  sync();
  engine?.light(mode);
};
function clean() {
  hidden = !hidden;
  document.body.classList.toggle("clean", hidden);
}
$("#clean").onclick = clean;
$("#info").onclick = () => {
  stop();
  $("#help").showModal();
};
const poses = [
  [-2.6, 5.35, 0.56, -0.057],
  [3.05, -0.741, -2.0, 0.232],
  [7.544, 2.728, 0.814, -0.076],
  [8.675, 0.376, 3.173, 0.019],
  [7.126, -7.254, 0.297, -0.186],
];
const tourStart = [...poses[0]];
const route = [
  tourStart,
  [-0.54, 4.857, 0.425, -0.121],
  [1.22, 3.728, 0.13, -0.116],
  [1.328, 1.633, -0.29, -0.19],
  [1.35, 0.134, 0.41, -0.154],
  [2.477, -0.632, 1.271, -0.094],
  [4.119, -0.729, 1.585, -0.076],
  [5.733, -0.724, 1.693, -0.072],
  [6.885, -0.752, 2.12, -0.124],
  [7.12, 0.449, 2.737, -0.061],
  [8.461, 1.639, 3.049, -0.087],
  [8.29, 3.281, 2.401, -0.095],
  [8.25, 4.73, 2.091, -0.214],
  [8.281, 3.131, 1.389, -0.088],
  [7.864, 1.934, 0.634, -0.054],
  [7.118, 0.927, 0.293, -0.1],
  [6.968, -0.557, 0.813, -0.126],
  [7.054, -1.927, 1.23, -0.146],
  [7.159, -3.781, 1.296, -0.112],
  [7.134, -5.261, 0.754, -0.121],
  [7.177, -6.636, 0.227, -0.124],
  [7.177, -7.72, 0.435, -0.163],
  [7.181, -8.369, 1.011, -0.212],
  [7.129, -7.607, 2.102, -0.23],
  [7.126, -6.5, 2.871, -0.182],
  [7.075, -5.183, 3.657, -0.09],
  [5.633, -4.91, 4.49, -0.047],
  [4.174, -4.87, 4.156, -0.14],
  [2.377, -4.6, 3.868, -0.079],
  [1.356, -3.38, 4.173, 0.202],
  [1.303, -1.882, -2.025, 0.482],
  [1.301, -0.481, -2.223, 0.095],
  [1.303, 1.134, -2.563, -0.221],
  [1.318, 2.997, -3.344, -0.15],
  [0.978, 4.537, -4.374, -0.101],
  [-0.572, 5.227, -5.343, -0.128],
  [-2.6, 5.35, 0.56 - 2 * PI, -0.057],
];
function room(a, b) {
  if (a > 46) return "Window bathroom · provisional";
  if (a > 35) return "Front entrance";
  if (a > 25) return "Guest bathroom";
  if (a > 16) return "Laundry";
  if (a < 5.95) return "Courtyard";
  if (b < -4.38 && b > -6.94) return "Office";
  if (b < -6.94) return a > 10.55 ? "En suite" : "Bedroom";
  if (b > 1.86) return a > 7.94 ? "Kitchen" : "Dining area";
  return "Living room";
}
function interior(a, b) {
  if (a > 12.687 || b > 7.938 || b < -11.118) return null;

  if (a < 6.278) {
    if (a < 5.055)
      return b >= -6.67 &&
        b <= 7.11 &&
        ![0.756, -3.49, 4.871].some((z) => Math.abs(z - b) < 0.427)
        ? 0.074
        : null;
    if (
      [
        [-5.351, -4.594],
        [-1.123, -0.365],
        [2.102, 2.87],
        [5.554, 6.334],
      ].some(([u, v]) => b >= u && b <= v)
    )
      return 0.117;
    return null;
  }
  if (b < -6.692 && b > -7.216 && (a < 6.886 || a > 7.506)) return null;
  if (b < -6.953) {
    if (a > 10.259 && a < 10.816 && (b < -9.135 || b > -8.376)) return null;
    if (a > 9.952 && a < 10.29 && b > -8.351) return null;
    if (a > 10.52) {
      if (
        (a > 12.06 && b > -9.811) ||
        (a > 12.52 && b < -9.739) ||
        (b < -10.494 && a < 11.58) ||
        (b > -7.911 && a < 11.46)
      )
        return null;
      if (Math.abs(a - 11.667) < 0.141 && b < -9.961) return null;
      return 0.135;
    }
    if (
      (a >= 6.889 && a < 9.34 && b < -8.86) ||
      (a < 9.982 && b < -10.52) ||
      hypot(a - 7.815, b + 7.914) < 0.404 ||
      (a > 8.21 && a < 9.52 && b > -7.92) ||
      (a < 6.92 && b > -7.76)
    )
      return null;
    return 0.117;
  }
  if (
    a > 10.18 &&
    (b < -2.217 || Math.abs(b - 0.253) < 0.266 || (b > 2.392 && b < 2.922))
  )
    return null;
  if (a > 10.17 && a < 10.706 && b < 0 && (b < -1.417 || b > -0.893))
    return null;
  if (
    (a > 10.38 && a < 12.419 && b > 0.338 && b < 0.946) ||
    (a > 10.82 && b > 1.935 && b < 3.832)
  )
    return null;
  if (
    (a > 7.447 && b < -5.841) ||
    hypot(a - 8.054, b + 5.548) < 0.469 ||
    (a > 8.423 && b < -4.282 && b > -5.095)
  )
    return null;
  if (
    (a < 6.78 && b > 0.016 && b < 1.802) ||
    (a < 6.897 && b < -2.405 && b > -3.36)
  )
    return null;
  if (
    (a > 7.143 && a < 8.158 && b > -1.187 && b < -0.196) ||
    (a > 7.46 && a < 8.551 && b > -2.786 && b < -1.105)
  )
    return null;
  if (
    (a > 8.725 && a < 10.209 && b > -3.53 && b < 0.416) ||
    (a > 7.857 && a < 9.601 && b > -3.448 && b < -2.198)
  )
    return null;
  if (
    (a < 7.938 && b > 2.941 && b < 5.574) ||
    (a > 6.438 && a < 7.845 && b > 7.216)
  )
    return null;
  if (a > 8.668 && a < 11.249 && b > 3.752 && b < 5.644) return null;
  if (
    (a > 11.207 && b > 3.187 && b < 5.061) ||
    (a > 11.881 && b > 4.996) ||
    (a > 8.451 && b > 7.084)
  )
    return null;
  return 0.117;
}
let [x, z, yaw, pitch] = poses[0],
  y = 1.336,
  eye = y,
  stick = [0, 0],
  keys = new Set(),
  look = null,
  pad = null,
  walk = null,
  dist = 0,
  fov = 1.08;
function resize() {
  let ratio = innerWidth / innerHeight,
    k = min(devicePixelRatio, 2, 3000 / max(innerWidth, innerHeight));
  const ar = [1, 7, 8, 9, 10].includes(cameraId)
    ? 1280 / 853
    : cameraId === 4
      ? 1198 / 960
      : cameraId === 5
        ? 938 / 960
        : 2 / 3;
  const cw = matched ? min(innerWidth, innerHeight * ar) : innerWidth,
    ch = matched ? cw / ar : innerHeight;
  Object.assign(canvas.style, {
    width: cw + "px",
    height: ch + "px",
    margin: "auto",
  });
  engine?.size(Math.round(cw * k), Math.round(ch * k));
  fov = clamp(1.08 + 0.258 * (1.6 - ratio), 0.86, 1.45);
}
function floor(a, b) {
  if (a > 46)
    return a > 49.02 &&
      a < 50.44 &&
      b > -1.56 &&
      b < 1.45 &&
      !(a < 49.93 && b > 0.28) &&
      !(a > 49.38 && Math.abs(b + 0.93) < 0.1)
      ? 0
      : null;
  if (a > 35)
    return a > 38.67 && a < 43.54 && b > -0.71 && b < 3.92
      ? a > 41.05
        ? -0.091
        : 0
      : null;
  if (a > 25)
    return a > 29.55 &&
      a < 30.414 &&
      b > -1.317 &&
      b < 1.177 &&
      !(a < 29.961 && b > 0.438)
      ? 0
      : null;
  if (a > 16)
    return a > 18.675 && a < 21.798 && b > -0.623 && b < 1.533 ? 0 : null;
  if (a > 4.907) return interior(a, b);
  if (a < -4.12 || b > 7.115 || b < -6.67) return null;
  if (
    (b < -5.847 && a < -0.68) ||
    (a < -3.28 && b > 5.8) ||
    (a < -0.6 && b > 6.19)
  )
    return null;
  if (a < 0.904 && b > -5.2 && b < 2.565) {
    if ((a <= -3.53 && b > -4.79) || (b > 2.285 && a < -2.35)) return 0.704;
    return null;
  }
  if (b >= 2.565 && b <= 3.42 && a < -1.676) {
    if (b <= 2.786 && a < -2.28) return 0.681;
    if (b <= 3.105 && a < -1.967) return 0.46;
    return 0.232;
  }
  if (
    a > 1.91 &&
    a < 4.52 &&
    [2.704, 3.923, 6.264].some((u) => Math.abs(b - u) < 0.584)
  )
    return null;
  if (a > 1.945 && a < 4.674 && b > -3.224 && b < -1.673) return null;
  if (hypot(a - 2.927, b - 3.01) < 0.535) return null;
  for (let [cx, cz] of [
    [4.81, 0.756],
    [4.74, -3.49],
    [4.813, 4.871],
    [3.02, -6.39],
    [0.1, -6.49],
    [3.26, 7.48],
    [3.98, 7.69],
  ])
    if (hypot(a - cx, b - cz) < 0.523) return null;
  return a >= 1.14 ? 0.076 : 0;
}
function move(dx, dz) {
  const good = (a, b) => {
    let u = floor(a, b);
    return u !== null && Math.abs(u - floor(x, z)) < 0.245;
  };
  if (good(x + dx, z)) x += dx;
  if (good(x, z + dz)) z += dz;
}
let selectedRoom = null;
function mark(n) {
  selectedRoom = [
    "Courtyard",
    "Pool terrace",
    "Living room",
    "Kitchen",
    "Bedroom",
  ][n];
  nav.forEach((b, i) => b.setAttribute("aria-current", String(i === n)));
}
function stop() {
  walk = null;
  $("#tour span").textContent = "Start tour";
  $("#tour path").setAttribute("d", "M6 4l13 8-13 8z");
}
function input() {
  if (matched) {
    matched = false;
    const u = new URL(location.href);
    u.searchParams.delete("shot");
    history.replaceState(null, "", u);
    resize();
  }
  stop();
  hint.style.opacity = 0;
}
function reset(i) {
  matched = false;
  if (loaded) resize();
  $("#compare").href = "index.html?shot=" + [1, 1, 10, 8, 12][i];
  const u = new URL(location.href);
  u.searchParams.delete("shot");
  u.searchParams.set("view", nav[i].textContent.toLowerCase());
  history.replaceState(null, "", u);
  input();
  [x, z, yaw, pitch] = poses[i];
  mark(i);
  eye = i ? 1.506 : 1.336;
  y = floor(x, z) + eye;
}
nav.forEach((b, i) => (b.onclick = () => reset(i)));
function sample(t) {
  let n = min(Math.floor(t), route.length - 2),
    s = t - n;
  return route[n].map((b, k) => {
    let a = route[max(0, n - 1)][k],
      c = route[n + 1][k],
      d = route[min(route.length - 1, n + 2)][k];
    return (
      b +
      0.5 *
        s *
        (c - a + s * (2 * a - 5 * b + 4 * c - d + s * (3 * b - 3 * c + d - a)))
    );
  });
}
tour.onclick = () => {
  if (walk !== null) {
    stop();
    return;
  }
  reset(0);
  mark(-1);
  walk = 0;
  $("#tour span").textContent = "Stop tour";
  $("#tour path").setAttribute("d", "M6 5h12v14H6z");
};
function joystick(e) {
  let rect = joy.getBoundingClientRect(),
    a = e.clientX - rect.x - rect.width / 2,
    b = e.clientY - rect.y - rect.height / 2;
  const r = rect.width * 0.31,
    l = max(hypot(a, b), r);
  stick = [a / l, -b / l];
  $("#joy div").style.transform =
    "translate(" + r * stick[0] + "px," + -r * stick[1] + "px)";
}
joy.onpointerdown = (e) => {
  if (pad !== null) return;
  input();
  pad = e.pointerId;
  joy.setPointerCapture(pad);
  joystick(e);
};
joy.onpointermove = (e) => {
  if (pad === e.pointerId) joystick(e);
};
joy.onlostpointercapture = () => {
  pad = null;
  stick = [0, 0];
  $("#joy div").style.transform = "";
};
canvas.onpointerdown = (e) => {
  if (look || !loaded) return;
  canvas.setPointerCapture(e.pointerId);
  look = { id: e.pointerId, a: e.clientX, b: e.clientY, amount: 0 };
};
canvas.onpointermove = (e) => {
  if (!look || look.id !== e.pointerId) return;
  const dx = e.clientX - look.a,
    dy = e.clientY - look.b;
  look.amount += Math.abs(dx) + Math.abs(dy);
  look.a = e.clientX;
  look.b = e.clientY;
  if (look.amount < 3) return;
  input();
  const sens =
    2.42 / min(900, Math.max(430, Math.min(innerWidth, innerHeight)));
  yaw -= dx * sens;
  pitch = clamp(pitch + dy * sens, -1.42, 1.38);
};
canvas.onpointerup = (e) => {
  if (look?.id === e.pointerId && look.amount < 4 && hidden) clean();
};
canvas.onlostpointercapture = () => (look = null);
window.addEventListener("keydown", (e) => {
  if (
    !loaded ||
    e.target.tagName === "SELECT" ||
    $("dialog[open]") ||
    e.metaKey ||
    e.altKey ||
    e.ctrlKey
  )
    return;
  if (e.code === "KeyH" && !e.repeat) clean();
  if (e.code === "KeyF" && !e.repeat) toggleMeter();
  if (e.code === "Home") reset(0);
  if (/^(Arrow(Left|Right|Down|Up)|Key[WASD])$/.test(e.code)) {
    e.preventDefault();
    input();
    keys.add(e.code);
  }
});
window.onkeyup = (e) => keys.delete(e.code);
window.onblur = () => {
  keys.clear();
  look = null;
  pad = null;
  stick = [0, 0];
  $("#joy div").style.transform = "";
};
const meter = $("#meter"),
  meterButton = $("#measure");
let frames = 0,
  since = 0;
function toggleMeter(show = meter.hidden) {
  meter.hidden = !show;
  meter.textContent = "… FPS";
  meterButton.setAttribute("aria-pressed", String(show));
  meterButton.textContent = show ? "Hide frame rate" : "Show frame rate";
  frames = since = 0;
}
meterButton.onclick = () => {
  toggleMeter();
  $("#help").close();
};
toggleMeter(link.get("fps") === "1");
document.addEventListener("visibilitychange", () => {
  frames = since = 0;
});
let time = 0,
  last = 0;
function animate(now) {
  requestAnimationFrame(animate);
  if (lost || !engine) return;
  if (!meter.hidden && loaded) {
    if (!since) since = now;
    else frames++;
    if (now - since >= 1250) {
      meter.textContent = ((1000 * frames) / (now - since)).toFixed(1) + " FPS";
      since = now;
      frames = 0;
    }
  }
  let dt = min(0.19, (now - last) * 0.001);
  last = now;
  time += dt;
  if (walk !== null) {
    walk = min(route.length - 1, walk + dt * 0.597);
    [x, z, yaw, pitch] = sample(walk);
    eye = 1.336 + 0.17 * min(1, walk, route.length - 1 - walk);
    if (walk >= route.length - 1) {
      stop();
      mark(0);
    }
  } else if (!$("dialog[open]")) {
    let f =
        stick[1] +
        keys.has("KeyW") -
        keys.has("KeyS") +
        keys.has("ArrowUp") -
        keys.has("ArrowDown"),
      s = stick[0] + keys.has("KeyD") - keys.has("KeyA");
    yaw += 1.55 * dt * (keys.has("ArrowRight") - keys.has("ArrowLeft"));
    if (f || s) {
      let k = (dt * 1.58) / max(1, hypot(f, s));
      let ox = x,
        oz = z;
      for (let j = 0; j < 4; j++)
        move(
          k * 0.25 * (f * sin(yaw) + s * cos(yaw)),
          k * 0.25 * (-f * cos(yaw) + s * sin(yaw)),
        );
      dist += hypot(x - ox, z - oz);
      eye = 1.506;
      mark(-1);
    }
  }
  if (!matched) y += ((floor(x, z) ?? 0) + eye - y) * (1 - Math.exp(-dt * 11));
  const title = matched
    ? [
        "Pool terrace",
        "Shower",
        "Double vanity",
        "Dining room",
        "Laundry",
        "Guest shower",
        "Living room and entry",
        "Kitchen",
        "Front entrance",
        "Living room",
        "Guest vanity",
        "Bedroom doorway",
        "Bedroom",
        "Bathroom window",
      ][cameraId - 1]
    : (selectedRoom ?? room(x, z));
  if ($(".sub span").textContent !== title) $(".sub span").textContent = title;
  engine.draw(
    x,
    y,
    z,
    yaw,
    pitch,
    matched
      ? match[5]
      : fov +
          0.148 * clamp((x - 4.94) / 1.57, 0, 1) +
          Math.max(0, 1.366 - fov) *
            clamp(2.44 - Math.hypot(x - 3.05, z + 0.741), 0, 1) *
            clamp(cos(yaw + 2) * 1.55, 0, 1),
    matched ? 0 : time,
    matched ? match[6] : 0,
  );
  if (!loaded && !lost) {
    loaded = true;
    $(".bar div").style.width = "100%";
    requestAnimationFrame(() => {
      if (loaded) document.body.classList.remove("loading");
    });
    setTimeout(() => (hint.style.opacity = 0), 8500);
  }
}
if (matchMedia("(pointer:coarse)").matches)
  hint.innerText = "Swipe to look  ·  Drag the joystick to walk";

const start = ["lawn", "pool", "living", "kitchen", "suite"].indexOf(
  link.get("view"),
);
if (match) {
  matched = true;
  [x, y, z, yaw, pitch] = match;
  eye = y - (floor(x, z) ?? (x > 14 ? 0 : 0.117));
  mark([0, 4, 4, 3, -1, -1, 2, 3, -1, 2, -1, 4, 4, 4][cameraId - 1]);
  hint.textContent = "Photo " + cameraId + " of 14  ·  Drag to look around";
} else if (start > 0) reset(start);
sync();
try {
  engine = await make(canvas, (p) => {
    $(".bar div").style.width = 4 + 84 * p + "%";
    if (p === 1) message("Preparing the light…");
  });
  engine.light(mode);
  if (link.has("capture")) window.engine = engine;
  else resize();
  addEventListener("resize", resize);
  if (!link.has("capture")) requestAnimationFrame(animate);
} catch (e) {
  window.failure = String(e);
  console.error(e);
  if (/WebGL|context/i.test(e.message)) setup();
  else
    showError(
      "Some villa files couldn’t load. Please reconnect and try again.",
    );
}
