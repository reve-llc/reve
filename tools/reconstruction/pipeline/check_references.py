"""Check the actual walk bundle and recompile the designs without the archive."""

import subprocess
import tempfile
from pathlib import Path
from unittest.mock import patch

import cv2 as cv
from closeups import ANGLES
from daylight import unpack
from geometry import read, save
from object_quality import load_study
from object_review import collect
from realism import assemble, fingerprint
from references import ARCHIVE, ROOT, identify, load_library, prepare, resolve
from surface_study import DEST, SOURCE, parts


def check(study, dest=DEST):
    collect(dest)
    records, owners = load_library()
    snapshot = read(dest / "quality.json")
    folder = ROOT / snapshot["inspection"]
    pins = read(folder / "checksums.json")
    if set(pins) != set(owners):
        raise ValueError("Incomplete design or inspection inventory")
    for key, checksum in pins.items():
        packet = read(folder / "objects" / (key + ".json"))
        if (
            packet["reference"] != owners[key]
            or tuple(packet["angles"]) != ANGLES
            or packet["sha256"] != checksum
            or fingerprint(folder / "views" / (key + ".png")) != checksum
        ):
            raise ValueError("Stale close-up " + key)
        if any(x["contrast"] == 0 for x in packet["angles"].values()):
            raise ValueError("Empty view for " + key)

    originals = set()
    for record in records.values():
        for image in record.get("images", []):
            pin = image["sha256"]
            originals.add(pin)
            path = ARCHIVE / record["id"] / pin
            if not path.is_file() or fingerprint(path) != pin:
                raise ValueError(
                    "Missing or damaged private reference for " + record["id"]
                )
    for path in dest.rglob("*"):
        if path.is_symlink() or path.is_file() and fingerprint(path) in originals:
            raise ValueError("Private asset " + str(path))
        if path.suffix in (".json", ".js", ".html"):
            data = path.read_bytes()
            if b"reve-reconstruction/references" in data or any(
                pin.encode() in data for pin in originals
            ):
                raise ValueError("Private metadata " + str(path))
    for item in read(dest / "items.json")["items"]:
        key = item["key"]
        sheet = cv.imread(str(dest / "angles" / (key + ".webp")))
        if sheet is None or sheet.shape != (640, 960, 3):
            raise ValueError("Missing inspection " + key)

    with (
        tempfile.TemporaryDirectory() as tmp,
        patch("references.research") as search,
        patch("references.fetch") as download,
    ):
        root = Path(tmp)
        site, plan, _ = assemble(root, study)
        # A normal lookup must skip research. Build again without a single
        # cached product image, and compare every vertex, UV and triangle.
        resolve(identify(study, site, plan), command="codex")
        search.assert_not_called()
        prepare(study, site, plan, offline=True, root=root / "empty")
        download.assert_not_called()
        save(root / "tour.json", site)
        subprocess.run(
            ["node", "pipeline/walk_mesh.mjs", root / "tour.json", root / "mesh"],
            check=True,
        )

        meta, batches = unpack(root / "mesh")
        villa = read(SOURCE / "villa.json")
        if meta != {k: villa[k] for k in ("draws", "audit")}:
            raise ValueError("Offline mesh changed")
        parts(villa, batches, dest)
    print(len(pins), "assemblies, offline geometry and export privacy checked")


if __name__ == "__main__":
    check(load_study(Path("dist/geometry-draft"))[0])
