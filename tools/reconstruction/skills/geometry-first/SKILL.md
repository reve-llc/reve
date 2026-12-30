---
name: geometry-first
description: Reconstruct Villa Jambo from the source photographs, evaluate independent geometry and reconcile it into one editable scene before tuning appearance.
---

# Geometry first

Work in `tools/reconstruction`. Follow the setup in the [studio guide](../../README.md). Keep the comparison inputs at revision `8001003`. Use the accepted renders only for evaluation. Do not read fitted transforms, poses, render outlines or legacy meshes when authoring geometry.

## Prepare observations

1. Assign one coordinator per photo. Begin with 4, 7, 8 and 10. Inspect the source WebP, plan, vanishing lines, landmarks and source outlines. Estimate camera position and target, eaves, ridges, openings, thresholds and floor contacts. Keep construction hypotheses and weaknesses in the view's evidence text.
2. Edit only the assigned [geometry file](../../properties/1018/geometry/). Index the original marks from one and append new observations under `extras`. Use 400 × 300 coordinates. Record an empty outline for inferred geometry. Give every repeated object a distinct stable key. Reuse a key across photos only for a physical correspondence. Use `[group, key, ...]` for collections or component observations and `[unresolved, reason]` for unknowns.
3. Use `[key, construction, x, baseY, z, width, height, depth, yaw, roll]` in metres and degrees. Roll about local Z is optional. Furniture faces +Z. The camera row gives XYZ, target XYZ and vertical field of view in degrees. Keep attached geometry in world coordinates and declare its parent in `parents`. Check the [editable unit constructions](../../pipeline/construction.py) when the shape needs correction.
4. Work from large surfaces and openings down to fittings, furniture, individual seats and accessories. Inspect every component and check that supporting surfaces still meet after a change. Never remove a source mark to improve a score.

## Run and verify

Run `npm run geometry-first`. Use `-- --rounds 7` for independent reviews or `-- --rounds 8` for the geometry lock. Repeat with the desired total after interruption. Local object agents propose corrections against depth renders. Only the coordinator accepts proposals. Check the six-object wave files and round histories in `.work/geometry-first/` if a review fails.

Require all fourteen independent reviews before reconciliation. Evaluate the shared model across every camera, including the open door in 7 and closed door in 9. Revisit conflicting identities and unsupported attachments at the source. Keep uncertain connections explicit. Never edit a sealed scene in place. Use round 9 for finishes and round 10 for lighting and verification.

Run `npm run test:geometry-first`. Check the paired depth score, worst photos, transparent surfaces, incomplete objects and registration assumptions. Inspect both browser sizes and enter the walkthrough from each camera. Publish only `dist/geometry-first/` using show-to-human. Keep private preview URLs out of Git and pull requests.
