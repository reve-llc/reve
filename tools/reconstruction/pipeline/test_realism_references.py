import copy
import json
import unittest
from hashlib import sha256
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

import cv2 as cv
import numpy as np
from closeups import ANGLES, inspect_sheet
from geometry import read, save
from references import identify, inherit, load_library, replace, resolve


class ReferenceDecisions(unittest.TestCase):
    def setUp(self):
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.folder = Path(temp.name)
        self.root = self.folder / "private"
        self.lock = copy.deepcopy(load_library()[0]["guardian"])
        self.lock["keys"] = ["unit1"]
        self.data = cv.imencode(".png", np.full((10, 10, 3), 128, np.uint8))[
            1
        ].tobytes()
        self.lock["images"] = [
            {"view": v, "url": "https://example.org/" + v} for v in ("front", "side")
        ]
        self.item = {
            "kind": "box",
            "dimensions": [1, 0.8, 0.7],
            "color": 125,
            "evidence": "imagined",
            "sources": [],
        }

    def test_completed_search_reused_and_corruption_never_changes_pin(self):
        save(self.folder / "units.json", [self.lock])
        with (
            patch("references.research") as worker,
            patch("references.fetch", return_value=self.data) as fetch,
        ):
            owners, files = resolve(
                {"unit1": self.item}, self.folder, self.root, "worker"
            )
            self.assertEqual(fetch.call_count, 2)
            pin = sha256(self.data).hexdigest()
            path = self.root / "guardian" / pin
            self.assertEqual(path.read_bytes(), self.data)
            fetch.reset_mock()
            resolve(
                {"unit1": self.item, "unit2": self.item},
                self.folder,
                self.root,
                "worker",
            )
            fetch.assert_not_called()
            path.write_bytes(b"damaged")
            fetch.return_value = b"changed"
            _, files = resolve({"unit1": self.item}, self.folder, self.root, "worker")
            self.assertIn("checksum mismatch", files["guardian"][1][0])
            self.assertEqual(path.read_bytes(), b"damaged")
            fetch.return_value = self.data
            resolve({"unit1": self.item}, self.folder, self.root, "worker")
            self.assertEqual(path.read_bytes(), self.data)
            worker.assert_not_called()
            before = read(self.folder / "units.json")
            self.assertEqual(before[0]["images"][0]["sha256"], pin)
            path.unlink()
            fetch.reset_mock()
            owners, files = resolve(
                {"unit1": self.item}, self.folder, self.root, "worker", offline=True
            )
            self.assertEqual(owners["unit1"]["geometry"], self.lock["geometry"])
            self.assertTrue(files["guardian"][1])
            fetch.assert_not_called()

    def test_provisional_retry_then_resume_only_missing_download(self):
        with (
            patch(
                "references.research", side_effect=[TimeoutError(), self.lock]
            ) as worker,
            patch(
                "references.fetch", side_effect=[self.data, OSError(), self.data]
            ) as fetch,
        ):

            def run():
                return resolve({"unit1": self.item}, self.folder, self.root, "worker")

            self.assertEqual(run()[0]["unit1"]["status"], "unavailable")
            self.assertFalse((self.folder / "decisions.json").exists())
            owners, files = run()
            self.assertTrue(files[owners["unit1"]["id"]][1])
            self.assertEqual(run()[1][owners["unit1"]["id"]][1], [])
            self.assertEqual(worker.call_count, 2)
            self.assertEqual(fetch.call_count, 3)

    def test_dimension_ranking_and_negative_lock(self):
        candidates = [
            self.lock | {"visualAgreement": 0.9, "sizeMetres": dims, "product": name}
            for name, dims in [("large", [2, 1.6, 2]), ("close", [1, 0.8, 0.7])]
        ]
        with (
            patch("references.subprocess.run") as run,
            patch("references.fetch", return_value=self.data),
        ):
            run.return_value.stdout = json.dumps({"candidates": candidates})
            owners, _ = resolve({"unit1": self.item}, self.folder, self.root, "worker")
            self.assertEqual(owners["unit1"]["product"], "close")
            run.return_value.stdout = json.dumps(
                {
                    "candidates": [],
                    "searched": ["slim console", "narrow entry table"],
                    "rejected": [
                        {"url": "https://example.org/table", "reason": "wrong depth"}
                    ],
                    "rationale": "shape mismatch",
                    "geometry": {"radius": 0.001},
                    "surface": {"finish": "paint"},
                }
            )
            inventory = {"console": self.item}
            decision = resolve(inventory, self.folder, self.root, "worker")[0][
                "console"
            ]
            self.assertEqual(decision["status"], "procedural")
            self.assertEqual(
                resolve(inventory, self.folder, self.root, "worker")[0]["console"],
                decision,
            )
            self.assertEqual(run.call_count, 2)

    def test_incomplete_negative_search_remains_provisional(self):
        with patch("references.subprocess.run") as run:
            for queries in ["console", ["console"], ["console", " Console "]]:
                run.return_value.stdout = json.dumps(
                    {
                        "candidates": [],
                        "searched": queries,
                        "rejected": [],
                        "rationale": "no match",
                        "geometry": {},
                        "surface": {},
                    }
                )
                owners, _ = resolve(
                    {"console": self.item}, self.folder, self.root, "worker"
                )
                self.assertEqual(owners["console"]["status"], "unavailable")
            self.assertEqual(run.call_count, 3)
            self.assertFalse((self.folder / "decisions.json").exists())

    def test_only_explicit_replacement_preserves_history(self):
        save(self.folder / "units.json", [self.lock])
        replace("guardian", self.lock | {"id": "revised"}, self.folder)
        current = load_library(self.folder)[1]["unit1"]
        self.assertEqual(current["history"], [self.lock])
        self.assertEqual(current["id"], "revised")

    def test_photo_overrides_propagate_without_mutating_the_lock(self):
        evidence = {"photo": 1, "mark": 2}
        inventory = {
            "source": self.item | {"sources": [evidence]},
            "copy": self.item.copy(),
        }
        owners = {k: self.lock for k in inventory}
        original = copy.deepcopy(self.lock)
        changes = {"source": [evidence | {"geometry": {"slots": 5}}]}
        models = inherit(inventory, owners, {"copy": "source"}, changes)
        self.assertEqual(models["copy"]["geometry"]["slots"], 5)
        self.assertTrue(inventory["source"]["issues"])
        self.assertEqual(self.lock, original)
        inventory["copy"]["sources"] = [evidence]
        self.assertEqual(
            inherit(inventory, owners, {"copy": "source"}, changes)["copy"]["geometry"][
                "slots"
            ],
            8,
        )
        self.assertEqual(models["copy"]["id"], "guardian")
        with self.assertRaises(ValueError):
            inherit(inventory, owners, {"copy": "source", "source": "copy"})

    def test_no_outline_or_camera_distance_exemption(self):
        mark = {
            "name": "post",
            "keys": ["a"],
            "number": 1,
            "material": "metal",
            "outline": [],
        }
        site = {
            "objects": {k: ["box", 1, 0, 0, 0.5, 0.8, 0.9, 0, 0, 123] for k in "ab"}
        }
        study = {
            "views": {
                "1": {
                    "marks": [
                        mark,
                        mark | {"keys": ["b"], "outline": [0, 0, 3, 0, 3, 2]},
                    ]
                }
            }
        }
        items = identify(study, site, {"aliases": {}})
        self.assertEqual(items["a"]["evidence"], "imagined")
        self.assertEqual(items["b"]["evidence"], "distant")
        self.assertEqual(len(items), 4)
        self.assertEqual(mark["outline"], [])

    def test_blank_rear_and_detail_are_reported(self):
        sheet = np.full((640, 960, 3), (145, 141, 137), np.uint8)
        sheet[50:120, 50:120] = 0
        angles, issues = inspect_sheet(sheet)
        self.assertEqual(tuple(angles), ANGLES)
        self.assertIn("Empty rear projection", issues)
        self.assertIn("Low detail contrast", issues)
        self.assertNotIn("Empty front projection", issues)
        with self.assertRaises(ValueError):
            inspect_sheet(sheet[:620, :610])

    def test_property_inventory_has_unique_pins(self):
        records, owners = load_library()
        self.assertEqual(len(owners), 568)
        pins = set()
        for row in records.values():
            if row["status"] == "procedural":
                self.assertIn("seed", row)
            for image in row.get("images", []):
                self.assertNotIn(image["sha256"], pins)
                pins.add(image["sha256"])
                self.assertRegex(image["sha256"], "^[a-f0-9]{64}$")
                self.assertRegex(image["retrieved"], r"^\d{4}-\d{2}-\d{2}$")
