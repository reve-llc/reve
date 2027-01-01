"""Regression tests for cases exposed by the dining and reverse views."""

import tempfile
import unittest
from pathlib import Path

from geometry import save
from geometry_quality import failures, physical_errors, regressions
from object_agent import masks_for, observations
from perspective import initial
from solid import Camera
from visual_review import review


class Review(unittest.TestCase):
    def test_deterioration_is_not_averaged_away(self):
        before = {i: {"iou": 0.5, "missing": False} for i in range(20)}
        after = {i: {"iou": 0.8, "missing": False} for i in before}
        after[4]["iou"] = 0
        after[7]["iou"] = 0.25
        self.assertEqual(
            regressions(before, after), ["4 lost overlap", "7 lost 0.250 IoU"]
        )
        with self.assertRaises(ValueError):
            regressions(before, {})
        self.assertTrue(failures(after[4]))

    def test_component_and_assembly_masks(self):
        pose = initial([1.2, 1.5, 3, 0, 0.5, 0, 60])
        objects = {
            "table": ["table", 0, 0, 0, 2, 0.8, 1, 0, 0],
            "box": ["box", 0, 0.8, 0, 0.25, 0.3, 0.25, 0, 0],
        }
        marks = [
            {"keys": ["table"]},
            {"keys": ["table"], "component": "front-right-leg"},
            {"keys": ["table"], "include": ["box", "unmerged"]},
        ]
        table, leg, assembly = masks_for(
            {"marks": marks}, objects, Camera(pose, (180, 240), (960, 1280))
        )
        self.assertTrue(0 < leg.sum() < table.sum() < assembly.sum())
        self.assertFalse((leg & ~table).any())

    def test_transparent_panel_does_not_erase_fixture(self):
        scene = {
            "glass": ["glass", 0, 0, -2, 2, 2, 0.02, 0, 0],
            "fixture": ["box", 0, 0.75, -3, 0.5, 0.5, 0.1, 0, 0],
        }
        camera = Camera(initial([0, 1, 0, 0, 1, -1, 90]), (180, 240), (960, 1280))
        glass, fixture = masks_for(
            {"marks": [{"keys": [k]} for k in scene]}, scene, camera
        )
        self.assertTrue(glass[90, 120] and fixture[90, 120])

    def test_shower_glass_transmits_the_window_behind_it(self):
        scene = {
            "screen": ["glass", 0, 0, -2, 2, 2, 0.01, 0, 0],
            "tap": ["box", 0, 0.9, -3, 0.2, 0.2, 0.1, 0, 0],
            "pane": ["glass", 0, 0, -4, 2, 2, 0.01, 0, 0],
        }
        camera = Camera(initial([0, 1, 0, 0, 1, -1, 90]), (180, 240), (960, 1280))
        screen, tap, pane = masks_for(
            {"marks": [{"keys": [key]} for key in scene]}, scene, camera
        )
        self.assertTrue(screen[90, 120] and tap[90, 120])
        self.assertFalse(pane[90, 120])
        self.assertTrue(screen[90, 132] and pane[90, 132])

    def test_support_and_knee_clearance(self):
        scene = {
            "kitchen.island": ["box", 0, 0, 1, 2, 0.9, 1, 0, 0],
            "kitchen.stool1": ["meshstool", 0, 0, 0.4, 0.5, 1, 0.5, 0, 0],
            "bedroom.bed": ["bed", 3, 0, 0, 2, 1, 2, 0, 0],
            "bedroom.accent": ["pillow", 3, 1, 0, 0.5, 0.5, 0.2, 0, 0],
        }
        self.assertEqual(
            set(physical_errors(scene)), {"kitchen.stool1", "bedroom.accent"}
        )
        scene["bedroom.accent"][2] = 0.64
        scene["kitchen.stool1"][3] = 0
        self.assertFalse(physical_errors(scene))
        for i in (12, 13):
            self.assertIn("bedroom.accent", observations(i)["objects"])

    def test_approval_requires_current_visual_evidence(self):
        with tempfile.TemporaryDirectory() as path:
            folder = Path(path)
            for stage in ("photo", "independent", "reconciled", "final"):
                (folder / f"{stage}-4.webp").write_bytes(b"first")
            row = {"iou": 0.8, "missing": False, "occluded": False}
            mark = {
                "number": 1,
                "original": True,
                "keys": ["seat"],
                "agent": "photo-04/seat",
                "independent": row,
                "final": row.copy(),
            }
            view = {"photo": 4, "marks": [mark]}
            data = {
                "views": {"4": view},
                "lock": {"physical": {}, "regressions": {}, "seal": "seal"},
            }

            def check():
                review(data, folder, folder)
                return data["quality"]["status"]

            self.assertEqual(check(), "blocked")
            token = view["review"]["token"]
            file = folder / "reviews" / token / "verdicts.json"
            answer = {
                "decision": "pass",
                "reviewer": "test",
                "evidence": "Both front legs meet the floor.",
            }
            record = {"token": token, "scene": answer, "jobs": {}}
            save(file, record)
            self.assertEqual(check(), "blocked")
            record["jobs"][mark["agent"]] = answer
            save(file, record)
            self.assertEqual(check(), "verified")
            mark["final"]["iou"] = 0
            self.assertEqual(check(), "blocked")
            mark["final"]["iou"] = 0.8
            (folder / "final-4.webp").write_bytes(b"new render")
            self.assertEqual(check(), "blocked")
            self.assertEqual(data["quality"]["pending"], 2)
