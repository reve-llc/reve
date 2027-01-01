// Shared by the visibility pass and the walkthrough.
export function primitives(T) {
  const cushion = new T.SphereGeometry(0.5, 16, 10);
  const vertices = cushion.attributes.position.array;
  for (let i = 0; i < vertices.length; i++) {
    const x = 2 * vertices[i];
    vertices[i] = (Math.sign(x) * Math.abs(x) ** 0.36) / 2;
  }
  cushion.computeVertexNormals();
  const profile = new T.Shape();
  profile.moveTo(-0.5, -0.5);
  profile.lineTo(0.5, -0.5);
  profile.lineTo(-0.5, 0.5);
  profile.closePath();
  const gable = new T.ExtrudeGeometry(profile, {
    depth: 1,
    bevelEnabled: false,
  });
  gable.translate(0, 0, -0.5);
  return {
    gable,
    cushion,
    // Revolve a continuous ceramic rim around the open bowl.
    bowl: new T.LatheGeometry(
      [
        [0, -0.5],
        [0.43, -0.5],
        [0.48, -0.38],
        [0.5, 0.47],
        [0.49, 0.5],
        [0.455, 0.5],
        [0.446, 0.44],
        [0.422, -0.26],
        [0.38, -0.31],
        [0, -0.31],
      ].map(([x, y]) => new T.Vector2(x, y)),
      32,
    ),
    box: new T.BoxGeometry(),
    sphere: new T.SphereGeometry(0.5, 16, 10),
    cylinder: new T.CylinderGeometry(0.5, 0.5, 1, 16),
  };
}
