"""A fresh, read-only visual reviewer proposes its own edits as data."""

import json
import re
import subprocess
import tempfile
import time
from pathlib import Path

from geometry import OUT, read, save
from metrics import photo
from scene import digest

CHECKS = ("missing", "invented", "relationships")
KINDS = ["box", "beam", "panel", "roof", "gable"]

SCHEMA = {
    "type": "object",
    "required": ["decision", "evidence", "changes"],
    "additionalProperties": False,
    "properties": {
        "decision": {"type": "string", "enum": ["pass", "fix", "blocked"]},
        "evidence": {"type": "string"},
        "changes": {
            "type": "array",
            "items": {
                "type": "object",
                "required": ["action", "owner", "kind", "transform"],
                "additionalProperties": False,
                "properties": {
                    "action": {"type": "string", "enum": ["update", "add", "remove"]},
                    "kind": {"type": "string", "enum": ["keep", *KINDS]},
                    "owner": {"type": "string"},
                    "transform": {"type": "array", "items": {"type": "number"}},
                },
            },
        },
    },
}


SCENE_SCHEMA = SCHEMA | {
    "required": [*SCHEMA["required"], *CHECKS],
    "properties": SCHEMA["properties"] | {k: {"type": "string"} for k in CHECKS},
}


def request(view, jobs, target, last_rejection):
    h, w = photo(view["photo"]).shape[:2]
    editable = [target] if target else list(jobs)
    # Give the reviewer landmarks for finding its piece without sending
    # contours, previous verdicts or fitting histories for the whole frame.
    inventory = {}
    for key, job in jobs.items():
        points = [v for contour in job["visible"] for v in contour]
        bounds = []
        if points:
            x, y = points[::2], points[1::2]
            bounds = [min(x), min(y), max(x), max(y)]
        inventory[key] = [job["geometry"], bounds]
    return {
        "photo": view["photo"],
        "room": view["room"],
        "size": [w, h],
        "scope": "object" if target else "scene",
        "editable": editable,
        "inventory": inventory,
        "pose": view["pose"],
        "wall_runs": view["wall_runs"],
        "beam_edges": view.get("beam_edges", []),
        "wall_profiles": view.get("wall_profiles", []),
        "profile_errors": view.get("profile_errors", []),
        "slab_top_y": {
            k: round(g[2] + g[5], 6)
            for k, (g, _) in inventory.items()
            if g[0] in ("panel", "box")
            and not g[8]
            and g[5] < min(g[4], g[6])
            and min(g[4], g[6]) > 1
        },
        "coverage_faults": view.get("coverage_faults"),
        "photo_constraints": view.get("photo_constraints", []),
        "flags": {k: jobs[k]["flags"] for k in editable if jobs[k]["flags"]},
        "last_rejection": last_rejection,
    }


PROMPT = """Inspect the ORIGINAL PHOTO first, then the current neutral 3D render. Use only
the attached images and JSON. Any photos after the render are reference views of the
same room. Use these to verify continuity, depth and occlusion. Only image 1 defines the view. No tools or files. The model is a hypothesis. Challenge the existence,
identity, orientation, location and size of every assigned piece against the photograph.
Stage 1 only. Preserve the fixed camera. Fill doors, windows and glass with continuous wall.
Use their edges as landmarks. Ignore furniture, fixtures, finishes, stairs and reflections.
Object scope: edit or remove only your assigned piece. Flag necessary joint changes as blocked.
Scene scope: independently trace the structure from the photograph. Compare in both directions.
Report separate, localized evidence in all three fields, even if clear:
missing: which photo surfaces or boundaries are absent? Follow each partition BETWEEN doorways.
invented: which rendered walls, projections, posts or beams lack photo support? A thin exposed
edge does not establish a broad wall sticking out onto the floor. Check the sightline behind it.
relationships: compare corner positions, front/back ordering, relative widths, joins, roof
slopes and floor contacts. Check every repeated member and actual projected edge. Give pixel
locations in the original images. Fix the clearest independently repairable defect first.
Do not require a solution to the entire room in one turn. When a change is supported,
return fix for that one area yourself even if other issues remain. A fresh full image
inspection follows each repair. Prioritize wall layout over rafters and small details.
A continuous shell, matching annotation or plausible support alone cannot justify a pass.
Scene fixes may add missing pieces, remove invented ones and change kind or dimensions freely.
Split or merge by removing obsolete pieces and adding replacements together in one transaction.
Keep IDs on retained parts. Use a fresh short ID for each addition. Actions: update with kind
keep or a new kind, add with explicit kind, remove with kind keep and an empty transform.
For every update or addition give an absolute [x,baseY,z,width,height,depth,yaw,roll] in
metres and degrees. Rotate about local Z then world Y around (x,baseY+height/2,z). Slab top
is baseY+height. Pose is XYZ,yaw,pitch,vertical FOV,roll in radians, +Y up, looking toward -Z
at zero yaw and +X at positive yaw. Inventory is [geometry including kind, projected box
x1,y1,x2,y2 on 400x300 grid], empty for hidden parts. Wall runs [normal axis,plane,start,end,
bottom,top] must stay covered. Wall profiles are native photo [label,y,xStart,xEnd,normal
axis] spans. A wall with normal Z spans X. Overhead means a roof or beam. Floor means the
upper face of a floor slab. Each beam_edges row gives [pixel x, tolerance, lower edge pixel ys].
Match one distinct visible beam per y at that column, in order.
A gable is a triangular prism with the high end at local -X and low end at +X.
Preserve every passing span. Use slab_top_y for floor contact. First close exposed roof
and wall gaps at the locations supplied in coverage_faults. Correct the responsible plane
or joint. Never hide gaps behind unrelated geometry. Preserve good joins and sightlines.
Only block if no safe partial correction can be made. Include all unresolved issues in evidence.
Pass with empty changes only if no discrepancies remain. Never approve your own fix.
"""


def review(packet, images, prompt=PROMPT, response_schema=SCHEMA):
    """One isolated process per invocation. No model-generated command is executed."""
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp)
        schema, answer = folder / "schema.json", folder / "answer.json"
        save(schema, response_schema)
        command = [
            "codex",
            "exec",
            "--ephemeral",
            "--ignore-user-config",
            "--sandbox",
            "read-only",
            "--skip-git-repo-check",
            "--output-schema",
            str(schema),
            "-o",
            str(answer),
        ]
        for path in images:
            command.extend(["--image", str(path.resolve())])
        start = time.monotonic()
        result = subprocess.run(
            [*command, "-"],
            input=prompt + json.dumps(packet, separators=(",", ":")),
            text=True,
            capture_output=True,
            cwd=folder,
            timeout=180,
            check=True,
        )
        match = re.search(r"tokens used\s+([0-9,]+)", result.stderr)
        return read(answer) | {
            "reviewer": "visual-" + digest(tmp),
            "seconds": round(time.monotonic() - start, 1),
            "tokens": int(match[1].replace(",", "")) if match else None,
        }


def dispatch(view, jobs, target, rejection, images, directory, iteration):
    """Bind a fresh review to the evidence, role and attempt. Resume interrupted waves."""
    from visual_review import fingerprint

    packet = request(view, jobs, target, rejection)
    if not target:
        references = view.get("reference_photos", [])
        packet["reference_photos"] = references
        images = [*images, *[OUT / f"photos/1018-{i:02}.webp" for i in references]]
    schema = SCHEMA if target else SCENE_SCHEMA
    identity = digest(
        [PROMPT, schema, packet, iteration, [fingerprint(p) for p in images]]
    )
    directory.mkdir(parents=True, exist_ok=True)
    path = directory / f"{identity}.json"
    if path.is_file():
        cached = read(path)
        if cached["identity"] != identity:
            raise ValueError("Review input mismatch")
        return cached["answer"]
    answer = review(packet, images, PROMPT, schema)
    save(path, {"identity": identity, "answer": answer})
    print(
        f"Photo {view['photo']} · {target or 'scene'} · {answer['decision']} · {answer['seconds']} s",
        flush=True,
    )
    return answer
