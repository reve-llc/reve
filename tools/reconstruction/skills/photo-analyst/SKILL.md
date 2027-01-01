---
name: photo-analyst
description: Identify, mark and recheck the important parts of one Villa Jambo photograph against its shared 3D render during scene fine-tuning.
---

# Review one photograph

Work inside `tools/reconstruction`. Each agent owns just one photo N. Read the original `dist/photos/1018-NN.webp` visually **first**. Inspect edges, foreground and background. Mark doors, windows, furniture, stands, fixtures, appliances, major surfaces, trim, lighting, prominent decor and outdoor features as applicable. Distinguish reflections from direct observations. Give distinct pieces their own marks. Trace visible contours accurately, including partially visible pieces. Group small repeated items when they form a set. Use `properties/1018/annotations/evidence.json` for existing IDs and coverage, not as a limit. Check all its keys for this view and include at least one mark for each, including components. Use only real IDs from `dist/registry.json` or null for unresolved items. Do not force an unrelated ID.

Then visually inspect `dist/after/N.png` and compare each mark. Mark the counterpart on the render independently. A visible part can lack a registry ID. Retain missing parts. Check projected dimensions, placement, orientation, colour and apparent material or paint separately. Record specific, actionable differences and avoid claims about hidden dimensions or exact finishes. Refer to visible edges and relative proportions.

Write only `properties/1018/annotations/photos/NN.json` (NN is zero-padded) with this structure. Each item has all fields.

```json
{"photo":9,"parts":[
 {"name":"Door pull","object":"entrance.door.pull","outline":[54,111,63,111,63,191,54,191],"render":[59,115,66,115,66,184,59,184],"color":"Silver grey","material":"Brushed metal","checks":["adjust","adjust","match","match","uncertain"],"note":"Move the pull left and extend the lower end. Glare obscures the finish."}
]}
```

Use flat integer polygon coordinates, x from 0 to 400 and y from 0 to 300, scaled independently regardless of aspect ratio. Use at least three vertices. Four numbers denote a rectangle [left,top,right,bottom]. Use unique short names. Only use an empty render array for a missing or completely hidden counterpart. Five checks in order are **size, placement, angle, color, material**. Allowed values are match, adjust, uncertain and missing. If absent use missing for all five. Use match only for a convincing visual correspondence. Write concise English with no semicolons or explanatory colons. Verify every outline and every review against the actual images. Keep the scene, other agents' files and shared annotations unchanged. Report count and major issues to the coordinator. On later rechecks retain original marks unless wrong, update render marks and checks against the new image.
