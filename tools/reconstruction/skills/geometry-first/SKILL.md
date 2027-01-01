---
name: geometry-first
description: Reconstruct Villa Jambo from the source photographs, evaluate independent geometry and reconcile it into one editable scene before tuning appearance.
---

# Geometry first

Work in `tools/reconstruction`. Follow the setup in the [studio guide](../../README.md). Keep the comparison inputs at revision `8001003`. Use the accepted renders only for evaluation. Do not read fitted transforms, poses, render outlines or legacy meshes when authoring geometry.

## Start on the 2D plan

1. Work from the empty [room and wall layout](../../properties/1018/architecture/layout.yaml). Use metres, +X right and +Z down. Set the scale, align floor edges and openings, and leave the unknown room connections and unseen areas marked as estimates. The older camera survey uses local insets. Use the explicit origins to put those cameras on the site.
2. **Place every camera first.** Use the source photo, structural landmarks, long edges and the corresponding view in reverse where possible. Record position, aim, vertical field, roll and principal point before relying on a chair, plant or other small detail. Check the lens against the shell. Use a registered pose only when the shared frame needs its own structural calibration. Record the reason. Do not move a camera to rescue an object score.
3. On the plan, draw the major footprints, then the smaller floor contacts. Use one key for the same physical object across views. Store the room, X/Z centre, local width, depth and yaw. Measure the floor projection of a tilted panel. Use the supporting base of a counter so a stool can sit under its lip. Keep flat mats on their own layer. Record the parents of dependent pieces so a correction carries the entire assembly. The [additional tour contents](../../properties/1018/architecture/tour-contents.yaml) have their own site coordinates where the connected model needs them.
4. Inspect **each of the fourteen photographs**. Compare relative size and order against the camera and at least one directly visible footprint in the view. Record the finding and object keys in the plan. Use the source mark numbers in the exported evidence to check differences across views. Reflections and outlines with no visible surface cannot establish a position. Keep competing observations in the surveys. Resolve conflicts in the shared placement and explain any remaining uncertainty.
5. Run `npm run plan`. It stops before the first numerical object fit. Check [the floor plan](http://127.0.0.1:8087/geometry-plan/plan.html) using `npm run studio`. Inspect the camera headings, footprint dimensions and passage widths. Correct invalid bounds, intersections and missing evidence at the source. Every full run repeats these checks and checks the cameras again after the structural fit. A pass establishes internal consistency only.
6. Fit openings, large furniture and then small items against the frozen local cameras. Preserve the independent photo studies for comparison. At assembly use the shared plan placements and test the result against every view. Preserve the local coordinate frames of inset studies until placing them in the connected tour. A change to a shared pose or placement requires a new lock and visual review. Rebuild the connected plan and walkthrough together after a tour-only change.

## Hand off between layers

Use a fresh context at the plan, shell, openings, furniture, details, independent review, shared geometry, finishes and lighting checkpoints. Keep each visual task to one photo and one assembly. Stop earlier if the next step would require loading another room or a full comparison file. Save evidence against the current assignment token before stopping. Never infer approval from a handoff.

- Run `npm run handoff -- 7` for the latest checkpoint of photo 7. Add `--stage furniture` for a specific checkpoint. Pass the next agent the photo number, stage, packet command and the unresolved question. The packet includes the camera, relevant plan entries, source paths and up to six findings. Follow the page command for more. Read only the affected marks, support and comparison images. Leave whole scene JSON, logs, other photos and completed verdicts on disk.
- Use `npm run handoff -- 7 --advance` to run through the next **property-wide** checkpoint and stop. The number selects the briefing. Every required camera still participates. The full log stays in `.work/geometry-first/handoff/`. The command checks inputs, reruns the normal gates and reuses compatible checkpoints. A blocked stage retries the same stage. If inputs change, regenerate the plan. When reviews are missing, use the review command for that stage.
- For final inspection, `npm run review:assembled -- --photos 7 --max-batches 1` runs one fresh reviewer on the full frame or up to twelve pending marks, saves the decisions and exits. Repeat for the next pending batch. Use `npm run review:assembled -- --collect-only` to refresh the diagnostic handoff without re-rendering. Only a full round 10 can promote the scene. A verified outcome requires the original acceptance checks.

## Prepare observations

1. Assign one coordinator per photo. Begin with 4, 7, 8 and 10. Inspect the source WebP, plan, vanishing lines, landmarks and source outlines. Estimate camera position and target, eaves, ridges, openings, thresholds and floor contacts. Keep construction hypotheses and weaknesses in the view's evidence text.
2. Edit only the assigned [geometry file](../../properties/1018/geometry/). Index the original marks from one and append new observations under `extras`. Use 400 × 300 coordinates. Record an empty outline for inferred geometry. Give every repeated object a distinct stable key. Reuse a key across photos only for a physical correspondence. Use `[group, key, ...]` for collections or component observations and `[unresolved, reason]` for unknowns.
3. Use `[key, construction, x, baseY, z, width, height, depth, yaw, roll]` in metres and degrees. Roll about local Z is optional. Furniture faces +Z. The camera row gives XYZ, target XYZ and vertical field of view in degrees. Keep attached geometry in world coordinates and declare its parent in `parents`. Check the [editable unit constructions](../../pipeline/construction.py) when the shape needs correction.
4. Work from large surfaces and openings down to fittings, furniture, individual seats and accessories. Inspect every component and check that supporting surfaces still meet after a change. Never remove a source mark to improve a score.

## Fit in order

List each physical key once in the photo YAML under `stages`. Keep group observations separate. Give every step, roof plane, wall section, door and window its own key and agent. Use zero-based `shell_landmarks` indices for structural points only. An empty list keeps the surveyed camera. Check the survey against the plan and adjacent views before locking it. A bad survey requires a new Stage 1 fit with fresh reviews. Never move the camera during object corrections.

| Rounds | Layer | Scope |
| --- | --- | --- |
| 1–2 | shell | Walls, roof planes, ceilings, rafters, floors, raised landings, decks and pool surfaces |
| 3–4 | openings | Doors, windows, stairs including individual pool steps, jambs, screens and door sills |
| 5 | furniture | Large furniture, built-ins and large appliances |
| 6 | details | Small objects, chairs, hardware, textiles and fittings |

## Read only the instructions for the current assignment

Start with the checkpoint packet. Keep the coordinator responsible for transitions across all 14 cameras. Give a reviewer one photo or one assembly with its nearby supports, current evidence and acceptance criteria. The reviewer should return its decision, evidence, affected keys and any proposed change to the coordinator. Leave unrelated reference files closed.

| Current task | Required instructions |
| --- | --- |
| Verify a camera or resolve conflicting surveys | [Camera calibration](calibration.md) |
| Fit the shell | [Structural checks](shell.md) |
| Register or repair a junction | [Edges, back faces and stopping rules](joints.md) |
| Resolve geometry across views | [Connected pieces and surfaces](alignment.md) |
| Inspect a source photograph | [Independent inspection](inspection.md) and [beam checks](beams.md) for timber work |
| Compare alternative shell builders | [Shell experiments](experiments.md) |
| Advance a layer or carry an unresolved issue forward | [Review and deferral rules](layers.md) |
| Fit materials or lighting | [Finishes and path tracing](finishes.md) |
| Improve and inspect the live walkthrough | [Per-object realism and lighting](realism.md) |
| Inspect the assembled draft | [Visual review and retries](review.md) |

## Run and verify

Run `npm run geometry-first`. Use `-- --rounds 7` for independent reviews or `-- --rounds 8` for the geometry lock. Repeat with the desired total after interruption. Local object agents propose corrections against depth renders. Only the coordinator accepts proposals. Check the six-object wave files and round histories in `.work/geometry-first/` if a review fails.

Require all fourteen independent reviews before reconciliation. Evaluate the shared model across every camera, including the open door in 7 and closed door in 9. Revisit conflicting identities and unsupported attachments at the source. Keep uncertain connections explicit. Never edit a sealed scene in place. Use round 9 for finishes and round 10 for lighting and verification.

Run `npm run test:geometry-first`. Check the paired depth score, worst photos, transparent surfaces, incomplete objects and registration assumptions. Inspect both browser sizes and enter the walkthrough from each camera. For a complete comparison publish only `dist/geometry-first/` using show-to-human. Keep private preview URLs out of Git and pull requests.

For a walkable result, continue through the [connected property realism checks](realism.md) after the camera comparison. Run `npm run realism` and `npm run test:realism`. Inspect the resulting material assignments per item. The updated walk is in `dist/geometry-surfaces/`. Keep the lighting baseline and source comparison in separate exports.
