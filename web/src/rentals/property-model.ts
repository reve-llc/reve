import {
  Box3, DirectionalLight, HemisphereLight, Mesh, PerspectiveCamera, Scene,
  Sphere, Texture, WebGLRenderer,
} from "three";
import { OrbitControls } from "three/addons/controls/OrbitControls.js";
import { GLTFLoader } from "three/addons/loaders/GLTFLoader.js";

// Loaded only when a guest opens a model. The dialog owns the request and GPU resources.
export async function openModel(canvas: HTMLCanvasElement, url: string, signal: AbortSignal) {
  const response = await fetch(url, { signal });
  if (!response.ok) throw new Error("Model unavailable");
  const { scene: model } = await new GLTFLoader().parseAsync(await response.arrayBuffer(), "");
  function disposeModel() {
    model.traverse(item => {
      if (!(item instanceof Mesh)) return;
      item.geometry.dispose();
      for (const material of [item.material].flat()) {
        for (const value of Object.values(material)) {
          if (value instanceof Texture) {
            value.dispose();
            if (typeof ImageBitmap !== "undefined" && value.image instanceof ImageBitmap) value.image.close();
          }
        }
        material.dispose();
      }
    });
  }
  if (signal.aborted) return disposeModel();
  signal.addEventListener("abort", disposeModel, { once: true });

  const { center, radius } = new Box3().setFromObject(model).getBoundingSphere(new Sphere());
  if (!Number.isFinite(radius) || radius <= 0) throw new Error("Empty model");
  model.position.sub(center);

  const scene = new Scene();
  const sun = new DirectionalLight(0xfff0dc, 2.2);
  sun.position.set(4, 7, 3);
  scene.add(model, sun, new HemisphereLight(0xfffcf2, 0xb4aea3, 2));
  const renderer = new WebGLRenderer({ canvas, antialias: true, alpha: true });
  renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
  const camera = new PerspectiveCamera(40, 1, radius / 1000, radius * 50);
  const controls = new OrbitControls(camera, canvas);
  controls.minDistance = radius * 0.05;
  controls.maxPolarAngle = Math.PI / 2;
  const draw = () => renderer.render(scene, camera);

  function fit() {
    const { clientWidth: width, clientHeight: height } = canvas;
    if (!width || !height) return;
    renderer.setSize(width, height, false);
    camera.aspect = width / height;
    camera.updateProjectionMatrix();
    // Fit the bounding sphere to the narrower field of view, including on portrait phones.
    const halfAngle = Math.atan(Math.tan(camera.fov * Math.PI / 360) * Math.min(1, camera.aspect));
    const distance = 1.06 * radius / Math.sin(halfAngle);
    controls.maxDistance = distance * 2;
    controls.target.set(0, 0, 0);
    camera.position.set(1, 0.9, 1.5).setLength(distance);
    controls.update();
    controls.saveState();
    draw();
  }

  window.addEventListener("keydown", event => {
    if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    switch (event.key) {
      case "ArrowLeft": controls.rotateLeft(Math.PI / 12); break;
      case "ArrowRight": controls.rotateLeft(-Math.PI / 12); break;
      case "ArrowUp": controls.rotateUp(Math.PI / 12); break;
      case "ArrowDown": controls.rotateUp(-Math.PI / 12); break;
      default: return;
    }
    event.preventDefault();
  }, { signal });

  const observer = new ResizeObserver(fit);
  signal.addEventListener("abort", () => {
    observer.disconnect();
    controls.removeEventListener("change", draw);
    controls.dispose();
    renderer.dispose();
  }, { once: true });
  fit();
  observer.observe(canvas);
  controls.addEventListener("change", draw);
  return controls;
}
