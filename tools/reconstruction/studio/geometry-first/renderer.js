import * as T from "./three.module.js";
const rad = Math.PI / 180;
import { primitives } from "./shapes.js";
const shapes = primitives(T);
// Map a print to the +Z face only. Keep the thin reverse and sides on
// the frame border without changing any vertices or triangle indices.
shapes.print = shapes.box.clone();
const { normal, uv } = shapes.print.attributes;
for (let i = 0; i < uv.count; i++) {
  if (normal.getZ(i) < 0.99) uv.setXY(i, 0.01, 0.5);
}
// One atlas for the end grain and the flat cabinet faces. Select by
// local face normal so the material follows the island in every camera.
shapes.cabinet = shapes.box.clone();
const cabinet = shapes.cabinet.attributes;
for (let i = 0; i < cabinet.uv.count; i++) {
  const side = Math.abs(cabinet.normal.getX(i)) > 0.5;
  cabinet.uv.setX(i, (side ? 0 : 0.5) + 0.005 + 0.49 * cabinet.uv.getX(i));
}
function matrix(x, y, z, w, h, d, yaw, roll) {
  return new T.Matrix4().compose(
    new T.Vector3(x, y, z),
    new T.Quaternion().setFromEuler(
      new T.Euler(0, yaw * rad, roll * rad, "YXZ"),
    ),
    new T.Vector3(w, h, d),
  );
}
// RGB means of the bundled maps in sampling space. The fitted tint already
// carries the pigment, so retain the grain without applying that pigment twice.
const means = {
  wood_floor: [0.2173, 0.1179, 0.0555],
  marble_01: [0.695, 0.617, 0.477],
  fine_grained_wood: [0.259, 0.189, 0.127],
  white_stucco: [0.843, 0.827, 0.815],
  rough_linen: [0.569, 0.672, 0.804],
};
const maps = new Map();
async function texture(file) {
  if (!file) return null;
  if (!maps.has(file)) {
    const map = await new T.TextureLoader().loadAsync(file + ".webp");
    // Keep full sRGB contrast on planks and use subtler modulation on finishes.
    map.colorSpace =
      file === "wood_floor" || file.startsWith("object-")
        ? T.SRGBColorSpace
        : T.NoColorSpace;
    map.anisotropy = 4;
    map.wrapS = map.wrapT = T.RepeatWrapping;
    if (file === "wood_floor") map.repeat.set(3, 3);
    maps.set(file, map);
  }
  return maps.get(file);
}
// Bake a floor-space ambient occlusion estimate from the actual construction
// pieces. Legs contribute narrow contacts while tabletops cast broader shade.
// Box top UVs correspond to local X and -Z. CanvasTexture flips V on upload.
export function floorOcclusion(floor, casters) {
  const [, x, y, z, w, h, d, yaw] = floor;
  const ppm = Math.min(130, 1536 / Math.max(w, d));
  const surface = document.createElement("canvas");
  surface.width = Math.ceil(w * ppm);
  surface.height = Math.ceil(d * ppm);
  const ctx = surface.getContext("2d");
  ctx.fillStyle = "white";
  ctx.fillRect(0, 0, surface.width, surface.height);
  const layer = surface.cloneNode(),
    pen = layer.getContext("2d");
  const origin = matrix(x, y + h, z, 1, 1, 1, yaw, 0).invert();
  const local = new T.Matrix4();
  for (const [near, far, spread, amount] of [
    [0.4, 1.05, 0.24, 0.68],
    [0.09, 0.4, 0.105, 0.64],
    [-0.25, 0.09, 0.04, 0.94],
  ]) {
    pen.clearRect(0, 0, layer.width, layer.height);
    for (const m of casters) {
      const e = local.multiplyMatrices(origin, m).elements;
      const bottom =
        e[13] - (Math.abs(e[1]) + Math.abs(e[5]) + Math.abs(e[9])) / 2;
      if (
        bottom < near ||
        bottom >= far ||
        Math.abs(e[12]) > w / 2 + 2 ||
        Math.abs(e[14]) > d / 2 + 2
      )
        continue;
      pen.setTransform(
        ppm * e[0],
        ppm * e[2],
        ppm * e[8],
        ppm * e[10],
        (w / 2 + e[12]) * ppm,
        (d / 2 + e[14]) * ppm,
      );
      pen.fillRect(-0.5, -0.5, 1, 1);
      pen.resetTransform();
    }
    ctx.globalAlpha = amount;
    ctx.filter = "blur(" + ppm * spread + "px)";
    ctx.drawImage(layer, 0, 0);
  }
  return new T.CanvasTexture(surface);
}

// A projecting wall can have exactly the same normal and brightness as the
// wall behind it. Shade real depth steps in the shell preview. Object IDs
// would also outline flush joints, including the temporary window infill.
function shellEdges(camera, width, height) {
  // Supersample colour without resolving different depths across a silhouette.
  const target = new T.WebGLRenderTarget(2 * width, 2 * height, {
    depthTexture: new T.DepthTexture(2 * width, 2 * height),
  });
  const screen = new T.Mesh(
    new T.PlaneGeometry(2, 2),
    new T.ShaderMaterial({
      uniforms: {
        surface: { value: target.texture },
        depths: { value: target.depthTexture },
        pixel: { value: new T.Vector2(1 / width, 1 / height) },
        clip: { value: new T.Vector2(camera.near, camera.far) },
      },
      vertexShader: `
        void main() { gl_Position = vec4(position.xy, 0., 1.); }
      `,
      fragmentShader: `
        #include <packing>
        uniform sampler2D surface, depths;
        uniform vec2 pixel, clip;
        float depthStep(vec2 uv, vec2 axis) {
          // Window depth is affine on each projected plane. Reject one-pixel
          // cracks at shared vertices by checking the next sample too.
          float a = texture2D(depths, uv + pixel * .25 - axis).x;
          float b = texture2D(depths, uv + pixel * .25).x;
          float c = texture2D(depths, uv + pixel * .25 + axis).x;
          float d = texture2D(depths, uv + pixel * .25 + 2. * axis).x;
          float z = perspectiveDepthToViewZ(b, clip.x, clip.y);
          float jump = abs(c - b) - max(abs(b - a), abs(d - c));
          return jump * z * z * (1. / clip.x - 1. / clip.y);
        }
        void main() {
          vec2 uv = gl_FragCoord.xy * pixel;
          vec2 dx = vec2(pixel.x, 0.), dy = vec2(0., pixel.y);
          float horizontal = max(depthStep(uv, dx), depthStep(uv, -dx));
          float vertical = max(depthStep(uv, dy), depthStep(uv, -dy));
          float edge = smoothstep(.015, .10, max(horizontal, vertical));
          gl_FragColor = vec4(texture2D(surface, uv).rgb * (1. - .38 * edge), 1.);
          #include <colorspace_fragment>
        }
      `,
    }),
  );
  screen.frustumCulled = false;
  return {
    draw(renderer, scene) {
      renderer.setRenderTarget(target);
      renderer.render(scene, camera);
      renderer.setRenderTarget(null);
      renderer.render(screen, camera);
    },
    dispose() {
      target.dispose();
      screen.geometry.dispose();
      screen.material.dispose();
    },
  };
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
    const final = mode === "final" || data.objectStudy === true,
      single = mode === "independent";
    if (this.scene) {
      for (const o of this.scene.children) {
        if (o.isReflector) {
          o.geometry.dispose();
          o.dispose();
        }
        if (o.isInstancedMesh) {
          o.dispose();
          if (o.userData.clipped) o.geometry.dispose();
          o.material.aoMap?.dispose();
          o.material.dispose();
        }
        o.shadow?.dispose();
      }
      this.env?.dispose();
    }
    const scene = (this.scene = new T.Scene());
    scene.background = new T.Color(final ? 0xe6eef4 : 0xcdd4da);
    const pose = single ? view.pose : data.lock.cameras[view.photo];
    const [x, y, z, yaw, pitch, fov, roll, dx = 0, dy = 0] = pose;
    camera.position.set(x, y, z);
    camera.rotation.set(pitch, -yaw, roll, "YXZ");
    camera.fov = fov / rad;
    camera.aspect = view.width / view.height;
    camera.near = 0.025;
    camera.far = 90;
    if (dx || dy) {
      camera.setViewOffset(
        view.width,
        view.height,
        -dx,
        -dy,
        view.width,
        view.height,
      );
    } else {
      camera.clearViewOffset();
    }
    renderer.setSize(view.width, view.height, false);
    this.edges?.dispose();
    this.edges =
      single &&
      ["shell", "openings", "furniture", "details"].includes(view.phase)
        ? shellEdges(camera, view.width, view.height)
        : null;
    renderer.toneMapping = final ? T.NeutralToneMapping : T.NoToneMapping;
    renderer.shadowMap.enabled = final;
    renderer.shadowMap.autoUpdate = false;
    renderer.shadowMap.needsUpdate = final;
    const objects = single
      ? view.objects
      : { ...data.lock.objects, ...(view.photo === 7 ? data.lock.open : {}) };
    const active = new Set(
      single && ["openings", "furniture", "details"].includes(view.phase)
        ? view.marks.filter((m) => m.phase === view.phase).map((m) => m.id)
        : [],
    );
    const cutMeshes = data.cutMeshes?.[single ? view.photo : "lock"] ?? {};
    const groups = new Map(),
      casters = [];
    for (const [key, [kind, a, b, c, w, h, d, angle, slope]] of Object.entries(
      objects,
    )) {
      const base = matrix(a, b + h / 2, c, w, h, d, angle, slope);
      const style = data.objectStudy && view.styles?.[key];
      const [rgb, file] = final
        ? [style?.color ?? data.finishes[key][0], data.finishes[key][1]]
        : [active.has(key) ? 0xa1bab8 : 0xd9d9d9, null];
      const floor =
        final &&
        (key.toLowerCase().includes("floor") || kind === "rug") &&
        w > 0.4 &&
        d > 0.4 &&
        Math.hypot(a - x, c - z) < 16;
      const casts =
        final &&
        kind !== "glass" &&
        !floor &&
        b < 2 &&
        h < 2.55 &&
        !/wall|partition|curtain|roof|floor|ceiling|pier|jamb/i.test(key);
      const surface =
        kind === "glass"
          ? "glass"
          : final && kind === "mirror"
            ? "mirror"
            : file || "plain";
      if (objects[key].length > 9) {
        if (!cutMeshes[key]) throw new Error("Missing cut mesh for " + key);
        const geometry = new T.BufferGeometry();
        geometry.setAttribute(
          "position",
          new T.Float32BufferAttribute(cutMeshes[key], 3),
        );
        geometry.computeVertexNormals();
        groups.set("hip:" + key, {
          geometry,
          surface,
          file,
          casts,
          rows: [[new T.Matrix4(), new T.Color(rgb), key]],
        });
        continue;
      }
      for (const [index, [shape, u, v, t, W, H, D, Y, R, tone]] of data.parts[
        kind
      ].entries()) {
        // Material trials only. Use the original meshes, depth and shadow casters.
        const detail = style?.detail;
        const layer = detail?.parts?.[index] ?? detail?.base;
        const part = base.clone().multiply(matrix(u, v, t, W, H, D, Y, R));
        if (casts && b < 1.2) casters.push(part);
        const id =
          shape +
          surface +
          casts +
          (floor ? key : "") +
          (layer ? JSON.stringify(layer) : "");
        if (!groups.has(id))
          groups.set(id, {
            shape:
              shape === "box" && layer?.cabinet
                ? "cabinet"
                : layer?.frontOnly && shape === "box"
                  ? "print"
                  : shape,
            surface,
            layer,
            file: layer ? layer.map : file,
            rows: [],
            casts,
            floor: floor ? objects[key] : null,
          });
        // Light passes through the woven backs. Keep the tube frames dark.
        const weave =
          (kind === "meshchair" || kind === "meshstool") && tone > 0.3;
        groups
          .get(id)
          .rows.push([
            part,
            new T.Color(layer?.color ?? rgb).multiplyScalar(
              layer?.tone ?? (final ? tone * (weave ? 2.25 : 1) : 1),
            ),
            key,
          ]);
      }
    }
    const reflecting = [];
    for (const {
      shape,
      geometry,
      surface,
      layer,
      file,
      rows,
      casts,
      floor,
    } of groups.values()) {
      const glass = surface === "glass",
        mirror = surface === "mirror";
      const material = new T.MeshStandardMaterial({
        map: await texture(file),
        aoMap: floor ? floorOcclusion(floor, casters) : null,
        roughness: layer?.roughness ?? (mirror ? 0.13 : floor ? 0.65 : 0.82),
        metalness: layer?.metalness ?? (mirror ? 0.85 : 0),
        transparent: glass,
        opacity: glass ? 0.14 : 1,
        depthWrite: !glass,
      });
      if (layer?.relief && material.map) {
        material.bumpMap = material.map;
        material.bumpScale = layer.relief;
      }
      if (means[file]) {
        const [r, g, b] = means[file];
        material.color
          .setRGB(1 / r, 1 / g, 1 / b)
          .multiplyScalar(file === "wood_floor" ? 0.53 : 0.7);
      }
      const mesh = new T.InstancedMesh(
        geometry ?? shapes[shape],
        material,
        rows.length,
      );
      mesh.userData.clipped = Boolean(geometry);
      mesh.userData.keys = rows.map((r) => r[2]);
      mesh.castShadow = casts;
      mesh.receiveShadow = !glass;
      rows.forEach(([m, color], i) => {
        mesh.setMatrixAt(i, m);
        mesh.setColorAt(i, color);
      });
      scene.add(mesh);
      if (mirror) reflecting.push(mesh);
    }
    // This doorway is visible only by reflection. Use a true plane mirror
    // so the reflected perspective follows the observer in the walkthrough.
    if (
      view.photo === 11 &&
      objects["p11.reflectedDoor"] &&
      objects["bathB.mirror"]
    ) {
      const { Reflector } = await import("./Reflector.js");
      const [, x, y, z, w, h, d, yaw, roll] = objects["bathB.mirror"];
      const surface = new Reflector(new T.PlaneGeometry(w, h), {
        textureWidth: 512,
        textureHeight: 768,
        color: 0x888888,
        clipBias: 0.0001,
      });
      surface.position.set(x, y + h / 2, z);
      surface.rotation.set(0, yaw * rad, roll * rad, "YZX");
      surface.translateZ(d / 2 + 0.0002);
      scene.add(surface);
    }
    const light = new T.HemisphereLight(
      0xffffff,
      final ? 0xfff9f1 : 0xd5d5d5,
      final ? 2.25 : 1.98,
    );
    scene.add(light);
    const sun = new T.DirectionalLight(0xf6faff, final ? 1.64 : 1.3);
    sun.position.set(x - 4, 9, z + 2);
    sun.target.position.set(x, 0, z);
    scene.add(sun, sun.target);
    if (final) {
      // Use a few broad window fills for daylight gradients. Keep them anchored
      // to the openings as the viewer moves and avoid the glare of a camera lamp.
      const distance = ([, a, , c]) => Math.hypot(x - a, z - c);
      const windows = Object.entries(objects)
        .filter(
          ([key, [kind, , , , , height]]) =>
            height > 1 && (kind === "window" || key.endsWith(".window")),
        )
        .map(([, row]) => row)
        .sort((a, b) => distance(a) - distance(b));
      for (const [, a, b, c, w, h] of windows.slice(0, 3)) {
        const fill = new T.PointLight(
          0xf5f8ff,
          Math.min(2.2, 0.73 * w * h),
          5,
          1,
        );
        fill.position.set(a, b + h * 0.65, c);
        scene.add(fill);
      }
      // Let the indirect daylight pass through the envelope. Furniture and
      // fittings cast PCF shadows onto floors, walls and one another.
      sun.castShadow = true;
      Object.assign(sun.shadow.camera, {
        left: -10,
        right: 10,
        top: 10,
        bottom: -10,
        near: 0.1,
        far: 22,
      });
      sun.shadow.camera.updateProjectionMatrix();
      sun.shadow.bias = -0.00015;
      sun.shadow.normalBias = 0.006;
      sun.shadow.radius = 4.5;
      sun.shadow.mapSize.set(2048, 2048);
      const bounce = new T.DirectionalLight(0xfffaf4, 1.1);
      bounce.position.set(x + 4, -5, z - 1);
      bounce.target.position.set(x, 1, z);
      scene.add(bounce, bounce.target);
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
    if (this.edges) this.edges.draw(this.renderer, this.scene);
    else this.renderer.render(this.scene, this.camera);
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
