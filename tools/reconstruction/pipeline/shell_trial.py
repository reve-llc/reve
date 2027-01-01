"""Run isolated Stage 1 review loops without advancing or modifying the control."""

import argparse
import shutil

from geometry import OUT, read, save
from geometry_first import CACHE, independent
from scene import digest, order
from shell_build import build, record
from shell_loop import render_revision, run_loop
from shell_quality import camera_errors
from shell_reviewer import review
from visual_review import fingerprint

JUDGE = """You are an independent visual judge. First image is the source. The next two images are anonymous neutral structural renderings A then B. Judge the entire visible structural geometry only. Both should intentionally have SOLID WALL across doors and windows, without furniture, glass, stairs, fittings, fixtures or finishes. Compare wall and floor junctions, corners, projected slopes, heights, occlusions, beam count, positions, joins and relative proportions. Select A or B if clearly more accurate or tie when differences are negligible. Identify the most important visible residual issues in both, with approximate pixel positions. Give a brief evidence-based explanation. Use only images, no tools."""


def compare(source, directory):
    """Counterbalance display order. Identical captures need no model call."""
    schema = record(
        {
            "winner": {"type": "string", "enum": ["A", "B", "tie"]},
            "evidence": {"type": "string"},
        }
    )
    votes = []
    for n, modes in enumerate((["split", "whole"], ["whole", "split"])):
        images = [source, *[directory / k / "final.webp" for k in modes]]
        hashes = [fingerprint(path) for path in images]
        out = directory / f"judge-{n}.json"
        answer = read(out) if out.exists() else {}
        if hashes[1] == hashes[2]:
            answer = {"winner": "tie", "tokens": 0, "evidence": "Identical images."}
        elif answer.get("files") != hashes:
            answer = review({}, images, JUDGE, schema)
        save(out, answer | {"order": modes, "files": hashes})
        votes.append({"A": modes[0], "B": modes[1], "tie": "tie"}[answer["winner"]])
    return votes


def experiment(view, source, start, folder, mode, workers):
    path = folder / mode
    path.mkdir(exist_ok=True, parents=True)
    builders = []
    if start is None:
        view = build(view, source, path / "generation", mode, workers)
        builders = read(path / "generation/build.json")
        start = render_revision(view, path / "preview")
    save(path / "seed.json", view)
    shutil.copyfile(start, path / "first.webp")
    result, output = run_loop(
        view, [source, path / "first.webp"], path, mode, workers=workers
    )
    shutil.copyfile(output, path / "final.webp")
    if result["calibrationReturn"]:
        # Quarantine the trial geometry. The next production checkpoint
        # rechecks cameras against originals, never a trial's fitted pose.
        from cross_calibration import return_to_survey

        return_to_survey(CACHE, view, result["calibrationReturn"])
    if not result["verified"]:
        print(f"Photo {view['photo']} · {mode} remains blocked", flush=True)
        scene = result["scene"]
        for k in ("evidence", "missing", "invented", "relationships"):
            print(f"  {k} · {scene[k]}", flush=True)
        for key, piece in result["pieces"].items():
            if piece["decision"] != "pass":
                print(f"  {key} · {piece['evidence']}", flush=True)
        for issue in result["coverage"]["profileErrors"]:
            print(f"  photo mismatch · {issue}", flush=True)
    calls = builders + [r for wave in result["history"] for r in wave["reviews"]]
    return {
        "calls": len(calls),
        "tokens": sum(r["tokens"] for r in calls)
        if all(r["tokens"] is not None for r in calls)
        else None,
        "edits": sum(len(wave.get("edited", [])) for wave in result["history"]),
        "verified": result["verified"],
        "added": result["added"],
        "removed": result["removed"],
        "rejected": sum(len(w.get("rejected", [])) for w in result["history"]),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--photos", type=int, nargs="+", choices=order, required=True)
    parser.add_argument(
        "--workflow", choices=("split", "whole", "compare"), default="split"
    )
    parser.add_argument("--start", choices=("fitted", "survey"), default="fitted")
    parser.add_argument("--workers", type=int, choices=range(1, 7), default=4)
    args = parser.parse_args()
    modes = ("split", "whole") if args.workflow == "compare" else (args.workflow,)
    for i in dict.fromkeys(args.photos):
        view = independent(i, 2, CACHE)
        if camera_errors(view):
            continue
        source = OUT / f"photos/1018-{i:02}.webp"
        folder = (
            CACHE
            / "experiments"
            / args.start
            / f"{i:02}"
            / digest([view, fingerprint(source)])
        )
        start = (
            render_revision(view, folder / "initial")
            if args.start == "fitted"
            else None
        )
        summary = {
            m: experiment(view, source, start, folder, m, args.workers) for m in modes
        }
        if args.workflow == "compare":
            summary["blind"] = compare(source, folder)
        save(folder / (args.workflow + ".json"), summary)
        print(f"Photo {i} · {folder} · {summary}", flush=True)


if __name__ == "__main__":
    main()
