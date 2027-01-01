"""A fresh, read-only visual reviewer proposes its own edits as data."""

import json
import re
import subprocess
import tempfile
import time
from pathlib import Path

import numpy as np
from geometry import OUT, PROP, read, save
from geometry_quality import beam_bearings, rafter_fits
from metrics import photo
from roof_joints import beam_end, frame, seated_face
from scene import digest
from shell_quality import (
    floor_guides,
    gable_roofs,
    rafter_bears_on,
    render_shell,
    roof_crossings,
    wall_top_guides,
)
from solid import triangles
from survey_tolerance import PIXEL_ERROR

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


def scene_schema(occlusions):
    if not occlusions:
        return SCENE_SCHEMA
    evidence = {
        "type": "object",
        "properties": {k: {"type": "string"} for k in occlusions},
        "required": list(occlusions),
        "additionalProperties": False,
    }
    return SCENE_SCHEMA | {
        "required": [*SCENE_SCHEMA["required"], "occlusion_evidence"],
        "properties": SCENE_SCHEMA["properties"] | {"occlusion_evidence": evidence},
    }


PLAN_WALLS = read(PROP / "architecture/plan.json")["walls"]


def plan_walls(row):
    """Only expose surveyed wall segments intersecting the local footprint."""
    footprint = triangles(tuple(row)).reshape(-1, 3)[:, [0, 2]]
    low, high = footprint.min(axis=0), footprint.max(axis=0)
    return [
        line
        for line in PLAN_WALLS
        if all(
            min(a, b) <= hi and max(a, b) >= lo
            for a, b, lo, hi in zip(line[:2], line[2:], low, high, strict=True)
        )
    ]


def local_inventory(view, jobs, target):
    """Limit an object review to its own geometry, contacts and nearest peers."""

    def bounds(key):
        xyz = triangles(tuple(jobs[key]["geometry"])).reshape(-1, 3)
        return xyz.min(axis=0), xyz.max(axis=0)

    low, high = bounds(target)
    kind = jobs[target]["geometry"][0]
    keys = {target, *view.get("occlusions", {}).get(target, [])}
    # Keep the required support in scope even after a move opens a gap.
    for edge in view.get("floor_edges", []):
        owners = edge[1:3] + edge[6:]
        if target in owners:
            keys.update(owners)
    for slab, *walls in view.get("floor_bearings", []):
        if target == slab:
            keys.update(walls)
        elif target in walls:
            keys.add(slab)
    for field in ("rafter_bearings", "eave_runs", "cap_bearings"):
        for run in view.get(field, []):
            if target in run:
                keys.update(run)
    for join in view.get("beam_joins", []):
        if join[6:] and target in join[4:6]:
            keys.update(join[4:6])
    peers = []
    for key, job in jobs.items():
        if key == target:
            continue
        a, b = bounds(key)
        if np.all(low <= b + 0.001) and np.all(a <= high + 0.001):
            keys.add(key)
        if job["geometry"][0] == kind:
            peers.append((np.linalg.norm((low + high) - (a + b)), key))
    # Adjacent repeated rafters can be separated by open space.
    keys.update(key for _, key in sorted(peers)[:2])
    return {k: job for k, job in jobs.items() if k in keys}


def truss_bearings(context):
    """Check each end centre against the other timbers in their own frames."""
    (key,) = context["editable"]
    members = context["inventory"]
    row = members[key][0]
    if (
        row[0] != "beam"
        or not row[8]
        or context.get("seated_beams")
        or context.get("top_seats")
    ):
        return []

    kinds = ("beam", "panel") if key == "kitchen.crossbeam" else ("beam",)
    return beam_bearings(
        row,
        {name: g for name, (g, _) in members.items() if name != key and g[0] in kinds},
    )


def underside_contact(row, support, high):
    sign = np.sign(frame(row)[1][0, 1]) * (1 if high else -1)
    point = beam_end(row, sign, underside=True)
    return point.round(6).tolist(), bool(rafter_bears_on(row, support, high))


def visible_masks(view):
    """Share a native first-hit render across the pieces that need one."""
    ids = None

    def visible(key):
        nonlocal ids
        if ids is None:
            _, ids, _ = render_shell(view)
        return ids == list(view["objects"]).index(key) + 1

    return visible


def locate_unsampled_beam(context, measured, visible):
    """Locate a beam whose bounds overlap only other members' survey marks."""
    (key,) = context["editable"]
    row, bounds = context["inventory"][key]
    if row[0] != "beam" or not bounds:
        return
    marks = {(x, y) for x, _, ys in context.get("beam_edges", []) for y in ys}
    if not marks or any(
        (x, y) in marks for x, y, _, _ in context.get("measured_beams", [])
    ):
        return
    # A sloping member can cross a large rectangular image area. When all
    # surveyed edges there belong outside its local inventory, use the
    # actual visible run. Never discard an unaccounted or failed sample.
    others = {(x, y) for x, y, _, owner in measured if owner != key}
    if not marks <= others:
        return
    ys, xs = np.nonzero(visible(key))
    if not len(xs):
        return
    cols = np.unique(xs)
    sample = cols[np.unique(np.linspace(0, len(cols) - 1, 7, dtype=int))]
    context["beam_edges"] = []
    context["rendered_run"] = {
        "note": "Render only. Each [x, top, bottom] locates this beam in the original. The nearby surveyed edges belong to other beams. Compare this run visually.",
        "columns": [
            [int(x), int(ys[xs == x].min()), int(ys[xs == x].max())] for x in sample
        ],
    }


def add_joint_evidence(context, sightlines=()):
    """Send numeric evidence only to the reviewer of the corresponding joint."""
    (key,) = context["editable"]
    # The photo band and one-pixel sampling allowance answer different
    # questions. Give only the owner its measured residuals beyond one row.
    bands = {
        (x, y): tolerance
        for x, tolerance, rows in context.get("beam_edges", [])
        for y in rows
    }
    for x, y, actual, owner in context.get("measured_beams", []):
        if (
            owner == key
            and (x, y) in bands
            and (abs(actual - y) > PIXEL_ERROR or abs(actual - y) > bands[x, y])
        ):
            tolerance = bands[x, y]
            context.setdefault("edge_residuals", []).append(
                {
                    "x": x,
                    "photoY": y,
                    "renderY": actual,
                    "errorPx": actual - y,
                    "tolerancePx": tolerance,
                    "withinBand": abs(actual - y) <= tolerance,
                    # beam_profile only emits an out-of-band measurement
                    # after checking uniqueness, both supports and exposure.
                    **(
                        {"samplingAccepted": True}
                        if abs(actual - y) == tolerance + PIXEL_ERROR
                        else {}
                    ),
                }
            )
    members = context["inventory"]
    row = members[key][0]
    if row[0] == "beam" and len(row) > 9:
        for other, (roof, _) in members.items():
            if seated_face(row, roof, above=True):
                context.setdefault("top_seats", []).append(other)
    if bearings := truss_bearings(context):
        context["truss_bearings"] = bearings
    if row[0] == "beam" and row[8]:
        for timber, upper, lower in context.get("rafter_bearings", []):
            if key != timber:
                continue
            for high, support in [(True, upper), (False, lower)]:
                if support not in members:
                    continue
                point, inside = underside_contact(row, members[support][0], high)
                context.setdefault("underside_ends", []).append(
                    ["high" if high else "low", support, point, inside]
                )
    # Verify the entire trimmed wall face, including any hip or ridge cuts.
    if row[0] in ("panel", "beam", "roof"):
        for other in members:
            panel, support = (key, other) if row[0] == "panel" else (other, key)
            wall, member = members[panel][0], members[support][0]
            if (
                wall[0] == "panel"
                and len(wall) > 9
                and member[0] in ("roof", "beam")
                and seated_face(wall, member)
            ):
                context.setdefault("panel_bearings", []).append([panel, support])
    if row[0] == "gable" and not row[8]:
        roofs = gable_roofs(row, {k: g for k, (g, _) in members.items()})
        if roofs:
            context["gable_roofs"] = roofs
    if row[0] == "roof":
        crossed = roof_crossings({k: g for k, (g, _) in members.items()})
        if key in crossed:
            context["roof_crossings"] = crossed[key]
    for check in sightlines:
        if check.get("end") and check["end"]["owner"] == key:
            # JSON object keys are strings. Preserve the same sorted order
            # before and after saving an assignment (e.g. photos 8 and 10).
            ranges = {str(i): band for i, band in check["ranges"].items()}
            context.setdefault("joint_survey", []).append(check | {"ranges": ranges})


def piece_token(token, context):
    # A grouped annotation may hide the fact that this member needs a
    # reverse view. That view is then added after the photo-wide digest.
    if context.get("individual") and context.get("reverse_view"):
        token = digest([token, context["reverse_view"]])
    for field in (
        "individual",
        "edge_residuals",
        "rendered_run",
        "truss_bearings",
        "top_seats",
        "panel_bearings",
        "supported_ends",
        "underside_ends",
        "gable_roofs",
        "base_coverage",
        "joint_survey",
        "provisional_end",
        "roof_crossings",
        "disputed_view",
        "beam_trace",
        "measured_faces",
        "beam_faces",
        "beam_stops",
        "beam_joins",
        "flags",
    ):
        if evidence := context.get(field):
            token = digest([token, evidence])
    return token


def native_bounds(job, w, h):
    points = [v for contour in job["visible"] for v in contour]
    if not points:
        return []
    x, y = points[::2], points[1::2]
    return [
        int(min(x) * w / 400),
        int(min(y) * h / 300),
        int((max(x) + 1) * w / 400) - 1,
        int((max(y) + 1) * h / 300) - 1,
    ]


def request(view, jobs, target, last_rejection):
    h, w = photo(view["photo"]).shape[:2]
    if target:
        jobs = local_inventory(view, jobs, target)
    editable = [target] if target else list(jobs)
    # Give the reviewer landmarks for finding its piece without sending
    # contours, previous verdicts or fitting histories for the whole frame.
    inventory = {}
    for key, job in jobs.items():
        bounds = native_bounds(job, w, h) if target else native_bounds(job, 400, 300)
        if target and "individual" in job:
            bounds = job["individual"]["bounds"]
        inventory[key] = [job["geometry"], bounds]
    packet = {
        "photo": view["photo"],
        "room": view["room"],
        "size": [w, h],
        "scope": "object" if target else "scene",
        "editable": editable,
        **(
            {"individual": jobs[target]["individual"]}
            if target and "individual" in jobs[target]
            else {}
        ),
        "occlusions": view.get("occlusions", {}),
        "inventory": inventory,
        "pose": view["pose"],
        "wall_tops": wall_top_guides(view),
        "wall_runs": view["wall_runs"],
        "beam_edges": view.get("beam_edges", []),
        "measured_beams": [
            m for m in view.get("measured_beams", []) if not target or m[3] in jobs
        ],
        "wall_profiles": view.get("wall_profiles", []),
        "shared_traces": view.get("shared_traces", []),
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

    if target:
        row = jobs[target]["geometry"]
        if row[0] in ("panel", "gable", "box"):
            packet["plan_walls"] = plan_walls(row)
        if row[0] in ("beam", "roof"):
            packet["seated_beams"] = [
                [beam, roof]
                for beam, (b, _) in inventory.items()
                if b[0] == "beam"
                for roof, (r, _) in inventory.items()
                if r[0] == "roof" and target in (beam, roof) and rafter_fits(b, r)
            ]
        packet["occlusions"] = {
            k: v for k, v in packet["occlusions"].items() if k == target
        }
        # Filter measured spans by the target projection. A hidden object
        # retains the survey so its expected location can still be checked.
        if bounds := inventory[target][1]:
            left, top, right, bottom = bounds
            packet["wall_profiles"] = [
                p
                for p in packet["wall_profiles"]
                if top <= p[1] <= bottom and left <= p[3] and right >= p[2]
            ]
            packet["shared_traces"] = [
                t
                for t in packet["shared_traces"]
                if any(
                    left - tol <= x <= right + tol and top <= y <= bottom
                    for x, y, tol in t["samples"]
                )
            ]
            packet["beam_edges"] = [
                [x, tol, ys]
                for x, tol, rows in packet["beam_edges"]
                if left <= x <= right
                and (ys := [y for y in rows if top - tol <= y <= bottom + tol])
            ]
            packet["wall_tops"] = [
                p
                for p in packet["wall_tops"]
                if p["line"][0][0] <= right and p["line"][1][0] >= left
            ]
    # A neighbouring return can obscure the floor behind a partition.
    # Give its reviewer the same first-hit evidence as the two owners.
    if measured := {
        name: edge
        for name, edge in view.get("measured_faces", {}).items()
        if not target
        or target in edge["owners"]
        or all(k in jobs for k in edge["owners"])
    }:
        packet["measured_faces"] = measured
    if faces := [f for f in view.get("beam_faces", []) if not target or target in f[1]]:
        packet["beam_faces"] = faces
    for field in ("eave_runs", "cap_bearings"):
        if runs := [r for r in view.get(field, []) if not target or target in r]:
            packet[field] = runs
    if floors := [
        row
        for row in view.get("floor_edges", [])
        if not target or target in row[1:3] + row[6:]
    ]:
        packet["floor_edges"] = floors
    if bases := [
        r if not target or target == r[0] else [r[0], target]
        for r in view.get("floor_bearings", [])
        if not target or target in r
    ]:
        packet["floor_bearings"] = bases
    if stops := [
        s for s in view.get("beam_stops", []) if not target or target in s[:2]
    ]:
        packet["beam_stops"] = stops
    if bearings := [
        row for row in view.get("rafter_bearings", []) if not target or target in row
    ]:
        packet["rafter_bearings"] = bearings
        if target:
            # Support reviewers need the finished endpoints of their neighbours.
            # Reconstructing them from stock lengths ignores bevels and pitch.
            ends = []
            for key, upper, lower in bearings:
                if target not in (upper, lower) or key not in inventory:
                    continue
                row = inventory[key][0]
                if row[0] != "beam" or not row[8]:
                    continue
                high = target == upper
                point, inside = underside_contact(row, inventory[target][0], high)
                ends.append([key, "high" if high else "low", point, inside])
            if ends:
                packet["supported_ends"] = ends
    if joins := [
        row for row in view.get("beam_joins", []) if not target or target in row[4:6]
    ]:
        packet["beam_joins"] = joins
    if guides := floor_guides(view, packet["wall_profiles"]):
        packet["visible_floor_spans_xyz"] = guides
    return packet


MEASUREMENT_POLICY = """Accept isolated one-pixel sampling differences and dimensional estimates
within 1% of the affected span. For example, a 10 cm discrepancy in a 10 m length is
acceptable. Use the local thickness for a thickness discrepancy. Keep the uncertainty
in your evidence and stop iterating when only such differences remain. Missing objects,
continuous gaps, lost supports, occlusions and failed physical checks still need repair.
For a measured edge use its supplied photo tolerance. A three-pixel difference
inside a four-pixel band passes that measurement. A measured_beams hit one
pixel beyond its band has also passed sampling, both supports and end exposure.
In edge_residuals this is samplingAccepted even when withinBand is false.
Keep the actual residual. Never move a member solely for either passing result.
Check the full visible run between the tip and opposite joint independently.
A measured edge of a neighbouring timber cannot establish this timber's angle.
A chosen provisional depth remains uncertain. Leave it fixed unless new evidence appears.
"""

OBJECT_PROMPT = (
    MEASUREMENT_POLICY
    + """The first image is the original. The second is the fixed-camera Stage 1 render.
Review ONLY the editable ID. If local_only is true, judge this independent fit with
the supplied pose fixed. Report any cross-view disagreement separately. Do not
change a camera or force a locally sound piece to match a conflicting camera.
A local pass never certifies agreement across views. If provisional_end is set,
the shared coordinate has already been chosen. The render shows the independent
fit. Do not repeat the compromise calculation. Check both visible ends, even on a beam fully seated
against the roof. An inferred_contact join needs actual 3D contact and a continuous
projection. Its exact location is an estimate. Flag an exposed stub absent in the photo.
Inventory gives [geometry, approximate visible bounds x1,y1,x2,y2
in original pixels] for this piece, its possible contacts and two nearby examples. An empty
box means hidden. Individual gives the assigned solid's exact native pixel count and
bounds without any other parts in its annotation. Zero pixels means fully hidden,
even if neighbouring rafters are visible. Never cite a neighbouring face as direct
evidence of the target. Nearby inventory bounds can cover an assembly. If reverse_view is present, images 3 and 4 are the other camera's
original and render of the identical shell. Use its native bounds and measurements to
check the same hidden piece, including its extent and contacts.
If disputed_view is present, images 3 and 4 are a second original and an independent
render with a conflicting estimate of this ID. Compare both originals using the supplied
bounds, geometry and poses. Identify what each view actually shows and what is concealed.
For disputed_view.roof, maximum is the worst centre height difference in metres
across the common footprint. Sample is the worst sampled XZ exposed in both renders.
RadiusPx counts clear pixels around the projection in both models. Prefer interior,
when available, for checking the originals away from rafters and edges. A one-pixel
margin alone is weak evidence. A null sample gives no common evidence.
Neither projection proves the photos show the same physical point. Allowance is 1% of
the shorter slope, overlap is the vertical separation at which the slabs just touch.
Do not treat either estimate as ground truth. Block unresolved joint changes. No tools. Doors and windows are filled with wall by design. Ignore furniture,
fixtures, colour and lighting. Check location, extent, overlap and support. For each concealed
part, check the actual foreground and supporting geometry. Plan_walls are nearby plan
segments [x1,z1,x2,z2] in metres. They constrain concealed continuations but do not prove
their height. Seated_beams lists [beam,roof] pairs whose top edges meet the underside at
both ends within 3 cm. A cut beam instead lists each slope in contact with its trimmed
top. Together they must cover the entire sloping face. Truss_bearings gives each end centre in XYZ metres, the member
that contains it and the distance inside its nearest face in metres. These are actual
3D contacts, not apparent gaps inferred from a projection. Check their location in the photo.
Extra roof, panel or beam fields after roll are cuts [nx,ny,nz,c] in world coordinates.
Each retains nx*X+ny*Y+nz*Z+c <= 0. Check the retained solid and hip, including
hidden extents and rafter contacts. A trimmed wall or beam follows the finite roof undersides.
Return only the eight blank transform numbers.
Roof_crossings lists slabs passing completely through this roof. Check the hidden
extent and actual hip or ridge. Block unresolved shared cuts. Never assume a crossing is a joint.
Gable_roofs lists the finite roof slabs covering the entire gable rake, checked in
each roof's own frame and split at any shared miter. Joint_survey gives the photographed segment,
the shared coordinate ranges and the finite model end on the stated plane.
In end.measurement, basis band, pixel or span passes this photo's endpoint check.
Only outside misses the local limits. Keep a shared conflict open separately.
Do not move a locally passing end to compensate for another camera.
Check other contacts and any concealed extents.
Beam_edges lists [x,tolerancePx,photoYs]. Measured_beams lists
[x,photoY,renderY,owner] in native pixels. Edge_residuals compares the assigned
timber's larger offsets with the corresponding band. Use the tolerance for
that sample only. A passing measurement does not certify the supports.
Beam_trace samples [x,photoY,renderY] follow the assigned timber's lower edge.
For axis "x" use [y,photoX,renderX] at the right edge. With edge "top" follow the
first visible pixel of the assigned timber or wall panel from above. Null means missing or ambiguous.
Check the exposed run even if an end is concealed. Top_seats lists the
roof faces that support the entire trimmed underside of an exterior cap.
Eave_runs names a strip and the adjoining roof panels in the same pitched frame.
Check the strip's uphill edge against the panels over the entire run.
Panel_bearings [panel,support] records a panel cut to the finite underside of a roof or beam.
The panel stock above that plane has been removed. Check the adjoining wall too.
Underside_ends [highOrLow,support,XYZ,inSupport] gives the finished underside
midpoint and containment test for each end of the assigned beam. Y in the inventory is base Y. The uncut centre
is at Y + height/2. For a horizontal uncut beam the top is Y + height.
Supported_ends [member,highOrLow,XYZ,inSupport] gives the finished underside
midpoint in metres and whether it falls inside the assigned support after cuts.
Use these coordinates when checking a neighbouring timber. Check the visible
joint and end exposure separately.
Beam_stops [member,wall,axis,side] cut a timber vertically at the inner wall face.
Check the full cut against the finite wall including its roof trim.
Rafter_bearings lists [rafter,highSupport,lowSupport]. Even when the top touches a
ceiling, check the midpoint of each end of the underside against that support. Check
for exposed end faces. Allow one pixel per end only when both ends bear. For a beam
with a vertical cut plane, check the end
at the miter where the underside intersects the cut. Ignore stock beyond this plane.
Measured_faces samples [photoX,y,renderX,lastX] are native first-hit results.
At row y the left owner ends at renderX-1. The right owner is visible from
renderX through lastX inclusive. Null means missing or ambiguous. Use these
runs to check whether another object blocks a surveyed point.
For axis "y" read [photoY,x,renderY,lastY] down each column. Check the
wall foot against the floor, allowing for projecting skirting and occlusion.
For edge "rafter", renderY is the first pixel of the underside directly below
the side face of the same beam. Check that crease separately from its silhouette.
For fascia measurements, the upper trace enters the front of the strip and the
lower trace leaves it for the soffit or background. Both roof faces must join
along the full eave. The stock dimensions precede the cuts.
Beam_faces rows [label,allowedIDs,[[x,top,bottom],...]] mark the visible face
and its foreground rafters. Check for gaps across the full band between columns.
A beam can touch both supports yet show a rear rafter or wall through its face.
Beam_joins rows [label,y,minX,maxX,leftID,rightID] require an adjacent visible transition.
An inferred_seat row reads vertically [label,x,minY,maxY,rafter,support,inferred_seat].
Check the lower end of the rafter underside inside the support and the direct visible
transition. Trace the timbers above the bar to the ridge. Flag missing runs or free ends.
Check physical bearing separately as a foreground pier can hide the true support.
Check raised landings as separate floor slabs. Floor_edges gives [label,upper,lower,
topTolerance,footTolerance,points]. Each native [x,yTop,yFoot] must show the upper floor,
its vertical face and the lower floor in order. Verify full flush support.
If a wall ID follows points, require that wall on the upper slab, its exposed vertical
slab edge, then the adjoining lower deck. They meet side by side without overlap.
Floor_bearings lists a slab followed by walls whose full bases must rest on that slab.
Cap_bearings lists a cap followed by the pieces that must cover its full underside.
Visible_floor_spans_xyz are minimum required floor spans in metres from pixel centres at
the surveyed elevation (sixth profile field). They cannot establish a hidden outer edge.
Fields seven and eight, if present, are the infill and slab IDs. Keep the infill visible.
Every ray must hit the slab top if only that infill is removed.
Positive renderY minus photoY means the render is lower. Respect measurement uncertainty. Report localized visual evidence.
A wall_runs row ending in "gable" requires a full-width triangular cap seated in a roof slab.
A row ending in "beam" needs an inverted gable under the panel with its full rake on a beam.
Shared_traces names fixed corners at xz and strips from xz to end_z. Samples are [x,y,tolerance]
in native pixels. Retain these shared coordinates across photos.
Base_coverage is the measured fraction of the full base over flush floor slabs.
One means the entire footprint is covered. For a partial base check neighbouring floors.
Every piece needs a physical connection back to the floor or ground. Check hidden joints
in 3D. An edge or corner alone cannot support a piece. Never invent a connector.
A survey observation, failed profile or gap may concern a different object. Do not repair those.
Pass only when supported. Block uncertain or shared repairs with a specific reason. Fix an
independent error yourself with one update or remove, never both. Only remove an invented piece.
Use an empty transform for remove and kind keep to retain a primitive. An update gives absolute
[x,baseY,z,width,height,depth,yaw,roll] in metres and degrees about the centre, local Z roll
then world Y yaw. A gable rises at local -X. Pose is XYZ, yaw, pitch, vertical FOV, roll in
radians looking down -Z at zero yaw. Optional final dx,dy shift the optical centre right and down in native pixels. Do not move the camera. Never approve your own fix.
"""
)


PROMPT = (
    MEASUREMENT_POLICY
    + """Inspect the ORIGINAL PHOTO first, then the current neutral 3D render. Use only
the attached images and JSON. Any photos after the render are reference views of the
same room. Use these to verify continuity, depth and occlusion. Only image 1 defines the view. No tools or files. The model is a hypothesis. Challenge the existence,
identity, orientation, location and size of every assigned piece against the photograph.
Measured_faces [photoX,y,renderX,lastX] gives the visible transition between
the named owners and the last uninterrupted column of the right owner.
For axis "y" read [photoY,x,renderY,lastY] down each column. Check the
wall foot against the floor, allowing for projecting skirting and occlusion.
For edge "rafter", renderY is the first pixel of the underside directly below
the side face of the same beam. Check that crease separately from its silhouette.
For fascia measurements, the upper trace enters the front of the strip and the
lower trace leaves it for the soffit or background. Both roof faces must join
along the full eave. The stock dimensions precede the cuts.
Check the full area of every Beam_faces band for visible gaps behind the front rafters.
Check raised landings as separate floor slabs. Floor_edges gives [label,upper,lower,
topTolerance,footTolerance,points]. Each native [x,yTop,yFoot] must show the upper floor,
its vertical face and the lower floor in order. Verify full flush support.
If a wall ID follows points, require that wall on the upper slab, its exposed vertical
slab edge, then the adjoining lower deck. They meet side by side without overlap.
Floor_bearings lists a slab followed by walls whose full bases must rest on that slab.
Cap_bearings lists a cap followed by the pieces that must cover its full underside.
Visible_floor_spans_xyz are minimum floor spans at the surveyed elevation, not outer limits.
Stage 1 only. Preserve the fixed camera. Fill doors, windows and glass with continuous wall.
Use their edges as landmarks. Ignore furniture, fixtures, finishes, stairs and reflections.
Object scope: edit or remove only your assigned piece. Flag necessary joint changes as blocked.
Scene scope: independently trace the structure from the photograph. Compare in both directions.
Report separate, localized evidence in all three fields, even if clear:
missing: which photo surfaces or boundaries are absent? Follow each partition BETWEEN doorways.
invented: which rendered walls, projections, posts or beams lack photo support? A thin exposed
edge does not establish a broad wall sticking out onto the floor. Check the sightline behind it.
relationships: compare corner positions, front/back ordering, relative widths, joins, roof
slopes and floor contacts. Check for floating assemblies, including unseen supports. Partial_bases gives the fraction of each wall or post base on flush floor slabs when less than one.
Every piece needs a chain of face contacts back to the ground. Require photo or plan
evidence for every added support. Check every repeated member and actual projected edge. Give pixel
locations in the original images. Fix the clearest independently repairable defect first.
Do not require a solution to the entire room in one turn. When a change is supported,
return fix for that one area yourself even if other issues remain. A fresh full image
inspection follows each repair. Prioritize wall layout over rafters and small details.
A continuous shell, matching annotation or plausible support alone cannot justify a pass.
Occlusions names unchanged parts newly hidden by edits and the foreground pieces responsible.
Check the original at each location. A scene pass must explain why each occlusion is supported
in occlusion_evidence. If the object must be visible, fix the obstruction. If uncertain, block.
Scene fixes may add missing pieces, remove invented ones and change kind or dimensions freely.
Split or merge by removing obsolete pieces and adding replacements together in one transaction.
Keep IDs on retained parts. Use a fresh short ID for each addition. Actions: update with kind
keep or a new kind, add with explicit kind, remove with kind keep and an empty transform.
For every update or addition give an absolute [x,baseY,z,width,height,depth,yaw,roll] in
metres and degrees. Extra roof, wall or beam fields after roll are cut planes [nx,ny,nz,c]
retaining nx*X+ny*Y+nz*Z+c <= 0. Check the actual trimmed solids, especially across hips.
Return only the eight pre-cut numbers. Rotate about local Z then world Y around (x,baseY+height/2,z). Slab top
is baseY+height. Pose is XYZ,yaw,pitch,vertical FOV,roll in radians, +Y up, looking toward -Z
at zero yaw and +X at positive yaw. Optional final dx,dy shift the optical centre right and down in native pixels. Inventory is [geometry including kind, projected box
x1,y1,x2,y2 on 400x300 grid], empty for hidden parts. Wall runs [normal axis,plane,start,end,
bottom,top] must stay covered. Wall profiles are native photo [label,y,xStart,xEnd,normal
axis] spans. A wall with normal Z spans X. Overhead means a roof or beam. Floor means the
upper face of a floor slab. A floor profile ending [elevation,infillID,slabID] requires
that infill foremost and the slab top behind it across all measured pixels. Each beam_edges row gives [pixel x, tolerance, lower edge pixel ys].
Match one distinct visible beam per y at that column, in order. Measured_beams lists
[x,photoY,renderY,owner] in native pixels for matches within uncertainty. Use the actual
signed residuals before proposing an edit. Beam_traces maps owners to their own lower edge
samples [x,photoY,renderY]. For axis "x" compare [y,photoX,renderX] at the right edge.
For edge "top" follow the upper edge. Eave_runs gives a fascia strip and the roof
panels adjoining its uphill face. Their low ends must cover the full run without gaps.
Null means a missing or ambiguous edge. Do not detach beams to chase measurement noise.
A wall_runs row ending in "gable" requires a full-width triangular cap seated in a roof slab.
A row ending in "beam" needs an inverted gable under the panel with its full rake on a beam.
For shared_traces preserve the common vertical corner at xz or floor strip from xz to end_z
at the specified top and width. Samples are [x,y,tolerance] in native pixels. A failed trace
also gives the projected x and whether a matching physical piece is visible at the sample.
For each wall_tops line the world endpoints are XYZ on the visible wall face. Match the
whole boundary with roof or beam immediately above and wall below. Use both endpoint heights
and the projected slope. Inspect adjacent pieces that could obstruct the view. For a failed
line, renderY is the nearest visible roof-to-wall transition and atTarget names the piece
covering the required pixel. Fix these measured mismatches before cosmetic adjustments.
A gable is a triangular prism with the high end at local -X and low end at +X.
Preserve every passing span. Use slab_top_y for floor contact. First close exposed roof
and wall gaps at the locations supplied in coverage_faults. Correct the responsible plane
or joint. Never hide gaps behind unrelated geometry. Preserve good joins and sightlines.
Only block if no safe partial correction can be made. Include all unresolved issues in evidence.
Pass with empty changes only if no discrepancies remain. Never approve your own fix.
"""
)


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
    if target:
        locate_unsampled_beam(
            packet, view.get("measured_beams", []), visible_masks(view)
        )
        add_joint_evidence(packet)
        if trace := view.get("measured_traces", {}).get(target):
            packet["beam_trace"] = trace
    if not target:
        packet["beam_traces"] = view.get("measured_traces", {})
        references = view.get("reference_photos", [])
        packet["reference_photos"] = references
        images = [*images, *[OUT / f"photos/1018-{i:02}.webp" for i in references]]
    schema = SCHEMA if target else scene_schema(packet["occlusions"])
    prompt = OBJECT_PROMPT if target else PROMPT
    identity = digest(
        [prompt, schema, packet, iteration, [fingerprint(p) for p in images]]
    )
    directory.mkdir(parents=True, exist_ok=True)
    path = directory / f"{identity}.json"
    if path.is_file():
        cached = read(path)
        if cached["identity"] != identity:
            raise ValueError("Review input mismatch")
        return cached["answer"]
    answer = review(packet, images, prompt, schema)
    save(path, {"identity": identity, "answer": answer})
    print(
        f"Photo {view['photo']} · {target or 'scene'} · {answer['decision']} · {answer['seconds']} s",
        flush=True,
    )
    return answer
