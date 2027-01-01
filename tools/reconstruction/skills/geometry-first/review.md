## Visual review and retries

Start each layer with the pilot photos. After the layer checks, round 7 writes source photos, neutral renders and mark histories to `.work/geometry-first/pilot/`. Inspect each full frame, then the flagged parts in `review-N.json`. Check ceiling seams and beam bearings, door swing and hardware, counts of repeated furniture, leg contacts, shadows, objects in the foreground and background items missing from the inventory. Look for unmarked defects even on high-scoring surfaces. Repeat for the remaining photos in `.work/geometry-first/independent/`.

- Compare the actual outline with the visible surface it names. Use `include` for the visible members of a whole assembly. Use `components` when a mark isolates a single part. Keep the source marks intact. Match the same physical item to one stable ID across views before combining estimates.
- Inspect the shared neutral frame and final render against the photo. Check every affected view including the reverse angle after a repair. Inspect both warning lists in the camera panel and the object history. Resolve an issue in the editable source, construction, support rule or merge proposals. Keep a diagnostic export for comparison before rerunning.
- The local fitting agents perform numerical checks only. Assign the visual work in `.work/geometry-first/reviews/<token>/queue.json` to reviewers who can open all four referenced images in the current draft folder. Each job has its own key. Check the whole frame independently and inspect attachments together with their parent. Record visible evidence for each decision. Never infer a visual pass from overlap, a completed round or another object's verdict.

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
