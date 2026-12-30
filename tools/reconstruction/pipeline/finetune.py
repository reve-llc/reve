"""Run bounded per-photo corrections against a single shared scene."""

import numpy as np

from geometry import WORK, read, save
from metrics import priority, quality
from optimize import Coordinator, allows, candidates, stopped
from photo_reviews import collect, records, stamp, current
from publish import adjusted
from refit import target_fit
from scene import axes, channels, digest, order, transform


def masks(reports):
    return {
        i: {p["name"]: p["outline"] for p in v["parts"]} for i, v in reports.items()
    }


def camera_steps(i, pose, fit, cycle):
    # Test the joint fit alongside smaller adjustments to individual axes.
    j = (3, 4, 5, 0, 2, 1, 6, 3, 4, 5)[cycle % 10]
    step = [0.033, 0.018, 0.045, 0.011, 0.009, 0.018, 0.003][j] / (1 + cycle // 5)
    for sign in (-1, 1):
        yield {f"camera.{i:02}." + axes[j]: float(pose[j] + sign * step)}
    if fit is not None:
        for fraction in (1, 0.5, 0.25, 0.125):
            yield {
                f"camera.{i:02}." + k: float(x)
                for k, x in zip(axes, pose + fraction * (fit - pose))
            }


def object_steps(c, i, parts, cycle):
    # Reprioritize after each accepted edit. Rotate through unresolved
    # objects instead of repeatedly proposing edits to just the largest one.
    score = c.run["scores"][str(i)]
    ranked = {}
    for part in parts:
        key = part["object"]
        while key and key not in priority:
            key = key.rpartition(".")[0]
        if key not in c.names or key not in score["objects"]:
            continue
        checks = part.get("checks", [])
        if checks and set(checks) == {"match"}:
            continue
        value = score["part_errors"][part["name"]] + 1 - score["objects"][key]["score"]
        if key not in ranked or value > ranked[key][0]:
            ranked[key] = (value, checks)
    if not ranked:
        return None, []
    names = sorted(ranked, key=lambda k: -ranked[k][0])
    k = names[(cycle // 3) % len(names)]
    checks = ranked[k][1]
    fields = [f for f in priority[k]["fields"] if allows(c.config, k + "." + f)]
    choices = [f for f in fields if (f in transform[3:6]) == (cycle % 3 == 1)]
    if checks:
        choices.sort(
            key=lambda f: (
                checks[2 if f == "yaw" else 0 if f in transform[3:6] else 1] != "adjust"
            )
        )
    m = score["objects"][k]
    if (cycle % 3 == 2 or not choices) and m["render_rgb"]:
        gain = {}
        for j, f in enumerate(channels):
            if allows(c.config, k + "." + f):
                prev = c.run["scene"]["objects"].get(k, {}).get(f, 1)
                ratio = (m["reference_rgb"][j] + 12) / (m["render_rgb"][j] + 12)
                gain[k + "." + f] = max(
                    0.55, min(1.8, prev * ratio ** (0.8 / (1 + cycle // 3)))
                )
        if gain:
            return k, [gain]
    if not choices:
        choices = fields
    if not choices:
        return None, []
    field = choices[(cycle // (3 * len(names))) % len(choices)]
    return k, candidates(k + "." + field, c.run["scene"], cycle + 4)


def tune(c, reports, rounds):
    if not (c.review.get("geometry") and c.review.get("materials")):
        raise ValueError("Review geometry and finishes before fine-tuning")
    run = c.run
    c.stage = "photo"
    for i in order:
        if str(i) not in run["scores"]:
            run["scores"][str(i)] = c.e.evaluate(run["scene"], i)
            save(c.path, run)
    for i in c.ids:
        key = f"photo.{i:02}"
        p = run["progress"].setdefault(key, dict(cycles=0, stale=0, rounds=[]))
        while not p.get("reason"):
            cycle = p["cycles"]
            m = run["scores"][str(i)]
            reason = stopped(c.stop, [m], cycle, p["stale"], run["tokens"])
            if reason or cycle >= rounds:
                p["reason"] = reason or "round limit"
                break
            pose = np.asarray(run["scene"]["poses"][i - 1])
            fit = (
                target_fit(i, pose, m, adjusted(c.e.reg, run["scene"]))
                if cycle in (0, 5, 9)
                else None
            )
            proposals = [
                {k: v for k, v in step.items() if allows(c.config, k)}
                for step in camera_steps(i, pose, fit, cycle)
            ]
            start = quality(m)
            history = len(run["history"])
            c.trial(proposals, photo=i)
            focus, changes = object_steps(c, i, reports[str(i)]["parts"], cycle)
            if changes:
                c.trial(changes, focus=focus, photo=i)
            gain = quality(run["scores"][str(i)]) - start
            p["rounds"].append(
                dict(object=focus, gain=gain, accepted=len(run["history"]) - history)
            )
            p["cycles"] += 1
            p["stale"] = (
                p["stale"] + 1
                if gain
                < (c.stop.get("convergence") or {}).get("minimum_improvement", 1e-6)
                else 0
            )
            save(c.path, run)
        print(
            key,
            p["cycles"],
            p["reason"],
            sum(a["accepted"] for a in p["rounds"]),
            "accepted",
            flush=True,
        )
        save(c.path, run)


def run_photo_fit(ev, config, initial, rounds, command, reserve, captures, resume):
    from optimize import select

    seed = {str(i): {"visible": {}} for i in order}
    ids, _ = select(config, ev.reg, seed)
    path = WORK / "photo-fit.json"
    ledger_path = WORK / "photo-owners.json"
    if not resume:
        for f in (path, ledger_path):
            if f.exists():
                f.replace(f.with_suffix(".previous.json"))
    elif not ledger_path.exists():
        raise ValueError("No photo job to resume")
    ledger = read(ledger_path) if ledger_path.exists() else dict(tokens=0)
    signature = digest([config, ev.version, initial, rounds, command, reserve])
    if ledger.setdefault("version", signature) != signature:
        raise ValueError("Changed photo job")
    save(ledger_path, ledger)
    cap = config["stop"].get("maximum_agent_tokens")
    if command:
        reports = collect(
            "mark", ids, ev.reg, ledger, ledger_path, command, cap, reserve, {}
        )
    else:
        reports = ledger.get("reports") or records(ids, ev.reg)
        for i in ids:
            r = reports.get(str(i))
            if not r or (not resume and not current(r.get("review"), stamp(i, r))):
                raise ValueError(
                    f"Photo {i} needs a current owner review. Run photos --record after reviewing."
                )
        ledger["reports"] = reports
        save(ledger_path, ledger)
    ev.marks = masks(reports)
    ev.version = digest([ev.version, ev.marks])
    before = captures(ev, initial, "before")
    c = Coordinator(ev, config, before, path, initial)
    run = c.run
    run["tokens"] = ledger["tokens"]
    tune(c, reports, rounds)
    after = captures(ev, run["scene"], "after")
    if command:
        run["photo_reviews"] = collect(
            "check",
            ids,
            ev.reg,
            ledger,
            ledger_path,
            command,
            cap,
            reserve,
            reports,
            after,
        )
        run["tokens"] = ledger["tokens"]
    run["completed"] = ["photo"]
    save(path, run)
    return before, after, run
