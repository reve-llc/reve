"""Render every approach direction and keep product comparisons private."""

import subprocess
import tempfile
from pathlib import Path

import cv2 as cv
import numpy as np
from geometry import PROP, read, save
from realism import digest, fingerprint
from references import ROOT

ANGLES = ("front", "side", "rear", "three-quarter", "detail", "context")


def revision(stage):
    inputs = [
        stage / "tour.html",
        Path("pipeline/walk_capture.mjs"),
        Path("pipeline/inspection_capture.mjs"),
    ]
    inputs.extend(
        sorted(
            p
            for p in stage.iterdir()
            if p.suffix in (".js", ".webp", ".png", ".json", ".gz")
            and p.name not in ("paisley.png", "quality.json", "items.json")
        )
    )
    return digest({p.name: fingerprint(p) for p in inputs})


def inspect_sheet(sheet):
    if sheet is None or sheet.shape != (640, 960, 3):
        raise ValueError("Incomplete six-angle sheet")
    issues = []
    result = {}
    for n, angle in enumerate(ANGLES):
        x, y = n % 3 * 320, n // 3 * 320
        tile = sheet[y : y + 320, x : x + 320]
        grey = cv.cvtColor(tile, cv.COLOR_BGR2GRAY)
        edges = cv.Canny(grey, 20, 60)
        result[angle] = {
            "contrast": round(float(grey.std()), 2),
            "edgePixels": int(np.count_nonzero(edges)),
        }
        if angle != "context":
            delta = cv.absdiff(tile, np.full_like(tile, (145, 141, 137)))
            mask = np.max(delta, axis=2) > 4
            result[angle]["coverage"] = round(float(mask.mean()), 5)
            if not mask.any():
                issues.append("Empty " + angle + " projection")
            if angle == "detail" and not edges.any():
                issues.append("Low detail contrast")
    return result, issues


def compare(sheet, paths, out):
    # Local side-by-side review. Different lens, background and exposure
    # preclude treating pixel similarity as proof of a product match.
    tiles = []
    for path in paths[:6]:
        img = cv.imread(path)
        if img is None:
            raise ValueError("Unreadable reference " + path)
        h, w = img.shape[:2]
        scale = 320 / max(w, h)
        tile = cv.resize(
            img,
            (max(1, round(w * scale)), max(1, round(h * scale))),
            interpolation=cv.INTER_AREA,
        )
        h, w = tile.shape[:2]
        x, y = (320 - w) // 2, (320 - h) // 2
        panel = np.full((320, 320, 3), 245, np.uint8)
        panel[y : y + h, x : x + w] = tile
        tiles.append(panel)
    if tiles:
        while len(tiles) % 3:
            tiles.append(np.full_like(tiles[0], 245))
        product = np.vstack(
            [np.hstack(tiles[j : j + 3]) for j in range(0, len(tiles), 3)]
        )
        if not cv.imwrite(str(out), np.vstack([sheet, product])):
            raise OSError(out)


def review(stage, inventory, root):
    data = read(stage / "villa.json")
    plan = read(stage / "layout.json")
    supports = {key: name for name, keys in plan["attachments"].items() for key in keys}
    site = read(stage / "tour.json")
    packets = root / "objects"
    packets.mkdir(exist_ok=True)
    if set(inventory) != {row["name"] for row in data["audit"]}:
        raise ValueError("Missing reference assessment")
    findings = read(PROP / "reference-findings.json")
    digests = {}
    finishes = {
        (r["group"] + "/" + r["finish"], start): data["finishes"][str(sid)]
        for r in data["draws"]
        for start, _, sid in r.get("ranges", [])
    }
    for row in data["audit"]:
        key = row["name"]
        item = inventory[key]
        sheet_path = root / "views" / (key + ".png")
        sheet = cv.imread(str(sheet_path))
        angles, issues = inspect_sheet(sheet)
        issues.extend(item["issues"])
        comparison = packets / (key + ".jpg")
        compare(sheet, item["archive"], comparison)
        components = []
        for span, start, count in row["spans"]:
            finish = span.split("/")[1]
            material = item["reference"]["surface"].get("profiles", {}).get(finish)
            profile = finishes.get((span, start))
            if material and profile and profile["material"] != material:
                issues.append(
                    f"Check {finish} against photo evidence for {profile['material']} instead of {material}"
                )
            components.append(
                {
                    "finish": finish,
                    "triangles": count // 3,
                    "designMaterial": material,
                    "profile": profile,
                    "evidence": item["evidence"]
                    if len(row["spans"]) == 1
                    else "partial"
                    if item["sources"]
                    else "imagined",
                }
            )
        if (
            key != "pool.water"
            and key in plan["footprints"]
            and not site["objects"][key][8]
            and row["extents"][1] > 0.012
        ):
            issues.append("Check support gap above planned base")
        if row["triangles"] <= 12:
            issues.append("Review edge construction")
        if key in findings:
            issues.append(findings[key])
        digests[key] = fingerprint(sheet_path)
        packet = {
            **item,
            "issues": issues,
            "key": key,
            "token": root.name,
            "angles": angles,
            "support": supports.get(key),
            "parts": components,
            "recipe": row["recipe"],
            "sheet": str(sheet_path),
            "comparison": str(comparison) if item["archive"] else None,
            "sha256": digests[key],
        }
        save(packets / (key + ".json"), packet)
    save(root / "checksums.json", digests)
    save(
        ROOT / "latest.json",
        {"token": root.name, "path": str(root), "count": len(inventory)},
    )
    print("Object inspections", len(digests), root, flush=True)


def capture_sheets(stage, root, keys, variant):
    combined = variant == "assembly"
    folder = root / ("assemblies" if combined else "views")
    folder.mkdir(parents=True, exist_ok=True)
    stamp = root / ("assemblies.json" if combined else "checksums.json")
    pins = read(stamp) if stamp.exists() else {}
    missing = [
        key
        for key in keys
        if not (folder / (key + ".png")).is_file()
        or fingerprint(folder / (key + ".png")) != pins.get(key)
    ]
    if missing:
        subprocess.run(
            ["node", "pipeline/walk_capture.mjs", stage, folder, variant, *missing],
            check=True,
        )
    if combined:
        save(stamp, {key: fingerprint(folder / (key + ".png")) for key in keys})


def capture(stage, inventory, *, final=False):
    root = ROOT / revision(stage)
    ROOT.mkdir(parents=True, mode=0o700, exist_ok=True)
    if final:
        capture_sheets(
            stage, root, read(stage / "layout.json")["attachments"], "assembly"
        )
    capture_sheets(stage, root, inventory, "inspect")
    review(stage, inventory, root)
    return root


def inspect(source, study, inventory):
    from surface_study import apply, setup

    with tempfile.TemporaryDirectory() as tmp:
        stage = Path(tmp) / "stage"
        _, _, villa, _, ranges, _, _, profiles = setup(
            source, stage, study, Path(tmp) / "raw"
        )
        apply(stage, villa, ranges, profiles)
        return capture(stage, inventory)


def export(dest, root, items):
    # Only re-encode the synthetic sheets. Never copy a queue or any archive.
    output = dest / "angles"
    output.mkdir(exist_ok=True)
    pins = read(root / "checksums.json")
    groups = read(root / "assemblies.json")
    for parent, pin in groups.items():
        path = root / "assemblies" / (parent + ".png")
        if fingerprint(path) != pin:
            raise ValueError("Changed assembly " + parent)
        encode(path, output / ("assembly-" + parent + ".webp"))
    for item in items:
        key = item["key"]
        path = root / "views" / (key + ".png")
        packet = read(root / "objects" / (key + ".json"))
        if fingerprint(path) != pins[key] or pins[key] != packet["sha256"]:
            raise ValueError("Changed inspection " + key)
        encode(path, output / (key + ".webp"))
        parent = packet["support"] or key
        item["inspection"] = {
            "evidence": packet["evidence"],
            "decision": packet["reference"]["status"],
            "parent": packet.get("sourceObject"),
            "assembly": parent if parent in groups else None,
        }


def encode(path, output):
    if not cv.imwrite(str(output), cv.imread(str(path)), [cv.IMWRITE_WEBP_QUALITY, 90]):
        raise OSError(output)
