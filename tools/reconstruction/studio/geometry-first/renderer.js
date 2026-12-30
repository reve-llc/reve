import * as T from "./three.module.js";
const rad = Math.PI / 180;
const shapes = {
  box: new T.BoxGeometry(),
  sphere: new T.SphereGeometry(0.5, 16, 10),
  cylinder: new T.CylinderGeometry(0.5, 0.5, 1, 16),
};
function matrix(x, y, z, w, h, d, yaw, roll) {
  return new T.Matrix4().compose(
    new T.Vector3(x, y, z),
    new T.Quaternion().setFromEuler(
      new T.Euler(0, yaw * rad, roll * rad, "YXZ"),
    ),
    new T.Vector3(w, h, d),
  );
}
const maps = new Map();
async function texture(file) {
  if (!file) return null;
  if (!maps.has(file)) {
    const map = await new T.TextureLoader().loadAsync(file + ".webp");
    map.wrapS = map.wrapT = T.RepeatWrapping;
    map.repeat.set(file === "wood_floor" ? 4 : 2, 2);
    maps.set(file, map);
  }
  return maps.get(file);
}
export class Viewer {
  constructor(canvas) {
    this.renderer = new T.WebGLRenderer({
      canvas,
      antialias: true,
      preserveDrawingBuffer: true,
    });
    this.renderer.shadowMap.type = T.PCFShadowMap;
    this.camera = new T.PerspectiveCamera();
  }
  async load(data, view, mode) {
    const { renderer, camera } = this;
    const final = mode === "final",
      single = mode === "independent";
    if (this.scene) {
      for (const o of this.scene.children) {
        if (o.isInstancedMesh) {
          o.dispose();
          o.material.dispose();
        }
        o.shadow?.dispose();
      }
      this.env?.dispose();
    }
    const scene = (this.scene = new T.Scene());
    scene.background = new T.Color(final ? 0xe6eef4 : 0xcdd4da);
    const pose = single ? view.pose : data.lock.cameras[view.photo];
    const [x, y, z, yaw, pitch, fov, roll] = pose;
    camera.position.set(x, y, z);
    camera.rotation.set(pitch, -yaw, roll, "YXZ");
    camera.fov = fov / rad;
    camera.aspect = view.width / view.height;
    camera.near = 0.025;
    camera.far = 90;
    camera.updateProjectionMatrix();
    renderer.setSize(view.width, view.height, false);
    renderer.shadowMap.enabled = final;
    renderer.shadowMap.autoUpdate = false;
    renderer.shadowMap.needsUpdate = final;
    const objects = single
      ? view.objects
      : { ...data.lock.objects, ...(view.photo === 7 ? data.lock.open : {}) };
    const groups = new Map();
    for (const [key, [kind, a, b, c, w, h, d, angle, slope]] of Object.entries(
      objects,
    )) {
      const base = matrix(a, b + h / 2, c, w, h, d, angle, slope);
      const [rgb, file] = final ? data.finishes[key] : [0xd9d9d9, null];
      const surface =
        kind === "glass"
          ? "glass"
          : final && kind === "mirror"
            ? "mirror"
            : file || "plain";
      for (const [shape, u, v, t, W, H, D, Y, R, tone] of data.parts[kind]) {
        const id = shape + surface;
        if (!groups.has(id)) groups.set(id, { shape, surface, file, rows: [] });
        groups
          .get(id)
          .rows.push([
            base.clone().multiply(matrix(u, v, t, W, H, D, Y, R)),
            new T.Color(rgb).multiplyScalar(final ? tone : 1),
            key,
          ]);
      }
    }
    const reflecting = [];
    for (const { shape, surface, file, rows } of groups.values()) {
      const glass = surface === "glass",
        mirror = surface === "mirror";
      const material = new T.MeshStandardMaterial({
        map: await texture(file),
        roughness: mirror ? 0.13 : 0.82,
        metalness: mirror ? 0.85 : 0,
        transparent: glass,
        opacity: glass ? 0.14 : 1,
        depthWrite: !glass,
      });
      const mesh = new T.InstancedMesh(shapes[shape], material, rows.length);
      mesh.userData.keys = rows.map((r) => r[2]);
      mesh.castShadow = mesh.receiveShadow = !glass;
      rows.forEach(([m, color], i) => {
        mesh.setMatrixAt(i, m);
        mesh.setColorAt(i, color);
      });
      scene.add(mesh);
      if (mirror) reflecting.push(mesh);
    }
    const light = new T.HemisphereLight(
      0xffffff,
      final ? 0xfff4e5 : 0xb5b5b5,
      final ? 2.1 : 1.65,
    );
    scene.add(light);
    const sun = new T.DirectionalLight(0xfff9ed, final ? 1.18 : 1.65);
    sun.position.set(x + 3, y + 5, z + 2);
    sun.target.position.set(x, 0, z);
    scene.add(sun, sun.target);
    if (final) {
      const lamp = new T.SpotLight(0xfff6e6, 9, 13, 1.36, 0.8, 1.5);
      lamp.position.set(x, y + 0.38, z);
      lamp.target.position
        .copy(camera.getWorldDirection(new T.Vector3()))
        .add(camera.position);
      lamp.castShadow = true;
      lamp.shadow.bias = -0.0004;
      lamp.shadow.normalBias = 0.012;
      lamp.shadow.mapSize.set(1024, 1024);
      scene.add(lamp, lamp.target);
      if (
        Object.entries(objects).some(
          ([, o]) => o[0] === "mirror" && Math.hypot(x - o[1], z - o[3]) < 5,
        )
      ) {
        this.env = new T.WebGLCubeRenderTarget(128, {
          generateMipmaps: true,
          minFilter: T.LinearMipmapLinearFilter,
        });
        const cube = new T.CubeCamera(0.05, 30, this.env);
        cube.position.copy(camera.position);
        reflecting.forEach((m) => (m.visible = false));
        cube.update(renderer, scene);
        reflecting.forEach((m) => {
          m.visible = true;
          m.material.envMap = this.env.texture;
        });
      }
    }
    this.lights = scene.children
      .filter((o) => o.isLight)
      .map((o) => [o, o.intensity]);
    this.expose(final ? view.exposure || 1 : 1);
  }
  expose(gain) {
    for (const [light, base] of this.lights)
      light.intensity = base * gain ** 2.2;
    this.draw();
  }
  draw() {
    this.renderer.render(this.scene, this.camera);
  }
  pick(x, y) {
    const ray = new T.Raycaster();
    ray.setFromCamera({ x: 2 * x - 1, y: 1 - 2 * y }, this.camera);
    const hit = ray
      .intersectObjects(this.scene.children)
      .find((h) => h.object.userData.keys);
    return hit?.object.userData.keys[hit.instanceId];
  }
}
