// Installed only by the local Playwright harness. Use the walk's actual
// materials, shadow map, vertex probes and metre UVs, without listing poses.
export function inspector(T, renderer, scene, mirrors, roof, site, canvas) {
  const size = 320;
  renderer.setSize(3 * size, 2 * size, false);
  roof(true, true, false);
  mirrors.forEach((m) => (m.visible = false));
  renderer.shadowMap.needsUpdate = true;
  const cam = new T.PerspectiveCamera(36, 1, 0.001, 140);
  cam.position.set(8, 1, 1);
  renderer.render(scene, cam);
  const meshes = new Map();
  scene.traverse((m) => {
    if (m.isMesh && m.name) meshes.set(m.name, m);
  });
  const background = scene.background;
  const neutral = new T.Color(0x898d91);
  const V = (x, y, z) => new T.Vector3(x, y, z);
  return ({ name, spans, extents, members }) => {
    // Preserve material groups, including subranges on a shared draw.
    const visible = [...meshes.values()].filter((m) => m.visible);
    for (const m of visible) m.visible = false;
    const isolated = [];
    const points = [];
    const copies = [];
    for (const [key, start, count] of [...spans, ...members]) {
      let src = meshes.get(key);
      // Siblings often share one draw. Keep independent ranges on the
      // same vertex/index buffers so the last door cannot hide the rest.
      if (src.visible) {
        const copy = src.clone();
        const g = new T.BufferGeometry();
        g.attributes = src.geometry.attributes;
        g.index = src.geometry.index;
        g.groups = src.geometry.groups;
        copy.geometry = g;
        src.parent.add(copy);
        copies.push(copy);
        src = copy;
      }
      const g = src.geometry;
      g.setDrawRange(start, count);
      src.visible = true;
      src.parent.visible = true;
      isolated.push(src);
      for (let j = start; j < start + count; j += members.length ? 1 : 3) {
        const p = new T.Vector3().fromBufferAttribute(
          g.attributes.position,
          g.index.getX(j),
        );
        points.push(p);
      }
    }
    const [, x, y, z, , h, , yaw, roll] =
      site.objects[name] || Array(9).fill(0);
    const rot = new T.Euler(
      0,
      (yaw * Math.PI) / 180,
      (roll * Math.PI) / 180,
      "YXZ",
    );
    const center = V(...extents.slice(0, 3)).lerp(V(...extents.slice(3)), 0.5);
    center.y -= h / 2;
    center.applyEuler(rot).add(V(x, y + h / 2, z));
    const dims = V(...extents.slice(3)).sub(V(...extents.slice(0, 3)));
    if (members.length) {
      const bounds = new T.Box3().setFromPoints(points);
      bounds.getCenter(center);
      bounds.getSize(dims);
    }
    const radius = dims.length() / 2;
    const front = V(0, 0, 1).applyEuler(rot),
      up = V(0, 1, 0).applyEuler(rot);
    const angle = V(0.85, 0.54, 1).normalize().applyEuler(rot);
    // Aim at a real surface vertex near the upper front quarter, even
    // when the middle is an opening or the object is an annular frame.
    const aim = center
      .clone()
      .addScaledVector(up, dims.y * 0.23)
      .addScaledVector(front, dims.z * 0.5);
    if (name === "kitchen.fridge" && members.length) {
      aim.set(x, y + 0.64 * h, z).addScaledVector(front, dims.z / 2);
    }
    if (name === "kitchen.hob")
      aim.copy(center).addScaledVector(up, dims.y / 2);
    const detail = points.reduce((a, b) =>
      a.distanceToSquared(aim) < b.distanceToSquared(aim) ? a : b,
    );
    const underside = [
      "suite.shower.head",
      "p06.rainHead",
      "laundry.fan",
    ].includes(name);
    const views = [
      front,
      V(1, 0, 0).applyEuler(rot),
      front.clone().negate(),
      angle,
      underside ? V(0.35, -1, 0.46).normalize().applyEuler(rot) : angle,
      angle,
    ];
    // A view precisely along a zero-thickness sheet has no silhouette.
    // Keep the approach direction but lift the pool views and move slightly
    // off the tangent to the glass panes.
    if (name === "kitchen.hob") {
      for (const i of [0, 1, 2, 4, 5])
        views[i] = views[i].clone().addScaledVector(up, 0.62).normalize();
      views[3] = angle.clone().addScaledVector(up, 2).normalize();
    }
    if (name === "pool.water")
      for (const i of [0, 1, 2]) views[i].addScaledVector(up, 0.27).normalize();
    if (name.startsWith("pane."))
      views[1].addScaledVector(front, 0.22).normalize();
    renderer.setScissorTest(true);
    scene.background = neutral;
    for (let i = 0; i < 6; i++) {
      if (i === 5) {
        for (const m of isolated) {
          m.geometry.setDrawRange(0, Infinity);
          m.visible = false;
        }
        for (const m of copies) m.removeFromParent();
        for (const m of visible) m.visible = true;
        scene.background = background;
      }
      const origin = i === 4 ? detail : center;
      const r = i === 4 ? Math.min(0.145, radius * 0.27) : radius;
      const distance = i === 5 ? r * 4.7 : r * 3.55;
      cam.near =
        i === 5 ? distance - 1.04 * r : Math.max(0.0001, distance - r * 1.4);
      cam.far = distance + Math.max(80, 4 * r);
      cam.up.copy(up);
      cam.position.copy(origin).addScaledVector(views[i], distance);
      cam.lookAt(origin);
      cam.updateProjectionMatrix();
      const viewport = [size * (i % 3), i < 3 ? size : 0, size, size];
      renderer.setViewport(...viewport);
      renderer.setScissor(...viewport);
      renderer.render(scene, cam);
    }
    renderer.setScissorTest(false);
    return canvas.toDataURL("image/png").split(",")[1];
  };
}
