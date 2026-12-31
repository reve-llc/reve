"""Render and score object-specific finish trials on the frozen independent models."""

import shutil

import cv2 as cv
import numpy as np
from geometry import OUT, WORK, read, save
from geometry_stages import require_previous
from geometry_studio import prepare, render
from metrics import photo, polygon
from reconcile import verify
from solid import Camera

ROOT = WORK / "geometry-first" / "object-quality"
DEST = OUT / "geometry-objects"


def load_study(folder):
    data = read(folder / "comparison.json")
    verify(data["lock"])
    views = {}
    for i, v in data["views"].items():
        require_previous(v, "merge", int(i))
        if (folder / f"photo-{i}.webp").read_bytes() != (
            OUT / f"photos/1018-{int(i):02}.webp"
        ).read_bytes():
            raise ValueError(f"Source photograph {i} has changed")
        views[i] = {
            k: v[k]
            for k in (
                "photo",
                "room",
                "width",
                "height",
                "objects",
                "pose",
                "exposure",
                "phase",
            )
        }
    return data, {
        "views": views,
        "parts": data["parts"],
        "finishes": data["finishes"],
        "objectStudy": True,
    }


def capture(study, name, maps=None):
    folder = ROOT / name
    prepare(folder, study["finishes"])
    from scene import digest
    from visual_review import fingerprint

    files = {}
    for key, im in (maps or {}).items():
        path = folder / f"object-{key}.webp"
        if not cv.imwrite(
            str(path),
            np.clip(im, 0, 255).astype("uint8"),
            [cv.IMWRITE_WEBP_QUALITY, 101],
        ):
            raise OSError(path)
        files[key] = fingerprint(path)
    render(
        study | {"materialVersion": digest(files)},
        folder,
        preview=True,
        cache=folder / "cache",
    )
    return {i: cv.imread(str(folder / f"independent-{i}.webp")) for i in study["views"]}


def outline(mask):
    contours, _ = cv.findContours(
        mask.astype("uint8"), cv.RETR_EXTERNAL, cv.CHAIN_APPROX_SIMPLE
    )
    return [
        cv.approxPolyDP(c, 1, True).ravel().tolist()
        for c in contours
        if cv.contourArea(c) > 2
    ]


def placement(ref, hit, ids, keys):
    """Describe a mismatch in image space without inferring a world-space edit."""
    behind = ids[ref & ~hit]
    visible = behind[behind > 0]
    facts = []
    if hit.any():

        def center(mask):
            x, y, w, h = cv.boundingRect(mask.astype("uint8"))
            return np.array([x + w / 2, y + h / 2])

        dx, dy = np.rint(center(hit) - center(ref)).astype(int)
        if abs(dx) + abs(dy) > 2:
            facts.append(f"Visible bounds offset {dx:+} px right and {dy:+} px down")
    else:
        facts.append("No visible surface")
    if visible.size:
        counts = np.bincount(visible)
        index = counts.argmax()
        fraction = counts[index] / max(1, ref.sum())
        if fraction >= 0.15:
            facts.append(
                f"{keys[index - 1]} occupies {fraction:.0%} of the marked area"
            )
    return facts


def evidence(data):
    """Measure visible, individually outlined surfaces. Keep ambiguity explicit."""
    rows = []
    for i, v in data["views"].items():
        image = photo(int(i))
        h, w = image.shape[:2]
        ids = Camera(v["pose"], (h, w), image.shape, data["parts"]).render(v["objects"])
        number = {k: j for j, k in enumerate(v["objects"], 1)}
        for m in v["marks"]:
            key = m.get("id")
            if not key or m["phase"] == "shell":
                continue
            kind = v["objects"][key][0]
            record = {
                "key": key,
                "name": m["name"],
                "view": i,
                "kind": kind,
                "group": key,
                "phase": m["phase"],
                "status": "held",
            }
            if key == "entry.door" and i == "9":
                record["group"] += "/outside"
            rows.append(record)
            if not m["outline"] or kind == "glass":
                record["reason"] = "No isolated opaque outline"
                continue
            ref = polygon((h, w), m["outline"])
            hit = ids == number[key]
            mask = ref & hit
            overlap = float(mask.sum() / max(1, (ref | hit).sum()))
            record["iou"] = round(overlap, 4)
            region = cv.boundingRect((hit | ref).astype("uint8"))
            record["box"] = region
            record["sourceOutline"] = outline(ref)
            record["visibleOutline"] = outline(hit)
            y, x = np.nonzero(cv.erode(mask.astype("uint8"), np.ones((3, 3), "uint8")))
            if overlap < 0.1 or len(y) < 80:
                record["reason"] = "Insufficient visible overlap for a reliable finish"
                record["placement"] = placement(ref, hit, ids, list(v["objects"]))
                continue
            train = (x // 8 + y // 8) % 2 == 0
            if min(train.sum(), (~train).sum()) < 25:
                record["reason"] = "Too little separate evidence to check the fit"
                continue
            record["status"] = "tested"
            record["pixels"] = len(y)
            record["_surface"] = np.nonzero(hit)
            record["_coords"] = y, x
            record["_train"] = train
    return rows


def sample(images, rows):
    # The same indices, camera, geometry and exposure are used in every trial.
    for i, image in images.items():
        gray = cv.cvtColor(image, cv.COLOR_BGR2GRAY)
        dx = cv.Sobel(gray, cv.CV_32F, 1, 0, scale=0.125)
        dy = cv.Sobel(gray, cv.CV_32F, 0, 1, scale=0.125)
        for r in rows:
            if r["view"] == i and "_coords" in r:
                idx = r["_coords"]
                yield r, np.column_stack([image[idx], dx[idx], dy[idx]]).astype("f")


def score(images, rows, stage):
    for r, values in sample(images, rows):
        train = r["_train"]
        if stage == "original":
            r["_target"] = values
            r["_reference"] = images[r["view"]][r["_surface"]].astype("f")
            continue
        delta = r["_target"] - values
        r["_correction"] = np.median(delta[train, :3], axis=0)[::-1]
        error = np.abs(delta[~train])
        color = float(error[:, :3].mean())
        edges = float(error[:, 3:].mean())
        contrast = float(
            abs(
                values[~train, :3].mean(axis=1).std()
                - r["_target"][~train, :3].mean(axis=1).std()
            )
        )
        surface = images[r["view"]][r["_surface"]]
        ref = r["_reference"]
        whole = float(
            np.abs(surface - ref).mean()
            + 0.5 * abs(surface.mean(axis=1).std() - ref.mean(axis=1).std())
        )
        r[stage] = {
            "surface": round(whole, 3),
            "color": round(color, 3),
            "edge": round(edges, 3),
            "contrast": round(contrast, 3),
            "error": round(color + edges + 0.5 * contrast, 3),
        }


def rgb(rgb):
    return np.array([(rgb >> n) & 255 for n in (16, 8, 0)], float)


def tint(color, delta):
    value = np.clip(rgb(color) + np.clip(delta, -95, 95), 8, 255).round().astype(int)
    return int(value @ [65536, 256, 1])


def groups(rows):
    result = {}
    for r in rows:
        if "_coords" in r:
            result.setdefault(r["group"], []).append(r)
    return result


def fit(study, rows, maps, previous=None):
    from material_recipes import recipe

    patches = {}
    for group, batch in groups(rows).items():
        k = batch[0]["key"]
        base = study["finishes"][k][0]
        detail = recipe(
            k, batch[0]["kind"], maps, outside=group == "entry.door/outside"
        )
        if group == "entry.door/outside":
            base = 0x32333C
        if detail and k.startswith("dining.print"):
            base = 0xFFFFFF
        if previous:
            base = previous[group]["color"]
        change = np.median([r["_correction"] for r in batch], axis=0)
        if not previous and (
            group == "entry.door/outside" or k.startswith("dining.print")
        ):
            change = np.zeros(3)
        color = tint(base, change)
        if k == "kitchen.top":
            # The narrow worktop outline includes a dark hob and stool backs.
            # Anchor its pigment to the same light wood as the end boards.
            color = tint(0xD9BCA5, np.clip(rgb(color) - rgb(0xD9BCA5), -20, 20))
        patches[group] = {"color": color, "detail": detail}
    return patches


def trial(study, rows, patches, name, maps):
    views = {i: v | {"styles": {}} for i, v in study["views"].items()}
    for r in rows:
        if "_coords" in r and r["group"] in patches:
            views[r["view"]]["styles"][r["key"]] = patches[r["group"]]
    return capture(study | {"views": views}, name, maps)


def improves(row, stage):
    # Keep fine surface detail only if the fit improves on withheld pixels
    # and on the whole visible surface, including missed outline regions.
    return (
        row["before"]["error"] - row[stage]["error"] > 0.25
        and row[stage]["surface"] <= row["before"]["surface"]
    )


def choose(rows, proposals):
    selected = {}
    for group, batch in groups(rows).items():
        qualified = [
            name for name in proposals if all(improves(r, name) for r in batch)
        ]
        if qualified:

            def gain(name, batch=batch):
                # Each view has a veto above. Among the remaining choices,
                # favor the finish that recovers the most visible detail.
                return np.average(
                    [r["before"]["error"] - r[name]["error"] for r in batch],
                    weights=[r["pixels"] for r in batch],
                )

            winner = max(qualified, key=gain)
            selected[group] = proposals[winner][group]
        else:
            winner = "before"
        for r in batch:
            r["winner"] = winner
    return selected


def frame_error(source, images):
    return {i: float(np.mean(cv.absdiff(im, images[i]))) for i, im in source.items()}


def conflicts(rows, selected, before, after):
    bad = {
        r["group"]
        for r in rows
        if r.get("winner", "before") != "before"
        and r["group"] in selected
        and not improves(r, "after")
    }
    # Changing a reflective surface can affect another object. If the assembled
    # room regressed, undo its finishes across all corresponding photographs.
    lost = {i for i in before if after[i] > before[i]}
    lost.update(
        r["view"]
        for r in rows
        if "after" in r
        and r["after"]["error"] > r["before"]["error"] + 0.25
        and r["group"] not in selected
    )
    return bad | {
        r["group"] for r in rows if r["view"] in lost and r["group"] in selected
    }


def generate(folder):
    from material_recipes import textures

    data, study = load_study(folder)
    rows = evidence(data)
    sources = {i: photo(int(i)) for i in study["views"]}
    maps = textures(data["views"]["8"], sources["8"])
    score(sources, rows, "original")
    before = capture(study, "before")
    score(before, rows, "before")
    initial = frame_error(sources, before)
    first = fit(study, rows, maps)
    plain = {k: v | {"detail": None} for k, v in first.items()}
    score(trial(study, rows, first, "detail", maps), rows, "detail")
    second = fit(study, rows, maps, first)
    score(trial(study, rows, second, "balance", maps), rows, "balance")
    score(trial(study, rows, plain, "color", {}), rows, "color")
    proposals = {"detail": first, "balance": second, "color": plain}
    selected = choose(rows, proposals)
    print("Candidate", len(selected), "of", len(first), flush=True)
    # Three fitting trials, then up to two tests of the complete assembly.
    rejected = set()
    for attempt in ("combined", "checked"):
        after = trial(study, rows, selected, attempt, maps)
        score(after, rows, "after")
        final = frame_error(sources, after)
        bad = conflicts(rows, selected, initial, final)
        if not bad:
            break
        rejected.update(bad)
        for k in bad:
            del selected[k]
    else:
        # The last tested combination failed. Never publish untested edits.
        rejected.update(selected)
        selected.clear()
        score(before, rows, "after")
        after, final = before, initial
    for r in rows:
        if r["status"] == "held":
            continue
        key = r["group"]
        if key in selected:
            r["status"] = "improved"
            r["treatment"] = (selected[key]["detail"] or {}).get(
                "label", "Color balance"
            )
        else:
            r["winner"] = "before"
            r["status"] = "retained"
            r["reason"] = (
                "Assembly check failed"
                if key in rejected
                else "No trial improved every measured view"
            )
    public = [{k: v for k, v in r.items() if not k.startswith("_")} for r in rows]
    save(ROOT / "results.json", public)
    save(ROOT / "materials.json", selected)
    save(
        ROOT / "geometry-requests.json",
        [
            {k: r[k] for k in ("key", "view", "phase", "reason", "placement", "iou")}
            for r in public
            if r.get("placement") and r["iou"] < 0.1
        ],
    )
    export(study, public, initial, final, selected, attempt if selected else "before")
    print(f"Improved {len(selected)} surface groups · see {DEST}/index.html")


def export(study, rows, before, after, styles, attempt):
    from geometry_studio import STUDIO

    DEST.mkdir(parents=True, exist_ok=True)
    for i in study["views"]:
        shutil.copy(OUT / f"photos/1018-{int(i):02}.webp", DEST / f"photo-{i}.webp")
        for name, src in (("before", "before"), ("after", attempt)):
            shutil.copy(ROOT / src / f"independent-{i}.webp", DEST / f"{name}-{i}.webp")
    for f in ("hanken-grotesk-latin.woff2", "marcellus-400-latin.woff2"):
        shutil.copy(ROOT / "before" / f, DEST / f)
    save(
        DEST / "study.json",
        {
            "rooms": {i: v["room"] for i, v in study["views"].items()},
            "before": before,
            "after": after,
            "rows": rows,
            "styles": styles,
        },
    )
    shutil.copy(STUDIO / "objects.html", DEST / "index.html")


if __name__ == "__main__":
    generate(OUT / "geometry-draft")
