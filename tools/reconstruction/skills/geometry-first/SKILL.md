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

## Fit in order

List each physical key once in the photo YAML under `stages`. Keep group observations separate. Give every step, roof plane, wall section, door and window its own key and agent. Use zero-based `shell_landmarks` indices for structural points only. An empty list keeps the surveyed camera.

| Rounds | Layer | Scope |
| --- | --- | --- |
| 1–2 | shell | Walls, roof planes, ceilings, rafters, floors, decks and pool surfaces |
| 3–4 | openings | Doors, windows, stairs including individual pool steps, jambs, screens and thresholds |
| 5 | furniture | Large furniture, built-ins and large appliances |
| 6 | details | Small objects, chairs, hardware, textiles and fittings |

### Check the structural shell

Run `npm run geometry-first -- --rounds 2` to stop after Stage 1. Review all 14 source and neutral image pairs in `dist/geometry-stages/shell/`. Compare corners, roof pitches, beam contacts, floor edges and pool boundaries. Use **Show wall infill** to see projected wall sections on both images. The overlay shows the estimated wall geometry. Exact opening positions can remain uncertain when a curtain, an open door or a foreground object obscures them.

- Fit a continuous wall across every door, window and glazed passage. Match the plane and thickness of the adjoining panels from sill to header or floor to ceiling. Assign a separate `shell.` key to each temporary section. Give it a piece agent, inspect its joins and keep it solid for the whole review. The approved shell retains those transforms in its seal when the openings layer replaces them.
- Define `stages.wall_runs` for the uninterrupted rectangular spans. Each row gives the normal axis (`x` or `z`), plane coordinate, horizontal start and end along the other axis, and bottom and top elevations in metres. The checker slices axis-aligned panels and boxes at each plane and verifies their union, including areas hidden by another surface. Check sloped gables separately in the preview.
- Use `stages.fixed` for fitted members sharing surveyed joints. Their trials are diagnostic. Refine a constrained joint in the source together with adjoining pieces. If a floor lies beyond a filled doorway, map its key to the blocking panel in `stages.behind`. The reviewer checks that removing only that panel exposes the floor within its source mark. Keep the floor in the shell.
- A single unexplained background pixel at native resolution or a gap in a declared wall span blocks the stage. Only exterior views with `stages.exterior: true` can have open sky. Check that the exempt region above the horizon connected to the top edge really is sky. Inspect `coverage.regions` in `stages.json` for pixel bounds and `coverage.wallGaps` for the plane, interval and height of each break. Fix the source and rerun the shell before continuing.

### Compare shell workflows

Run `npm run review:shell -- --photos 5 11 --start survey --workflow compare` from a built studio to test both paths. Supply `--workers 2` to limit parallel object calls. Each agent starts with a fresh context. A reviewer that finds a defect proposes its own correction in that same response. Only a fresh inspection can clear the correction.

1. Freeze the camera and structural survey once per photo. With `survey`, agents see the photo, camera, main floor bounds and height, and declared wall runs. With `fitted`, both paths begin at the identical round 2 shell and skip construction.
2. In `split`, one agent lists the parts and a separate builder places each part. Review each assembled object independently. Render accepted changes and repeat for moved pieces, changed projections, contacts and supports. Then review the whole image using only that inventory. A scene correction returns to affected object reviews before another whole-image pass. Shared problems can be deferred to the scene reviewer. An unresolved piece still blocks the final result.
3. In `whole`, one builder identifies and places all parts. A fresh reviewer checks the complete shell, fixes the affected pieces together and repeats whole-image review after each change.
4. Both paths allow five attempted repairs per object and per scene. Rejections count. A final verification cannot make another edit beyond that budget. The program rejects lost visibility, new physical flags, holes, wall gaps and loss of flush wall contacts on horizontal slabs. Fitted trials also check annotated overlap. A single step may move up to one metre along each axis and halve or double any dimension. These limits screen proposals. They do not establish accuracy. If calibration or inventory is wrong, record it upstream and start a new comparison.
5. Inspect the final renders against the source. Two blind comparisons reverse the presentation order. Keep residual issues open even if a judge prefers that image. Never copy experimental verdicts to the stage queue.

### Review each layer

Finish each layer across all 14 photos before starting the next. Each piece reviewer edits its own object. After assembly a whole-image reviewer can adjust several current pieces together. The program checks geometry and preserves earlier layers. Inferred pieces use grouped evidence, support constraints or image edges. Check for unmodeled pieces before passing a stage. Add missing pieces to the correct layer and rerun.

Inspect the neutral preview in `dist/geometry-stages/<layer>/` at the end of rounds 2, 4 and 5. For each piece, dispatch its individual `piece-N.json` under the printed `.work/geometry-first/stages/<layer>/<token>/` directory. Examine the source and independent image named in that file. Keep the reviewer focused on this one piece. Save `verdict-N.json` beside the assignment with its exact `agent` and `token`, the `reviewer`, a `decision` of `pass` or `revise`, and concrete visible `evidence`. Never substitute another piece's verdict or approve a piece from a score alone. For an inferred surface document the support or alignment evidence and uncertainty.

For the shell, rerun after all piece verdicts pass to generate `scene.json`. Give a fresh whole-image reviewer only the listed structural objects and image pair. Write `verdict-scene.json` with the scene assignment's own token, agent and the same verdict fields. If it finds a defect, have that reviewer correct the affected pieces together. Recheck the changed assembly from the piece level. A changed piece verdict invalidates the whole-image verdict.

Fix failed fits in the source geometry, marks or fitting rules and rerun the command. A changed stage image invalidates affected reviews. Missing decisions, revision requests, incomplete trials and failed checks stop the next layer. Only publish the active stage directory during a blocked run. A previous complete export can remain on disk.

## Run and verify

Run `npm run geometry-first`. Use `-- --rounds 7` for independent reviews or `-- --rounds 8` for the geometry lock. Repeat with the desired total after interruption. Local object agents propose corrections against depth renders. Only the coordinator accepts proposals. Check the six-object wave files and round histories in `.work/geometry-first/` if a review fails.

Require all fourteen independent reviews before reconciliation. Evaluate the shared model across every camera, including the open door in 7 and closed door in 9. Revisit conflicting identities and unsupported attachments at the source. Keep uncertain connections explicit. Never edit a sealed scene in place. Use round 9 for finishes and round 10 for lighting and verification.

Run `npm run test:geometry-first`. Check the paired depth score, worst photos, transparent surfaces, incomplete objects and registration assumptions. Inspect both browser sizes and enter the walkthrough from each camera. For a complete comparison publish only `dist/geometry-first/` using show-to-human. Keep private preview URLs out of Git and pull requests.

## Visual review and retries

Start each layer with the pilot photos. After the layer checks, round 7 writes source photos, neutral renders and mark histories to `.work/geometry-first/pilot/`. Inspect each full frame, then the flagged parts in `review-N.json`. Check ceiling seams and beam bearings, door swing and hardware, counts of repeated furniture, leg contacts, shadows, objects in the foreground and background items missing from the inventory. Look for unmarked defects even on high-scoring surfaces. Repeat for the remaining photos in `.work/geometry-first/independent/`.

- Compare the actual outline with the visible surface it names. Use `include` for the visible members of a whole assembly. Use `components` when a mark isolates a single part. Keep the source marks intact. Match the same physical item to one stable ID across views before combining estimates.
- Inspect the shared neutral frame and final render against the photo. Check every affected view including the reverse angle after a repair. Inspect both warning lists in the camera panel and the object history. Resolve an issue in the editable source, construction, support rule or merge proposals. Keep a diagnostic export for comparison before rerunning.
- The local fitting agents perform numerical checks only. Assign the visual work in `.work/geometry-first/reviews/<token>/queue.json` to reviewers who can open all four referenced images in `dist/geometry-first/`. Each job has its own key. Check the whole frame independently and inspect attachments together with their parent. Record visible evidence for each decision. Never infer a visual pass from overlap, a completed round or another object's verdict.

Write `verdicts.json` beside its queue. Copy the queue token, use `scene` for the whole frame, and use `jobs` for individual observations. This example shows one correction in a partial review.

```json
{
  "token": "<copy from queue>",
  "scene": {"decision": "revise", "reviewer": "scene-reviewer", "evidence": "The partition stops below the roof."},
  "jobs": {
    "photo-04/entry.pull": {"decision": "revise", "reviewer": "door-reviewer", "evidence": "The pull is hidden from the dining camera."}
  }
}
```

Use `pass` only for an inspected match. Omitted jobs remain pending. Rerun with `-- --require-verified` to enforce acceptance. A different source, render, assignment or shared scene requires a fresh review. Keep blocked results labeled as diagnostic. The ten rounds are a budget for each revision. Fix the inputs for a new revision and carry unresolved findings forward for inspection.
