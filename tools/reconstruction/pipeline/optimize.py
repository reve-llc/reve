"""Coordinator. Every trial is a copy. Only the committed state reaches disk."""

import copy
import math
from statistics import median

import numpy as np

from geometry import PROP, read, save
from metrics import calibrate, evidence, quality, priority
from scene import state, axes, baseline, digest, order, transform, channels
from specialists import dispatch, jobs
from publish import adjusted
from refit import target_fit

clearances = read(PROP / "constraints/clearance.json")


def fits_space(scene, reg):
    # Project the transformed bounding boxes on the specified separation
    # axis. A yaw change can bring a corner into a neighbouring assembly.
    matrices = state(scene, reg)["transforms"]

    def span(k, axis):
        r = reg[k]
        row = np.asarray(matrices.get(k, np.eye(4))).reshape(4, 4).T[axes.index(axis)]
        mid = row[:3] @ r["center"] + row[3]
        half = np.abs(row[:3]) @ r["size"] / 2
        return mid - half, mid + half

    return all(
        span(right, a)[0] - span(left, a)[1] >= gap
        for left, right, a, gap in clearances
    )


stages = [
    "evidence",
    "calibration",
    "architecture",
    "placement",
    "geometry",
    "materials",
    "lighting",
    "validation",
]


def contains(parent, key):
    return parent == key or key.startswith(parent + ".")


def stopped(stop, scores, cycles, stale, tokens, reserve=0):
    if stop.get("maximum_agent_tokens") is not None and (
        tokens >= stop["maximum_agent_tokens"]
        or tokens + reserve > stop["maximum_agent_tokens"]
    ):
        return "agent budget"
    goal = stop.get("similarity")
    if goal and all(
        all(
            s[m] >= v
            and all(
                o["iou" if m == "silhouette_iou" else m] >= v
                for o in s["objects"].values()
            )
            for m, v in goal.items()
        )
        for s in scores
    ):
        return "similarity"
    if stop.get("convergence") and stale >= stop["convergence"]["patience"]:
        return "convergence"
    if (
        stop.get("maximum_cycles_per_stage") is not None
        and cycles >= stop["maximum_cycles_per_stage"]
    ):
        return "cycle limit"


def allows(config, key):
    scope = config["scope"]
    name, field = key.rsplit(".", 1)
    for k in scope.get("locked", []):
        if (
            contains(k, key)
            or contains(key, k)
            or contains(name, k)
            and k.rsplit(".", 1)[0] != name
            or (field in channels and k == "materials")
        ):
            return False
    if (
        name in priority
        and field not in channels
        and field not in priority[name]["fields"]
    ):
        return False
    return scope["mode"] != "strict" or key in config["targets"].get("parameters", [])


def cameras(keys, reg, report):
    result = set()
    for key in keys:
        name = key.rsplit(".", 1)[0]
        if key.startswith("camera."):
            result.add(int(key.split(".")[1]))
            continue
        if key.startswith(("lighting.", "materials.")):
            return order
        room = reg[name]["room"]
        # All main spaces communicate through doorways, windows or reflections.
        result.update(
            {
                "window-bath": [14],
                "entrance": [9],
                "laundry": [5],
                "guest-bath": [6, 11],
            }.get(room, [1, 2, 3, 4, 7, 8, 10, 12, 13])
        )
        for i, view in report.items():
            if any(
                contains(name, k) or contains(k, name)
                for k in [*view["visible"], *evidence[str(i)][2]]
            ):
                result.add(int(i))
    return [i for i in order if i in result]


def select(config, reg, report):
    t = config["targets"]
    mode = config["scope"]["mode"]
    if mode == "global":
        return order, set(reg)
    names = set(t.get("objects", []) + t.get("components", []))
    for key in t.get("parameters", []):
        name = key.rsplit(".", 1)[0]
        if name in reg:
            names.add(name)
    for k, r in reg.items():
        if r["room"] in t.get("rooms", []) or r["category"] in t.get("categories", []):
            names.add(k)
    if names - reg.keys():
        raise ValueError("Unknown objects " + str(names - reg.keys()))
    if t.get("include_children"):
        names.update([k for k in reg if any(contains(x, k) for x in names)])
    if mode == "related" and t.get("include_children", False):
        names.update(
            [
                r["parent"]
                for k, r in reg.items()
                if k in names and r["parent"] and "." in r["parent"]
            ]
        )
    if mode == "related":
        names.update([k for x in names for k in reg[x]["related"]])
    ids = set(t.get("photos") or map(int, t.get("regions", {})))
    if not ids and names:
        ids = set(cameras([k + ".x" for k in names], reg, report))
    ids = ids or set(order)
    if not ids.issubset(order):
        raise ValueError("Unknown photo")
    if not names:
        names = {
            k for i in ids for k in [*evidence[str(i)][2], *report[str(i)]["visible"]]
        }
    return [i for i in order if i in ids], names


def apply(scene, changes):
    new = copy.deepcopy(scene)
    for key, value in changes.items():
        name, field = key.rsplit(".", 1)
        if not math.isfinite(value):
            raise ValueError(key)
        if name.startswith("camera."):
            new["poses"][int(name.split(".")[1]) - 1][axes.index(field)] = value
        elif name == "lighting":
            new["lighting"][field] = value
        elif name.startswith("materials."):
            new["materials"][name.split(".")[1]][field] = value
        else:
            new["objects"].setdefault(name, {})[field] = value
    return new


def stage_keys(stage, scene, reg, names, ids):
    for i in ids:
        if stage == "calibration":
            for axis in axes:
                yield f"camera.{i:02}.{axis}"
    if stage in ["architecture", "placement", "geometry"]:
        for name in sorted(names):
            r = reg[name]
            if r["source"] == "renderer" or r["category"] == "room":
                continue
            arch = r["category"] == "architecture"
            if arch != (stage == "architecture"):
                continue
            fields = (
                transform
                if arch
                else transform[:3] + ["yaw"]
                if stage == "placement"
                else transform[3:6]
            )
            for f in fields:
                if name not in priority or f in priority[name]["fields"]:
                    yield name + "." + f
    if stage == "materials":
        for name in sorted(names & priority.keys()):
            for c in channels:
                yield name + "." + c
        for m in scene["materials"]:
            if any(m in reg[k]["materials"] for k in names):
                for attr in ("gain", "repeat"):
                    yield "materials." + m + "." + attr
    if stage == "lighting":
        for key in ("sun", "sky", "exposure"):
            yield "lighting." + key


def candidates(key, scene, cycle):
    name, field = key.rsplit(".", 1)
    if name.startswith("camera."):
        p = scene["poses"][int(name.split(".")[1]) - 1]
        current = p[axes.index(field)]
        step = dict(
            x=0.065, y=0.026, z=0.08, yaw=0.024, pitch=0.021, vfov=0.045, roll=0.006
        )[field]
    elif name.startswith("materials."):
        current = scene["materials"][name.split(".")[1]][field]
        step = 0.12 if field == "repeat" else 0.16
    elif name == "lighting":
        current = scene["lighting"][field]
        step = 0.13
    else:
        scale = field in transform[3:6] or field in channels
        current = scene["objects"].get(name, {}).get(field, 1 if scale else 0)
        step = 0.042 if scale else 0.032
    return [{key: current + sign * step / (1 + cycle // 4)} for sign in [1, -1]]


def within_bounds(scene, changes):
    for key, value in changes.items():
        if not isinstance(value, (int, float)) or not math.isfinite(value):
            return False
        name, field = key.rsplit(".", 1)
        if name.startswith("camera."):
            p = scene["poses"][int(name.split(".")[1]) - 1]
            if (
                abs(value - p[axes.index(field)])
                > [0.67, 0.18, 0.5, 0.24, 0.18, 0.22, 0.06][axes.index(field)]
            ):
                return False
        elif name == "lighting" or name.startswith("materials."):
            if not 0.45 <= value <= 1.7:
                return False
        elif field in channels:
            if not 0.55 <= value <= 1.8:
                return False
        elif field in transform[3:6]:
            if not 0.85 <= value <= 1.15:
                return False
        elif abs(value) > 0.19:
            return False
    return True


def regression(prev, curr):
    if prev["iou"] - curr["iou"] > 0.035:
        return True
    if prev["position"] is None:
        return False
    if curr["position"] is None or prev["score"] - curr["score"] > 0.025:
        return True
    for f, tolerance in (
        ("width_error", 0.13),
        ("height_error", 0.13),
        ("position", 0.035),
        ("orientation", 0.18),
        ("finish_error", 0.065),
    ):
        if (
            prev[f] is not None
            and curr[f] is not None
            and curr[f] - prev[f] > tolerance
        ):
            return True
    return False


def accept(old, new, protected):
    gains = [quality(new[i]) - quality(old[i]) for i in new]
    if protected:
        for i, gain in zip(new, gains):
            if any(
                v - old[i]["part_errors"][name] > 0.045
                for name, v in new[i].get("part_errors", {}).items()
            ):
                return 0
            if gain < -0.001 or set(new[i]["missing"]) - set(old[i]["missing"]):
                return 0
            if any(
                (
                    regression(o, new[i]["objects"][k])
                    if k in priority
                    else o["iou"] - new[i]["objects"][k]["iou"] > 0.035
                )
                for k, o in old[i]["objects"].items()
            ):
                return 0
    return max(0, sum(gains) / len(gains))


class Coordinator:
    def __init__(
        self, e, config, report, checkpoint, initial=None, agent=None, reserve=4096
    ):
        self.initial = initial or baseline()
        self.agent = agent
        self.reserve = reserve
        self.e = e
        self.config = config
        self.report = report
        self.ids, self.names = select(config, e.reg, report)
        self.path = checkpoint
        version = digest(
            [
                e.version,
                clearances,
                config,
                self.initial,
                agent,
                reserve,
                read(PROP / "revisions/review.json"),
            ]
        )
        if checkpoint.exists():
            self.run = read(checkpoint)
            if self.run["version"] != version:
                raise ValueError("Changed inputs. Start a new run.")
        else:
            self.run = dict(
                version=version,
                config=config,
                use_agent=bool(agent),
                scene=self.initial,
                tokens=0,
                completed=[],
                progress={},
                history=[],
                scores={},
            )
        self.stop = config["stop"]
        self.review = read(PROP / "revisions/review.json")

    def trial(self, proposals, focus=None, photo=None):
        run = self.run
        gain = 0
        winner = None
        for changes in proposals:
            if not within_bounds(self.initial, changes):
                continue
            if not changes or not all(allows(self.config, k) for k in changes):
                continue
            affected = cameras(changes, self.e.reg, self.report)
            trial = apply(run["scene"], changes)
            if any(
                k.split(".")[-1] in transform and not k.startswith("camera.")
                for k in changes
            ) and not fits_space(trial, self.e.reg):
                continue
            # Screen on directly annotated views, then check all connected
            # views before committing even a one-channel change.
            new = {}
            if photo is not None:
                if photo not in affected:
                    continue
                key = str(photo)
                new[key] = self.e.evaluate(trial, photo)
                if quality(new[key]) <= quality(run["scores"][key]):
                    continue
            if focus:
                new = {
                    str(i): self.e.evaluate(trial, i)
                    for i in affected
                    if focus in evidence[str(i)][2]
                }
                local = [
                    m["objects"][focus]["score"]
                    - run["scores"][i]["objects"][focus]["score"]
                    for i, m in new.items()
                ]
                if not local or sum(local) <= 0:
                    continue
                if not accept(
                    run["scores"],
                    new,
                    self.config["scope"].get("protect_other_views", True),
                ):
                    continue
            new.update(
                {
                    str(i): self.e.evaluate(trial, i)
                    for i in affected
                    if str(i) not in new
                }
            )
            delta = accept(
                run["scores"],
                new,
                self.config["scope"].get("protect_other_views", True),
            )
            if focus and delta:
                delta += sum(local) / len(local)
            if delta > gain + 1e-6:
                gain = delta
                winner = (trial, new, changes, affected)
        if winner:
            run["scene"], new, changes, affected = winner
            run["scores"].update(new)
            run["history"].append(
                dict(stage=self.stage, changes=changes, affected=affected, gain=gain)
            )
        return gain

    def refit(self):
        """One optional camera-only pass after validating a geometry fit."""
        run = self.run
        if run["completed"] != stages:
            raise ValueError("Refit requires a validated checkpoint")
        self.stage = "refit"
        model = adjusted(self.e.reg, run["scene"])
        for i in self.ids:
            name = f"refit/camera.{i:02}"
            if name in run["progress"]:
                continue
            current = run["scores"][str(i)]
            reason = stopped(self.stop, [current], 0, 0, run["tokens"])
            keys = {
                f"camera.{i:02}." + axis: j
                for j, axis in enumerate(axes)
                if allows(self.config, f"camera.{i:02}." + axis)
            }
            if not keys:
                reason = reason or "no unlocked parameters"
            if not reason:
                pose = np.array(run["scene"]["poses"][i - 1])
                fit = target_fit(i, pose, current, model)
                gain = self.trial(
                    [
                        {
                            key: float(pose[j] + a * (fit[j] - pose[j]))
                            for key, j in keys.items()
                        }
                        for a in (1, 0.75, 0.5, 0.25, 0.125)
                    ]
                )
                reason = "accepted" if gain else "no protected improvement"
                cycles = 1
            else:
                cycles = 0
            run["progress"][name] = dict(cycles=cycles, reason=reason)
            save(self.path, run)

    def optimize(self, stage):
        self.stage = stage
        run = self.run
        if stage in run["completed"]:
            return
        if run["completed"] != stages[: stages.index(stage)]:
            raise ValueError("Missing prerequisite for " + stage)
        for lock in ("geometry", "materials"):
            if stages.index(stage) > stages.index(lock) and not self.review.get(lock):
                raise ValueError("Review required for " + lock)
        for i in order:
            if str(i) not in run["scores"]:
                run["scores"][str(i)] = self.e.evaluate(run["scene"], i)
                save(self.path, run)
        keys = [
            k
            for k in stage_keys(stage, run["scene"], self.e.reg, self.names, self.ids)
            if allows(self.config, k)
        ]
        if self.agent and not stopped(
            self.stop,
            [run["scores"][str(i)] for i in self.ids],
            0,
            0,
            run["tokens"],
        ):
            requests = jobs(
                stage, keys, self.ids, self.e.reg, self.config, run["scene"]
            )
            dispatch(
                self.agent,
                requests,
                run,
                self.path,
                self.stop.get("maximum_agent_tokens"),
                self.reserve,
            )
            for key, response in run.get("agents", {}).items():
                if key.startswith(stage + "/") and response["status"] == "returned":
                    response["status"] = (
                        "accepted" if self.trial([response["changes"]]) else "rejected"
                    )
                    save(self.path, run)
        if stage not in ("evidence", "validation"):
            if stage == "calibration":
                fits = calibrate(self.initial["poses"], self.ids)
                for i in self.ids:
                    self.iterate(
                        f"camera.{i:02}",
                        [i],
                        [k for k in keys if k.startswith(f"camera.{i:02}.")],
                        fits[i],
                    )
            else:
                # Each observed assembly gets independent convergence and
                # cycle counters. Unannotated geometry remains a shared search.
                groups = {}
                shared = []
                targeted = any(
                    self.config["targets"].get(k)
                    for k in ("objects", "components", "parameters")
                )
                for key in keys:
                    obj = key.rsplit(".", 1)[0]
                    if obj in priority or targeted:
                        groups.setdefault(obj, []).append(key)
                    elif not any(
                        contains(obj, k) or contains(k, obj) for k in priority
                    ):
                        shared.append(key)
                for obj, params in groups.items():
                    direct = [i for i in self.ids if obj in evidence[str(i)][2]]
                    self.iterate(
                        stage + "/" + obj,
                        direct or self.ids,
                        params,
                        focus=obj if direct and obj in priority else None,
                    )
                if shared:
                    observed = {k for i in self.ids for k in evidence[str(i)][2]}
                    shared.sort(key=lambda k: k.rsplit(".", 1)[0] not in observed)
                    self.iterate(stage, self.ids, shared)
        run["completed"].append(stage)
        save(self.path, run)
        print(stage, len(run["history"]), "accepted", flush=True)

    def iterate(self, name, ids, keys, fit=None, focus=None):
        run = self.run
        progress = run["progress"].setdefault(name, dict(cycles=0, stale=0))
        while not progress.get("reason"):
            cycle = progress["cycles"]
            reason = stopped(
                self.stop,
                [run["scores"][str(i)] for i in ids],
                cycle,
                progress["stale"],
                run["tokens"],
            )
            if progress["stale"] >= max(8, len(keys) * 2) and not self.stop.get(
                "convergence"
            ):
                reason = reason or "candidate set exhausted"
            if reason or not keys:
                progress["reason"] = reason or "no unlocked parameters"
                break
            if fit is not None and cycle == 0:
                pose = run["scene"]["poses"][ids[0] - 1]
                proposals = [
                    {
                        k: pose[j] + a * (fit[j] - pose[j])
                        for k in keys
                        for j in [axes.index(k.split(".")[-1])]
                    }
                    for a in (1, 0.75, 0.5, 0.25, 0.125)
                ]
            elif focus and self.stage == "materials":
                objects = [run["scores"][str(i)]["objects"][focus] for i in ids]
                values = run["scene"]["objects"].get(focus, {})
                changes = {}
                for key in keys:
                    field = key.split(".")[-1]
                    j = channels.index(field)
                    ratios = [
                        (m["reference_rgb"][j] + 12) / (m["render_rgb"][j] + 12)
                        for m in objects
                        if m["render_rgb"]
                    ]
                    if ratios:
                        value = values.get(field, 1) * median(ratios) ** (
                            1.5 / (1 + cycle)
                        )
                        changes[key] = max(0.55, min(1.8, value))
                proposals = (
                    [changes]
                    if changes
                    else candidates(keys[cycle % len(keys)], run["scene"], cycle)
                )
            elif focus:
                proposals = candidates(keys[cycle % len(keys)], run["scene"], cycle)
            else:
                fields = {
                    "calibration": ["vfov", "yaw", "pitch", "x", "z", "y", "roll"],
                    "architecture": ["height", "x", "z", "depth", "width"],
                    "placement": ["x", "z", "yaw"],
                    "geometry": ["width", "depth", "height"],
                    "materials": ["gain", "repeat"],
                    "lighting": ["exposure", "sun", "sky"],
                }[self.stage]
                preferred = fields[(cycle - int(fit is not None)) % len(fields)]
                choices = [k for k in keys if k.endswith("." + preferred)] or keys
                key = choices[(cycle // len(fields)) % len(choices)]
                proposals = candidates(key, run["scene"], cycle)
            gain = self.trial(proposals, focus)
            progress["cycles"] += 1
            progress["stale"] = (
                progress["stale"] + 1
                if gain == 0
                or gain
                < (self.stop.get("convergence") or {}).get("minimum_improvement", 1e-6)
                else 0
            )
            save(self.path, run)
