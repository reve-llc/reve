// Adapter for the imported Three.js renderer. Keep packed draw calls intact.
// The ID pass shares positions, projection and depth testing with the beauty pass.
async function inspect(
  renderer,
  camera,
  scene,
  batches,
  materials,
  water,
  grass,
  sky,
) {
  const [registry, ids, initial] = await Promise.all([
    fetch("registry.json").then((r) => r.json()),
    fetch("ids.gz")
      .then((r) =>
        new Response(
          r.body.pipeThrough(new DecompressionStream("gzip")),
        ).arrayBuffer(),
      )
      .then((b) => new Uint16Array(b)),
    fetch("state.json").then((r) => r.json()),
  ]);
  const pass = new Ui(),
    target = new At(1, 1),
    selected = { value: 0 },
    entries = [],
    edits = new Map();
  const shader = new zt({
    side: kt,
    uniforms: { selected },
    vertexShader: `attribute float objectId; varying float code;
  void main(){code=objectId;gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);}`,
    fragmentShader: `varying float code; uniform float selected;
  void main(){
   if(selected>0. && abs(code-selected)>.5) discard;
   float depth=floor(gl_FragCoord.z*65535.);
   gl_FragColor=vec4(mod(code,256.),floor(code/256.),mod(depth,256.),floor(depth/256.))/255.;
  }`,
  });
  let offset = 0;
  function register(geometry, tag, source) {
    const count = geometry.attributes.position.count;
    const codes = tag
      ? new Uint16Array(count).fill(registry[tag].number)
      : ids.subarray(offset, (offset += count));
    geometry.setAttribute("objectId", new Gt(codes, 1));
    const mesh = new yt(geometry, shader);
    if (source) {
      source.updateMatrixWorld();
      mesh.applyMatrix4(source.matrixWorld);
    }
    pass.add(mesh);
    entries.push({ mesh, source, codes, groups: new Set(codes) });
  }
  for (const [name, geometry] of batches) {
    // Glass is a transparent layer. Pick the first opaque surface behind it.
    register(geometry);
    if (name === "mist") entries.at(-1).mesh.visible = false;
  }
  if (offset !== ids.length) throw Error("Geometry index out of sync");
  register(water.geometry, "terrace.pool.water", water);
  register(grass.geometry, "terrace.lawn", grass);
  for (const node of scene.children) {
    if (
      node.isMesh &&
      node !== sky &&
      !node.geometry.attributes.objectId &&
      !node.isReflector
    ) {
      if (node.material.uniforms?.textureMatrix) continue;
      register(node.geometry, "terrace.lanterns", node);
    }
  }
  const colors = Object.fromEntries(
    Object.entries(materials).map(([m, v]) => [m, v.color.clone()]),
  );
  // Per-assembly linear RGB reflectance corrections. Restore original
  // vertex colors on every trial, including after a rejected proposal.
  const previous = new Map();
  function apply(state) {
    const gains = new Map(
      Object.entries(state.tints ?? {}).map(([k, v]) => [
        registry[k].number,
        v,
      ]),
    );
    for (const { mesh, codes, groups, source } of entries) {
      if (
        source ||
        ![...groups].some(
          (id) => gains.get(id)?.join() !== previous.get(id)?.join(),
        )
      )
        continue;
      const g = mesh.geometry,
        color = g.attributes.color;
      const base = (g.userData.color ??= color.array.slice());
      for (let i = 0; i < codes.length; i++) {
        const scale = gains.get(codes[i]);
        for (let ch = 0; ch < 3; ch++) {
          const j = i * 3 + ch;
          color.array[j] = Math.min(
            255,
            Math.round(base[j] * (scale?.[ch] ?? 1)),
          );
        }
      }
      color.needsUpdate = true;
    }
    previous.clear();
    for (const [id, values] of gains) previous.set(id, values);

    const matrices = new Map();
    for (const [id, matrix] of Object.entries(state.transforms))
      matrices.set(registry[id].number, new Matrix(matrix));
    for (const { mesh, codes, groups, source } of entries) {
      if (
        source ||
        ![...groups].some(
          (id) =>
            matrices.get(id)?.world.elements.join() !==
            edits.get(id)?.world.elements.join(),
        )
      )
        continue;
      const g = mesh.geometry,
        { position, normal } = g.attributes;
      const orig = (g.userData.base ??= [position.clone(), normal.clone()]);
      const v = new z();
      for (let i = 0; i < codes.length; i++) {
        let m = matrices.get(codes[i]);
        v.fromBufferAttribute(orig[0], i);
        if (m) v.applyMatrix4(m.world);
        position.setXYZ(i, v.x, v.y, v.z);
        v.fromBufferAttribute(orig[1], i);
        if (m) v.transformDirection(m.normal);
        normal.setXYZ(i, v.x, v.y, v.z);
      }
      position.needsUpdate = normal.needsUpdate = true;
      g.computeBoundingBox();
      g.computeBoundingSphere();
      for (const child of scene.children)
        if (child.geometry === g)
          child.userData.bounds?.copy(g.boundingBox).expandByScalar(0.15);
    }
    edits.clear();
    for (const [id, m] of matrices) edits.set(id, m);
    for (const [name, { gain, repeat }] of Object.entries(state.materials)) {
      const m = materials[name];
      m.color.copy(colors[name]).multiplyScalar(gain);
      if (m.map) {
        if (!m.userData.privateMap) {
          m.map = m.map.clone();
          m.map.needsUpdate = true;
          m.userData.privateMap = true;
        }
        m.map.repeat.setScalar(repeat);
      }
    }
  }
  function Matrix(data) {
    this.world = camera.matrix.clone().fromArray(data);
    this.normal = this.world.clone().invert().transpose();
  }
  function pixels(width, height, id = 0) {
    target.setSize(width, height);
    selected.value = id;
    const buffer = new Uint8Array(width * height * 4);
    renderer.setRenderTarget(target);
    renderer.render(pass, camera);
    renderer.readRenderTargetPixels(target, 0, 0, width, height, buffer);
    renderer.setRenderTarget(null);
    let str = "";
    for (let i = 0; i < buffer.length; i += 8192)
      str += String.fromCharCode(...buffer.subarray(i, i + 8192));
    return btoa(str);
  }
  apply(initial);
  return { apply, pixels, initial };
}
