"""One real specular bounce for survey marks seen only in a plane mirror."""

from copy import copy

import numpy as np
from roof_joints import frame


def reflected_ids(camera, objects, primary, mirror_key, *, glass=False):
    """Trace only front-face mirror pixels and preserve the primary camera's hits.

    Object numbers use the supplied scene order, including transparent entries.
    As in Camera.render, glass=False passes through all glazing. For a pane in
    reflection, supply the opaque scene plus the pane and pass glass=True.
    """
    mirror = objects[mirror_key]
    if mirror[0] != "mirror":
        raise ValueError(f"Expected a mirror at {mirror_key}")
    center, axes = frame(mirror)
    normal = axes[2]
    face = center + normal * mirror[6] / 2
    result = np.zeros_like(primary)
    pixels = np.flatnonzero(primary == list(objects).index(mirror_key) + 1)
    if not len(pixels):
        return result
    incoming = camera.directions[pixels].astype(float)
    origins = camera.origins[pixels].astype(float)
    cosine = incoming @ normal
    # The opaque housing's back and side faces do not reflect.
    valid = cosine < -1e-8
    distance = np.divide(
        (face - origins) @ normal, cosine, out=np.zeros_like(cosine), where=valid
    )
    points = origins + distance[:, None] * incoming
    local = (points - face) @ axes[:2].T
    valid &= (distance > 0) & np.all(abs(local) <= np.array(mirror[4:6]) / 2, axis=1)
    if not valid.any():
        return result
    reflected = incoming[valid] - 2 * cosine[valid, None] * normal
    probe = copy(camera)
    probe.shape = (len(reflected),)
    # Offset along the normal by 0.01 mm to avoid intersecting the same face.
    probe.origins = np.ascontiguousarray(points[valid] + normal * 1e-5, dtype="f")
    probe.directions = np.ascontiguousarray(reflected, dtype="f")
    result.flat[pixels[valid]] = probe.render(objects, glass=glass)
    return result
