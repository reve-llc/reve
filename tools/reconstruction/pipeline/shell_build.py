"""Compare photo-only inventory and geometry construction with fixed calibration."""

from concurrent.futures import ThreadPoolExecutor

import numpy as np
from geometry import read, save
from metrics import photo
from perspective import project
from scene import digest
from shell_quality import camera_errors, floor_guides, wall_top_guides
from shell_reviewer import KINDS, plan_walls, review
from visual_review import fingerprint

PROMPT = """Stage 1 ONLY. Build the visible structural shell in the attached photo. No tools or files.
Use only the photo and supplied survey. Identify and include every visible structural part,
including floors, raised landings, wall runs, any piers, returns, ceiling planes, beams, posts and each rafter.
Exclude furniture, mirrors, fixtures, glass, reflections, stairs and trim. Door and window areas are
solid wall. Use separate stable simple names. Fit all joins without cracks. Include enough length
beyond the crop. Use metre units, +Y up. Bounds are [xmin, xmax, zmin, zmax] at the floor.
The wall runs MUST be fully covered. Each is [normal axis, plane, start, end along the other
axis, bottom, top]. A final "gable" requires an additional triangular end spanning the
entire run from top into a single roof slab. Pose [x,y,z,yaw,pitch,vertical FOV,roll] uses radians, looking down -Z at
zero yaw and toward +X at positive yaw. Optional final dx,dy shift the optical centre right and down in native pixels. Transform [x,baseY,z,width,height,depth,yaw,roll] uses
metres and DEGREES with box centered at x,baseY+height/2,z. Rotate around local Z then world Y.
Use kind panel for walls, roof for ceiling, beam for structural timber, gable for a triangular wall end, box otherwise.
A gable is a right triangular prism with its high end at local -X and low end at +X.
Fit both ends to the adjoining roof. Avoid hidden gaps between rafters.
Plan_walls lists floor plan segments [x1,z1,x2,z2] in metres. Check their location against
visible landmarks. Keep the openings between them filled in Stage 1.
Projected wall run ends are pixel coordinates [left/start bottom, end bottom] in run order.
Treat runs as minimum coverage, not the full layout. Include internal dividing walls between
doors. Trace each change of wall direction, including wall ends near the camera. Distinguish
a narrow exposed edge from a freestanding wall. Respect open floor space and sightlines.
Respect the measured image spans in wall_profiles [label, pixel y, first x, last x, visible
normal axis, floor, overhead or open sky on exteriors]. Keep the indicated surface foremost across the entire span.
A floor row may end with a surveyed elevation. Visible_floor_spans_xyz gives the minimum
required coverage at this elevation in metres. The concealed extent remains uncertain.
If the row ends [elevation,infillID,slabID], use those two IDs. Keep that infill foremost.
The entire span must reveal the slab top when only that infill is removed.
Each beam_edges row gives [pixel x, tolerance, lower edge pixel ys].
Match one distinct visible beam per y at that column, in order.
For floor_edges [label,upperID,lowerID,topTolerance,footTolerance,points], build a raised
floor fully supported by the lower floor. Each [x,yTop,yFoot] traces the two transitions
from the upper surface through its vertical face to the lower floor, in native pixels.
If a wall ID follows points, require that wall on the upper slab, its exposed vertical
slab edge, then the adjoining lower deck. They meet side by side without overlap.
Floor_bearings lists a slab followed by walls whose full bases must rest on that slab.
Cap_bearings lists a cap followed by the pieces that must cover its full underside.
For beam_joins [label,y,x0,x1,leftID,rightID], require a direct visible transition
between those IDs in the given band. A trailing inferred_contact also requires contact
in 3D. For [label,x,y0,y1,rafter,support,inferred_seat], scan down the column.
Fit the midpoint of the lower end of the rafter underside into the supporting beam.
Count each run over the crossbeam and follow it to its opposite end.
The precise construction of these joints remains uncertain.
Each eave_runs row names the eave strip followed by the adjoining roof panels.
Join both faces over the full length, including hidden corners. An oblique strip
can use a different pitch. Check both surfaces along the finished seam.
For rafter_bearings [rafter,highSupport,lowSupport], seat both underside endpoints
in the named members. One visible end pixel is advisory only with both bearings intact.
For beam_stops [member,wall,axis,side], cut the end vertically on the inside face
of the wall. The whole finished cut must fit the trimmed wall.
For beam_miters, fit the named pair on one vertical bisector with matching width and
vertical depth. Use the cut face as the end when checking both contacts.
For face_edges [label,leftID,rightID,tolerance,points], the first visible surface
must change from leftID to rightID within tolerance pixels of x at each [x,y].
If a final "y" follows points, scan down the column at x and measure y instead.
For a final "fascia", use the front of the eave (positive local Z) at each x.
A null leftID marks the first front pixel. A null rightID marks the first pixel
below the front, even when the same strip continues on its underside.
Check the actual wall foot against the named floor, including the full visible run.
A null leftID allows alternating visible neighbours on a diagonal silhouette.
The rightID must start on that edge, with no empty pixel immediately to its left.
For beam_faces [label,allowedIDs,[[x,top,bottom],...]], check the entire band
between columns. Fit the face behind the front rafters. A mitered member can also
have roof seats. Preserve its lower edge and trim its top against the finite roof.
For beam_traces [owner,tolerance,points], use that exact object ID. Its lower exposed
edge must be visible at every [x,y] within the vertical tolerance. A fourth
field "x" measures the right edge at those rows with a horizontal tolerance.
The fourth field "top" measures the first visible row of a timber or wall panel from above.
Each wall_tops guide gives visible image endpoints and their XYZ intersections with the
surveyed wall face. Follow the full line between them with roof above and wall below.
Shared_traces gives fixed correspondences from multiple cameras. A corner is a vertical edge at
xz. A strip runs from xz to end_z at the given top and width. Samples are [x,y,tolerance] in
photo pixels. Keep these shared coordinates exact, including the far side of each wall.
Every solid needs face contact with a continuous chain back to the floor or ground.
Check hidden ends. Never invent a support or close a visible gap to connect a floating piece.
Where a wall turns, connect both faces at the same corner. The floor surface is baseY + height.
Check the roof meets the wall tops and close gables. Use a unique short owner ID per object.
"""


def record(fields):
    return {
        "type": "object",
        "properties": fields,
        "required": list(fields),
        "additionalProperties": False,
    }


def build(view, source, directory, mode, workers):
    if mode not in ("whole", "split"):
        raise ValueError(mode)
    if errors := camera_errors(view):
        raise ValueError(f"Check camera and measurements before review: {errors}")
    directory.mkdir(parents=True, exist_ok=True)
    # Use the main floor or deck, including thin panel floors and split levels.
    _, floor = max(
        (
            (key, row)
            for key, row in view["objects"].items()
            if row[0] in ("panel", "box")
            and row[5] < min(row[4], row[6])
            and min(row[4], row[6]) > 1
            and not row[8]
        ),
        key=lambda pair: (pair[0].endswith(".floor"), pair[1][4] * pair[1][6]),
    )
    _, x, y, z, w, h, d, yaw, _ = floor
    if yaw % 180 == 90:
        w, d = d, w
    survey = {
        "wall_tops": wall_top_guides(view),
        "plan_walls": plan_walls(floor),
        "room": view["room"],
        "size": photo(view["photo"]).shape[1::-1],
        "bounds": [x - w / 2, x + w / 2, z - d / 2, z + d / 2],
        "floor_top": y + h,
        "wall_runs": view["wall_runs"],
        "beam_edges": view.get("beam_edges", []),
        "floor_edges": view.get("floor_edges", []),
        "face_edges": view.get("face_edges", []),
        "beam_faces": view.get("beam_faces", []),
        "beam_joins": view.get("beam_joins", []),
        "rafter_bearings": view.get("rafter_bearings", []),
        "beam_miters": view.get("beam_miters", []),
        "beam_stops": view.get("beam_stops", []),
        "eave_runs": view.get("eave_runs", []),
        "floor_bearings": view.get("floor_bearings", []),
        "cap_bearings": view.get("cap_bearings", []),
        "beam_traces": view.get("beam_traces", []),
        "wall_profiles": view.get("wall_profiles", []),
        "shared_traces": view.get("shared_traces", []),
        "photo_constraints": view.get("photo_constraints", []),
        "pose": view["pose"],
    }
    if guides := floor_guides(view, survey["wall_profiles"]):
        survey["visible_floor_spans_xyz"] = guides
    survey["projected_run_ends"] = [
        project(
            view["pose"],
            photo(view["photo"]).shape,
            [
                [plane, bottom, t] if axis == "x" else [t, bottom, plane]
                for t in (start, end)
            ],
        )
        .round()
        .astype(int)
        .tolist()
        for axis, plane, start, end, bottom, *_ in view["wall_runs"]
    ]
    text = {"type": "string"}

    def call(instruction, context, geometry):
        fields = {
            "owner": text,
            "description": text,
            "kind": {"type": "string", "enum": KINDS},
        }
        if geometry:
            fields["transform"] = {"type": "array", "items": {"type": "number"}}
        schema = record({"objects": {"type": "array", "items": record(fields)}})
        task = PROMPT + instruction
        packet = survey | context
        key = digest([packet, task, schema, fingerprint(source)])
        path = directory / f"{key}.json"
        if path.is_file():
            return read(path)
        answer = review(packet, [source], task, schema)
        save(path, answer)
        return answer

    if mode == "whole":
        replies = [
            call(
                "Identify AND construct all the pieces together. Supply their absolute transforms.",
                {},
                True,
            )
        ]
        rows = replies[0]["objects"]
    else:
        plan = call(
            "List the individual pieces with concise location descriptions, one per physical part. Supply no transforms.",
            {},
            False,
        )

        def single(item):
            result = call(
                "Construct exactly the requested single item using the survey and photo. Reuse its key and kind. The other items are reference only.",
                {"requested": item, "inventory": plan["objects"]},
                True,
            )
            [piece] = result["objects"]
            if piece["owner"] != item["owner"] or piece["kind"] != item["kind"]:
                raise ValueError("Builder returned another item")
            return result

        with ThreadPoolExecutor(max_workers=workers) as pool:
            pieces = list(pool.map(single, plan["objects"]))
        replies = [plan, *pieces]
        rows = [answer["objects"][0] for answer in pieces]
    objects = {}
    names = {row["owner"] for row in rows}
    unique = len(names) == len(rows) and all(k.strip() for k in names)
    for n, row in enumerate(rows, 1):
        key = row["owner"] if unique else f"{n:02} {row['description']}"
        tr = row["transform"]
        if (
            key in objects
            or not key
            or len(tr) != 8
            or min(tr[3:6]) <= 0
            or not np.isfinite(tr).all()
        ):
            raise ValueError("Invalid structural piece")
        objects[key] = [row["kind"], *tr]
    if not objects:
        raise ValueError("No geometry")
    save(directory / "build.json", replies)
    return {
        k: view[k]
        for k in ("photo", "room", "pose", "wall_runs", "exterior", "phase", "round")
    } | {
        "wall_tops": view.get("wall_tops", []),
        "reference_photos": view.get("reference_photos", []),
        "photo_constraints": view.get("photo_constraints", []),
        "beam_edges": view.get("beam_edges", []),
        "floor_edges": view.get("floor_edges", []),
        "face_edges": view.get("face_edges", []),
        "beam_faces": view.get("beam_faces", []),
        "beam_joins": view.get("beam_joins", []),
        "rafter_bearings": view.get("rafter_bearings", []),
        "beam_miters": view.get("beam_miters", []),
        "beam_stops": view.get("beam_stops", []),
        "eave_runs": view.get("eave_runs", []),
        "floor_bearings": view.get("floor_bearings", []),
        "cap_bearings": view.get("cap_bearings", []),
        "beam_traces": view.get("beam_traces", []),
        "wall_profiles": view.get("wall_profiles", []),
        "shared_traces": view.get("shared_traces", []),
        "objects": objects,
        "parents": {},
        "marks": [],
        "discovery": True,
    }
