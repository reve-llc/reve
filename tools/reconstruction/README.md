# Villa Jambo reconstruction studio

This project runs independently of the rentals site, API and Android builds. Its only property is 1018. The importer reads the 14 WebP files already in `web/src/rentals/portfolio`. It copies them into the inspection bundle for comparison. The 3D renderer never loads those photos.

## Build and inspect

From this directory on Linux, use Node 24, Python 3.12, uv and Chrome or Chromium with WebGL 2.

```sh
npm ci
uv venv --python 3.12
uv pip install -r requirements.txt
npm run build
npm test
.venv/bin/python pipeline/parity.py
npm run studio
```

Open [the local studio](http://127.0.0.1:8087). If Vulkan is unavailable, set `SOFTWARE=1` before running the build and tests. Allow several minutes for the lighting bake and the first captures. Browser and GPU versions can cause small pixel differences. Publish only `dist/` as a static directory served over HTTP. Generated geometry, caches, snapshots, feedback jobs and checkpoints belong in `.work/` or `dist/`. Both directories are ignored.

Select a numbered camera or thumbnail. Drag the split line or adjust the overlay. Use **Results** for the per-photo changes and stop reasons. **Walk in 3D** opens the accepted pose. A swipe or keyboard movement releases the matched camera. The day, afternoon and night modes use the same geometry. The separate bath, entrance and laundry spaces are accessible through their photographs.

Click a photo polygon, rendered surface or footprint. P denotes a photo observation and R denotes a rendered match. Use the granularity control for individual components. Positions are XYZ metres, with Y up and the front of a zero-yaw camera facing −Z. Angles in JSON are radians. **Region** draws a rectangular flag. Feedback stays in this browser on this origin until exported. Use **Targets & export** to download a job. Multiple flags for one photograph remain in the job. The latest rectangle for each view supplies its numerical crop.

## Local pipeline

Run `.venv/bin/python pipeline/cli.py COMMAND` from this directory.

| Command | Effect |
| --- | --- |
| import | Regenerate the combined scene, materials and illumination from the imported walkthrough. |
| index | Build the object hierarchy and compressed per-vertex IDs. Check cached evidence against it. |
| build | Import, index, capture the baseline and accepted revision, measure and assemble the static studio. |
| render, compare | Capture and measure the versioned pair, reusing matching cached results. |
| calibrate | Start a new job and checkpoint after camera fitting. |
| optimize | Start a job, optionally with `--config FILE` and `--stage geometry` to pause after a stage. |
| resume | Continue the checkpoint with its original config. Changed inputs invalidate it. |
| review | Print the last per-camera comparison, stop reasons and accepted edits. |

New optimization jobs rotate the last checkpoint to `.work/previous.json`. The default Balanced preset starts from the imported scene. Exported review jobs start from the accepted model. The coordinator writes `.work/checkpoint.json` atomically and refreshes the studio after validation. To promote a reviewed result, retain its scene, progress, history and tokens in `properties/1018/revisions/accepted.json` and rebuild. Preserve the old revision in Git.

JSON and YAML jobs follow [the job schema](schemas/job.schema.json). An example that only tries the island width is below.

```yaml
property: 1018
targets:
  photos: [4, 8, 10]
  objects: [kitchen.island]
  parameters: [kitchen.island.width]
scope:
  mode: strict
  locked: [camera.08, lighting]
  protect_other_views: true
stop:
  convergence: {minimum_improvement: 0.002, patience: 3}
  maximum_cycles_per_stage: 8
```

- Target photos, rooms, categories, objects, components, parameters and regions. Coordinates use a 400 × 300 annotation grid scaled to the image. Strict scope requires exact parameter paths. Related scope includes linked objects and shared camera, material and lighting adjustments. Global scope considers the whole property. Locks always apply.
- Object positions are metre offsets, yaw is relative and width, height and depth are multipliers about the base center. Camera fields are x, y, z, yaw, pitch, vfov and roll. Material paths use `materials.woven.gain` or `materials.oak.repeat`. Lighting supports exposure, sun and sky multipliers.
- Omit a stop condition to disable it. All enabled similarity thresholds must pass for every targeted view and its annotated objects. A cycle cap, patience, token limit or exhausted numerical candidates can stop the search earlier. The Balanced job uses independent calibration limits for each camera and prioritizes high-area errors for the shared stages. Explicit object jobs track the selected components separately.
- Protected trials reject new missing objects, view quality drops over 0.001 and annotated IoU drops over 0.035. Main-building edits conservatively include the courtyard and connected spaces. Detached rooms have their own camera groups. Lighting and material edits check every camera. Only improvements are committed. See `pipeline/metrics.py` for the objective and `revisions/review.json` for geometry and material review notes. Clear a review when a change needs renewed inspection.

## Specialist interface

The first pass used reviewed human-readable photo annotations and local numerical search, with zero external specialist calls. The 60,000-token budget covers dispatched specialist jobs across stages. The CLI works without a model provider. The eight [role instructions](agents/) and [skills](skills/) are project-local.

For assisted runs, supply a trusted executable with `--agent /absolute/path --reserve 4096`. The adapter receives one JSON request on stdin with role, stage, instructions, local crops, existing values, editable paths and maximum tokens. It must enforce that total input and output allowance, then write one JSON response such as `{"tokens":650,"changes":{"kitchen.island.width":1.02},"findings":"End panel ends inside the reference edge."}`. The coordinator precharges each job before running up to four disjoint proposals in parallel per stage. It refunds unused reservations on success and retains interrupted reservations. It applies proposals serially through the same local comparison and rollback checks. Review jobs return findings with empty changes. No external service or agent executable is bundled.

## Evidence limits and provenance

- `engine/source/` contains the fixed legacy mesh, batch layout and licensed bundled renderer needed as inputs to the procedural generator. `engine/all.mjs` rebuilds the architecture, appliances, furniture and fixtures. `engine/bake.py` computes ambient occlusion and bounce lighting. The Three.js adapter preserves semantic vertex IDs through batching. [Asset credits and licenses](engine/assets/licenses.txt) cover Three.js, Poly Haven assets and fonts.
- The registry uses welded mesh connectivity and property-specific spatial rules. Grouped parts and bounding dimensions are estimates. The plan is a schematic with line-of-sight clipping against mapped walls. The walking collision volumes are hand-authored. Large topology changes require revisiting the map and collision bounds.
- Original observations are manually reviewed coarse polygons, including separate reflection regions. The ID pass estimates visible pixels on a 360-pixel-long-edge grid. It skips transparent shower screens and treats reflected content separately. Occlusion compares isolated and shared depth passes for substantial surfaces. Unannotated rendered objects are review candidates. Dark-region IoU and edges inside marked reflective areas approximate shadow and reflection alignment.
- Calibration uses shared architectural landmarks in views 4, 7, 8 and 10, vanishing directions, bounded lens priors and image comparisons. Missing point observations are null. The lens equivalent uses the full-frame diagonal. Zero radial distortion is a prior. Detached insets, the third bathroom and two unobserved bedrooms remain unverified.
- Full-size renders are measured on the diagnostic grid for consistency. The first Balanced pass improved mean SSIM from 0.416 to 0.427 and mean annotated silhouette IoU from 0.384 to 0.404. All views remain below the requested similarity thresholds. Open Results to inspect individual discrepancies.
