"""Bounded visual correction of the current layer, with earlier fits frozen."""

import subprocess
from concurrent.futures import ThreadPoolExecutor
from itertools import chain

from geometry import read, save
from metrics import photo
from scene import digest
from shell_assignments import checked_images
from shell_loop import affected, check_reply
from shell_reviewer import SCENE_SCHEMA, SCHEMA, review
from stage_progress import LIMIT

PROMPT = """Compare the original photo then its neutral reconstruction. Review only the
editable object(s) of the current layer. Earlier layers and camera are locked. Ignore
materials, later objects, and their shadows. Do not fill openings simply because they
reveal the background. Check size, placement, support and alignment. Bounds and outlines are on the same 400 by 300 grid, not native
pixels. The current layer is tinted teal. A hidden piece cannot be placed precisely
from a silhouette. Describe the uncertainty. If you see a supported correction, fix
it yourself with action update, kind keep and the absolute transform in metres
[x,baseY,z,width,height,depth,yawDeg,rollDeg]. Preserve attachments and construction.
If a correction would require guessing or moving a frozen support, use blocked with
specific evidence. Pass only if supported. No tools. """
SCENE = """Review the assembled layer. Check for missing and invented pieces and
incorrect relationships across the whole photo. Only propose corrections involving
the listed editable pieces. """
PIECE = "Inspect only the single named piece. "


def describe(job):
    coords = list(chain.from_iterable(job["visible"]))
    box = []
    if coords:
        x, y = coords[::2], coords[1::2]
        box = [min(x), min(y), max(x), max(y)]
    return {k: job[k] for k in ("name", "geometry", "flags", "outline")} | {
        "bounds": box
    }


def inspect(folder, packet, agent=None, *, cached_only=False):
    jobs = packet["jobs"]
    scene = agent is None
    selected = jobs.values() if scene else [jobs[agent]]
    editable = {j["owner"]: describe(j) for j in selected}
    context = {
        "photo": packet["photo"],
        "layer": packet["phase"],
        "imageSize": list(photo(packet["photo"]).shape[1::-1]),
        "editable": editable,
    }
    prompt = PROMPT + (SCENE if scene else PIECE)
    schema = SCENE_SCHEMA if scene else SCHEMA
    files = packet["images"]
    images = checked_images(folder, files)
    key = digest([prompt, schema, context, files, packet["token"]])
    directory = folder / packet["token"] / "reviews"
    directory.mkdir(exist_ok=True)
    path = directory / f"{key}.json"
    if path.exists():
        reply = read(path)
    elif cached_only:
        return None
    else:
        instruction = prompt
        for attempt in range(3):
            try:
                reply = review(context, images, instruction, schema)
                check_reply(reply, editable, scene=scene)
                break
            except (
                subprocess.CalledProcessError,
                subprocess.TimeoutExpired,
                ValueError,
            ) as exc:
                if attempt == 2:
                    raise
                print(
                    f"Retrying {packet['phase']} {packet['photo']} {agent or 'scene'}: {exc}",
                    flush=True,
                )
                instruction = prompt + (
                    "Return an empty changes list for pass or blocked. With any edits, "
                    "choose fix, including when there are also unresolved issues. "
                    "Only update the named objects. No edits if there are no safe fixes. "
                )
        checked_images(folder, files)
        save(path, reply)
        print(agent or f"photo-{packet['photo']}/scene", reply["decision"], flush=True)
    check_reply(reply, editable, scene=scene)
    return reply


def inspect_batch(folder, packets, workers, *, scene=False):
    tasks = [
        (i, agent)
        for i, p in packets.items()
        for agent in ([None] if scene else p["jobs"])
    ]

    def run(task):
        i, agent = task
        return inspect(folder, packets[i], agent, cached_only=not workers)

    if not workers:
        return {task: run(task) for task in tasks}
    with ThreadPoolExecutor(max_workers=workers) as pool:
        return dict(zip(tasks, pool.map(run, tasks), strict=True))


def proposed(view, changes):
    """Atomic trial. No edits outside the current layer, even from a scene review."""
    from geometry_first import evaluate
    from geometry_quality import physical_errors
    from opening_fit import fit_openings
    from shell_connectivity import floor_contacts, lost_support

    before = view["objects"]
    active = {
        m["id"]: m["number"]
        for m in view["marks"]
        if m.get("id") and m["phase"] == view["phase"]
    }
    after = before.copy()
    targets = set()
    for edit in changes:
        k = edit["owner"]
        if k not in active or edit["action"] != "update" or edit["kind"] != "keep":
            return None, f"Cannot replace or edit {k}"
        if len(before[k]) != 9:
            return None, f"Cannot change a finished cut on {k}"
        after[k] = [before[k][0], *edit["transform"]]
        targets.add(active[k])
    trial = view | {"objects": after}
    if view["phase"] == "openings" and fit_openings(trial)["objects"] != after:
        return None, "Would leave the surveyed opening"
    if floor_contacts(before) - floor_contacts(after) or lost_support(before, after):
        return None, "Would break a support contact"
    for k, parent in view["parents"].items():
        if (
            abs(before[k][2] - before[parent][2] - before[parent][5]) < 1e-6
            and abs(after[k][2] - after[parent][2] - after[parent][5]) > 1e-6
        ):
            return None, f"Would detach {k} from {parent}"
    previous = physical_errors(before)
    for key, flags in physical_errors(after).items():
        if set(flags) - set(previous.get(key, [])):
            return None, f"New contact or geometry error at {key}"
    old = evaluate(view, before, view["pose"])
    new = evaluate(view, after, view["pose"])
    improved = False
    for n, a in old.items():
        b = new[n]
        if (not a["missing"] and b["missing"]) or b["iou"] < a["iou"]:
            return None, f"Reduced overlap at observation {n}"
        if n in targets and b["iou"] > a["iou"]:
            improved = True
    if not improved:
        return None, "No measured improvement at the proposed piece"
    return trial, "Improved overlap"


def unchanged_issues(previous, packet, answers, view):
    """Retain an unresolved finding only while its piece remains unaffected."""

    def owners(p):
        return {j["owner"]: j for j in p["jobs"].values()}

    before, after = owners(previous), owners(packet)
    dirty = affected(before, after, view["parents"])
    # A group outline may be the only evidence for one of its members.
    for m in view["marks"]:
        group = set(m.get("keys", [])) | set(m.get("include", []))
        if group & dirty:
            dirty.update(group)
    carried = {}
    for agent, job in packet["jobs"].items():
        row = answers.get(agent, {})
        if (
            row.get("decision") == "blocked"
            and not row.get("changes")
            and job["owner"] not in dirty
            and previous["jobs"].get(agent) == job
        ):
            carried[agent] = row | {
                "sourceToken": row.get("sourceToken", previous["token"])
            }
    return carried


def iterate(phase, views, cache, workers):
    """Repair pieces first, then the assembled layer. Recheck any changed photo."""
    from geometry import OUT
    from geometry_stages import check_stage

    if phase == "shell":
        raise ValueError("The shell has its own calibration and review loop")
    folder = cache / "stages" / phase
    dest = OUT / "geometry-stages" / phase
    history = {i: [] for i in views}
    previous = {}
    remaining = set(views)
    finished = {}
    for cycle in range(1, LIMIT + 1):
        status = check_stage(phase, views, cache)
        report = read(dest / "stages.json")
        packets = {i: report[str(i)] for i in views if i in remaining}
        requests = {}
        pieces = {}
        for i, p in packets.items():
            kept = {}
            if i in previous:
                old, answers = previous[i]
                kept = unchanged_issues(old, p, answers, views[i])
            requests[i] = p | {
                "jobs": {a: j for a, j in p["jobs"].items() if a not in kept}
            }
            pieces.update({(i, a): row for a, row in kept.items()})
        pieces.update(inspect_batch(folder, requests, workers))
        if None in pieces.values():
            return status
        changed = set()
        for i, p in packets.items():
            kept = {
                a: pieces[i, a]["sourceToken"]
                for a in p["jobs"]
                if "sourceToken" in pieces[i, a]
            }
            history[i].append(
                {"token": p["token"], "repairs": [], "carriedIssues": kept}
            )

        def try_edits(i, reply, cycle=cycle, changed=changed):
            edits = reply["changes"]
            if not edits:
                return
            if cycle == LIMIT:
                trial, why = None, "Review limit reached"
            else:
                trial, why = proposed(views[i], edits)
            history[i][-1]["repairs"].append(
                {"edits": edits, "evidence": reply["evidence"], "result": why}
            )
            if trial is not None:
                views[i] = trial
                changed.add(i)
            print(phase, i, cycle, [e["owner"] for e in edits], why, flush=True)

        for (i, _), reply in pieces.items():
            try_edits(i, reply)
        # Only the detail layer can contain dozens of unrelated small items.
        # Always run all piece checks again after a scene correction.
        previous = {
            i: (packets[i], {a: pieces[i, a] for a in packets[i]["jobs"]})
            for i in changed
            if phase == "details"
        }
        assembled = {i: p for i, p in packets.items() if i not in changed}
        scenes = inspect_batch(folder, assembled, workers, scene=True)
        if None in scenes.values():
            return status
        for (i, _), scene in scenes.items():
            try_edits(i, scene)
            if i in changed:
                continue
            packet = packets[i]
            checks = {a: pieces[i, a] for a in packet["jobs"]}
            if scene["reviewer"] in {r["reviewer"] for r in checks.values()}:
                raise ValueError("Scene reviewer must be independent")

            def verdict(reply):
                return reply | {
                    "decision": "pass" if reply["decision"] == "pass" else "revise"
                }

            finished[i] = {
                "token": packet["token"],
                "cycles": history[i],
                "scene": verdict(scene),
                "jobs": {a: verdict(row) for a, row in checks.items()},
                "reason": "Review limit reached"
                if cycle == LIMIT
                else "No further supported correction after piece and scene review",
            }
        if not changed:
            break
        remaining = changed
    return check_stage(phase, views, cache, reviewed=finished)
