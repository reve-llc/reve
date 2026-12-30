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

List each physical key once in the photo YAML under `stages`. Keep group observations separate. Give every step, roof plane, wall section, door and window its own key and agent. Use zero-based `shell_landmarks` indices for structural points only. An empty list keeps the surveyed camera. Check the survey against the plan and adjacent views before locking it. A bad survey requires a new Stage 1 fit with fresh reviews. Never move the camera during object corrections.

| Rounds | Layer | Scope |
| --- | --- | --- |
| 1–2 | shell | Walls, roof planes, ceilings, rafters, floors, decks and pool surfaces |
| 3–4 | openings | Doors, windows, stairs including individual pool steps, jambs, screens and thresholds |
| 5 | furniture | Large furniture, built-ins and large appliances |
| 6 | details | Small objects, chairs, hardware, textiles and fittings |

### Check the structural shell

Run `npm run geometry-first -- --rounds 2` to stop after Stage 1. Review all 14 source and neutral image pairs in `dist/geometry-stages/shell/`. Compare corners, roof pitches, beam contacts, floor edges and pool boundaries. Thin dark lines in the neutral render highlight depth changes so a projecting face stays visible against a parallel wall. Flush panel boundaries can disappear. Use **Show wall infill** to see projected wall sections on both images. The overlay shows the estimated wall geometry. Exact opening positions can remain uncertain when a curtain, an open door or a foreground object obscures them.

- Fit a continuous wall across every door, window and glazed passage. Match the plane and thickness of the adjoining panels from sill to header or floor to ceiling. Assign a separate `shell.` key to each temporary section. Give it a piece agent, inspect its joins and keep it solid for the whole review. The approved shell retains those transforms in its seal when the openings layer replaces them.
- Define `stages.wall_runs` for the uninterrupted rectangular spans. Each row gives the normal axis (`x` or `z`), plane coordinate, horizontal start and end along the other axis, and bottom and top elevations in metres. The checker slices axis-aligned panels and boxes at each plane and verifies their union, including areas hidden by another surface. Append `gable` as a seventh field when a single triangular end fills the full run under a pitched roof. The rectangular wall must end at its declared top. All four corners of the sloping face must lie inside the same finite roof slab. Split runs at changes of pitch and use `wall_tops` for the visible edge. Check stacked panels for overlap, including under continuous headers. The physical checks flag overlapping axis-aligned panels with the same centre plane and thickness. They also flag a pitched beam that runs inside a wall with its entire middle cross section buried. Inspect other intersections in both projections.
- Use `stages.fixed` for fitted members sharing surveyed joints. Their trials are diagnostic. Refine a constrained joint in the source together with adjoining pieces. If a floor lies beyond a filled doorway, map its key to the blocking panel in `stages.behind`. The reviewer checks that removing only that panel exposes the floor within its source mark. Keep the floor in the shell.
- A single unexplained background pixel at native resolution or a gap in a declared wall span blocks the stage. Only exterior views with `stages.exterior: true` can have open sky. Check that the exempt region above the horizon connected to the top edge really is sky. Inspect `coverage.regions` in `stages.json` for pixel bounds and `coverage.wallGaps` for the plane, interval and height of each break. Fix the source and rerun the shell before continuing.

### Register shared edges before piece reviews

Identify a physical corner or floor strip in at least two originals. Measure the same edge at several native image rows, using the middle of the visible transition. Exclude concealed portions and record each uncertainty from the photo. Use the plan and opposite views to estimate a common location in metres. Check floor contacts, verticals, roof edges and the other visible faces before locking the camera. Set `camera_roll_deg` next to `camera` when the photographed verticals support a rotation around the optical axis. A value of zero is the default.

Store each shared line once in `properties/1018/architecture/shell-traces.yaml`. Use a unique label and a `photos` map from photo number to samples `[pixel x, pixel y, horizontal uncertainty in pixels]`.

- A `corner` has an `xz` position on the vertical edge of a wall.
- A `strip` runs in positive Z from `xz` to `end_z`. Give its centreline X, top elevation `top` and full `width`.

Before fitting pieces, Stage 1 checks whether a single upright line could cross all the measured bands of each corner at the current camera angle. This check uses the vertical vanishing point and works independently of the wall location. If the bands miss, the photo stays at round zero. The preview shows the source geometry and `coverage.cameraErrors` lists the conflicting rows. Review the original measurements and the camera once for that photo. Object and scene reviewers wait until the conflict clears. Keep the original as evidence for other photos and exclude the uncalibrated render.

Start with a centred lens. When several independent verticals, floor contacts and corners support an off-centre projection, estimate `principal_offset_px: [dx, dy]` next to `camera`. Use native pixels relative to the image centre, positive right and down. The saved pose appends those two values after roll. Keep them fixed during fitting. Check the resulting poses against other roof lines and edges that were withheld from calibration. Record the uncertainty in the photo evidence. An offset inferred from the image does not establish how the photo was taken or cropped.

Run `.venv/bin/python pipeline/survey_camera.py 8` to compare a centred camera and a shifted one before locking the survey. Both start from the same pose and zero offset. The command prints candidates and checks the current shell without changing the source. Use `camera_survey` in the photo YAML for the extra controls. All uncertainties are in native pixels.

- `verticals` rows give [world X, world Z, pixel x, pixel y, sigma].
- `feet` rows give [world X, world Y, world Z, pixel y, sigma].
- `floor_lines` rows give [start XYZ, end XYZ, pixel x, pixel y, sigma].
- `offset_sigma_px` sets the scale of the penalty for moving the optical centre. Use photo evidence to check the result. The solver weights shared corners at half the recorded tolerance. The acceptance checks still use the original tolerances.

Stage 1 projects the common line at each sample row. A panel or box must match the surveyed edge, reach that elevation and be visible at the projected column. Piece names can vary across views. Use the measured edge selector to compare photo samples with projections and inspect signed horizontal errors. A positive value means the projected line is to the right. Resolve failures against the original and the other views. Keep the survey fixed during repairs. Rebuild and repeat affected reviews after any survey correction. Passing these samples checks only the specified edges. Compare the rest of each piece separately.

For an edge whose location is still disputed, record a short segment spanning its measurement uncertainty in each original in `architecture/shell-sightlines.yaml`. Declare the plane containing the edge and the coordinate being compared. For example, measure a floor contact on a known Y plane and compare its Z range. To compare an axis-aligned panel or slab, list its ID under `positive_end` for each photo that models it. The viewer marks the measured interval on the original and the projection of the model’s high-coordinate end on the render. Infill can hide the actual contact. A missing end or a projection outside the measured band blocks the survey. Disjoint ranges block the joint survey even when the local visual reviews pass. Recheck the assumed plane, edge identity and camera poses together. Overlapping ranges alone cannot confirm the hidden geometry.

For repeated rafters match the visible tips in order across both originals. Check the identity of each member against its neighbours and the roof junction. A matching number in two inventories can identify different beams. For each correspondence, use `rafter` to map photo numbers to beam IDs. Give the rear wall plane, a vertical pixel band at each tip, `coordinate: y` and a horizontal `column_tolerance` in pixels. The survey intersects the actual lower centreline of the finite beam with the wall. A detached rafter, a misplaced tip or incompatible heights keep both views open. Recheck the cameras and the assumed wall plane as a group before changing individual rafters.

### Check the photo independently

Look at the original first. Trace the wall faces, the space between doors, the turns at the ends of the walls, the ceiling slopes and their supports. Then inspect the neutral render. Compare both directions. Record missing structure, invented projections and incorrect relationships separately, with image locations. Check the reverse angles before completing a partly hidden wall. Never extend a ceiling junction to the floor on the strength of a roof edge alone.

When two cameras cover the same room, fit their wall corners, roof edges and rafter stations together. Once both projections agree, put the complete structural `objects` mapping and `wall_runs` in `geometry/shared/<name>.yaml`. Set `stages.shared_shell` to that name in each view, use `[id, shared]` for every shell observation and lock the entire shell in `fixed`. Keep camera poses, photo measurements and review assignments independent. Recheck every linked photo after a change. Never move a concealed wall to clear just one sightline.

For recurrent mistakes, record the visible evidence under `stages` in the photo YAML. Use `reference_photos` for alternate views and `photo_constraints` for observations from the original. A `wall_profiles` row gives a unique label, native image y, inclusive left and right x, and the expected visible face. Use `x` or `z` for the dominant world normal of a wall, `overhead` for a roof or beam `floor` for the top of a slab and `sky` above an exterior roof. Pair sky and roof spans across the silhouette. For a shared roof, compare the two height ranges across the common footprint. A ridge match can hide a large error at the eave. Resolve conflicting slabs jointly before advancing. Check both sides of a visible wall foot. When the floor elevation is established, append it in metres as the sixth field on a floor row. The first visible slab must match this level. The camera rays through both ends establish a minimum visible span for construction and review. Keep the hidden boundary uncertain. A `beam_edges` row gives the native image column, measurement uncertainty in pixels and the ordered y coordinates of the distinct lower beam edges. Sample multiple columns to constrain pitch and spacing. Compare the actual lower edges in `coverage.measuredBeams`. Each match gives x, photo y, render y and the beam ID. A larger render y means the beam appears lower in the render. Mark only unambiguous spans. For short rafters sample near the upper joint, along the exposed diagonal and at the lower tip. Check the matched IDs to distinguish the diagonal from a nearby crossbeam. These checks measure the surface facing the camera even if objects have been renamed or split. They complement the hidden wall runs. Check the full images as well.

Use `wall_tops` for visible roof-to-wall boundaries. Each row contains a unique label, the wall normal axis, the coordinate of the visible face in metres, measurement uncertainty in native pixels and two pixel endpoints ordered left to right. Measure the endpoints in the photo and use a surveyed wall plane. Split the trace where the pitch changes. Use a tolerance consistent with the width of the visible transition.

```yaml
wall_tops:
  - [Office partition rake, x, 10.435, 2, [565, 300], [655, 332]]
```

The checker intersects the endpoint rays with the wall plane and tests every column for roof or beam above the upright face. It allows a visible wall cap within the measured edge band. Select the trace in the viewer and use **Photo overlay** to compare the full image as well. The estimated heights depend on the camera and plane. A matching trace alone cannot verify depth.

Keep the same physical ID on a wall panel or gable in every view. For an end shared by disputed wall faces, select the flagged comparison in the measured edge menu. The solid line shows the local projection. The dashed line shows the alternative through this same camera. The reported offset is measured at the midpoint of their common image height. Check for occlusion before using it as evidence. Stage 1 flags both assignments if the same axis-aligned panel has incompatible orientations or disjoint footprints across photos. Inspect the coordinates in the notes, confirm the object identity, then check the plan, corners and camera survey. Review the affected photos again after correcting the source. Overlapping intervals do not establish identical wall extents, pitches or positions.

### Compare shell workflows

Run `npm run review:shell -- --photos 5 11 --start survey --workflow compare` from a built studio to test both paths. Supply `--workers 2` to limit parallel object calls. Each agent starts with a fresh context. An object assignment includes nearby contacts, two nearby examples of the same kind when available and local measurements. Check concealed walls against the supplied plan segments. For beams and roofs, use the computed bearing pairs to check whether both ends reach the roof. For a truss web, `truss_bearings` reports the centre of each end and its distance inside the nearest support face. Verify the projected position even when the contacts pass. A reviewer that finds a defect proposes its own correction in that same response. Only a fresh inspection can clear the correction.

1. Freeze the camera and structural survey once per photo. With `survey`, agents see the photo, camera, main floor bounds and height, declared wall runs and any measured photo spans and observations. With `fitted`, both paths begin at the identical round 2 shell and skip construction.
2. In `split`, one agent lists the parts and a separate builder places each part. Review each assembled object independently. Render accepted changes and repeat for moved pieces, changed projections, contacts and supports. Then give an independent reviewer the whole image. Each piece reviewer can update or remove its own piece. The whole-image reviewer can change the full inventory. A scene correction returns to affected object reviews before another whole-image pass. Shared problems can be deferred to the scene reviewer. An unresolved piece still blocks the final result.
3. In `whole`, one builder identifies and places all parts. A fresh reviewer checks the complete shell, fixes the affected pieces together and repeats whole-image review after each change.
4. Both paths allow five attempted repairs per object and per scene. Rejections count. A final verification cannot make another edit beyond that budget. A reviewer can resize, move, reclassify, add or remove structural parts. Split or merge by removing obsolete parts and adding replacements in the same scene edit. If only part of a scene can be corrected with confidence, fix that area and record the other concerns for review. A rejected proposal leaves the previous geometry intact. The program checks visibility of retained pieces, supports, wall profiles, beam edges, solid wall runs and exposed pixels. Partial repairs may leave existing holes open for the next correction. A new hole rejects the patch. Any remaining hole or profile mismatch blocks completion. The loop rejects a repeated cycle of changes. Inspect `coverage.profileErrors` for the measured locations. Annotation overlap remains diagnostic in the trial. The next reviewer compares the new render with the original.
5. If an edit covers an unchanged piece, recheck the piece and the actual foreground objects. The next whole-image reviewer must explain every new occlusion using the photo. If the foreground changes again, recompute the covering surfaces and repeat the affected reviews. Moving a visible piece completely out of view rejects the edit.
6. Inspect the final renders against the source. Two blind comparisons reverse the presentation order. Keep residual issues open even if a judge prefers that image. Never copy experimental verdicts to the stage queue.

### Review each layer

Finish each layer across all 14 photos before starting the next. Each piece reviewer edits its own object. After assembly a whole-image reviewer can adjust several current pieces together. The program checks geometry and preserves earlier layers. Inferred pieces use grouped evidence, support constraints or image edges. Check for unmodeled pieces before passing a stage. Add missing pieces to the correct layer and rerun.

Inspect the neutral preview in `dist/geometry-stages/<layer>/` at the end of rounds 2, 4 and 5. For each piece, dispatch its individual `piece-N.json` under the printed `.work/geometry-first/stages/<layer>/<token>/` directory. Examine the source and independent image named in that file. Keep the reviewer focused on this one piece. Save `verdict-N.json` beside the assignment with its exact `agent` and `token`, the `reviewer`, a `decision` of `pass` or `revise`, and concrete visible `evidence`. Never substitute another piece's verdict or approve a piece from a score alone. For an inferred surface document the support or alignment evidence and uncertainty.

For the current shell queue, run `npm run review:assignments -- --photos 2 3 --workers 2`. To check only selected pieces, add `--pieces suite.eastwall suite.divider`. This starts one isolated visual reviewer per pending assignment. A hidden piece can get a second original and render if another reference camera sees it and both use identical geometry. The reverse view supplies only the target bounds and matching beam measurements. Check these images with the primary view even when a wall fully conceals the piece. When placements conflict, a piece agent can instead receive a `disputed_view`. Images three and four show an original and an independent reconstruction with a different placement. Compare the visible faces in both originals. Use the second placement as a hypothesis, keep the camera fixed and leave unresolved shared edits open. The agent receives at most one extra pair, selected by the largest visible bounding rectangle among conflicting views. A change to this evidence invalidates that piece and its downstream scene review. A change to the local render invalidates the full photo review.

The command verifies the image fingerprints and records each finding with its own token. A blocked or corrective response stays open as `revise` with the original evidence and proposed edits. Inspect and apply supported corrections in the source, then rebuild. Resume after interruption with the same command. Existing decisions for the same assignment are preserved. Keep the five-repair limit per object and scene across rebuilds.

For the shell, rerun `npm run geometry-first -- --rounds 2` after all piece verdicts pass to generate `scene.json`. Run the assignment command again without the piece filter for the new scene review, then rebuild to collect the result. Give a fresh whole-image reviewer the source, current render, reference photos and structural hypotheses. Write `verdict-scene.json` with the scene assignment's own token, agent, the same verdict fields and concrete evidence in `missing`, `invented` and `relationships`. A piece reviewer cannot grant this verdict. If it finds a defect, have that reviewer correct the affected pieces together. Recheck the changed assembly from the piece level. A changed piece verdict invalidates the whole-image verdict.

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
