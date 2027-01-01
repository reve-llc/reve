"""Cross-camera fit, frozen geometry and independent Living check."""

from copy import deepcopy
from unittest import TestCase
from unittest.mock import patch

import yaml
from geometry import PROP
from photo_bundle import CHAIRS, FLOOR, assembly, constraints, fit_pair, stats


def fixture():
    config = yaml.safe_load((PROP / "architecture/photo-bundle.yaml").read_text())
    p = {k: v[0] for k, v in config["parameters"].items()}
    objects = assembly(p)
    objects["office.musicstand"] = [
        "panel",
        7.98,
        0.812,
        -5.19,
        0.57,
        0.226,
        0.037,
        0,
        0,
    ]
    base = {"objects": objects, "width": 1280, "height": 853, "marks": []}
    views = {
        4: deepcopy(base)
        | {
            "width": 1198,
            "height": 960,
            "pose": [6.24, 1.34, 6.437, 0.488, -0.0446, 1.3024, 0],
        },
        8: deepcopy(base)
        | {"pose": [7.922, 1.317, 0.453, 3.106, 0.0259, 1.078, 0.0075, 22.63, 66.71]},
    }
    del views[4]["objects"]["kitchen.island.end"]
    living = {
        "width": 1280,
        "height": 853,
        "pose": [6.622, 1.313, -2.995, 2.758, 0.0296, 1.051, 0.016, 12.83, 30.19],
    }
    return p, views, living


class JointGeometry(TestCase):
    def test_contact_after_resizing(self):
        p, _, _ = fixture()
        p["island"][3] += 0.08
        p["table"][3] -= 0.04
        p["oven"][3] += 0.05
        pieces = assembly(p)
        for k in (*CHAIRS, "kitchen.island", "kitchen.stool1", "kitchen.oven"):
            self.assertEqual(pieces[k][2], FLOOR)
        for lower, upper in (
            ("kitchen.island", "kitchen.top"),
            ("kitchen.island.end", "kitchen.top"),
            ("kitchen.top", "kitchen.hob"),
            ("dining.table", "dining.runner"),
            ("dining.runner", "dining.bowl"),
            ("kitchen.siderack", "kitchen.jar1"),
            ("kitchen.return", "kitchen.espresso"),
        ):
            self.assertAlmostEqual(
                pieces[lower][2] + pieces[lower][5], pieces[upper][2]
            )
        p["stools"][1] = p["island"][1]
        self.assertGreater(max(constraints(p)), 0.3)

    def test_actual_solve_with_disjoint_control_photo(self):
        _, views, living = fixture()
        snapshot = deepcopy(views)
        trial, report = fit_pair(views, living)
        self.assertEqual(snapshot, views)
        self.assertEqual(trial[8]["pose"], views[8]["pose"])
        self.assertNotEqual(trial[4]["pose"], views[4]["pose"])
        self.assertEqual(report["status"], "diagnostic")
        self.assertLess(report["clearanceViolation"], 0.001)
        for k, r in report["shared"].items():
            self.assertEqual(trial[4]["objects"][k], r)
            self.assertEqual(trial[8]["objects"][k], r)
        for h in report["holdout"].values():
            self.assertEqual(h["count"], 15)
            self.assertNotIn(
                "kitchen.island.end", [a["key"] for a in h["observations"]]
            )
        living["pose"][7] += 140
        other, changed = fit_pair(views, living)
        self.assertEqual(trial, other)
        self.assertGreater(
            changed["holdout"]["joint"]["mean"], report["holdout"]["joint"]["mean"] + 80
        )

    def test_protected_object_cannot_be_overwritten(self):
        p, views, living = fixture()
        views[4]["marks"] = [{"phase": "openings", "keys": ["kitchen.tall"]}]
        with (
            patch(
                "photo_bundle.solve", return_value=(views[4]["pose"], assembly(p), 0)
            ),
            self.assertRaisesRegex(ValueError, "structural"),
        ):
            fit_pair(views, living)

    def test_distances_in_original_pixels(self):
        camera = {"pose": [0, 0, 0, 0, 0, 1.57, 0], "width": 200, "height": 100}
        objects = {"box": ["box", 0, -0.5, -3, 1, 1, 1, 0, 0]}
        self.assertEqual(
            stats(camera, objects, {"box": [[[0, 0, 0], [103, 54]]]})["mean"], 5
        )
