"""Proportionate measurement checks and bounded landing reconciliation."""

import tempfile
import unittest
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

import numpy as np
import yaml
from geometry import PROP
from object_agent import activate, observations
from shell_compromise import evaluate, resize_slab, settle_disputes
from shell_quality import shared_member_conflicts, significant_gaps
from survey_camera import sightline_ranges
from survey_tolerance import compare_intervals


class PracticalTolerance(unittest.TestCase):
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
