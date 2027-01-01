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

**Photo parts** opens the per-photo review. Select a thumbnail, then a number or a list entry. Switch between **Photo** and **Render** to compare the same mark. Hide the numbers to examine its outline. Use the filter to find adjustments, uncertain attributes and missing or hidden parts. A missing mark has no visible counterpart in this view. The colour samples come from each marked region and include illumination. Open **Projected measurements** for pixel dimensions, centre shift and principal-axis difference. The five checks are the photo agent's visual judgments. A review can be complete while the object still needs work.

Use **Inspect in studio** for an overlay, or open **Studio** to use the floor map. Select a numbered camera or thumbnail. Drag the split line or adjust the overlay. Use **Results** for the per-photo changes and stop reasons. **Walk in 3D** opens the accepted pose. A swipe or keyboard movement releases the matched camera. The day, afternoon and night modes use the same geometry. The separate bath, entrance and laundry spaces are accessible through their photographs.

Click a photo polygon, rendered surface or footprint. P denotes a photo observation and R denotes a rendered match. Use the granularity control for individual components. Positions are XYZ metres, with Y up and the front of a zero-yaw camera facing −Z. Camera angles and yaw adjustments are radians. Registry profiles show local axes and final yaw in degrees. **Region** draws a rectangular flag. Feedback stays in this browser on this origin until exported. Use **Targets & export** to download a job. Multiple flags for one photograph remain in the job. The latest rectangle for each view supplies its numerical crop.

## Geometry-first comparison

Use the [geometry-first skill](skills/geometry-first/SKILL.md) for the second workflow. Build the accepted control as described above. Keep `dist/after` and the review stamps intact. The comparison checks source, pose, capture, ID and review fingerprints before presenting revision `8001003`. A mismatched graphics stack may require the original accepted build.

The workflow starts with the [metric 2D layout](properties/1018/architecture/layout.yaml). It checks all camera positions and headings before accepting furniture footprints. It tests rotated bounds, walls, glazing, door passages, source observations and [additional tour contents](properties/1018/architecture/tour-contents.yaml). The shell review can reopen calibration. Later object fits cannot move the camera. The camera studies retain independent observations. Round 8 applies the shared placements and moves attached objects with their supports before scoring every camera again.

Run `npm run plan` to stop at the plan, then `npm run studio` to open the [camera and floor plan](http://127.0.0.1:8087/geometry-plan/plan.html). Select a photo to see its camera, approximate viewing direction, visible footprints and observation notes. Select an object to compare its dimensions and linked photos. Room connections, camera registration and dimensions remain estimates.

For a short agent session, run `npm run handoff -- 7`. This shows one photo at the latest checkpoint and at most six findings. Use `--stage furniture` or `--page 2` to narrow the handoff. Add `--advance` to run through one more checkpoint across all photos. It preserves the full log on disk and stops there. The [handoff instructions](skills/geometry-first/SKILL.md#hand-off-between-layers) explain the review and resume commands. The full workflow also writes a handoff at every checkpoint.

```sh
npm run geometry-first
npm run test:geometry-first
npm run studio
```

Open [the layer review](http://127.0.0.1:8087/geometry-stages/) to switch stages while keeping the same photograph. Each stage displays the current pieces alongside frozen earlier layers. The active openings, furniture or details appear in teal. Expand **Deferred for this photo** to see unresolved measurements and reviewer evidence from every preceding stage. Select a current issue to highlight the piece.

Run `npm run geometry-first -- --review-layers 4` to use up to four simultaneous visual reviewers after the structural shell. This may start hundreds of authenticated Codex CLI calls on a new project. Limit a run with `--rounds 4` for openings, `--rounds 5` for furniture, `--rounds 6` for details or `--rounds 7` for independent geometry. Without `--review-layers`, the command replays matching saved reviews and stops at missing decisions without starting visual agents.

A verified stage has no open findings. A provisional stage can continue with the measured geometry and explicit issues. An incomplete stage stops. The shell must have complete local coverage, connected solids and valid local camera and profile checks. For cross-camera disputes run `npm run reconcile:shell -- --review` after the piece reviews, then resume the build. If the reviewed combinations are exhausted, the next build carries the unresolved measurements forward. Rebuilding the same fit does not spend another attempt.

Subsequent layers use independent piece reviews followed by a whole-photo review. A scene change restarts all piece reviews for that photo. Between individual small-object edits, retain only unresolved findings for unaffected pieces and record their original review tokens. Stop after five cycles or when no supported improvement remains. The review saves the evidence in `dist/geometry-stages/<layer>/issues.json` and the attempt history under `.work/geometry-first/stages/<layer>/<token>/`. A refused or unsupported edit stays visible. A failed reviewer process cannot grant a pass.

Every transition checks the camera, prior transforms, wall sections, support declarations and decisions against the previous checkpoint, including after a cache hit. Only sections explicitly listed in `properties/1018/architecture/wall-infill.yaml` move into the archive. A new wall stays visible by default. New layers may partially occlude previous geometry. Recheck each common observation and stop if a visible surface disappears or loses all measured overlap. Corrections to the current layer must preserve measured overlap on other observations and may not break existing floor contacts. A shared comparison goes to `dist/geometry-draft/`. Only a verified build can replace `dist/geometry-first/`.

Use `npm run geometry-first -- --rounds 2` for Stage 1 alone. Walls span doors and windows continuously. **Show wall infill** overlays those inferred sections on both images. The [shell checks](skills/geometry-first/shell.md#check-the-structural-shell) test full-resolution coverage, continuity through declared wall planes and 3D contact between solids. Each piece must connect through the shell to the main floor or ground slab. Select a piece and follow its **3D contact path** to inspect the joints. For walls and posts resting on floor slabs, the preview shows the percentage of the base covered by those slabs. Check partial contact against adjacent views, especially at exterior walls. Roofs, wall panels and beams use the same cut solids for contact checks, image measurements and 3D rendering. A roof seat must fit the actual underside across every supporting slope. A declared hip or ridge must meet along both its top and underside. Open sky is reported separately. Any detached group, roof crossing, multiple uncovered pixels, wall gap, failed fit or outstanding visual review blocks verification. Run `PYTHONPATH=pipeline .venv/bin/python -m unittest test_shell_quality test_shell_connectivity test_roof_joints test_rafter_ends` and `SHELL_ONLY=1 node pipeline/geometry_browser.mjs` to check just this stage.

After the independent stages and reconciliation, open [the comparison](http://127.0.0.1:8087/geometry-first/). The self-contained export lives in `dist/geometry-first/`. Select two stages, change the comparison mode and click a marked region. Repeated clicks cycle overlapping marks. Enable Outlines to see the original mark in green and the visible projected surface in orange. Next issue advances through flagged observations. Gold shows projected independent measurements. Walk in 3D loads the same reconciled model as the final capture. Drag to look around and use WASD or the direction buttons. Change photos to jump to another room. Movement is free and can pass through walls.

In the [Stage 1 viewer](http://127.0.0.1:8087/geometry-stages/shell/), use **Photo overlay** to compare the render with the original. Select a measured edge to zoom both views. The notes include conflicts between wall positions in different photographs. The [shared edge survey](skills/geometry-first/joints.md#register-shared-edges-before-piece-reviews) compares photo measurements with visible 3D corners and floor strips across views. Select a shared edge to see the photo samples on the left and projections on the right. Use **Measured edge** to inspect the same timber across several columns. Each side shows its own measured positions. Passage floor spans show the filled shell. A second visibility check removes only the specified infill and tests the underlying slab across every sampled span. A continuous image can still have the wrong wall depth. Resolve the conflicts before advancing.

In photos 08 and 10, select **Header above the oven** to check the continuous face behind the descending rafters. The outline encloses the area where the rear rafters must stay hidden. In 08, select **All beam joins** to inspect the crossbeam above the oven. The three vertical bands mark where the sloping rafters meet the bar. Select an individual joint to compare its projected position with the photo. Select **Crossbeam to angled tie** to inspect the inferred miter. The joint readout gives the estimated XYZ position at the centre of the underside and the largest difference in height at its two outer corners. The model has a 1.31 mm step there. The photos cannot resolve that detail. If the bend differs across cameras, select the flagged comparison to see both estimates in one view. The solid tick locates the underside in this view. The dashed tick shows the estimate from the other view.

The two views use the same 46 pieces in `properties/1018/geometry/shared/kitchen.yaml`. Both fixed cameras now project one header bend, brace and rafter bank. Each photograph keeps independent edge measurements. The crossbeam and second rafter end flush against the east wall. Stage 1 checks that every corner of each cut rests on that wall. A mismatch in the finished cuts or the bend keeps Stage 1 open. The hidden construction and 165 mm header width remain estimates.

In 14, select **WC partition beside floor** or **WC base beside floor**. Each tick compares the photographed edge with the transition to the floor in the render. The reviewer also receives the last visible column of the floor at that row.

In 08, select **Measured edge · Near dining rafter** and **Measured edge · Second dining rafter from right** to compare the two partial runs at the upper right. They correspond to rafters 6 and 7 in Living. The shadow at the curtain head leaves the exact endpoint of the second rafter uncertain.

Use the **High end** and **Low end** links to inspect the supports of any sloping beam in 08. In photo 10, select **Hall tie at visible rafter 6** to check the same two contacts above the console. Both views check even the rafters hidden by walls. A connection to the roof along a beam’s length can still leave a free end.

In **12 / Bedroom**, select **Headwall beside the bath** to compare the inside corner at nine heights. Select **Rafters at x = 400** to inspect the fourth rafter. Its lower edge is 2 px above the photographed edge, within the ±4 px survey tolerance. Both bedroom views use the same walls and roof. Select a rafter to check both bearings. For a miter, the viewer also reports the maximum step between the lower edges of the finished timbers. A flush model joint does not establish the exact construction behind the ceiling.

Use **First rafter below hip** in both bedroom photos to inspect the run between the joint and the headwall. For the fourth timber, choose **Measured edge · Right rafter** in 12 and **Fourth rafter above bath** in 13. Each run has 11 samples. The inclination, the hidden timber across the ridge and the cut above the short wall are estimates.

Choose **Left return at floor** in 12 and **Window wall at floor** in 13. The horizontal marks compare where the wall ends and the floor begins. In 13, **Window infill by near wall** and **Window infill by rear wall** mark the limits of the flush panels. The blind conceals the exact head and sill.

Under **Cross-calibration**, the fan hub and four corners of the footboard help locate the bedroom cameras at different depths. This assumes the bed stayed in place. Its corners count as one feature and three use the extra pixel of sampling tolerance. The opposite shelf end, fourth rafter foot, first rafter at the rear hip, lamps and hat check the camera fit independently. The cameras' optical centres are estimated. No furnishings enter the shell.

Choose **Measured edge · West hip rear** in photos 12 and 13. The markers follow the lower edge of the diagonal in 12 and the right edge of that same timber in 13. In 12, **Sampled columns · West hip rear** zooms in on the eight measurements around the first rafter. Select **Rafters at x = 148** through **Rafters at x = 172** for individual measurements. Select the low end to inspect the supporting wall above the window. Its exact depth is inferred.

In **01 / Pool**, select **Terrace at facade** to check the top and foot of the exposed floor slab at seven columns beside the nearest doorway. All eight wall sections must rest fully on the slab. The lower deck must meet its outside edge. Photos 12 and 13 check the base of the bedroom window wall against the same outside line. The concealed slab depth and the pool dimensions remain estimates.

Select **Upper edge · Garden wall behind pool** to compare its height at seven points. The wall and the building behind it face the same direction. Only the garden wall counts at these points. The pool coping also needs full support across the joints between the liner, side walls and front face.

For outlines covering several parts, **Show piece** separates the original group outline from the visible part of the selected solid in orange. Choose **07 / Hall** and select `main.roof1`. The hip and rafters are visible, but the main slope has no exposed pixels. The viewer keeps group coverage separate from the individual pixel count.

Open **Roof height differences** in **01 / Pool** and choose **08 / Kitchen**. The independent models disagree by up to 60.9 cm, but the Pool fascia hides that location and the Kitchen camera faces away from it. The clearest shared patch differs by 25.8 cm. On the shorter 5.01 m slope after trimming, the 1% allowance is 5.0 cm. Select **Show largest exposed difference** to inspect the 37.8 cm sample near a rafter. The circles show where each model projects its own face at the same floor-plan position. Check both originals before treating the positions as the same physical feature. The comparison keeps the fitted cameras and the unresolved roof geometry intact.

In **01 / Pool**, select **Fascia below shingles** for 35 points along the bright roof edge. **Fascia above soffit** checks 22 points along the bottom of the front face. Its middle is hidden by the projecting rail. Select a shorter range such as **Fascia below shingles · x430–580** to see the corner in detail. The camera is fixed. The estimated 119 mm fascia follows the photographed edges within 3 px. The cut against the roof must close over the entire run, including beyond the right crop. The hidden taper and the main roof height remain uncertain.

In **01 / Pool**, select **Upper edge · Far roof rake** to compare the seven measured points with the finished cut. The contact path links to the overhang and both supporting slopes. Photos 12 and 13 constrain the lower pitch over the bedroom. The pool photo constrains the exposed edge and the turn beyond the ridge. The far rake section, the hidden hip and the exact roof construction between these measurements remain estimates.

For disputed dimensions, the review allows 1% of the affected span. An isolated native pixel can pass. The viewer separates the local wall or floor measurement from agreement across cameras. A local pass keeps that end fixed during review. Shared disagreement still holds the scene. In Dining, both ends of 65 timbers have named supports. A single pixel on an end face is advisory when the timber bears at both ends. The viewer retains the count. A real break in a support or a continuous crack still needs repair. The [stopping criteria](skills/geometry-first/joints.md#decide-when-to-stop) explain which errors remain blocking.

In photos 04, 07 and 10, use **Show provisional landing** to see the same selected depth in all three views. The viewer shows the worst error from each measured view. Switch it off to return to the independent fit.

In **04 / Dining**, select **Measured edge · Entrance lintel beam**, then **Entrance tail beside bench** and **Entrance tail beside return**. The ticks follow the underside of the beam and the change from the bright side to the underside of each rafter. In **07 / Hall**, select **Upper edge · Entry crossbeam** and the three **Entrance beam below** measurements. The green ticks check the photo projection. A separate check tests whether each rafter actually bears on the beam.

Select the beam end at **Z 0.37 m** in either view. The solid line marks the local estimate of the underside midpoint, and the dashed line projects the other model into this camera. They are 22.4 cm apart in 3D. The two soffits use the same plane, with separate trims at the provisional walls. The beam position, concealed spans and individual rafter correspondences remain uncertain.

For photos 07 and 10, select **Entrance landing** to compare the top and foot of the raised floor against both renders. **Entrance landing front** compares the depth ranges implied by the two views. An unresolved difference holds Stage 1 even when both sets of local measurements pass.

In **04 / Dining**, select **Bench shoulder above office** to inspect the sloping edge, then **Bench wall facing the entrance** to follow the vertical to the skirting. The shell check also casts rays 12 cm above and below every interior camera. Open edges in either view count as wall gaps even if the source view is completely covered.

Stage 1 checks the cameras together after fitting the structural surfaces, before dispatching visual reviews. Open **Cross-calibration** in the viewer to compare native photo crops. Each square marks the recorded uncertainty. Orange dots show the best common point projected through the current cameras. Teal dots show a rejected trial. For a wall detail, the common point must also lie on the estimated plane shown above the crops. A mismatch can come from a mistaken correspondence. Verify the same physical feature in each original before changing a camera.

In **04 / Dining**, select **Appliance wall at return · row 415**. The photo puts the turn at x=978. The dots project the depth estimated from Hall, Kitchen and Living using each camera hypothesis. The retained camera misses by about 108 px and the rejected trial by 133 px. The independent Dining model keeps its local depth. The camera fit uses both edges of the near pier and leaves the three measurements of the far turn for verification. The island obscures the floor contact, so the shared depth remains uncertain.

The [camera checkpoint](skills/geometry-first/calibration.md#return-to-camera-calibration) reopens the affected views when two independent features disagree or when three different corrections fail to reconcile a shared structure. A fresh fit has to pass withheld observations and a full shell refit. Rejected poses remain separate from the current model under `.work/geometry-first/calibration/`. The original comparison stays unchanged. After a rejected joint fit, **Local reviews open** means the retained shell passed its local geometry checks. The same applies to one disputed held-out landmark when two other features pass independent checks. Individual pieces can be reviewed at that fixed pose. The disputed cameras still block whole-photo approval and later stages.

The camera check also tests the volume between the lens and the renderer’s 25 mm near plane against the cut solids. A wall in this space can disappear from the browser image even when every ray hits it. A lens clearance failure names the intersecting pieces and blocks the fit.

If the viewer shows **Camera survey required** for a vertical edge, select that edge. Its note identifies the measured rows that the current camera cannot fit at any wall location. Recheck the camera and source measurements together before fitting that photo. Other photos can still run.

Run `npm run review:assignments -- --photos 2 3 --workers 2` to send the current shell assignments to isolated visual reviewers. The [layer review instructions](skills/geometry-first/layers.md#review-each-layer) cover resuming a partial run, inspecting proposed edits and issuing whole-image reviews. Each reviewer uses the local Codex CLI and its configured model access. A fresh review is required after a repair.

### Reconcile Stage 1 across photographs

After building Stage 1, run `npm run reconcile:shell -- --review --capture` to try the kitchen return, entrance, office hip and main roof together. For a single assembly, add `--group return`, `--group entrance`, `--group office` or `--group roof`. The command uses the camera and geometry snapshots from the last Stage 1 build. It leaves the surveyed cameras, source files and verdicts intact.

The entrance trial fits the roof over the bench wall and recalculates five rafter seats in Dining and Hall. It tries the shared slope together with the linked camera poses and wall edges. If the camera or shell checks fail, it retries with the original cameras. Inspect `entrancePitch.cameraRejection`, `edgeErrorsPx` and the `before` and `after` roof disagreements in metres. A locally supported slope can still disagree with Living. It does not clear any object or camera holds.

The office trial fits one roof plane in Dining and Hall, then recalculates the adjoining gables, diagonal beam and rafter ends. The kitchen return moves the ends of members that bear against it. The trial records the resulting local geometry in `dependencies` and changed supports in `supportChanges`. A true `planeSupported` means both local fits support the plane. A disagreement at the west roof cut or diagonal still blocks the assembly.

The optional `--review` sends original and independent image pairs to one authenticated Codex reviewer per group. The reviewer can propose a common correction. The optional `--capture` keeps rejected renders when the solids can be constructed. Inspect `.work/geometry-first/reconciliation/<group>/result.json` for the trial geometry, affected pieces, measured errors and render filenames. The full run records the combined alternatives in `combined.json`. A combination that fails a joint during construction stops before rendering. A surviving trial still needs new piece and scene reviews. See the [joint review instructions](skills/geometry-first/alignment.md#reconcile-connected-pieces).

### Compare Stage 1 workflows

The optional comparison uses an authenticated Codex CLI. Each new assignment sends the selected images and geometry to a fresh agent. Whole-image reviews also include any reference photographs declared for the view. The command can use many model calls. Use it only for the requested photos. See the [shell review procedure](skills/geometry-first/experiments.md#compare-shell-workflows).

```sh
npm run review:shell -- --start survey --photos 4 --workflow whole
npm run review:shell -- --start survey --photos 5 11 --workflow compare
npm run review:shell -- --start fitted --photos 4 5 11 --workflow compare
PYTHONPATH=pipeline .venv/bin/python -m unittest test_shell_loop test_shell_quality
```

Use `--workflow split` for individual agents followed by a whole-image reviewer or `--workflow whole` for one agent covering all pieces per pass. Both run visual review and correction. The default is `split` with the fitted shell. The survey option tests construction and review together. The fitted option isolates review. Keep the camera fixed within a comparison.

Every full-image reviewer compares the source and render independently for missing structure, invented pieces and incorrect relationships. The reviewer can add, remove, split, merge and reclassify structural pieces. There is no cap on the size of a geometric change. The old annotation score remains available for diagnosis. Each scene edit is applied as a single transaction, with a new render and independent review after an accepted change. The [photo checks](skills/geometry-first/inspection.md#check-the-photo-independently) describe how to protect observed wall faces and roof sightlines.

Inspect `compare.json`, the two `judge-*.json` files and each alternative’s `first.webp`, `final.webp` and `result.json` in the printed directory under `.work/geometry-first/experiments/`. The calls and token totals count the completed assignments contributing to each run, including reused answers. They exclude judges and interrupted requests. Repeating a command reuses matching evidence. To collect independent samples archive the previous experiment directory first. Trial results stay separate from the stage decisions and the accepted control.

### Visual checks

The default run stops at the first incomplete stage across the 14 views. Once those checks pass or their reviewed issues have been recorded it builds a diagnostic comparison and prints its review status. Use `npm run geometry-first -- --require-verified` for a failing exit status when any check is pending or fails. A geometry seal freezes a candidate for diagnostic rendering. It does not grant approval. The [review procedure](skills/geometry-first/review.md#visual-review-and-retries) explains the image assignments and revision-bound decisions.

After round 10, run `npm run review:assembled -- --workers 4` to inspect all four images per camera. Add `--photos 5 11` to limit the run. Use `--max-batches 1` to save one fresh review and pause. The local Codex CLI reviews each full frame separately and returns a decision for each observation in groups of up to twelve. The command can resume from the same review queue. An edited image invalidates the assignment. Use `npm run review:assembled -- --collect-only` to check all assignment fingerprints and refresh the diagnostic draft and lighting handoff without starting reviewers or rendering again. This command never promotes a draft. Run `npm run geometry-first -- --require-verified` again to collect the decisions and check for unresolved work.

To compare a retry, copy the previous export to an empty directory outside `dist`, then pass its path with `npm run geometry-first -- --previous .work/before`. The studio checks the source photos, reprojects the archived construction with the current mask definitions and adds Previous attempt to both selectors. Results shows the two attempts alongside the fixed control.

Round 8 tests assembly changes across cameras and records vetoes in the shared checkpoint. A previously visible mark disappearing, losing all overlap, losing more than 0.20 IoU, or a mean view loss above 0.015 blocks that proposal. Final verification checks the merged scene against each independent fit. It also flags absent surfaces, overlap below 0.10, possible occlusion, unexpected foreground objects and selected physical conflicts. These thresholds are screening heuristics. Physical checks cover specified supports and clearances only. A reviewer must still check appearance, counts, connections, unmarked objects and the whole frame.

### Improve object finishes

The complete round 10 run also builds the [object comparison](http://127.0.0.1:8087/geometry-objects/). Run `npm run enhance:objects` to repeat just this pass from the saved `dist/geometry-draft/comparison.json`. It uses the independent camera and geometry for each photo. The shared draft, previous studio and all four layer decisions stay unchanged.

Choose a photograph and an object. **Close-up** shows the same crop before and after. **Whole photo** shows the assembled result. **Outlines** marks the photo annotation in blue and the rendered surface in orange. An improvement describes one appearance of an object in one view. Filter by **Retained** for unsuccessful trials or **Insufficient evidence** for surfaces that could not be measured reliably.

The pass tests a role-specific material, a corrected tint of that material and a color-only change. It then tests the assembly and can rerender once after rollback. Each trial keeps lighting, shadows, camera, shape and placement fixed. Artwork uses rectified crops of the three printed sheets. Other detail maps are procedural. The reported scores measure this set of input photos. They do not establish accurate hidden geometry or predict quality from unseen angles.

The selected settings, per-view scores and geometry follow-ups are in `.work/geometry-first/object-quality/{materials,results,geometry-requests}.json`. Review each geometry request in its owning layer. The object study cannot grant approval or replace a geometry checkpoint.

### Whole-property tour and path-traced comparisons

After the object comparison, install the Blender Python module in a separate environment. The scene builder uses the existing reconstruction environment. Only the CPU renderer uses Blender.

```sh
uv venv --python 3.13 .work/real/venv
uv pip install --python .work/real/venv/bin/python bpy==5.3.1
npm run photo:match
npm run studio
```

Start with the [connected 2D layout](http://127.0.0.1:8087/geometry-photo/plan.html) or open the [whole-property tour](http://127.0.0.1:8087/geometry-photo/tour.html). Select a room label or use the menu to jump between 16 spaces. **Cutaway**, **Plan** and **Exterior** support drag, pinch, scroll and keyboard rotation with the canvas focused. In **Walk**, drag to look around and use WASD or the four step buttons to move. The camera stops at wall panels and fixed windows. It can cross furniture, the pool, open doors and the two terrace sliders. **Reset** returns to the whole property.

The [tour layout](pipeline/property_tour.py) uses the shared furniture and fixtures in an illustrative, connected shell. The en suite combines 02 and 03. Bathroom 2 uses 11. Bathroom 3 pairs the shower in 06 with the vanity in 14. The pairing, links between rooms, roof, landscaping, boundaries and dimensions are estimates. Only the main bedroom appears in the photos. The listing supplies the bedroom count, parking and barbecue amenities. The tour labels spaces without photos as estimates. It cannot establish the listed floor and land areas. The original camera studies and review decisions remain separate.

To refresh only the tour after building the comparison, run `.venv/bin/python pipeline/property_tour.py`. Use `PHOTO_ONLY=1 node pipeline/geometry_browser.mjs` to exercise both pages at desktop and phone sizes. To share the interactive bundle, serve just `dist/geometry-photo/` over HTTP with `plan.html` as the entry.

Open the [camera comparison](http://127.0.0.1:8087/geometry-photo/). Select a photograph in the heading. Drag the divider, or switch among the photograph, the new render and the previous object preview. The region menu ranks increases in mean absolute RGB error first. Select a region to see its bounds. The score uses the original polygon inside those bounds, including occlusions. The full-frame scores also measure structural similarity and edge agreement within two pixels. Only identical decoded RGB values count as an exact match.

Choose **Assembled model · Estimate** to inspect the draft from all 14 cameras. The divider compares the original photo with the shared WebGL render. **Previous** shows the independent object preview used as the baseline for the scores. The export checks each image against its review assignment. This mode retains disputed surfaces and separate local frames for rooms with unknown connections. The walkable tour supplies an estimated placement for those rooms.

In **Independent fit**, all 14 comparisons keep the independent survey camera, shell and openings fixed. Camera 10 uses a separate living room furniture fit. Eleven other cameras retain the existing objects and add materials, lighting and render details. Dining and Kitchen fit measured points in [photo-fit.yaml](properties/1018/architecture/photo-fit.yaml) against the native photograph. Each assembly gets up to five steps. A step must improve landmark error and net silhouette overlap, preserve visible marks, limit overlap loss to 0.025 against the starting scene and introduce no new reported physical errors. When a wall annotation overlaps its mounted shelf and plants, the visible wall target excludes their photographed outlines in both comparisons. They retain separate scores.

Blender checks ten projected points against the survey camera before rendering. The renderer receives construction meshes, surface maps and camera data. Only the three framed prints use photographed artwork. The lighting, passage enclosure, wall above the side door, entry transom, curtain folds, fan support and accessory details are local estimates for each view. The placement checks use the construction primitives. Inspect the rendered details and any higher region errors separately. This study cannot approve a stage or change a previous scene.

The table below the frame compares objects with the same ID and an individual furniture or detail outline in both photos. The offset measures the distance between base centres in the layout frame. Each camera projects all eight corners of both oriented boxes. The largest distance to a nearest corner in either direction measures disagreement. A corner behind the near clip plane makes the pixel test unavailable. The comparison flags differences exceeding 1% of the shorter of the two longest dimensions unless both cameras report at most one pixel. This screen measures placement and size only. Symmetric boxes can conceal different orientations, and two independent estimates can both be wrong. Keep conflicts open for the shared geometry review.

Choose **Shared geometry · Trial** in 04, 08 or 10 to compare one set of 27 furniture and detail pieces across those three views. The trial starts from the independent results, holds 08 fixed, and fits a copy of the 04 camera alongside the island, stools, dining set, oven run and fan. The [joint settings](properties/1018/architecture/photo-bundle.yaml) include the background points that constrain the camera and the Living landmarks reserved for evaluation. The Living comparison scores only points that exist in all three models. The island end panel is absent from the original Dining geometry and its two points are excluded. The trial keeps the local shells, lights and surrounding objects. The oven cabinet stands away from the east wall and its backing is inferred. The fan rod reaches the local roof in each view. Neither support has been surveyed.

In this mode, the independent Cycles render is the baseline for image scores and the outline warnings. Every outline is checked again after moving the camera. Read the list of losses even when mean landmark error improves. Trial scenes and results stay under `.work/geometry-first/photo-match/joint/`. They cannot replace an independent fit or close a dispute.

Choose a region to compare mean brightness and fine contrast in the photograph and render. Fine contrast measures mean absolute grayscale difference from a Gaussian blur with a 1.5 pixel standard deviation. A four-pixel inset keeps the filter inside the annotation. Fewer than 64 interior pixels give no estimate. Use this to locate flat surfaces, then inspect the lighting, texture and edge placement directly. Shadows, noise and overlapping objects also affect this measure.

The floor texture uses the same scale and world coordinates in both rooms. Grain affects the surface normal and roughness. Each lighting setup still has an estimated tint, brightness curve and average roughness. Keep the geometry fixed during material trials and compare the full frame as well as the surface. A closer colour match can come with weaker edge or structural similarity.

In the 32-sample run, the mean structural similarity across all 14 independent frames rose from 0.641 to 0.673 against the object comparison. Mean absolute RGB error fell from 31.15 to 28.98 on a 0–255 scale. Some cameras regressed, including Hall. These metrics measure the independent renders against the photographs used for fitting. They do not measure the accuracy of the illustrative tour.

The default render uses 32 samples. Use `npm run photo:match -- --samples 8` for a draft or pass `--python PATH` to select another Blender environment. Each scene, attempt log, render and measurements stay in `.work/geometry-first/photo-match/<photo>/`. The viewer in `dist/geometry-photo/` includes the measurements, image fingerprints and unresolved issues from earlier layers.

### Detailed walk and camera checks

After `npm run photo:match`, run `npm run realism` followed by `npm run test:realism`. The default uses the Blender Python environment above. Pass `-- --python PATH` to use another bpy installation or `-- --no-cycles` to omit the path-traced stills and lighting trial. The draft stays separate from reviewed geometry. Use `-- --study dist/geometry-first --require-verified` to require an approved source.

Serve `dist/geometry-surfaces/` and open **walk.html** to start inside the living room. Drag to look around. Use WASD or the on-screen arrows to move. The room selector jumps to another space. The 2D plan and photo links use the same site registration. **walk-review.html** compares each listing photo with both browser renders and the optional path-traced still. The original listing images appear in the comparison and reference links. Only the framed art uses measured photo crops as surface textures.

The [realism workflow](skills/geometry-first/realism.md) describes the geometry freeze, detail recipes, material checks, depth-tested object review and lighting trials. Find the latest run in `.work/geometry-first/realism/latest.json`. Repeating the command reuses matching bake and image checkpoints. Each review packet contains one camera and at most six observations. Treat the imagery as an interpretation of the property, including both unseen bedrooms and estimated connections.

The final stage identifies likely materials for individual parts using the photo survey and mesh assignments. It checks two physical finishes in the live renderer. It preserves the lighting study under `dist/geometry-realism/`. Run `npm run materials` to repeat only the surface stage. Open **items.html** to search by item or finish, inspect the source, earlier render and new result, and compare fine texture and highlight contrast at the same pose. The original path-traced stills predate these live material changes. The measurements cannot establish exact material composition. See [material assessment](skills/geometry-first/realism.md#14-identify-the-material-on-each-part) for the selection rules and individual review packets.

### Private product references and six-angle checks

The realism build starts from the sealed study, exterior and 2D layout. It assesses all 566 placed items and the garden and upper infill assemblies before detailed mesh construction. The [design locks](properties/1018/references/) currently cover 183 items with 52 approximate products, 24 with photo-based construction and 361 with procedural decisions. No brand identity is confirmed. The fallback search used the [IKEA US product catalogue](https://www.ikea.com/sitemaps/sitemap.xml) and [Poly Haven model catalogue](https://api.polyhaven.com/assets?t=models) to look for related construction. Negative findings describe that search scope.

- Use `npm run realism -- --offline` to rebuild with the local designs. The existing sealed camera study, original listing photographs and installed dependencies are still required. Product downloads and the inspection cache are expendable for rendering. The default run verifies the original bytes under `$XDG_DATA_HOME/reve-reconstruction/references/1018/` (normally `~/.local/share/reve-reconstruction/references/1018/`). It retries missing downloads at their pinned URLs. A checksum disagreement stays open.
- A new, unresolved design starts one authenticated, read-only Codex research job with web search enabled. Use `--researcher /absolute/path` for a trusted JSON worker instead. The [worker brief](pipeline/references.py) specifies the evidence and response fields. For new negative decisions the worker records at least two distinct queries and the inspected alternatives with rejection reasons. A failed or incomplete search leaves a provisional design for the next online build. A completed search locks the selection before the first download. Commit the resulting JSON. Repeated builds of the current property need zero searches.
- Open **Materials → Inspect six angles** to see the front, side, rear, oblique, detail and in-place views of the selected item. The sheets use the final lighting and finishes after material rollback. Attached parts also show the fitted assembly. Select **Show → Needs correction** to see the affected items and the checks they failed. The public bundle includes only synthetic inspection sheets. Private comparisons and one-item review packets live under the path in `.work/geometry-first/references/latest.json`. Keep this directory private. Each packet contains the evidence, support, selected design, components, original paths and checks still requiring judgment.
- [Property patterns](properties/1018/patterns.json) link unobserved copies to photographed items. For a newly supported construction change, add a list under the object key in [reference overrides](properties/1018/reference-overrides.json). Each entry names a `photo`, `mark` and the individual `geometry` or `surface` parameters supported by it. Contradictions go into the private packet. Review and correct the object using the same reference. Keep placement changes in the survey workflow.
- Only after an explicit user request, use `.venv/bin/python pipeline/references.py --replace OLD_ID replacement.json`. Supply a single complete design record with a new ID. The original decision remains in its history and the original images stay in their own directory. Keep all product originals, catalogue contact sheets and private viewer URLs out of Git.

### Review objects up close

The walk builds a private queue for all 568 keys, including inferred objects. Building and collecting use no visual reviewer calls. Run a small pilot with the same authenticated Codex CLI used for camera review.

```sh
npm run review:objects -- --items kitchen.fridge kitchen.hob kitchen.ovenface --max-jobs 3
npm run review:objects -- --items kitchen.fridge.upper kitchen.fridge.lower kitchen.oven --max-jobs 3
npm run review:objects -- --collect-only --require-verified
```

Each job sends one item's final inspection, any assembled sheet, original and rendered camera pairs and applicable private product images to a fresh read-only reviewer. The default limit is one pending job. Omit `--items` to continue through the queue. The limit counts fresh calls. A second run skips completed reviews including requests for corrections. Collection only checks existing evidence.

Follow the [correction loop](skills/geometry-first/realism.md#15-review-the-final-object-and-its-assembly). The strict check always covers the entire property and the camera study, even after a filtered pilot. A diagnostic run can finish with pending reviews. The strict forms of `npm run materials` and `npm run realism` take `-- --require-verified` and preserve the previous final walk on review failure.

### Revisions and assumptions

The command `.venv/bin/python pipeline/cli.py geometry-first --rounds N` stops at a **total** of N rounds. The default is ten. Repeating the command reuses matching checkpoints and regenerates the inspection export. Independent revisions and six-object wave checkpoints live under `.work/geometry-first/NN/<input digest>/`. The shared directory contains the round 8 lock, round 9 finishes and round 10 scores. The old optimizer's resume command and checkpoint are separate.

- The [14 input scenes](properties/1018/geometry/) contain independent camera priors, architectural estimates and assignments for all 421 existing marks, plus inferred geometry and additional observations. Local numerical agents fit one editable construction each, with attached parts attributed to their parent. The solver uses original photo landmarks and lines, calibrated rays, support constraints and Embree visibility against the same primitives as Three.js. The diagnostic masks use the native photo aspect ratio. Completed waves are resumable without another model provider.
- Round 0 validates all camera surveys on the 2D layout before placing objects. Rounds 1–2 check calibration against the structural shell, including pool surfaces. Rounds 3–4 fit doors, windows, stairs and other openings. Round 5 fits large furniture and round 6 fits small objects. Round 7 rechecks all independent views. In round 8 the coordinator compares the strongest observed geometry and a visibility-weighted consensus using the frozen cameras. It scores both full scenes using all views and gives extra weight to the weakest view. A seal guards the selected geometry and cameras during appearance tuning. Round 9 samples marked surfaces. Round 10 estimates exposure, renders shadows and approximate reflections, and measures all cameras.
- The older local survey rectangles total 149.54 m² excluding entrance, terrace and pool. That is a consistency check against the listing's 150 m². The plan has uncertain connections and overlapping areas. Architectural ranges are heuristic margins of 10% or 22% depending on landmark coverage, with a minimum of 0.05 in the stated units. The calibration points also contribute to evaluation. These estimates cannot establish survey accuracy.
- The entrance inset registers against the hall door. The two door states share slab dimensions. The laundry is shifted clear of the porch. Baths and laundry remain provisional insets. Photos 6 and 11 suggest opposing vanity locations. The reflected door in 11 and turquoise area in 14 remain unresolved. Roof intersections, small fittings and truncated furniture can still disagree across views.
- **Paired depth IoU** compares original annotations grouped by registry link against visible surfaces from each workflow. **Silhouette IoU** includes all original marks, using the frozen manual render outlines for the control and visible geometry for the new workflow. Transparent screens have a separate visibility pass that preserves the objects behind them. Possible occlusion means less than 35% of the expected area. Projected errors use the 400 × 300 grid except for native landmark pixels. Architecture measures the fraction of annotated line pixels within three grid pixels of a render edge. Texture, shadow, RGB and luminance are image proxies. Results use per-photo means. Added observations do not enter the paired score.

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
| refit | Make one additional camera-only comparison per selected view using the validated objects. Repeating the command skips completed views. |
| photos | Validate per-camera marks, check image fingerprints and regenerate the parts overlay. Exit with an incomplete status if any camera lacks a current review. |
| fine-tune | Run up to ten rounds per selected camera using the marked regions and the accepted scene. Use `--continue-photo` to resume. |
| review | Print the last per-camera comparison, stop reasons and accepted edits. |

New optimization jobs rotate the last checkpoint to `.work/previous.json`. The default Balanced preset starts from the prior fit in `revisions/balanced.json` on the corrected model. Camera 14 receives the same translation as its new bathroom inset. **Before** and **After** use identical source geometry so their difference isolates numerical fitting. Exported review jobs start from the accepted model. The coordinator writes `.work/checkpoint.json` atomically and refreshes the studio after validation. To promote a reviewed result, retain its scene, progress, history and tokens in `properties/1018/revisions/accepted.json` and rebuild. Preserve the old revision in Git.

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
- Omit a stop condition to disable it. All enabled similarity thresholds must pass for every targeted view and its annotated objects. A cycle cap, patience, token limit or exhausted numerical candidates can stop the search earlier. The Balanced job applies independent calibration limits per camera and independent placement, geometry and finish limits per priority assembly. It also searches the remaining shared parameters. Explicit object jobs track the selected components separately.
- Protected trials reject new missing objects, view quality drops over 0.001 and annotated IoU drops over 0.035. Main-building edits conservatively include the courtyard and connected spaces. Detached rooms have their own camera groups. Lighting and global material edits check every camera. Per-object edits first screen the annotated views and check all connected views before acceptance. Only improvements are committed. See `pipeline/metrics.py` for the objective and `revisions/review.json` for geometry and material review notes. Clear a review when a change needs renewed inspection.

## One analyst per photograph

Follow the [coordinator skill](skills/coordinator/SKILL.md) and [photo analyst skill](skills/photo-analyst/SKILL.md). Assign each camera to a distinct owner. Keep that assignment through the final visual check. The initial inventory includes visible parts beyond the 3D registry. A null object ID preserves an unresolved match. The coordinator verifies all pre-existing evidence IDs and checks five attributes for every mark.

From a built studio, use the following commands for a new job.

```sh
.venv/bin/python pipeline/cli.py photos
.venv/bin/python pipeline/cli.py fine-tune --rounds 10
# After the assigned agents recheck their files against the final renders
.venv/bin/python pipeline/cli.py photos --record 1 2 3 4 5 6 7 8 9 10 11 12 13 14
```

The CLI uses [saved reviews](properties/1018/annotations/photos/) by default. Record only photos that the owner actually checked. Reviews are tied to the source, original marks, camera capture key and object-ID buffer. The render must match exactly or have negligible RGB rounding differences on a 24 × 18 sample grid with identical capture and ID fingerprints. A changed render keeps the original marks visible and hides outdated verdicts. A different graphics stack may require a new render check.

The [photo preset](properties/1018/targets/photos.json) runs a maximum of ten rounds per view. Each round proposes a bounded camera correction and, when eligible, a shared assembly correction. It prioritizes unresolved geometry, placement, yaw and colour using the marked parts and their errors. Even marks with no registry link influence the comparison. The objective combines the existing score (80%), mean agreement inside the photo outlines (15%) and worst region agreement (5%). Protected trials reject increases above 0.045 in any marked region's mean absolute RGB error. Changes still pass the original cross-view checks and physical constraints. This search cannot synthesize missing geometry or identify an exact paint formulation.

For a trusted external adapter, add `--agent PATH` and set `--reserve` for its per-request allowance. Each owner receives one mark packet and one check packet with the previous inventory and final render. The adapter routes both by owner ID. Batches contain up to four calls and continue until the queue drains or the token cap blocks progress. Incomplete jobs fail visibly. The local adapter budget is separate from Codex conversations. The current review used 14 dedicated Codex agents and local numerical fitting.

The photo checkpoint and owner responses are stored in `.work/photo-fit.json` and `.work/photo-owners.json`. Resume with the same options plus `--continue-photo`. Preserve the previous accepted scene as `revisions/detail.json` before promoting a reviewed photo fit with `base` set to `detail`. Keep the matching final per-photo records in Git. The studio compares those two revisions.

## Current photo fit

All 14 owners checked the same 421 original marks before and after 140 numerical rounds. The coordinator accepted 103 corrections. Mean silhouette IoU rose from 0.489 to 0.506 and SSIM rose from 0.447 to 0.451. The mean absolute RGB error across photo marks fell from 0.183 to 0.179. SSIM decreased slightly in 4 and 7. The owners still identified 74 missing or hidden counterparts. The numbers describe the fit to these photographs, with no independent physical survey.

## Inspecting doors, furniture and finishes

Run `optimize`, then `refit` to reproduce the detail pass. The second command back-projects visible object bounds at approximate assembly depth, then tests smaller steps towards a least-squares camera solution. It keeps the original job's locks, view protections and pose bounds. Both commands render the accepted state at full resolution.

- [Priority profiles](properties/1018/annotations/priority.json) specify finish hypotheses, local axes, pivots and editable geometry. The importer measures assembly dimensions from vertices in those axes. Dimensions include visible hardware and decorations. The entrance and hall share a modeled 1.62 × 2.29 × 0.067 m door slab. The open leaf turns about its jamb. Window frames and fixed fittings retain their attachments.
- [Clearances](properties/1018/constraints/clearance.json) specify ordered pairs, a separation axis and an assumed minimum gap in metres. Trials project rotated bounding boxes onto that axis. These constraints cover selected neighbours, including both sides of the bed. They are modeling assumptions. They do not establish building tolerances.
- Click **Results → Measurements** on a photo and select an object to open the overlay. Green outlines the photo annotation and amber shows the projected bounding box. The registry reports visible extents on the diagnostic grid, centre offset, projected principal-axis error, estimated model yaw and RGB medians from overlapping pixels. Shadows, reflections and exposure affect these samples. The photos cannot establish paint codes or precise material composition.
- The detail score weights silhouette IoU at 35%, centre alignment at 12%, width and height at 12% each, orientation at 9%, colour at 14% and local texture at 6%. The view objective combines the image metrics with both the mean and the weakest priority score. A protected trial also rejects individual priority score drops above 0.025, extra log-size errors above 0.13 per dimension, centre error increases above 3.5% of the diagonal, angle increases above 0.18 radians or sampled colour error increases above 0.065. These are per-trial limits. A nonzero score can coexist with disjoint masks, which Results flags separately.
- Use parameters such as `bedroom.nightstands.left.red`, `living-room.door.yaw` or `dining.table.width`. The solver estimates bounded RGB multipliers for each assembly from the median of observed colour ratios across its views. The same vertex colours are used by every camera. Lock `materials` to freeze global and per-object adjustments.

## Specialist interface

The first pass used reviewed human-readable photo annotations and local numerical search, with zero external specialist calls. The 60,000-token budget covers dispatched specialist jobs across stages. The CLI works without a model provider. The eight [role instructions](agents/) and [skills](skills/) are project-local.

For assisted runs, supply a trusted executable with `--agent /absolute/path --reserve 4096`. The adapter receives one JSON request on stdin with role, stage, instructions, local crops, existing values, editable paths and maximum tokens. It must enforce that total input and output allowance, then write one JSON response such as `{"tokens":650,"changes":{"kitchen.island.width":1.02},"findings":"End panel ends inside the reference edge."}`. The coordinator precharges each job before running up to four disjoint proposals in parallel per stage. It refunds unused reservations on success and retains interrupted reservations. It applies proposals serially through the same local comparison and rollback checks. Review jobs return findings with empty changes. No external service or agent executable is bundled.

## Evidence limits and provenance

- `engine/source/` contains the fixed legacy mesh, batch layout and licensed bundled renderer needed as inputs to the procedural generator. `engine/all.mjs` rebuilds the architecture, appliances, furniture and fixtures. `engine/bake.py` computes ambient occlusion and bounce lighting. The Three.js adapter preserves semantic vertex IDs through batching. [Asset credits and licenses](engine/assets/licenses.txt) cover Three.js, Poly Haven assets and fonts.
- The registry uses procedural part tags, with welded mesh connectivity and property-specific spatial rules as a fallback. Grouped parts and bounding dimensions are estimates. The plan is a schematic with line-of-sight clipping against mapped walls. The walking collision volumes are hand-authored. Large topology changes require revisiting the map and collision bounds.
- Original observations are manually reviewed coarse polygons, including separate reflection regions. The ID pass estimates visible pixels on a 360-pixel-long-edge grid. It skips transparent shower screens and treats reflected content separately. Occlusion compares isolated and shared depth passes for substantial surfaces. Unannotated rendered objects are review candidates. Dark-region IoU and edges inside marked reflective areas approximate shadow and reflection alignment.
- Calibration uses manually estimated points in all 14 views, shared architectural landmarks in 4, 7, 8 and 10, vanishing directions, bounded lens priors and image comparisons. Landmark errors are relative to the fixed survey points used for calibration. The lens equivalent uses the full-frame diagonal. Zero radial distortion is a prior. The side-mounted toilet, window and continuous mirror in photo 14 conflict with the doorway and separate mirrors in 3. The model treats 14 as a provisional third bathroom. Connections to the detached insets, the relationship between 6 and 11 and the two unobserved bedrooms remain unverified.
- Full-size renders are measured on the diagnostic grid for consistency. The first Balanced pass improved mean SSIM from 0.416 to 0.427. The follow-up revised both geometry and annotations, so silhouette scores from the first pass use a different reference set.

## Previous detail pass results

The corrected model includes 203 registry entries, 37 priority assemblies and 50 priority observations across 14 photos. The bounded fit accepted 248 changes. The camera-only pass accepted eight more. Nine initial camera searches reached convergence and five reached the cycle limit. All 14 views remain below the requested similarity thresholds.

| Measure | Before | After |
| --- | ---: | ---: |
| Mean SSIM | 0.434 | 0.447 |
| Mean photo silhouette IoU | 0.393 | 0.489 |
| Mean priority observation IoU | 0.378 | 0.475 |
| Mean priority centre error, fraction of diagonal | 0.038 | 0.025 |
| Mean priority projected axis error | 13.6° | 11.5° |
| Mean absolute median RGB error, sampled overlaps | 0.150 | 0.075 |

Mean priority detail score improved in every photo. SSIM decreased in 2 and 6. Overall silhouette IoU decreased slightly in 6. The distant doors in 4 still miss their annotated outlines. The bench in 7 and left nightstand in 12 also have weak overlap. Use Results to inspect individual changes.
