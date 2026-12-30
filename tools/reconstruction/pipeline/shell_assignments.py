"""Dispatch fresh visual reviewers for the current Stage 1 assignments."""

import argparse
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


def checked_images(folder, files):
    paths = [folder / name for name in files]
    if any(fingerprint(p) != files[p.name] for p in paths):
        raise ValueError("Stage image changed. Rebuild before reviewing.")
    return paths


def inspect_assignment(folder, assignment, path, *, scene=False):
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
    result = review(
        packet,
        images,
        PROMPT if scene else OBJECT_PROMPT,
        SCENE_SCHEMA if scene else SCHEMA,
    )
    check_reply(result, packet["editable"], scene=scene)
    checked_images(folder, files)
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
    if errors := queue.get("coverage", {}).get("cameraErrors"):
        print(f"Photo {photo} · review held for camera survey · {errors}")
        return
    jobs = queue["jobs"]
    if unknown := set(pieces) - {job["owner"] for job in jobs.values()}:
        raise ValueError(f"Unknown pieces {sorted(unknown)}")

    def one(item):
        agent, job = item
        number = job["number"]
        assignment = read(work / f"piece-{number}.json")
        if (
            assignment["agent"] != agent
            or assignment["token"] != piece_token(token, assignment["context"])
            or assignment["images"] != queue["images"]
            or assignment["job"] != job
            or assignment["context"]["editable"] != [job["owner"]]
        ):
            raise ValueError(f"Stale assignment for {agent}")
        return agent, inspect_assignment(
            folder, assignment, work / f"verdict-{number}.json"
        )

    replies = dict(
        pool.map(
            one, [(a, j) for a, j in jobs.items() if not pieces or j["owner"] in pieces]
        )
    )
    passed = sum(verdict(r) == "pass" for r in replies.values())
    print(f"Photo {photo} · {passed}/{len(replies)} selected pieces passed")
    if passed != len(jobs):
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
    inspect_assignment(folder, scene, work / "verdict-scene.json", scene=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--photos", nargs="+", type=int, required=True)
    parser.add_argument("--pieces", nargs="+", default=[])
    parser.add_argument("--workers", type=int, default=2)
    args = parser.parse_args()
    active = read(OUT / "geometry-stages/shell/stages.json")
    with ThreadPoolExecutor(max_workers=args.workers) as pool:
        for i in args.photos:
            process(STAGE, i, active[str(i)]["token"], pool, args.pieces)


if __name__ == "__main__":
    main()
