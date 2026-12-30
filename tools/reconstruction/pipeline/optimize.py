"""Coordinator. Every trial is a copy. Only the committed state reaches disk."""

import copy
import math

from geometry import PROP, read, save
from metrics import calibrate, evidence, quality
from scene import axes, baseline, digest, order, transform
from specialists import dispatch, jobs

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
    if any(contains(k, key) or contains(key, k) for k in scope.get("locked", [])):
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
            {"entrance": [9], "laundry": [5], "guest-bath": [6, 11]}.get(
                room, [1, 2, 3, 4, 7, 8, 10, 12, 13, 14]
            )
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
                yield name + "." + f
    if stage == "materials":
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
        scale = field in transform[3:6]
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
                > [0.45, 0.18, 0.5, 0.24, 0.18, 0.22, 0.06][axes.index(field)]
            ):
                return False
        elif name == "lighting" or name.startswith("materials."):
            if not 0.45 <= value <= 1.7:
                return False
        elif field in transform[3:6]:
            if not 0.85 <= value <= 1.15:
                return False
        elif abs(value) > 0.19:
            return False
    return True


def accept(old, new, protected):
    gains = [quality(new[i]) - quality(old[i]) for i in new]
    if protected:
        for i, gain in zip(new, gains):
            if gain < -0.001 or set(new[i]["missing"]) - set(old[i]["missing"]):
                return 0
            if any(
                o["iou"] - new[i]["objects"][k]["iou"] > 0.035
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

    def trial(self, proposals):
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
            new = {str(i): self.e.evaluate(trial, i) for i in affected}
            delta = accept(
                run["scores"],
                new,
                self.config["scope"].get("protect_other_views", True),
            )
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
                # Rank by observed area and error, then search one coordinate at a time.
                priority = {}
                for i in self.ids:
                    for k, m in run["scores"][str(i)]["objects"].items():
                        area = (
                            self.report[str(i)]["visible"].get(k, {}).get("pixels", 0)
                        )
                        priority[k] = max(
                            priority.get(k, 0), (1 - m["iou"]) * math.sqrt(area + 100)
                        )
                explicit = self.config["targets"].get("parameters", [])
                keys.sort(
                    key=lambda k: (
                        k not in explicit,
                        -priority.get(k.rsplit(".", 1)[0], 0),
                    )
                )
                # Resolve each explicitly selected component separately. Balanced searches
                # the highest-impact coordinate across the property at each stage.
                target = self.config["targets"]
                chosen = set(target.get("objects", []) + target.get("components", []))
                chosen.update(k.rsplit(".", 1)[0] for k in explicit)
                if chosen and self.config["scope"]["mode"] != "global":
                    groups = {k.rsplit(".", 1)[0] for k in keys}
                    for obj in sorted(groups):
                        self.iterate(
                            stage + "/" + obj,
                            self.ids,
                            [k for k in keys if k.rsplit(".", 1)[0] == obj],
                        )
                else:
                    self.iterate(stage, self.ids, keys)
        run["completed"].append(stage)
        save(self.path, run)
        print(stage, len(run["history"]), "accepted", flush=True)

    def iterate(self, name, ids, keys, fit=None):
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
                proposals = [{k: fit[axes.index(k.split(".")[-1])] for k in keys}]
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
            gain = self.trial(proposals)
            progress["cycles"] += 1
            progress["stale"] = (
                progress["stale"] + 1
                if gain == 0
                or gain
                < (self.stop.get("convergence") or {}).get("minimum_improvement", 1e-6)
                else 0
            )
            save(self.path, run)
