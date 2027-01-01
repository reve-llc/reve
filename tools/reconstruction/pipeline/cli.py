"""Local command-line interface. Run from tools/reconstruction."""

import argparse
from pathlib import Path

import yaml
from capture import Browser
from geometry import OUT, PROP, WORK, index, read, save
from jsonschema import validate
from metrics import evidence
from optimize import Coordinator, order, select, stage_keys, stages
from publish import bundle
from photo_reviews import records, sign, observations
from finetune import run_photo_fit, masks
from scene import Evaluator, baseline, digest, export, fingerprint, prepare


def job(path, reg):
    cfg = yaml.safe_load(Path(path).read_text())
    if (
        isinstance(cfg, dict)
        and isinstance(cfg.get("targets"), dict)
        and "regions" in cfg["targets"]
    ):
        cfg["targets"]["regions"] = {
            str(k): v for k, v in cfg["targets"]["regions"].items()
        }
    validate(cfg, read("schemas/job.schema.json"))
    scope = cfg["scope"]
    scope.setdefault(
        "mode", "related" if scope.get("allow_related_changes") else "strict"
    )
    t = cfg["targets"]
    if scope["mode"] == "strict" and not t.get("parameters"):
        raise ValueError("Strict scope needs parameters")
    keys = {
        k for stage in stages for k in stage_keys(stage, baseline(), reg, reg, order)
    }
    if set(t.get("parameters", [])) - keys:
        raise ValueError("Unknown editable parameter")
    for kind, field in [("rooms", "room"), ("categories", "category")]:
        if set(t.get(kind, [])) - {r[field] for r in reg.values()}:
            raise ValueError("Unknown " + kind)
    for x, y, u, v in t.get("regions", {}).values():
        if max(y, v) > 300 or min(abs(x - u), abs(y - v)) < 2:
            raise ValueError("Region outside 400 × 300 grid or too small")
    select(cfg, reg, {str(i): {"visible": {}} for i in order})
    return cfg


def summary(before, after, run):
    rows = {}
    for i in order:
        view = after[str(i)]
        m = view["metrics"]
        rows[i] = dict(
            camera=view["camera"],
            stop=run["progress"]
            .get(f"photo.{i:02}", run["progress"].get(f"camera.{i:02}", {}))
            .get("reason", "outside target"),
            before={
                k: before[str(i)]["metrics"][k]
                for k in (
                    "ssim",
                    "silhouette_iou",
                    "structural",
                    "detail",
                    "worst_detail",
                )
            },
            after={
                k: m[k]
                for k in (
                    "ssim",
                    "silhouette_iou",
                    "structural",
                    "detail",
                    "worst_detail",
                )
            },
            issue=evidence[str(i)][1],
        )
    return dict(
        photos=rows,
        progress=run["progress"],
        tokens=run["tokens"],
        history=run["history"],
    )


def captures(ev, scene, folder):
    path = WORK / (folder + ".json")
    signature = digest([ev.version, scene, ev.regions])
    checkpoint = read(path) if path.exists() else {}
    views = (
        checkpoint.get("views", {}) if checkpoint.get("signature") == signature else {}
    )
    for i in order:
        if str(i) in views and all(
            (OUT / f"{folder}/{i}{suffix}.png").exists()
            for suffix in ("", "-ids", "-depth")
        ):
            continue
        views[str(i)] = ev.evaluate(scene, i, OUT / folder)
        save(path, dict(signature=signature, views=views))
        print(folder, i, round(views[str(i)]["metrics"]["ssim"], 3), flush=True)
    return views


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "command",
        choices=[
            "import",
            "index",
            "calibrate",
            "render",
            "compare",
            "optimize",
            "review",
            "resume",
            "refit",
            "build",
            "fine-tune",
            "geometry-first",
            "photos",
        ],
    )
    parser.add_argument("--config", default=PROP / "targets/balanced.json")
    parser.add_argument("--agent", help="Local token-capped adapter executable")
    parser.add_argument("--reserve", type=int, default=4096)
    parser.add_argument("--stage", choices=stages)
    parser.add_argument(
        "--require-verified",
        action="store_true",
        help="Fail if the geometry review is incomplete",
    )
    parser.add_argument(
        "--previous", type=Path, help="Earlier geometry studio for visual comparison"
    )
    parser.add_argument(
        "--review-layers",
        type=int,
        metavar="WORKERS",
        default=0,
        help="Run visual correction after the shell with this many simultaneous reviewers",
    )
    parser.add_argument("--rounds", type=int, default=10, choices=range(11))
    parser.add_argument("--continue-photo", action="store_true")
    parser.add_argument("--record", nargs="+", type=int, choices=order)
    args = parser.parse_args()
    action = args.command
    if args.rounds == 0 and action != "geometry-first":
        parser.error("Round zero is the geometry plan")
    if action == "geometry-first":
        from geometry_first import run as geometry_run

        if args.rounds != 10 and (args.require_verified or args.previous):
            parser.error("Visual comparison and verification require round 10")
        if args.review_layers < 0:
            parser.error("--review-layers requires a nonnegative worker count")
        status = geometry_run(args.rounds, workers=args.review_layers)
        if status and status.get("status") == "provisional":
            issues = Path(status.get("folder", "dist/geometry-first")) / "issues.json"
            print(
                "Provisional · see",
                issues if issues.is_file() else WORK / "geometry-first/handoff/current.json",
            )
        if status and status.get("stage") and status["status"] == "blocked":
            raise SystemExit(
                f"Stopped at {status['stage']} · {status['blocked']} pieces need work · {status['folder']}"
            )
        if args.previous:
            from visual_review import previous_attempt

            output = Path(status["folder"])
            previous_attempt(read(output / "comparison.json"), output, args.previous)
        if args.rounds == 10:
            from object_quality import generate

            generate(Path(status["folder"]))
        if args.require_verified and status["status"] != "verified":
            raise SystemExit(
                "Geometry review blocked. Inspect the marked observations in the studio."
            )
        return
    if action == "review":
        print((WORK / "review.json").read_text())
        return
    if action in ("build", "import") or not (OUT / "view.js").exists():
        prepare()
        (WORK / "registry.json").unlink(missing_ok=True)
    if action == "import":
        return
    if action in ("build", "index") or not (WORK / "registry.json").exists():
        index()
    reg = read(WORK / "registry.json")
    for i in order:
        if not evidence[str(i)][1] or not set(evidence[str(i)][2]) <= reg.keys():
            raise ValueError(f"Invalid evidence {i}")
    if action == "index":
        return
    if action == "photos":
        if args.record:
            sign(args.record, reg)
        result = observations(order, reg)
        for key, entry in result.items():
            print(entry["owner"], entry["status"], len(entry["parts"]), "parts")
        save(OUT / "parts.json", result)
        if any(v["status"] != "reviewed" for v in result.values()):
            raise SystemExit("Photo reviews incomplete")
        return
    if action == "fine-tune" and args.config == PROP / "targets/balanced.json":
        args.config = PROP / "targets/photos.json"
    cfg = job(args.config, reg)
    version = fingerprint()
    path = WORK / "checkpoint.json"
    if action in ("resume", "refit"):
        if not path.exists():
            raise ValueError("No checkpoint available")
        cfg = read(path)["config"]
        if read(path).get("use_agent") and not args.agent:
            raise ValueError("Resume with the same local adapter")
    elif action in ("optimize", "calibrate"):
        if path.exists():
            path.replace(WORK / "previous.json")
    accepted = read(PROP / "revisions/accepted.json")
    initial = read(PROP / "revisions/balanced.json")["scene"]
    # Preserve the previous optical pose in the provisional bath inset.
    for axis, offset in enumerate((38.21, -0.112, 8.68)):
        initial["poses"][13][axis] += offset
    if (
        action in ("optimize", "calibrate", "resume", "refit")
        and cfg.get("preset") != "Balanced"
    ):
        initial = accepted["scene"]
    if action == "fine-tune":
        initial = accepted["scene"]
    elif action in ("build", "compare", "render") and accepted.get("base") == "detail":
        initial = read(PROP / "revisions/detail.json")["scene"]
        if args.config == PROP / "targets/balanced.json":
            cfg = job(PROP / "targets/photos.json", reg)
    export(initial, reg)
    with Browser() as b:
        ev = Evaluator(b, reg, version, cfg["targets"].get("regions", {}))
        if action == "fine-tune":
            before, after, run = run_photo_fit(
                ev,
                cfg,
                initial,
                args.rounds,
                args.agent,
                args.reserve,
                captures,
                args.continue_photo,
            )
            save(WORK / "review.json", summary(before, after, run))
            bundle(before, after, run, cfg, initial)
            return
        if (
            action in ("build", "compare", "render")
            and accepted.get("base") == "detail"
        ):
            ev.marks = masks(records(order, reg))
            ev.version = digest([ev.version, ev.marks])
        before = captures(ev, initial, "before")
        if action in ("build", "compare", "render"):
            run = accepted
        else:
            coordinator = Coordinator(
                ev, cfg, before, path, initial, args.agent, args.reserve
            )
            run = coordinator.run
            if action == "refit":
                coordinator.refit()
            for stage in stages[:-1]:
                coordinator.optimize(stage)
                if stage == (
                    args.stage or ("calibration" if action == "calibrate" else None)
                ):
                    print("Checkpoint saved. Continue with resume.")
                    return
        after = captures(ev, run["scene"], "after")
        if action in ("optimize", "resume", "calibrate"):
            coordinator.optimize("validation")
        save(WORK / "review.json", summary(before, after, run))
        bundle(before, after, run, cfg, initial)
        print("Ready in dist/index.html")


if __name__ == "__main__":
    main()
