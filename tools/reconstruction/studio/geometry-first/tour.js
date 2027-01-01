import * as T from "three";
import { Reflector } from "./Reflector.js";
import { OrbitControls } from "./OrbitControls.js";
import { floorOcclusion } from "./renderer.js";
import { primitives } from "./shapes.js";

const el = (id) => document.getElementById(id);
const deg = Math.PI / 180;
const shapes = primitives(T);
shapes.step = new T.CylinderGeometry(0.5, 0.5, 1, 48);
const transform = (x, y, z, w, h, d, yaw, roll) =>
  new T.Matrix4().compose(
    new T.Vector3(x, y, z),
    new T.Quaternion().setFromEuler(
      new T.Euler(0, yaw * deg, roll * deg, "YXZ"),
    ),
    new T.Vector3(w, h, d),
  );

function build(site, scene, textures, mirrors) {
  const batches = new Map();
  const floors = [],
    casters = [];
  const entrance = new T.Group(),
    service = new T.Group();
  scene.add(entrance, service);
  const enclosed = new T.Group(),
    open = new T.Group();
  scene.add(enclosed, open);
  // Batch by primitive and layer. Opening the roof swaps the walls and glazing
  // for low sections while keeping one copy of every piece of furniture.
  function put(shape, matrix, color, group = scene, finish = "matte") {
    const id = [group.id, shape, finish].join("/");
    if (!batches.has(id)) batches.set(id, { group, shape, finish, items: [] });
    batches.get(id).items.push([matrix, color]);
    if (group === scene && !["glass", "water"].includes(finish))
      casters.push(matrix);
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
        grass
          ? 0xb5ed8b
          : timber
            ? 0xfff6df
            : name === "service"
              ? 0x77767b
              : 0xfffcf2,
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
    if (kind === "mirror") {
      // The cutaway uses a tinted insert. Nearby mirrors reflect the actual
      // room from the visitor's position during a walk.
      const surface = new Reflector(new T.PlaneGeometry(w - 0.028, h - 0.028), {
        color: 0x8c8b8b,
        textureWidth: 288,
        textureHeight: 384,
        multisample: 0,
        clipBias: 0.0001,
      });
      surface.position.set(x, y + h / 2, z);
      surface.rotation.y = yaw * deg;
      surface.translateZ(d / 2 + 0.001);
      surface.visible = false;
      mirrors.push(surface);
      enclosed.add(surface);
    }
    if (kind === "glass" && name.endsWith("screen")) {
      // Expose the thin edge of the shower glass against the pale tile.
      for (const side of [-1, 1])
        put(
          "box",
          base
            .clone()
            .multiply(transform(side * 0.5, 0, 0, 0.011, 1, 1.1, 0, 0)),
          new T.Color(0x93aca7),
        );
    }
    if (name === "bedroom.coverlet") {
      put(
        "cushion",
        transform(x, y + h / 2, z, w * 1.065, h * 1.18, d * 1.04, yaw, roll),
        new T.Color(0xcfcac0),
        scene,
        "linen",
      );
      continue;
    }
    if (site.prints[name]) {
      const picture = new T.Mesh(
        new T.PlaneGeometry(w * 0.97, h * 0.97),
        new T.MeshStandardMaterial({ map: textures[name] }),
      );
      picture.position.set(x, y + h / 2, z);
      picture.rotation.y = yaw * deg;
      picture.translateZ(d / 2 + 0.001);
      picture.receiveShadow = true;
      enclosed.add(picture);
    }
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
      if (kind === "mirror") c.setHex(0x756454);
      if (kind === "tv") c.setHex(0x252627);
      if (kind === "stepladder" && idx === site.parts[kind].length - 1)
        c.setHex(0xbd3c2e);
      if (name === "entrance" && idx === 0) {
        // The door is charcoal outside and light grey inside. Use the same
        // hinge transform for the panel, inner faces and hardware.
        put(
          "box",
          base
            .clone()
            .multiply(transform(0, 0, -0.51, 0.997, 0.998, 0.026, 0, 0)),
          new T.Color(0xb6b6b3),
          entrance,
        );
      }
      if (name === "entrance" && idx > 0) {
        put(
          "box",
          base
            .clone()
            .multiply(transform(u, t, -0.54, width, height, 0.04, a, b)),
          new T.Color(0xd4d2cf),
          entrance,
        );
      }
      if (name === "pull") {
        put(
          shape,
          transform(12.91, y + h / 2, z, w, h, d, yaw, roll),
          new T.Color(0x292828),
          entrance,
        );
        for (const level of [y + 0.09, y + h - 0.09])
          put(
            "box",
            transform(x - 0.09, level, z, 0.18, 0.02, 0.02, 0, 0),
            new T.Color(0x474746),
            entrance,
          );
      }
      if (name.startsWith("pool.lip") || name.startsWith("pool.step"))
        c.setHex(0xf0e7d3);
      if (name === "pool.water") c.setHex(0x24acc2);
      if (
        name.startsWith("living.") &&
        ["sofa", "pillow"].includes(kind) &&
        !name.includes("pillow")
      )
        c.setHex(0x4c494e);
      let finish = "matte";
      if (kind === "glass" || (kind === "basketstand" && idx >= 4))
        finish = "glass";
      else if (name === "pool.water") finish = "water";
      else if (["sofa", "pillow", "rug", "curtain"].includes(kind))
        finish = "linen";
      else if (
        ["table", "drawers", "shelf", "bed"].includes(kind) ||
        name === "kitchen.top" ||
        name === "threshold"
      )
        finish = "timber";
      else if (
        ["bathB.counter", "bathC.counter", "suite.counter"].includes(name)
      )
        finish = "stone";
      else if (["tap", "oven", "hob"].includes(kind) || name === "pull")
        finish = "metal";
      put(
        name.startsWith("pool.step") && shape === "cylinder" ? "step" : shape,
        mat,
        c.multiplyScalar(tone),
        name === "entrance" || name === "pull"
          ? entrance
          : kind === "door"
            ? service
            : section
              ? enclosed
              : scene,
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
  function grain(name, strength, repeat) {
    const map = textures[name];
    map.wrapS = map.wrapT = T.RepeatWrapping;
    map.repeat.set(repeat, repeat);
    map.colorSpace = T.NoColorSpace;
    const material = new T.MeshStandardMaterial({ map, roughness: 0.77 });
    // Keep the fitted object colour while adding local variation in luminance.
    material.onBeforeCompile = (shader) => {
      shader.fragmentShader = shader.fragmentShader.replace(
        "#include <map_fragment>",
        "diffuseColor.rgb *= 1.0 + (dot(texture2D(map, vMapUv).rgb, vec3(.299, .587, .114)) - .65) * " +
          strength.toFixed(2) +
          ";",
      );
    };
    material.customProgramCacheKey = () => name;
    return material;
  }
  const materials = {
    timber: grain("fine_grained_wood", 0.9, 1.6),
    linen: grain("rough_linen", 1.8, 3),
    stone: grain("marble_01", 0.8, 1),
    metal: new T.MeshStandardMaterial({ roughness: 0.32, metalness: 0.36 }),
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
    mesh.castShadow = !["glass", "water"].includes(finish);
    mesh.receiveShadow = true;
    group.add(mesh);
  }
  return (roof, walk, openDoor = walk) => {
    service.visible = roof && !walk;
    entrance.visible = roof;
    // Rotate the panel and its handle about the same vertical line.
    const [, x, , z, width] = site.objects.entrance;
    const pivot = new T.Vector3(x, 0, z - width / 2);
    entrance.rotation.y = openDoor ? Math.PI / 2 : 0;
    entrance.position
      .copy(pivot)
      .sub(pivot.clone().applyQuaternion(entrance.quaternion));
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
  const bounce = new T.PointLight(0xfff9f0, 0, 8, 1.65);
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
  const sky = new T.HemisphereLight(0xfffaff, 0xfce6d7, 1.65);
  const terrace = new T.DirectionalLight(0xe8f5ff, 0);
  terrace.position.set(-7, 4, -2);
  scene.add(sun, sun.target, sky, terrace);
  const site = await (await fetch("tour.json")).json();
  const textures = {};
  await Promise.all(
    [
      "grass_ground",
      "wood_floor",
      "concrete_tiles",
      "grey_roof_tiles_02",
      "fine_grained_wood",
      "rough_linen",
      "marble_01",
    ].map(async (name) => {
      const map = await new T.TextureLoader().loadAsync(name + ".webp");
      map.colorSpace = T.SRGBColorSpace;
      map.anisotropy = 4;
      textures[name] = map;
    }),
  );
  await Promise.all(
    Object.entries(site.prints).map(async ([name, file]) => {
      const picture = await new T.TextureLoader().loadAsync(file);
      picture.colorSpace = T.SRGBColorSpace;
      textures[name] = picture;
    }),
  );
  const mirrors = [];
  const query = new URLSearchParams(location.search);
  const variant = query.get("variant") || "lit";
  const enhanced = site.realism && variant !== "base";
  const roof = enhanced
    ? await (
        await import("./daylight.js")
      ).detailed({
        renderer,
        scene,
        site,
        textures,
        mirrors,
        sun,
        sky,
        terrace,
        bounce,
        variant,
      })
    : build(site, scene, textures, mirrors);
  let mode = "cut",
    index = 0;
  const menu = el("rooms");
  const pins = [];
  const illustrated = (i) => i > 0 && !site.rooms[i][4].length;
  site.rooms.forEach(([name, x, z], i) => {
    const label = name + (illustrated(i) ? " · Estimate" : "");
    menu.add(new Option(label, i));
    if (!i) return;
    const button = document.createElement("button");
    button.textContent = label;
    button.classList.toggle("inferred", illustrated(i));
    button.onclick = () => focus(i);
    el("pins").append(button);
    pins.push({ button, point: new T.Vector3(x, 1, z), id: i });
  });
  // Keep the estimate visible as people walk beyond the selected room.
  function estimateLabel() {
    if (mode === "roof") return "Estimated roof and grounds";
    if (mode !== "walk")
      return illustrated(index)
        ? "Estimated room and contents"
        : "Estimated layout";
    const { x, z } = eye.position;
    if (x >= 10.5 && x <= 15.5 && z >= -7 && z < -3.5)
      return "Bedroom 2 · Estimate";
    if (x >= 6 && x <= 10.25 && z >= 8.08 && z <= 12)
      return "Bedroom 3 · Estimate";
    if (x >= 13 && x <= 19.5 && z >= -0.3 && z <= 4.7)
      return x < 15.2 || index === 2
        ? "Estimated entrance layout"
        : "Parking · Estimate";
    if (x >= -2.85 && x <= 2 && z >= 5 && z <= 8) return "Barbecue · Estimate";
    return "Estimated layout";
  }
  let doorOpen;
  function draw() {
    const note = estimateLabel();
    if (el("estimate").textContent !== note) el("estimate").textContent = note;
    if (mode === "walk") {
      const nearby = eye.position.x < 14.95;
      if (site.realism && nearby !== doorOpen) {
        doorOpen = nearby;
        roof(true, true, doorOpen);
        renderer.shadowMap.needsUpdate = true;
      }
      bounce.position.copy(eye.position);
      bounce.position.y = 2.45;
    }
    for (const surface of mirrors) {
      surface.visible =
        mode === "walk" &&
        surface.position.distanceToSquared(eye.position) < 14;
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
        (y < 58 && x - w < el("estimate").offsetWidth + 20) ||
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
    const scale = 16 / Math.max(1, Math.min(w, h - 52));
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
    bounce.intensity = walk ? 6.3 : 0;
    sky.intensity = walk ? 1.24 : 1.65;
    terrace.intensity = walk ? 1.25 : 0;
    control.enabled = !walk;
    scene.background = walk ? new T.Color(0xc6e1ef) : null;
    doorOpen = undefined;
    roof(mode === "roof" || walk, walk);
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
              Math.min(40, (36 * canvas.clientHeight) / canvas.clientWidth),
            ));
    camera.updateProjectionMatrix();
    control.update();
    el("description").textContent = !i
      ? "Drag to rotate. Pinch or scroll to zoom. Choose a label or use the room menu to explore."
      : illustrated(i)
        ? "Estimate · No photo shows this space. Its position and contents are inferred."
        : i === 13
          ? "Photos 06 and 14 may show opposite ends of this bathroom. Their connection and the room’s location are estimates."
          : i === 11
            ? "Photo 11 shows the vanity and toilet. The rest of the room and its location are estimates."
            : "Compare the camera study with the listing photo. The layout beyond the photo is estimated.";
    if (walk)
      el("description").textContent =
        (illustrated(i) ? "Estimated space · " : "") +
        "Drag to look around. Move with WASD or the step buttons. Select another space to jump there.";
    if (walk) canvas.focus({ preventScroll: true });
    el("floorplan").href = photos.length
      ? "plan.html?photo=" + photos[0]
      : "plan.html";
    el("photos").replaceChildren();
    for (const n of i ? photos : [1, 10]) {
      const a = document.createElement("a"),
        im = new Image();
      const code = String(n).padStart(2, "0");
      a.href =
        (site.realism ? "walk-review.html?photo=" : "index.html?photo=") + n;
      im.src = "1018-" + code + ".webp";
      im.alt = "";
      a.append(im, "Compare photo " + code + " ↗");
      el("photos").append(a);
    }
    if (site.realism?.materials) {
      const link = document.createElement("a");
      link.href = photos.length
        ? "items.html?photo=" + photos[0]
        : "items.html";
      link.textContent = "Inspect materials ↗";
      el("photos").append(link);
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
      if (key === "arrowleft" || key === "arrowright") draw();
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
  if (location.pathname.endsWith("/walk.html") || query.has("walk"))
    mode = "walk";
  const photo = Number(query.get("photo") || (mode === "walk" ? 10 : 0));
  focus(
    Math.max(
      0,
      site.rooms.findIndex((r) => r[4].includes(photo)),
    ),
  );
  // Start from a survey position while keeping the walk controls' responsive
  // field of view. The comparison captures retain the native camera crop.
  const start = site.realism?.eyes?.[photo];
  if (mode === "walk" && start) {
    eye.position.fromArray(start);
    eye.rotation.set(start[4], -start[3], 0, "YXZ");
    draw();
  }
  el("loading").hidden = true;
  document.body.dataset.ready = "true";
}
init().catch((error) => {
  el("loading").textContent =
    "Couldn’t load the 3D model. Use Compare photos to explore the villa.";
  console.error(error);
});
