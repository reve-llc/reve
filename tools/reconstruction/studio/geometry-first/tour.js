import * as T from "three";
import { OrbitControls } from "./OrbitControls.js";
import { floorOcclusion } from "./renderer.js";
import { primitives } from "./shapes.js";

const el = (id) => document.getElementById(id);
const deg = Math.PI / 180;
const shapes = primitives(T);
const transform = (x, y, z, w, h, d, yaw, roll) =>
  new T.Matrix4().compose(
    new T.Vector3(x, y, z),
    new T.Quaternion().setFromEuler(
      new T.Euler(0, yaw * deg, roll * deg, "YXZ"),
    ),
    new T.Vector3(w, h, d),
  );

function build(site, scene, textures) {
  const batches = new Map();
  const floors = [],
    casters = [];
  const doors = new T.Group();
  scene.add(doors);
  const enclosed = new T.Group(),
    open = new T.Group();
  scene.add(enclosed, open);
  // Batch by primitive and layer. Opening the roof swaps the walls and glazing
  // for low sections while keeping one copy of every piece of furniture.
  function put(shape, matrix, color, group = scene, finish = "matte") {
    const id = [group.id, shape, finish].join("/");
    if (!batches.has(id)) batches.set(id, { group, shape, finish, items: [] });
    batches.get(id).items.push([matrix, color]);
    if (group === scene && finish === "matte") casters.push(matrix);
  }
  function panel(name, x, y, z, w, h, d, yaw, roll, color, map, repeat, group) {
    const tex = textures[map].clone();
    tex.wrapS = tex.wrapT = T.RepeatWrapping;
    tex.repeat.set(w / repeat, d / repeat);
    tex.needsUpdate = true;
    const mesh = new T.Mesh(
      shapes.box,
      new T.MeshStandardMaterial({ color, map: tex, roughness: 0.8 }),
    );
    if (map === "concrete_tiles") {
      // Pale travertine outside, warm stone in the bathrooms.
      mesh.material.color.setHex(name.startsWith("tile.") ? 0xe9d2ab : color);
      mesh.material.onBeforeCompile = (shader) => {
        shader.fragmentShader = shader.fragmentShader.replace(
          "#include <map_fragment>",
          "#include <map_fragment>\ndiffuseColor.rgb = mix(diffuseColor.rgb, diffuse, .61);",
        );
      };
    }
    if (group === enclosed) {
      // The ceiling is painted white on the inside of the roof.
      const underside = new T.MeshStandardMaterial({ color: 0xfffaf2 });
      mesh.material = [
        mesh.material,
        mesh.material,
        mesh.material,
        underside,
        mesh.material,
        mesh.material,
      ];
    } else if (!["ground", "terrace.lawn", "pool.base"].includes(name))
      floors.push(mesh);
    mesh.name = name;
    mesh.applyMatrix4(transform(x, y + h / 2, z, w, h, d, yaw, roll));
    mesh.receiveShadow = true;
    mesh.castShadow = group === enclosed;
    group.add(mesh);
  }
  for (const [
    name,
    [kind, x, y, z, w, h, d, yaw, roll, color, layer],
  ] of Object.entries(site.objects)) {
    if (
      layer === "floor" ||
      name === "terrace.deck" ||
      name === "terrace.lawn"
    ) {
      const grass = ["ground", "terrace.lawn"].includes(name);
      const timber = ["house", "east"].includes(name);
      panel(
        name,
        x,
        y,
        z,
        w,
        h,
        d,
        yaw,
        roll,
        grass ? 0xb5ed8b : timber ? 0xfff6df : 0xfffcf2,
        grass ? "grass_ground" : timber ? "wood_floor" : "concrete_tiles",
        grass ? 4 : timber ? 2.8 : 3,
        scene,
      );
      continue;
    }
    if (layer === "roof") {
      panel(
        name,
        x,
        y,
        z,
        w,
        h,
        d,
        yaw,
        roll,
        0xc3c2b7,
        "grey_roof_tiles_02",
        2.4,
        enclosed,
      );
      continue;
    }
    const base = transform(x, y + h / 2, z, w, h, d, yaw, roll);
    if (kind === "bed") {
      const top = name === "bedroom.bed" ? 0.78 : 0.685;
      put(
        "cushion",
        transform(
          x,
          (y + 0.28 + top) / 2,
          z,
          w * 0.995,
          top - y - 0.28,
          d * 0.935,
          yaw,
          0,
        ),
        new T.Color(0xf4eee4),
      );
    }
    const section = layer === "window" || layer === "wall";
    if (section && (layer === "wall" || kind === "door")) {
      put(
        "box",
        transform(x, y + 0.49, z, w, 0.98, d, yaw, roll),
        new T.Color(color),
        open,
      );
    }
    for (const [
      idx,
      [shape, u, t, s, width, height, depth, a, b, tone],
    ] of site.parts[kind].entries()) {
      if (kind === "bed" && idx >= 6) continue;
      const mat = base
        .clone()
        .multiply(transform(u, t, s, width, height, depth, a, b));
      const c = new T.Color(color);
      if (kind === "plant")
        c.setHex(idx < 3 ? 0xad8261 : idx % 2 ? 0x42672f : 0x658638);
      if (kind === "bed") c.setHex(idx < 6 ? 0xbfa585 : 0xfffaf1);
      if (kind === "mirror") c.setHex(0xa3b7ba);
      if (kind === "tv") c.setHex(0x252627);
      if (name.startsWith("pool.lip") || name.startsWith("pool.step"))
        c.setHex(0xf0e7d3);
      if (name === "pool.water") c.setHex(0x24acc2);
      if (
        name.startsWith("living.") &&
        ["sofa", "pillow"].includes(kind) &&
        !name.includes("pillow")
      )
        c.setHex(0x4c494e);
      const finish =
        kind === "glass" ? "glass" : name === "pool.water" ? "water" : "matte";
      put(
        shape,
        mat,
        c.multiplyScalar(tone),
        kind === "door" || name === "pull" ? doors : section ? enclosed : scene,
        finish,
      );
    }
  }

  for (const mesh of floors) {
    mesh.material.aoMap = floorOcclusion(site.objects[mesh.name], casters);
  }
  // Stagger the border planting and curve each palm frond along its length.
  function palm(x, z, h) {
    put(
      "cylinder",
      transform(x, h / 2 - 0.1, z, 0.17, h, 0.17, 0, 0),
      new T.Color(0x886744),
    );
    for (let j = 0; j < 14; j++) {
      const angle = j * 2.4,
        length = 1.3 + 0.3 * Math.sin(j),
        rise = (j % 3) * 0.27;
      for (let n = 0; n < 6; n++) {
        const f = (n + 0.5) / 6,
          r = f * length;
        put(
          "sphere",
          transform(
            x + r * Math.cos(angle),
            h - 0.1 + f * (0.9 + rise) - 1.49 * f * f,
            z - r * Math.sin(angle),
            0.47,
            0.065,
            0.46 * Math.sin(f * Math.PI),
            angle / deg,
            Math.atan((0.9 + rise - 2.98 * f) / length) / deg,
          ),
          new T.Color([0x497232, 0x638c35, 0x73984a][j % 3]),
        );
      }
    }
  }
  for (const p of [
    [-3.68, -7.86, 4.1],
    [-3.63, 4.9, 3.4],
    [3.9, -11.45, 4.5],
    [3.7, 10.85, 3.3],
    [17.8, -8.4, 4.9],
    [17.8, 10.57, 4.1],
  ])
    palm(...p);
  for (let j = 0; j < 100; j++) {
    const side = j % 4,
      along = Math.floor(j / 4);
    if (side === 1 && along >= 11 && along <= 17) continue;
    const x = side === 0 ? -4.52 : side === 1 ? 19.05 : -4 + along * 0.95;
    const z = side === 2 ? -12.26 : side === 3 ? 12.48 : -12 + along;
    put(
      "sphere",
      transform(
        x,
        0.22,
        z,
        1.18,
        0.82 + 0.4 * Math.sin(j * 5),
        1.16,
        j * 33,
        0,
      ),
      new T.Color([0x567534, 0x6f883d, 0x3d6439][j % 3]),
    );
  }
  // Break up the pool surface with a repeatable ripple pattern.
  const water = document.createElement("canvas");
  water.width = 256;
  water.height = 512;
  const ctx = water.getContext("2d");
  const pixels = ctx.createImageData(256, 512);
  for (let y = 0; y < 512; y++)
    for (let x = 0; x < 256; x++) {
      const wave =
        Math.sin(x * 0.21 + Math.cos(y * 0.45)) +
        Math.sin(y * 0.29 + Math.sin(x * 0.15 + y * 0.09));
      const light =
        180 + 24 * wave + 23 * Math.sin(x * 0.57 + y * 0.39 + wave * 3);
      pixels.data.set([light, light, light + 10, 255], (y * 256 + x) * 4);
    }
  ctx.putImageData(pixels, 0, 0);
  const materials = {
    matte: new T.MeshStandardMaterial({ roughness: 0.76 }),
    glass: new T.MeshStandardMaterial({
      transparent: true,
      opacity: 0.33,
      depthWrite: false,
    }),
    water: new T.MeshStandardMaterial({
      map: new T.CanvasTexture(water),
      roughness: 0.23,
      metalness: 0.08,
    }),
  };
  for (const { group, shape, finish, items } of batches.values()) {
    const mesh = new T.InstancedMesh(
      shapes[shape],
      materials[finish],
      items.length,
    );
    items.forEach(([m, c], i) => {
      mesh.setMatrixAt(i, m);
      mesh.setColorAt(i, c);
    });
    mesh.castShadow = finish === "matte";
    mesh.receiveShadow = true;
    group.add(mesh);
  }
  return (roof, walk) => {
    doors.visible = roof && !walk;
    enclosed.visible = roof;
    open.visible = !roof;
  };
}

async function init() {
  const canvas = document.querySelector("canvas");
  const renderer = new T.WebGLRenderer({
    canvas,
    antialias: true,
    alpha: true,
  });
  renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
  renderer.shadowMap.enabled = true;
  renderer.shadowMap.type = T.PCFShadowMap;
  renderer.shadowMap.autoUpdate = false;
  const scene = new T.Scene();
  const bounce = new T.PointLight(0xfff5e8, 0, 8, 1.65);
  scene.add(bounce);
  const camera = new T.OrthographicCamera(-1, 1, 1, -1, 0.1, 180);
  const eye = new T.PerspectiveCamera(74, 1, 0.035, 95);
  eye.rotation.order = "YXZ";
  const control = new OrbitControls(camera, canvas);
  control.maxPolarAngle = 81 * deg;
  control.minZoom = 0.48;
  control.maxZoom = 12;
  control.zoomToCursor = true;
  const target = new T.Vector3(7, 0, 0);
  const sun = new T.DirectionalLight(0xfff3d9, 2.12);
  sun.position.set(-6, 26, 10);
  sun.target.position.copy(target);
  sun.castShadow = true;
  sun.shadow.mapSize.set(2048, 2048);
  Object.assign(sun.shadow.camera, {
    left: -19,
    right: 19,
    top: 19,
    bottom: -19,
    near: 0.5,
    far: 62,
  });
  sun.shadow.camera.updateProjectionMatrix();
  sun.shadow.normalBias = 0.018;
  sun.shadow.bias = -0.00013;
  sun.shadow.radius = 3;
  scene.add(sun, sun.target, new T.HemisphereLight(0xfffaff, 0xfce6d7, 1.65));
  const site = await (await fetch("tour.json")).json();
  const textures = {};
  await Promise.all(
    ["grass_ground", "wood_floor", "concrete_tiles", "grey_roof_tiles_02"].map(
      async (name) => {
        const map = await new T.TextureLoader().loadAsync(name + ".webp");
        map.colorSpace = T.SRGBColorSpace;
        map.anisotropy = 4;
        textures[name] = map;
      },
    ),
  );
  const roof = build(site, scene, textures);
  let mode = "cut",
    index = 0;
  const menu = el("rooms");
  const pins = [];
  const illustrated = (i) => i > 0 && !site.rooms[i][4].length;
  site.rooms.forEach(([name, x, z], i) => {
    const label = name + (illustrated(i) ? " *" : "");
    menu.add(new Option(label, i));
    if (!i) return;
    const button = document.createElement("button");
    button.textContent = label;
    button.onclick = () => focus(i);
    el("pins").append(button);
    pins.push({ button, point: new T.Vector3(x, 1, z), id: i });
  });
  function draw() {
    if (mode === "walk") {
      bounce.position.copy(eye.position);
      bounce.position.y = 2.45;
    }
    renderer.render(scene, mode === "walk" ? eye : camera);
    const bounds = [];
    for (const { button, point, id } of pins) {
      button.hidden = true;
      if (
        mode === "walk" ||
        index ||
        el("pins").hidden ||
        (mode === "roof" && ![1, 2, 15, 16].includes(id))
      )
        continue;
      const p = point.clone().project(camera);
      const x = ((p.x + 1) * canvas.clientWidth) / 2,
        y = ((1 - p.y) * canvas.clientHeight) / 2 - 10;
      button.hidden = false;
      const w = button.offsetWidth / 2;
      button.hidden =
        x < w ||
        x > canvas.clientWidth - w ||
        y < 32 ||
        y > canvas.clientHeight - 60 ||
        bounds.some(
          ([px, py, pw]) =>
            Math.abs(x - px) < w + pw + 4 && Math.abs(y - py) < 33,
        );
      if (!button.hidden) {
        bounds.push([x, y, w]);
        button.style.left = x + "px";
        button.style.top = y + "px";
      }
    }
  }
  function resize() {
    const w = canvas.clientWidth,
      h = canvas.clientHeight;
    if (!w || !h) return;
    renderer.setSize(w, h, false);
    eye.aspect = w / h;
    eye.fov = w < h ? 94 : 74;
    eye.updateProjectionMatrix();
    const scale = 16 / Math.min(w, h - 52);
    Object.assign(camera, {
      left: -w * scale,
      right: w * scale,
      top: (h - 52) * scale,
      bottom: -(h + 52) * scale,
    });
    camera.updateProjectionMatrix();
    draw();
  }
  function focus(i) {
    index = i;
    menu.value = i;
    const [, x, z, span, photos] = site.rooms[i];
    if (i && mode === "roof") mode = "cut";
    const walk = mode === "walk";
    roof(mode === "roof" || walk, walk);
    bounce.intensity = walk ? 4.7 : 0;
    control.enabled = !walk;
    scene.background = walk ? new T.Color(0xc6e1ef) : null;
    el("steps").hidden = !walk;
    el("minus").hidden = el("plus").hidden = walk;
    if (walk) {
      const [ex, ez] = site.eyes[i];
      eye.position.set(ex, 1.55, ez);
      eye.lookAt(x, 0.97, z);
    }
    for (const id of ["cut", "plan", "roof", "walk"])
      el(id).setAttribute("aria-pressed", id === mode);
    el("labels").hidden = walk || !!i;
    renderer.shadowMap.needsUpdate = true;
    control.target.set(x, 0.35, z);
    const offset =
      mode === "plan"
        ? [0, 1, 0.00001]
        : mode === "roof"
          ? [-0.91, 0.72, 0.48]
          : [-0.51, 1, 0.43];
    camera.position
      .copy(control.target)
      .add(new T.Vector3(...offset).setLength(60));
    camera.zoom =
      32 /
      (i
        ? span * 1.15
        : mode === "plan"
          ? 29
          : Math.max(
              span,
              36 * Math.min(1, canvas.clientHeight / canvas.clientWidth),
            ));
    camera.updateProjectionMatrix();
    control.update();
    el("description").textContent = !i
      ? "Drag to rotate. Pinch or scroll to zoom. Choose a label or use the room menu to explore."
      : illustrated(i)
        ? "The listing mentions this space. Its location and furnishings are illustrative."
        : "Compare the fixed camera study with the listing photo. The cutaway combines separate room models.";
    if (walk)
      el("description").textContent =
        "Drag to look around. Move with WASD or the step buttons. Select another space to jump there.";
    if (walk) canvas.focus({ preventScroll: true });
    el("photos").replaceChildren();
    for (const n of i ? photos : [1, 10]) {
      const a = document.createElement("a"),
        im = new Image();
      const code = String(n).padStart(2, "0");
      a.href = "index.html?photo=" + n;
      im.src = "1018-" + code + ".webp";
      im.alt = "";
      a.append(im, "Compare photo " + code + " ↗");
      el("photos").append(a);
    }
    draw();
  }
  control.addEventListener("change", draw);
  control.addEventListener("start", () => {
    if (mode === "plan") {
      mode = "cut";
      el("plan").setAttribute("aria-pressed", "false");
      el("cut").setAttribute("aria-pressed", "true");
    }
  });
  menu.onchange = () => focus(Number(menu.value));
  el("prev").onclick = () => focus((index + menu.length - 1) % menu.length);
  el("next").onclick = () => focus((index + 1) % menu.length);
  for (const id of ["cut", "plan", "roof", "walk"])
    el(id).onclick = () => {
      mode = id;
      focus(id === "roof" ? 0 : index);
    };
  el("labels").onclick = () => {
    el("pins").hidden = !el("pins").hidden;
    el("labels").setAttribute("aria-pressed", !el("pins").hidden);
    draw();
  };
  el("reset").onclick = () => {
    mode = "cut";
    focus(0);
  };
  for (const [id, step] of [
    ["plus", 1.25],
    ["minus", 0.8],
  ])
    el(id).onclick = () => {
      camera.zoom = T.MathUtils.clamp(
        camera.zoom * step,
        control.minZoom,
        control.maxZoom,
      );
      camera.updateProjectionMatrix();
      draw();
    };
  // Slide along partition faces. Low furniture can be crossed to inspect
  // tight spaces. Windows facing the terrace act as open sliding doors.
  const walls = Object.entries(site.objects)
    .filter(
      ([key, r]) =>
        r[10] === "wall" ||
        (r[0] === "window" && !["window.2.52", "window.6.42"].includes(key)),
    )
    .map(([, r]) => r);
  function blocked(x, z) {
    if (x < -4.55 || x > 19.2 || z < -12.3 || z > 12.6) return true;
    return walls.some(
      ([, cx, , cz, w, , d, yaw]) =>
        Math.abs(x - cx) < (yaw ? d : w) / 2 + 0.12 &&
        Math.abs(z - cz) < (yaw ? w : d) / 2 + 0.12,
    );
  }
  function step(key) {
    const angle =
      eye.rotation.y +
      { w: 0, s: Math.PI, a: Math.PI / 2, d: -Math.PI / 2 }[key];
    const pos = eye.position;
    for (let j = 0; j < 5; j++) {
      const x = pos.x - 0.08 * Math.sin(angle),
        z = pos.z - 0.08 * Math.cos(angle);
      if (!blocked(x, pos.z)) pos.x = x;
      if (!blocked(pos.x, z)) pos.z = z;
    }
    draw();
  }
  for (const b of el("steps").querySelectorAll("button"))
    b.onclick = () => step(b.dataset.key);
  let drag;
  canvas.addEventListener("pointerdown", (e) => {
    if (mode !== "walk") return;
    canvas.setPointerCapture(e.pointerId);
    drag = e;
  });
  canvas.addEventListener("lostpointercapture", () => {
    drag = null;
  });
  canvas.addEventListener("pointermove", (e) => {
    if (!drag || mode !== "walk" || e.pointerId !== drag.pointerId) return;
    eye.rotation.y += (e.clientX - drag.clientX) * 0.005;
    eye.rotation.x = T.MathUtils.clamp(
      eye.rotation.x + (e.clientY - drag.clientY) * 0.005,
      -1.35,
      1.35,
    );
    drag = e;
    draw();
  });
  canvas.onkeydown = (e) => {
    if (mode === "walk") {
      const key = e.key.toLowerCase();
      if (["w", "s", "a", "d"].includes(key)) step(key);
      else if (e.key === "ArrowLeft") eye.rotation.y += 0.17;
      else if (e.key === "ArrowRight") eye.rotation.y -= 0.17;
      else if (e.key === "ArrowUp") step("w");
      else if (e.key === "ArrowDown") step("s");
      else return;
      e.preventDefault();
      draw();
      return;
    }
    if (!["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(e.key))
      return;
    e.preventDefault();
    if (e.key === "ArrowLeft" || e.key === "ArrowRight")
      control.rotateLeft(e.key === "ArrowLeft" ? 0.2 : -0.2);
    else control.rotateUp(e.key === "ArrowUp" ? 0.2 : -0.2);
  };
  resize();
  new ResizeObserver(resize).observe(canvas);
  const photo = Number(new URLSearchParams(location.search).get("photo"));
  focus(
    Math.max(
      0,
      site.rooms.findIndex((r) => r[4].includes(photo)),
    ),
  );
  el("loading").hidden = true;
  document.body.dataset.ready = "true";
}
init().catch((error) => {
  el("loading").textContent =
    "Couldn’t load the 3D model. Use Compare photos to explore the villa.";
  console.error(error);
});
