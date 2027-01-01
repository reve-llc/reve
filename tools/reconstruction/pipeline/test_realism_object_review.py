import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import object_review as objects
from geometry import read, save
from realism import fingerprint


def answer():
    return {
        "reviewer": "inspector",
        "correction": "",
        **{
            field: {"decision": "pass", "evidence": field + " visible at the front"}
            for field in objects.CHECKS
        },
    }


class FinalInspections(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        self.stage = root / "walk"
        self.folder = root / "sheets" / "scene"
        self.reviews = root / "reviews"
        self.archive = root / "archive"
        self.keys = ["garden", "infill", "hob"]
        for path in (
            self.folder / "views",
            self.folder / "objects",
            self.folder / "assemblies",
            self.stage / "after",
            self.archive / "unit",
        ):
            path.mkdir(parents=True)
        self.owners = {}
        overrides = patch.multiple(
            objects,
            ROOT=root / "sheets",
            REVIEWS=self.reviews,
            ARCHIVE=self.archive,
            load_library=lambda: ({}, self.owners),
            revision=lambda stage: "scene",
        )
        overrides.start()
        self.addCleanup(overrides.stop)
        save(
            self.stage / "quality.json",
            {"inspection": "scene", "geometry": {"status": "verified"}},
        )
        save(self.stage / "items.json", {"items": [{"key": "hob", "inspection": {}}]})
        save(self.stage / "tour.json", {"objects": {"hob": []}})
        save(self.stage / "villa.json", {"audit": [{"name": k} for k in self.keys]})
        save(self.stage / "layout.json", {"attachments": {"garden": ["hob"]}})
        self.photo = self.stage / "1018-08.webp"
        self.photo.write_bytes(b"original")
        self.render = self.stage / "after/8.png"
        self.render.write_bytes(b"registered")
        self.assembly = self.folder / "assemblies/garden.png"
        self.assembly.write_bytes(b"group")
        save(self.folder / "assemblies.json", {"garden": fingerprint(self.assembly)})
        pins = {}
        for key in self.keys:
            sheet = self.folder / "views" / (key + ".png")
            sheet.write_text(key)
            pins[key] = fingerprint(sheet)
            self.owners[key] = {"id": key, "status": "procedural"}
            save(
                self.folder / "objects" / (key + ".json"),
                {
                    "key": key,
                    "token": "scene",
                    "sha256": pins[key],
                    "angles": dict.fromkeys(objects.ANGLES),
                    "reference": self.owners[key],
                    "support": "garden" if key == "hob" else None,
                    "sources": [{"photo": 8}] if key == "hob" else [],
                    "issues": [],
                },
            )
        save(self.folder / "checksums.json", pins)

    def test_partial_evidence_or_unactionable_rejection_never_pass(self):
        for key in objects.CHECKS:
            reply = answer()
            reply[key]["evidence"] = " "
            self.assertEqual(objects.decision(reply), "pending")
        reply = answer()
        reply["contact"]["decision"] = "revise"
        self.assertEqual(objects.decision(reply), "pending")
        reply["correction"] = "Seat grate on feet"
        self.assertEqual(objects.decision(reply), "revise")
        del reply["reviewer"]
        self.assertEqual(objects.decision(reply), "pending")

    def test_one_review_includes_support_and_registered_pair_and_cannot_approve_others(
        self,
    ):
        with patch.object(objects, "review", return_value=answer()) as reviewer:
            self.assertFalse(objects.collect(self.stage, ["hob"], 1))
            self.assertEqual(
                reviewer.call_args.args[1],
                [self.folder / "views/hob.png", self.assembly, self.photo, self.render],
            )
            self.assertFalse(objects.collect(self.stage, ["hob"], 1))
            reviewer.assert_called_once()
            self.assertTrue(objects.collect(self.stage, limit=2))
            self.assertEqual(reviewer.call_count, 3)
            save(
                self.stage / "quality.json",
                {"inspection": "scene", "geometry": {"status": "blocked"}},
            )
            self.assertFalse(objects.collect(self.stage))
            self.assertNotIn("inspector", (self.stage / "items.json").read_text())

    def test_revise_survives_retry_and_carries_forward_after_change(self):
        bad = answer()
        bad["unseen"]["decision"] = "revise"
        bad["correction"] = "Add rear ventilation"
        with patch.object(objects, "review", side_effect=[bad, answer()]) as reviewer:
            objects.collect(self.stage, ["hob"], 1)
            objects.collect(self.stage, ["hob"], 1)
            reviewer.assert_called_once()
            self.assertEqual(
                read(self.reviews / "queue.json")["hob"]["status"], "revise"
            )
            item = read(self.stage / "items.json")["items"][0]
            self.assertEqual(item["inspection"]["corrections"], ["unseen"])
            self.assertNotIn(bad["correction"], str(item))
            self.render.write_bytes(b"updated")
            objects.collect(self.stage, ["hob"], 1)
            self.assertEqual(
                reviewer.call_args.args[0]["previousCorrection"], bad["correction"]
            )
            self.assertEqual(read(self.reviews / "queue.json")["hob"]["status"], "pass")

    def test_changed_sheet_during_review_stays_unapproved(self):
        def swap(*args):
            self.assembly.write_bytes(b"changed")
            return answer()

        with (
            patch.object(objects, "review", side_effect=swap),
            self.assertRaises(objects.StaleAssignment),
        ):
            objects.collect(self.stage, ["hob"], 1)
        self.assertFalse(list((self.reviews / "hob").glob("*.json")))
        with self.assertRaises(objects.StaleAssignment):
            objects.assignments(self.stage)

    def test_missing_original_blocks_only_affected_item(self):
        path = self.folder / "objects/hob.json"
        ref = {
            "id": "unit",
            "status": "approximate",
            "images": [{"view": "front", "sha256": "missing"}],
        }
        self.owners["hob"] = ref
        save(path, read(path) | {"reference": ref})
        with patch.object(objects, "review") as reviewer:
            self.assertFalse(objects.collect(self.stage, ["hob"], 1))
            reviewer.assert_not_called()
        self.assertEqual(
            read(self.stage / "quality.json")["objectReviews"],
            {"blocked": 1, "pending": 2},
        )
