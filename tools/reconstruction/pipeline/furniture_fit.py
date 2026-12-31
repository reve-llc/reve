"""Try smaller measured furniture heights when a fit hides a surveyed edge."""

from itertools import product

from geometry_first import evaluate
from geometry_quality import physical_errors


def recover(views, previous):
    """Preserve the foot datum and use only height estimates from other cameras."""
    heights = {}
    for v in views.values():
        for m in v["marks"]:
            if m["phase"] == "furniture" and (key := m.get("id")):
                row = v["objects"][key]
                heights.setdefault((key, row[0]), set()).add(row[5])
    for i, v in views.items():
        prior = previous[i]
        reference = evaluate(prior, prior["objects"], prior["pose"])
        before = evaluate(v, v["objects"], v["pose"])
        for m in v["marks"]:
            key = m.get("id")
            if (
                m["phase"] != "furniture"
                or not key
                or key in v["parents"]
                or key in v["parents"].values()
                or not m["outline"]
            ):
                continue
            row = v["objects"][key]
            # Only consider freestanding pieces. Never move a fixed assembly,
            # an attached object or the base of a fitted counter.
            if m.get("fixed") or row[2] > 0.25 or row[0] in ("beam", "panel", "box"):
                continue
            candidates = [h for h in heights[key, row[0]] if h < row[5]]
            if not candidates:
                continue
            losses = {n for n, a in reference.items() if a["iou"] > before[n]["iou"]}
            if not losses:
                break
            rest = v["objects"].copy()
            del rest[key]
            without = evaluate(prior, rest, prior["pose"])
            lost = [n for n in losses if without[n]["iou"] > before[n]["iou"]]
            if not lost:
                continue
            issues = physical_errors(v["objects"])
            best = None
            for height, dx, dz in product(
                sorted(candidates), (0, -0.1, 0.1), (0, -0.05, 0.05)
            ):
                moved = row.copy()
                moved[1] += dx
                moved[3] += dz
                moved[5] = height
                trial = v["objects"] | {key: moved}
                scores = evaluate(v, trial, v["pose"])
                if scores[m["number"]]["iou"] <= before[m["number"]]["iou"]:
                    continue
                if any(scores[n]["iou"] < b["iou"] for n, b in before.items()):
                    continue
                gain = sum(scores[n]["iou"] - before[n]["iou"] for n in lost)
                if gain <= 0 or (best and gain <= best[0]):
                    continue
                if any(
                    set(flags) - set(issues.get(k, []))
                    for k, flags in physical_errors(trial).items()
                ):
                    continue
                best = gain, trial, scores
            if best:
                gain, v["objects"], before = best
                m["history"][-1]["peerHeight"] = v["objects"][key][5]
                print(
                    f"Recovered earlier edges in photo {i} by refitting {key}",
                    flush=True,
                )
