"""Proportionate measurement checks and bounded landing reconciliation."""

import tempfile
import unittest
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

import numpy as np
import yaml
from geometry import PROP
from geometry_stages import assess
from object_agent import activate, observations
from perspective import initial
from shell_compromise import evaluate, resize_slab, settle_disputes
from shell_quality import shared_member_conflicts, significant_gaps
from survey_camera import sightline_ranges
from survey_tolerance import compare_intervals, end_measurement


class PracticalTolerance(unittest.TestCase):
    def test_local_pass_does_not_release_the_disputed_scene(self):
        views = {i: activate(observations(i), {}, "shell") for i in (4, 7)}
        bench = next(
            row
            for row in yaml.safe_load(
                (PROP / "architecture/shell-sightlines.yaml").read_text()
            )
            if row["label"] == "Bench wall turn above the entrance"
        )
        rows = sightline_ranges(views, [bench])
        for i, basis, miss in [(4, "outside", 14.47), (7, "pixel", 0.68)]:
            row = rows[i][0]
            self.assertTrue(row["conflict"])
            local = row["end"]["measurement"]
            self.assertEqual(local["basis"], basis)
            self.assertAlmostEqual(local["missPx"], miss, delta=0.01)
            self.assertAlmostEqual(local["allowance"], 0.023)
            jobs = {"agent": {"flags": [], "owner": row["end"]["owner"]}}
            passed = {"decision": "pass", "reviewer": "local", "evidence": "test"}
            packet = {
                "jobs": {"agent": passed},
                "token": "test",
                "scene": passed
                | {
                    "reviewer": "scene",
                    "missing": "a",
                    "invented": "b",
                    "relationships": "c",
                },
            }
            self.assertEqual(
                assess(
                    views[i],
                    jobs,
                    "test",
                    packet,
                    {"pixels": 0, "wallGaps": []},
                    sightlines=rows[i],
                ),
                1,
            )
            self.assertEqual("surveyIssues" in jobs["agent"], i == 4)
            self.assertNotIn("shell", views[i]["accepted"])

    def test_rounding_compares_every_end_in_every_camera(self):
        pose = initial([0, 1, 0, 0, 1, -1, 90])
        views = {
            i: {
                "pose": pose,
                "objects": {"wall": ["panel", -0.1, 0, -4, 0.2, 3, 0.1, 0, 0]},
            }
            for i in (8, 10)
        }
        check = {
            "label": "Wall end",
            "plane": ["z", -4],
            "coordinate": "x",
            "photos": {8: [[635, 400], [639, 400]], 10: [[646, 420], [641, 420]]},
            "positive_end": {8: "wall", 10: "wall"},
        }

        def result():
            return sightline_ranges(views, [check])[8][0]

        self.assertFalse(result()["conflict"])
        self.assertTrue(result()["error"]["withinPixel"])
        # Both local measurements still pass and the ends differ by less
        # than 1%, but the second end is over a pixel out in the first view.
        views[10]["objects"]["wall"][1] += 0.001
        self.assertTrue(result()["conflict"])
        views[10]["objects"]["wall"][1] -= 0.001
        check["photos"][8][1][0] -= 1
        self.assertTrue(result()["conflict"])
        del views[8]["objects"]["wall"]
        self.assertTrue(result()["conflict"])

    def test_one_percent_and_pixel_budgets_are_alternatives(self):
        self.assertEqual(end_measurement([0, 1], 1.1, 10, 8)["basis"], "span")
        self.assertEqual(end_measurement([0, 1], 1.101, 10, 1.1)["basis"], "outside")
        self.assertEqual(end_measurement([1, 0], 0.5, 10, 0.1)["basis"], "outside")
        ranges = {4: [1, 2], 7: [1, 2]}
        ends = {i: {"value": v, "missing": False} for i, v in ((4, 1), (7, 1.2))}
        self.assertTrue(
            compare_intervals(ranges, ends, [10, 10], worst_pixel_miss=0.5)[0]
        )

    def test_ten_centimetres_on_ten_metres_not_on_a_step(self):
        ranges = {4: [2.0, 2.1], 7: [2.2, 2.3]}
        ends = {i: {"value": v, "missing": False} for i, v in ((4, 2.1), (7, 2.2))}
        conflict, error = compare_intervals(ranges, ends, [10, 10])
        self.assertFalse(conflict)
        self.assertAlmostEqual(error["fraction"], 0.01)
        self.assertTrue(compare_intervals(ranges, ends, [10, 1])[0])
        ends[4]["missing"] = True
        self.assertTrue(compare_intervals(ranges, ends, [10, 10])[0])

    def test_length_budget_cannot_be_spent_on_beam_depth_or_bad_cuts(self):
        views = {
            i: {
                "shared_members": {"beam": "roof/tie"},
                "objects": {"beam": ["beam", 1, 2, 1, 10, 0.2, 0.1, 0, 0]},
            }
            for i in (4, 7)
        }
        b = views[4]["objects"]["beam"]
        b[4] -= 0.1
        self.assertFalse(shared_member_conflicts(views)[4])
        b[5] -= 0.01
        self.assertTrue(shared_member_conflicts(views)[4])
        b[5] = 0.2
        b.extend([1, 0, 0, -4])
        self.assertTrue(shared_member_conflicts(views)[4])

    def test_single_pixel_is_advisory_and_a_crack_is_not(self):
        mask = np.zeros((10, 10), bool)
        mask[4, 4] = True
        self.assertFalse(significant_gaps(mask).any())
        self.assertTrue(mask[4, 4])
        mask[4, 5] = True
        np.testing.assert_array_equal(significant_gaps(mask), mask)

    def test_both_extremes_and_balanced_landing_are_checked_once(self):
        views = {i: activate(observations(i), {}, "shell") for i in (4, 7, 10)}
        old = deepcopy(views)
        m = next(
            m
            for m in yaml.safe_load(
                (PROP / "architecture/shell-sightlines.yaml").read_text()
            )
            if "floor_profile" in m
        )
        ranges = sightline_ranges(views, [m])
        reports = {
            i: {"accepted": False, "checkpoint": "test", "candidate": [{}]}
            for i in views
        }
        cache = Path(self.enterContext(tempfile.TemporaryDirectory()))
        (cache / "calibration").mkdir()
        with patch("shell_compromise.evaluate", wraps=evaluate) as run:
            for _ in range(2):
                settle_disputes(views, ranges, [m], reports, cache)
            self.assertEqual(run.call_count, 3)
        choice = reports[7]["compromise"]
        self.assertEqual(choice, reports[10]["compromise"])
        self.assertEqual(views, old)
        for row in choice["geometry"].values():
            self.assertAlmostEqual(row[1] - row[4] / 2, choice["target"])
            self.assertAlmostEqual(row[1] + row[4] / 2, 12.95)
        self.assertLess(
            choice["worst"], min(t["worst"] for t in choice["attempts"][:2])
        )
        with self.assertRaisesRegex(ValueError, "collapse"):
            resize_slab(views[7], "entry.landing", 0, -1, 13)
        views[7]["objects"]["main.floor"][2] -= 0.01
        self.assertIsNone(evaluate(views, m, {7: "entry.landing"}, choice["target"]))
