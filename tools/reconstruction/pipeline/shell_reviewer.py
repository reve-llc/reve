"""A fresh, read-only visual reviewer proposes its own edits as data."""

import json
import re
import subprocess
import tempfile
import time
from pathlib import Path

from geometry import read, save
from metrics import photo
from scene import digest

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
                "required": ["owner", "transform"],
                "additionalProperties": False,
                "properties": {
                    "owner": {"type": "string"},
                    "transform": {"type": "array", "items": {"type": "number"}},
                },
            },
        },
    },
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
        "flags": {k: jobs[k]["flags"] for k in editable if jobs[k]["flags"]},
        "last_rejection": last_rejection,
    }


PROMPT = """You review and correct one Stage 1 structural render. Image 1 is the source photograph.
Image 2 is the current neutral render. Use only the attached images and JSON. No tools or files.
Object scope: review exactly the one editable piece, including its joins. Other objects are
read-only references. Scene scope: review the entire assembled image, ONLY the listed pieces,
including relative positions, scale, missing contacts, intersections, slopes and perspective.
Ignore later objects and finishes. Doors, windows and passages are deliberately solid wall.
Keep camera, object identities, construction and inventory unchanged. Never cut openings.
Inventory values are [geometry, visible bounding box]. Boxes use x1,y1,x2,y2 on a 400x300 grid,
empty for hidden pieces. Geometry is [kind,x,baseY,z,width,height,depth,yaw,roll], metres,
+Y up, local Z roll then Y yaw in degrees. Pose is XYZ,yaw,pitch,vertical FOV,roll in radians,
looking toward -Z at zero yaw, positive yaw looks toward +X. Wall runs are [normal axis,
plane, horizontal start, end, bottom, top]. Preserve continuity and structural supports.
Check visible geometry, not a pixel-perfect match to noisy image edges. Inspect the actual
line of each joint. Pass small differences consistent with uncertainty. Report concise
concrete visual evidence. Pass with empty changes only when the assigned scope
is sound. For concealed parts check support geometry and explain uncertainty. If you spot a
defect, fix it yourself in this same response. Return fix with the smallest justified changes,
one absolute eight-number transform WITHOUT kind per edited owner. A scene fix may coordinate
several listed objects. Preserve good edges. Avoid speculative movement. If the correction is
outside scope or unsafe, return blocked with evidence and no changes. Never approve your own fix.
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
    identity = digest([PROMPT, packet, iteration, [fingerprint(p) for p in images]])
    directory.mkdir(parents=True, exist_ok=True)
    path = directory / f"{identity}.json"
    if path.is_file():
        cached = read(path)
        if cached["identity"] != identity:
            raise ValueError("Review input mismatch")
        return cached["answer"]
    answer = review(packet, images)
    save(path, {"identity": identity, "answer": answer})
    print(
        f"Photo {view['photo']} · {target or 'scene'} · {answer['decision']} · {answer['seconds']} s",
        flush=True,
    )
    return answer
