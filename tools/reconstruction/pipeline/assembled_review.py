"""Collect per-observation and independent scene verdicts for the assembled draft."""

import argparse
import fcntl
from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor

from assembly_fit import bound_view
from geometry import OUT, WORK, read, save
from reconcile import verify
from scene import digest
from shell_assignments import StaleAssignment, checked_images
from shell_reviewer import review
from visual_review import review_jobs, verdict

DRAFT = OUT / "geometry-draft"
REVIEWS = WORK / "geometry-first/reviews"
PROMPT = """Compare the original photograph, independent neutral view, assembled
neutral view and assembled lit view in that order. Use visual evidence. Check
silhouettes, counts, visible contacts, shadows, omissions and obstructions.
Hidden geometry is inferred. State uncertainties. A partly hidden piece may
pass if its visible supports agree. Mark incorrect or unsupported details
revise. Give specific visible evidence for every decision. Use no tools.
"""
SCENE = "Review the whole scene independently, including openings, beams, foreground and lighting."
ITEMS = """Review each assigned observation and its supports separately. Outlines
use a 400 by 300 grid. Each object row lists its kind, X, base Y, Z, width,
height, depth, yaw and slope. Report a separate verdict for each job key."""


def schema(fields):
    return {
        "type": "object",
        "properties": fields,
        "required": list(fields),
        "additionalProperties": False,
    }


ROW = schema(
    {
        "decision": {"type": "string", "enum": ["pass", "revise"]},
        "evidence": {"type": "string"},
    }
)


def answers(folder, token):
    path = folder / "verdicts.json"
    state = read(path) if path.exists() else {"token": token, "jobs": {}}
    if state.get("token") != token:
        raise StaleAssignment("Review belongs to a different draft")
    return state


def batches(view, lock, state):
    """Keep related observations together and assign the whole frame separately."""
    if verdict(state.get("scene")) == "pending":
        yield None
    world = lock["objects"] | (lock["open"] if view["photo"] == 7 else {})
    groups = defaultdict(list)
    for mark in bound_view(view, lock)["marks"]:
        if verdict(state.get("jobs", {}).get(mark["agent"])) == "pending":
            groups[mark.get("assembly") or mark.get("id") or mark["name"]].append(mark)
    items = {}
    for group in groups.values():
        if items and len(items) + len(group) > 12:
            yield items
            items = {}
        for m in group:
            keys = m["keys"] + m.get("include", [])
            items[m["agent"]] = {
                "name": m["name"],
                "outline": m["outline"],
                "objects": {k: world[k][:9] for k in keys if k in world},
                "component": m.get("component"),
                "reflected_by": m.get("reflected_by"),
            }
            if len(items) == 12:
                yield items
                items = {}
    if items:
        yield items


def inspect(unit):
    queue, jobs = unit
    token = queue["token"]
    folder = REVIEWS / token
    files = queue["files"]
    images = checked_images(DRAFT, files)
    packet = {"photo": queue["photo"]}
    if jobs is None:
        result = review(packet, images, PROMPT + SCENE, ROW)
    else:
        result = review(
            packet | {"jobs": jobs},
            images,
            PROMPT + ITEMS,
            schema(dict.fromkeys(jobs, ROW)),
        )

    def checked(row):
        answer = {
            "reviewer": result["reviewer"],
            "decision": row["decision"],
            "evidence": row["evidence"],
        }
        if verdict(answer) == "pending":
            raise ValueError("Reviewer supplied no visible evidence")
        return answer

    # Reviewers for one photo can finish in any order. Preserve prior decisions.
    with (folder / "verdicts.lock").open("a") as guard:
        fcntl.flock(guard, fcntl.LOCK_EX)
        checked_images(DRAFT, files)
        if read(folder / "queue.json") != queue:
            raise StaleAssignment("Assignments changed during inspection")
        state = answers(folder, token)
        if jobs is None:
            if verdict(state.get("scene")) == "pending":
                state["scene"] = checked(result)
        else:
            existing = state.setdefault("jobs", {})
            for key in jobs:
                if verdict(existing.get(key)) == "pending":
                    existing[key] = checked(result[key])
        save(folder / "verdicts.json", state)
        print(
            queue["photo"],
            len(state.get("jobs", {})),
            "of",
            len(queue["jobs"]),
            verdict(state.get("scene")),
            flush=True,
        )


def assignments(data, photos):
    lock = data["lock"]
    verify(lock)
    for key in photos:
        view = data["views"][key]
        token = view["review"]["token"]
        folder = REVIEWS / token
        queue = read(folder / "queue.json")
        files = {
            f"{name}-{key}.webp": queue["files"][f"{name}-{key}.webp"]
            for name in ("photo", "independent", "reconciled", "final")
        }
        if (
            queue["token"] != token
            or queue["photo"] != int(key)
            or digest([files, lock["seal"], queue["jobs"]]) != token
            or queue["jobs"] != review_jobs(view["marks"])
        ):
            raise StaleAssignment(f"Stale review queue for photo {key}")
        checked_images(DRAFT, files)
        for jobs in batches(view, lock, answers(folder, token)):
            yield queue | {"files": files}, jobs


def collect():
    """Refresh the diagnostic handoff from an unchanged draft without rendering."""
    import handoff
    import site_plan
    from object_quality import load_study
    from visual_review import review as assess

    inputs = handoff.source_id()
    data, _ = load_study(DRAFT)
    views = {int(i): v for i, v in data["views"].items()}
    if set(views) != set(site_plan.PHOTOS):
        raise StaleAssignment("A full draft requires all fourteen photographs")
    plan = site_plan.prepare(poses={i: v["pose"] for i, v in views.items()})
    if plan["revision"] != data["lock"].get("plan"):
        raise StaleAssignment("Rebuild the shared scene after a plan change")
    # Exhaust the iterator to verify every queue and source image, even for
    # a photo with no jobs left. Pending work remains explicitly pending.
    pending = sum(1 for _ in assignments(data, data["views"]))
    assess(data, DRAFT, REVIEWS.parent)
    status = data["quality"]
    if data.get("deferred") and status["status"] == "verified":
        status["status"] = "provisional"
    handoff.check_inputs(inputs)
    save(DRAFT / "comparison.json", data)
    handoff.write(plan, "lighting", status | {"folder": str(DRAFT)}, views)
    print(pending, "pending batches", status)
    return status


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--photos", nargs="+", choices=[str(i) for i in range(1, 15)])
    parser.add_argument("--workers", type=int, default=2)
    parser.add_argument(
        "--max-batches",
        type=int,
        help="Stop after this many outstanding review batches",
    )
    parser.add_argument(
        "--collect-only",
        action="store_true",
        help="Refresh the diagnostic draft and handoff without starting reviewers",
    )
    args = parser.parse_args()
    if args.collect_only:
        if args.photos or args.max_batches is not None:
            parser.error("Collection covers the full draft")
        collect()
        raise SystemExit(0)
    if args.max_batches is not None and args.max_batches < 1:
        parser.error("--max-batches must be positive")
    data = read(DRAFT / "comparison.json")
    units = list(assignments(data, args.photos or data["views"]))
    print(len(units), "pending review batches", flush=True)
    with ThreadPoolExecutor(max_workers=args.workers) as pool:
        list(pool.map(inspect, units[: args.max_batches]))
