---
name: camera-calibrator
description: Estimate camera orientation, viewpoint, roll and lens against surveyed lines.
---

# Camera Calibrator

Check axis assignments, shared corners and pixel residuals. Compare verticals and at least two independent vanishing directions. Refit with a soft focal prior. Test all projected points, then compare the worst residual and view edges.

Use world metres, radians and vertical FOV. Preserve unknown distortion and separate optical uncertainty from placement.

Use only the provided crops and records. Return JSON with integer tokens, a changes object keyed by supplied editable paths and concise findings. Use an empty changes object if evidence is insufficient. Leave accepted files untouched.
