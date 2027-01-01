# Check realism in the walkable property

Run this follow-up after the shared geometry and camera study. Preserve the original ten rounds, independent comparisons and review decisions. The connected shell includes inferred walls, outdoor boundaries, gardens, upper partitions and room connections. Keep the estimate labels when walking into spaces without photo coverage.

## 9. Freeze the connected layout

Run `npm run realism` after `npm run photo:match`. The command checks the source seal, source photographs, plan revision, every footprint key and all fourteen cameras before compiling the scene. The default source is `dist/geometry-draft`. To require prior approval, pass `-- --study dist/geometry-first --require-verified`. Stop an approval run if the source is blocked. Diagnostic runs may evaluate the draft and keep all outstanding findings.

Check the seal, cameras, footprints and metre dimensions in `freeze.json`. A placement correction belongs to the camera or geometry layer. Rebuild from there before continuing. Keep the camera fixed when judging a finish.

## 10. Model each physical object

Use one assembly per stable site key. `pipeline/walk_mesh.mjs` builds local shapes in metres, then applies the saved transform once. The recipe receives a box centred on X and Z with its base at local Y zero. Use the individual geometry modules for upholstery, fixtures, seating, joinery, plumbing, planting and architecture. Preserve the survey construction where no specialized recipe fits. Keep unsurveyed landscape and upper infill separate.

Inspect the bounds, triangle counts and recipe names under `villa.json` in the export. Compilation rejects missing objects, nonfinite data and assemblies extending outside the reference envelope by over 12 mm. Wall trim and the inside door pull have explicit allowances. This containment test cannot certify shape or position in a photograph.

## 11. Match physical surfaces

Check grain scale, fabric creases, shadow contact, brushed metal, glass edges and window treatments in the walk. Inspect materials in `studio/geometry-first/daylight.js`. Use the measured print crops only on the three artworks. Keep the procedural bedspread pattern and metre-scaled textures consistent across views. To isolate a problem, open the walk with `?variant=geometry` or `?variant=materials`. The standard `?variant=base` uses the simpler renderer on the same site.

## 12. Review objects in the recorded cameras

Use `walk-review.html`. Compare one view at a time, checking at least one other angle wherever possible. The camera comparison uses the source aspect, vertical field of view, roll and principal point. **Walk from here** keeps the survey position and direction with a responsive field of view and level horizon.

Depth rays record the first opaque object through transparent panes. Reflective surfaces identify the mirror itself. A missing site key, unknown group or absent outline stays unmapped. Require 10% overlap and 80 eroded interior pixels for a color measurement. Inspect low overlap first, then color error above 0.12 on the normalized RGB scale. These thresholds prioritize work. Every observation still requires visual judgment. Inspect `no-measurement.json` for objects with no reliable match.

## 13. Test the light across the villa

Compare basic and detailed WebGL captures at all fourteen poses. Test one shared lighting setup at a time. The default run evaluates three sky and sun settings and a fourth with Cycles vertex irradiance. Use `-- --no-cycles` for a WebGL-only run. Daylight samples the actual triangle surfaces for ambient occlusion, visible sky and reflected light. Cycles also renders separate stills with up to five diffuse bounces, denoising and camera exposure. Keep stills separate from live measurements.

Use the average normalized absolute RGB error plus 0.25 times edge disagreement and 0.15 times structural dissimilarity for lighting selection. A challenger must lower the score on the ten tuning photos without increasing it on the four remaining photos (03, 10, 12 and 14). These four photos are reserved for this selection check. All fourteen can inform manual changes. Compare individual regressions, native details and the apparent quality while moving. A better average alone never approves the result.

## Handoff and stopping

Read `.work/geometry-first/realism/latest.json` for the completed run path. Give a new reviewer only its token, the targeted `queue/photo-NN-BB.json` file, the matching source photo and that render. Each packet contains up to six observations. Resolve photo and render paths against the export and run directory respectively. Reply with the token, photo, affected keys, evidence and the responsible layer. Discard stale decisions when the token changes.

Run `npm run test:realism` and inspect both browser sizes. Retain the comparison and unverified findings if the photo evidence cannot settle the result. Never overwrite the accepted geometry or declare a diagnostic walkthrough verified. Publish only `dist/geometry-realism` with `walk.html` as the entry.
