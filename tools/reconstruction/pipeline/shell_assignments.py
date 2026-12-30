"""Dispatch fresh visual reviewers for the current Stage 1 assignments."""

import argparse
import fcntl
import subprocess
from concurrent.futures import ThreadPoolExecutor

from geometry import OUT, WORK, read, save
from scene import digest
from shell_loop import check_reply
from shell_reviewer import (
    OBJECT_PROMPT,
    PROMPT,
    SCENE_SCHEMA,
    SCHEMA,
    piece_token,
    review,
)
from visual_review import fingerprint, verdict

STAGE = WORK / "geometry-first/stages/shell"


class StaleAssignment(ValueError):
    """An in-progress rebuild has superseded this review."""


def checked_images(folder, files):
    paths = [folder / name for name in files]
    if any(not p.is_file() or fingerprint(p) != files[p.name] for p in paths):
        raise StaleAssignment("Stage image changed. Rebuild before reviewing.")
    return paths


def inspect_assignment(folder, assignment, source, path, *, scene=False):
    # Concurrent restarts can reach the same piece or scene. Lock a stable
    # sibling because the verdict and assignment files are replaced atomically.
    with path.with_suffix(".lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if not source.exists() or read(source) != assignment:
            raise StaleAssignment(f"Assignment changed for {assignment['agent']}")
        return review_locked(folder, assignment, source, path, scene=scene)


def review_locked(folder, assignment, source, path, *, scene):
    token, agent = assignment["token"], assignment["agent"]
    files = assignment["images"] | assignment.get("referenceImages", {})
    packet = assignment["context"]
    if peer := packet.get("reverse_view") or packet.get("disputed_view"):
        files |= peer["images"]
    images = checked_images(folder, files)
    if path.exists():
        previous = read(path)
        if (
            previous.get("token") == token
            and previous.get("agent") == agent
            and verdict(previous) != "pending"
        ):
            return previous
    for attempt in range(2):
        try:
            result = review(
                packet,
                images,
                PROMPT if scene else OBJECT_PROMPT,
                SCENE_SCHEMA if scene else SCHEMA,
            )
            break
        except (subprocess.CalledProcessError, subprocess.TimeoutExpired):
            if attempt:
                raise
            if not source.exists() or read(source) != assignment:
                raise StaleAssignment(f"Assignment changed for {agent}") from None
            checked_images(folder, files)
            print(f"{agent} · reviewer process failed, retrying once", flush=True)
    check_reply(result, packet["editable"], scene=scene)
    checked_images(folder, files)
    # A reverse view or joint measurement can change even if the local
    # render remains identical. Keep a late answer out of the new queue.
    if not source.exists() or read(source) != assignment:
        raise StaleAssignment(f"Assignment changed for {agent}")
    row = result | {
        "token": token,
        "agent": agent,
        "decision": "pass" if result["decision"] == "pass" else "revise",
    }
    save(path, row)
    print(agent, result["decision"], result["evidence"], flush=True)
    return row


def process(folder, photo, token, pool, pieces=()):
    work = folder / token
    queue = read(work / "queue.json")
    if (queue["photo"], queue["phase"], queue["token"]) != (photo, "shell", token):
        raise ValueError("Assignment is not from the selected shell")
    checked_images(folder, queue["images"])
    calibration = queue.get("survey", {}).get("calibration", {})
    local_only = calibration.get("localOnly", False)
    if calibration.get("hold") and not local_only:
        print(f"Photo {photo} · review held for cross-calibration")
        return
    if errors := queue.get("coverage", {}).get("cameraErrors"):
        print(f"Photo {photo} · review held for camera survey · {errors}")
        return
    if local_only:
        from geometry_stages import local_review_allowed

        if not local_review_allowed(calibration, queue["coverage"]):
            raise StaleAssignment("Independent shell is no longer reviewable")
        print(
            f"Photo {photo} · local reviews only · joint calibration pending",
            flush=True,
        )
    jobs = queue["jobs"]
    if unknown := set(pieces) - {job["owner"] for job in jobs.values()}:
        raise ValueError(f"Unknown pieces {sorted(unknown)}")

    def one(item):
        agent, job = item
        number = job["number"]
        source = work / f"piece-{number}.json"
        assignment = read(source)
        if (
            assignment["agent"] != agent
            or assignment["token"] != piece_token(token, assignment["context"])
            or assignment["images"] != queue["images"]
            or assignment["job"] != job
            or bool(assignment["context"].get("local_only")) != local_only
            or assignment["context"]["editable"] != [job["owner"]]
        ):
            raise StaleAssignment(f"Stale assignment for {agent}")
        return agent, inspect_assignment(
            folder, assignment, source, work / f"verdict-{number}.json"
        )

    replies = dict(
        pool.map(
            one, [(a, j) for a, j in jobs.items() if not pieces or j["owner"] in pieces]
        )
    )
    passed = sum(verdict(r) == "pass" for r in replies.values())
    print(f"Photo {photo} · {passed}/{len(replies)} selected pieces passed")
    if local_only or passed != len(jobs):
        return
    scene_path = work / "scene.json"
    scene = read(scene_path) if scene_path.exists() else {}
    if scene.get("token") != digest({"token": token, "jobs": replies}):
        print("Rebuild Stage 1 to issue a fresh scene assignment")
        return
    if (
        scene["agent"] != f"photo-{photo:02}/scene"
        or set(scene["context"]["editable"]) != {job["owner"] for job in jobs.values()}
        or scene["images"] != queue["images"]
    ):
        raise ValueError("Stale scene assignment")
    inspect_assignment(
        folder, scene, scene_path, work / "verdict-scene.json", scene=True
    )


def process_photos(folder, manifest, photos, pool, pieces=()):
    """Finish independent photos before retrying any replaced assignments once."""
    pending = list(photos)
    for _ in range(2):
        retry = []
        for i in pending:
            token = read(manifest)[str(i)]["token"]
            try:
                process(folder, i, token, pool, pieces)
            except StaleAssignment as exc:
                print(f"Photo {i} · {exc}", flush=True)
                retry.append(i)
        if not retry:
            return
        pending = retry
    raise StaleAssignment(f"Rebuild Stage 1 before reviewing photos {pending}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--photos", nargs="+", type=int, required=True)
    parser.add_argument("--pieces", nargs="+", default=[])
    parser.add_argument("--workers", type=int, default=2)
    args = parser.parse_args()
    manifest = OUT / "geometry-stages/shell/stages.json"
    with ThreadPoolExecutor(max_workers=args.workers) as pool:
        process_photos(STAGE, manifest, args.photos, pool, args.pieces)


if __name__ == "__main__":
    main()
