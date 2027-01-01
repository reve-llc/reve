"""The path-tracing experiment respects previous decisions even on a rejected fit."""

from copy import deepcopy
from unittest import TestCase
from unittest.mock import patch

import numpy as np
from photo_fit import candidates, fit_assemblies, targets
from photo_match import compare, regions


def fixture():
    view = {
        "photo": 8,
        "pose": [0, 0, 0, 0, 0, np.pi / 2, 0],
        "width": 200,
        "height": 100,
        "objects": {
            "table": ["table", 0, 0, -2, 1, 1, 1, 0, 0],
            "cup": ["cylinder", 0.1, 1, -2, 0.05, 0.1, 0.05, 0, 0],
            "wall": ["panel", 0, 0, -2.56, 2, 3, 0.12, 180, 0],
        },
        "parents": {"cup": "table"},
        "marks": [
            {"number": j, "id": k, "name": k, "phase": phase, "outline": box}
            for j, (k, phase, box) in enumerate(
                [
                    ("table", "furniture", [180, 80, 200, 90]),
                    ("cup", "details", [182, 75, 185, 80]),
                    ("wall", "shell", [120, 40, 300, 100]),
                ]
            )
        ],
    }
    group = {
        "root": "table",
        "axes": ["x"],
        "anchors": {"table": [[[0, -0.5, 0], [110, 50]]]},
    }
    return view, group


def metrics(iou, wall=0.8):
    return {i: {"iou": v, "missing": v == 0} for i, v in enumerate((iou, 0.55, wall))}


class PhotoFit(TestCase):
    def test_local_landmarks_and_support(self):
        source, group = fixture()
        snapshot = deepcopy(source)
        trials = list(candidates(source, group))
        objects, before, after = trials[0]
        self.assertEqual(len(trials), 5)
        self.assertLess(after, before)
        self.assertAlmostEqual(objects["cup"][1] - objects["table"][1], 0.1)
        self.assertEqual(source, snapshot)

    def test_dont_count_an_annotated_plant_as_exposed_wall(self):
        view, group = fixture()
        masks = targets(view, {"test": group | {"mounted": "wall"}})
        self.assertFalse((masks[0] & masks[2]).any())
        self.assertFalse((masks[1] & masks[2]).any())
        self.assertTrue(masks[2].any())
        self.assertTrue((targets(view, {})[2] & masks[0]).any())

    def test_reject_detached_shelf(self):
        view, group = fixture()
        view["objects"]["wall"][3] -= 0.07
        with self.assertRaisesRegex(ValueError, "support"):
            next(candidates(view, group | {"mounted": "wall", "axes": ["x", "y"]}))

    def run_fixture(self, view, group, results):
        with (
            patch("photo_fit.yaml.safe_load", return_value={8: {"assembly": group}}),
            patch("photo_fit.evaluate", side_effect=results),
            patch("photo_fit.physical_errors", return_value={}),
        ):
            return fit_assemblies(view)

    def test_five_unsafe_trials_keep_previous_state(self):
        view, group = fixture()
        output, log = self.run_fixture(
            view, group, [metrics(0.5)] + [metrics(0.7, 0.76)] * 5
        )
        self.assertEqual(output, view)
        self.assertEqual(len(log[0]["attempts"]), 5)
        self.assertNotIn("accepted", log[0])
        self.assertEqual(log[0]["attempts"][0]["lost"], [2])

    def test_first_safe_step_keeps_prior_camera_and_wall(self):
        view, group = fixture()
        initial = deepcopy(view)
        output, log = self.run_fixture(
            view, group, [metrics(0.5), metrics(0.7, 0), metrics(0.62)]
        )
        self.assertEqual(len(log[0]["attempts"]), 2)
        self.assertNotEqual(output, view)
        self.assertEqual(output["pose"], view["pose"])
        self.assertEqual(output["objects"]["wall"], view["objects"]["wall"])
        self.assertEqual(initial, view)

    def test_protected_child_cannot_follow_parent(self):
        view, group = fixture()
        view["marks"][1]["phase"] = "openings"
        with self.assertRaisesRegex(ValueError, "structural"):
            self.run_fixture(view, group, [metrics(0.5)])

    def test_single_pixel_difference_is_reported_even_when_mean_rounds_to_zero(self):
        target = np.zeros((300, 400, 3), np.uint8)
        test = target.copy()
        test[82, 190, 1] = 1
        self.assertTrue(compare(target, target)["exact"])
        self.assertFalse(compare(target, test)["exact"])
        view, _ = fixture()
        result = regions(view["marks"], target, target, test)
        self.assertGreater(result[0]["after"], result[0]["before"])
        self.assertEqual(result[1]["after"], 0)
        with self.assertRaises(ValueError):
            compare(target, test[:-1])

    def test_interior_contrast_is_independent_of_brightness(self):
        marks = [
            {
                "number": 1,
                "name": "surface",
                "phase": "details",
                "outline": [0, 0, 1280, 960],
            }
        ]
        grid = np.indices((64, 64)).sum(axis=0) % 2
        textured = np.repeat((grid * 40 + 80).astype(np.uint8)[:, :, None], 3, axis=2)
        flat = np.full_like(textured, 100)
        m = regions(marks, textured, textured + 20, flat)[0]["interior"]
        self.assertAlmostEqual(m["photo"]["brightness"], m["after"]["brightness"])
        self.assertGreater(m["photo"]["contrast"], 15)
        self.assertAlmostEqual(
            m["photo"]["contrast"], m["before"]["contrast"], places=3
        )
        self.assertAlmostEqual(m["after"]["contrast"], 0, places=4)


class PairedViews(TestCase):
    def test_projected_dispute_requires_both_views_to_be_within_a_pixel(self):
        from photo_match import agreement

        a, _ = fixture()
        b = deepcopy(a)
        b["photo"] = 4
        b["objects"]["table"][1] += 0.018
        rows = agreement(a, b)
        self.assertEqual({r["key"] for r in rows}, {"cup", "table"})
        self.assertFalse(rows[0]["disputed"])
        b["pose"][5] = 0.45
        result = agreement(a, b)[0]
        self.assertTrue(result["disputed"])
        self.assertAlmostEqual(result["offset"], 0.018)
        self.assertGreater(result["pixels"]["4"], 1)
        self.assertLess(result["pixels"]["8"], 1)
        self.assertEqual(agreement(b, a)[0]["pixels"], result["pixels"])

    def test_behind_camera_is_not_a_projection_agreement(self):
        from photo_match import agreement

        a, _ = fixture()
        b = deepcopy(a)
        b["photo"] = 4
        b["objects"]["table"][3] = 1
        r = agreement(a, b)[0]
        self.assertTrue(r["disputed"])
        self.assertIsNone(r["pixels"]["4"])

    def test_same_centre_does_not_hide_different_dimensions(self):
        from photo_match import agreement

        a, _ = fixture()
        b = deepcopy(a)
        b["photo"] = 4
        b["objects"]["table"][4] *= 0.5
        r = agreement(a, b)[0]
        self.assertTrue(r["disputed"])
        self.assertEqual(r["offset"], 0)
        self.assertAlmostEqual(r["maxDistance"], 0.25)

    def test_beam_attachment_sets_both_depth_and_height(self):
        view, group = fixture()
        view["objects"]["beam"] = ["beam", 0, 2, -2.1, 2, 0.2, 0.1, 0, 20]
        out = next(candidates(view, group | {"beam": "beam"}))[0]
        row = out["table"]
        self.assertEqual(row[3], -2.1)
        angle = np.deg2rad(20)
        self.assertAlmostEqual(
            row[2] + row[5], 2.1 + row[1] * np.tan(angle) - 0.1 / np.cos(angle)
        )

    def test_bookshelf_stops_before_side_wall_and_its_contents_follow(self):
        view, group = fixture()
        view["objects"]["wall"] = ["panel", 0.65, 0, -2, 2, 2, 0.1, 90, 0]
        out = next(candidates(view, group | {"clearance": "wall"}))[0]
        self.assertAlmostEqual(out["table"][1], 0.1)
        self.assertAlmostEqual(out["cup"][1], 0.2)

    def test_counter_run_stays_connected_and_does_not_change_source(self):
        view, group = fixture()
        v = view["objects"]
        v["kitchen.ovenface"] = ["oven", 0, 0.7, -2, 0.6, 0.58, 0.05, -90, 0]
        v["kitchen.tall"] = ["box", 0, 0, -3, 0.4, 1, 0.5, -90, 0]
        v["kitchen.return"] = ["drawers", 0, 0, 0, 1, 0.8, 0.5, -90, 0]
        v["kitchen.siderack"] = ["panel", 0, 1, 0, 1, 0.03, 0.3, -90, 0]
        v["kitchen.sidemixer"] = ["mixer", 0, 0.8, 0, 0.23, 0.21, 0.26, 0, 0]
        view["parents"].update(
            {"kitchen.ovenface": "table", "kitchen.sidemixer": "kitchen.return"}
        )
        group.update(
            cabinet=True,
            companions=["kitchen.tall", "kitchen.return", "kitchen.siderack"],
        )
        original = deepcopy(view)
        out = next(candidates(view, group))[0]
        counter = out["kitchen.return"]
        self.assertAlmostEqual(
            counter[3] - counter[4] / 2, out["table"][3] + out["table"][4] / 2
        )
        self.assertEqual(out["kitchen.sidemixer"][2], counter[2] + counter[5])
        self.assertEqual(view, original)

    def test_drawers_do_not_extend_above_worktop(self):
        from photo_fit import rebuild

        objects = {"base": ["box", 9, 0.11, 4, 2, 0.8, 0.75, 0, 0]}
        for k in ("top", "hob", "drawers", "drawerfront"):
            objects["kitchen." + k] = ["panel", 0, 0, 0, 1, 0.04, 0.05, 0, 0]
        rebuild(objects, "base", {"fronts": True})
        drawer = objects["kitchen.drawers"]
        top = objects["kitchen.top"]
        front = objects["kitchen.drawerfront"]
        self.assertLessEqual(drawer[2] + drawer[5], top[2])
        self.assertLessEqual(front[2] + front[5], top[2])
        self.assertAlmostEqual(top[2] + top[5], objects["kitchen.hob"][2])
        self.assertAlmostEqual(drawer[3] - drawer[6] / 2, 4 + 0.75 / 2)
