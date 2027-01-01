# Check realism in the walkable property

Run this follow-up after the shared geometry and camera study. Preserve the original ten rounds, independent comparisons and review decisions. The connected shell includes inferred walls, outdoor boundaries, gardens, upper partitions and room connections. Keep the estimate labels when walking into spaces without photo coverage.

## 9. Freeze the connected layout

Run `npm run realism` after `npm run photo:match`. The command checks the source seal, source photographs, plan revision, every footprint key and all fourteen cameras before compiling the scene. The default source is `dist/geometry-draft`. To require prior approval, pass `-- --study dist/geometry-first --require-verified`. Stop an approval run if the source is blocked. Diagnostic runs may evaluate the draft and keep all outstanding findings.

Check the seal, cameras, footprints and metre dimensions in `freeze.json`. A placement correction belongs to the camera or geometry layer. Rebuild from there before continuing. Keep the camera fixed when judging a finish.

## 10. Identify and model each physical object

Before modeling, follow the [private reference workflow](../../README.md#private-product-references-and-six-angle-checks). Inspect the registered marks for every object and part, including distant fittings, unobserved rooms and the exterior. Preserve direct photographic evidence. Follow the parent in `patterns.json` for missing details. Look up existing decisions before any research. Search only unresolved designs. Treat temporary failure as provisional. Keep the same reference when repairing a model, recovering a download or applying a newly photographed detail. Only a user request can change the selected product.

For new designs compare multiple product views, measured proportions and construction. Document what each image establishes, deviations from the villa and confidence. Use local metre dimensions and measured colors in preference to the catalogue. Lock procedural construction and a seed when a search yields no credible match. Commit the metadata and keep originals in the private archive.


Use one assembly per stable site key. `pipeline/walk_mesh.mjs` builds local shapes in metres, then applies the saved transform once. The recipe receives a box centred on X and Z with its base at local Y zero. Use the individual geometry modules for upholstery, fixtures, seating, joinery, plumbing, planting and architecture. Preserve the survey construction where no specialized recipe fits. Keep unsurveyed landscape and upper infill separate.

Inspect the bounds, triangle counts and recipe names under `villa.json` in the export. Compilation rejects missing objects, nonfinite data and assemblies extending outside the reference envelope by over 12 mm. Wall trim and the inside door pull have explicit allowances. This containment test cannot certify shape or position in a photograph.

## 11. Match physical surfaces

Check grain scale, fabric creases, shadow contact, brushed metal, glass edges and window treatments in the walk. Inspect materials in `studio/geometry-first/daylight.js`. Use the measured print crops only on the three artworks. Keep the procedural bedspread pattern and metre-scaled textures consistent across views. To isolate a problem, open the walk with `?variant=geometry` or `?variant=materials`. The standard `?variant=base` uses the simpler renderer on the same site.

### Inspect close up before lighting selection

Read one packet at a time under `objects/<key>.json` in the latest reference run. Compare the local sheet to the archived views. Inspect silhouette, rear and underside construction, support contacts, fasteners, seams, textile tension, grain direction, texture spacing and specular highlights. Check the in-place view for intersections and occlusion. A low-contrast surface may be a plain finish. Edge counts alone cannot certify realism. Correct the recipe and repeat the inspection with the same decision. Keep unresolved issues visible. Do not reduce interior or property detail to fit the listing camera distance. Leave inferred outlines disabled.

## 12. Review objects in the recorded cameras

Use `walk-review.html`. Compare one view at a time, checking at least one other angle wherever possible. The camera comparison uses the source aspect, vertical field of view, roll and principal point. **Walk from here** keeps the survey position and direction with a responsive field of view and level horizon.

Depth rays record the first opaque object through transparent panes. Reflective surfaces identify the mirror itself. A missing site key, unknown group or absent outline stays unmapped. Require 10% overlap and 80 eroded interior pixels for a color measurement. Inspect low overlap first, then color error above 0.12 on the normalized RGB scale. These thresholds prioritize work. Every observation still requires visual judgment. Inspect `no-measurement.json` for objects with no reliable match.

## 13. Test the light across the villa

Compare basic and detailed WebGL captures at all fourteen poses. Test one shared lighting setup at a time. The default run evaluates three sky and sun settings and a fourth with Cycles vertex irradiance. Use `-- --no-cycles` for a WebGL-only run. Daylight samples the actual triangle surfaces for ambient occlusion, visible sky and reflected light. Cycles also renders separate stills with up to five diffuse bounces, denoising and camera exposure. Keep stills separate from live measurements.

Use the average normalized absolute RGB error plus 0.25 times edge disagreement and 0.15 times structural dissimilarity for lighting selection. A challenger must lower the score on the ten tuning photos without increasing it on the four remaining photos (03, 10, 12 and 14). These four photos are reserved for this selection check. All fourteen can inform manual changes. Compare individual regressions, native details and the apparent quality while moving. A better average alone never approves the result.

## Handoff and stopping

Read `.work/geometry-first/realism/latest.json` for the completed run path. Give a new reviewer only its token, the targeted `queue/photo-NN-BB.json` file, the matching source photo and that render. Each packet contains up to six observations. Resolve photo and render paths against the export and run directory respectively. Reply with the token, photo, affected keys, evidence and the responsible layer. Discard stale decisions when the token changes.

Run `npm run test:realism` and inspect both browser sizes. Retain the comparison and unverified findings if the photo evidence cannot settle the result. Never overwrite the accepted geometry or declare a diagnostic walkthrough verified. Keep `dist/geometry-realism` as the comparison baseline for the material stage.

## 14. Identify the material on each part

The full run continues with the surface study. Run `npm run materials` to repeat this stage on `dist/geometry-realism/` after a material change. Keep registered cameras, geometry, UVs, light probes and exposure fixed. Use the matching `-- --study` option if the input came from a different study.

1. Read each photograph's material observations and the construction of each item. Use the most specific available evidence. Identify separate parts such as the sling, rails and feet of a chair. Check ambiguous phrases against the photo. Never infer the type of material from color alone. Keep glass, artwork and other unsupported surfaces on their existing shaders.
2. In `pipeline/item_materials.py`, resolve the observation to a plausible family and initial rendering parameters. In `studio/geometry-first/item-materials.js`, implement the surface response using the corresponding grain direction, physical repeat, relief, specular response or fine openings. The suggestions describe appearance and cannot establish exact composition.
3. Measure the overlap between the projected item and its photo outline. Sample only the visible material within that overlap, excluding the edge. Require at least 10% outline overlap, 80 interior pixels, and 25 pixels in each of two alternating 8-pixel tile sets. A text-supported material with insufficient pixels remains an unmeasured estimate. Flag overlap below 50% for placement review.
4. Use the first set to propose a change in roughness and pattern spacing. Test the second set in each camera. Compare fine texture, highlight contrast, brightness contrast and gradient strength. Require an improvement above 0.25 in every measured view with no increase in the whole-surface appearance error and at most one unit of additional RGB error. Revert the proposed family to the previous shader if a measured view loses more than two appearance units or seven RGB units against the previous walk. Recheck the assembled scene for changes from reflections. These checks screen rendering choices and do not grant geometry approval.
5. Inspect all 14 comparisons in `dist/geometry-surfaces/walk-review.html` and individual crops in `items.html`. Turn off Close-up for the sampled outline. Inspect one item at a time using the latest path in `.work/geometry-first/surfaces/latest.json` and `items/<key>.json`. Report the item, shader, cited photos, unresolved evidence and proposal. Reuse the token only for the same run. Preserve estimates and hold uncertain material decisions for review.

## 15. Review the final object and its assembly

Run the [appliance pilot and collection commands](../../README.md#review-objects-up-close) after the final shader rollback. Inspect one physical key at a time. Use its actual camera observations or its inherited sources, the private product originals and the six approach views under the selected lighting. Use the fitted assembly to check each attachment. Repeat this workflow for every remaining key regardless of visibility. Never use camera overlap or a distant silhouette to approve a close-up.

1. Read the item's entry in `.work/geometry-first/object-reviews/queue.json` and the matching `<key>/<token>.json` there. Keep the attached images and decisions private. A blocked entry needs evidence recovery or a new capture. Pending means there is no complete current verdict.
2. Require separate visual evidence for proportions, construction, material scale and lighting, physical contact and previously unseen surfaces. Check freezer alignment and grip clearance, gas burner hardware and grate supports, oven glazing and the fit of the face into its housing. An appliance assembled from several keys needs each verdict.
3. For a revision, fix the specified construction or shader with the same decision. Send placement defects back to the camera workflow. Repeat `npm run realism -- --offline` after a recipe change or `npm run materials` after a surface change. Revisit affected camera pairs and the assembled views. The new reviewer gets the previous correction. A retry on identical evidence keeps the rejection.
4. Run `npm run test:realism` for engineering checks, then `npm run review:objects -- --collect-only --require-verified` for acceptance. Missing evidence, pending work, a revision request or unresolved source geometry blocks approval. Label any earlier preview diagnostic.

For the complete walk including these finishes, publish `dist/geometry-surfaces/` with entry `walk.html`. The earlier path-traced stills show the lighting study before this stage.
