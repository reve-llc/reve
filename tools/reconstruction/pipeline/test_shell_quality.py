"""Regression checks confined to the structural shell."""

import unittest
from types import SimpleNamespace

import numpy as np
from geometry_stages import assess, inspect_pieces
from object_agent import activate, observations
from shell_quality import holes, inspect_shell, wall_gaps


class ShellQuality(unittest.TestCase):
    def test_only_connected_exterior_sky_is_exempt(self):
        mask = np.zeros((5, 6), bool)
        mask[:, 0] = True
        mask[1, 1] = True
        mask[2, 2] = True  # A diagonal contact is not a path to the sky.
        mask[1, 4] = True
        directions = np.ones((*mask.shape, 3))
        directions[3:, :, 1] = -1
        camera = SimpleNamespace(shape=mask.shape, directions=directions.reshape(-1, 3))
        np.testing.assert_array_equal(holes(camera, mask, False), mask)
        expected = mask.copy()
        expected[:3, 0] = expected[1, 1] = False
        np.testing.assert_array_equal(holes(camera, mask, True), expected)

    def test_all_declared_wall_sections_close(self):
        for i in range(1, 15):
            with self.subTest(photo=i):
                view = activate(observations(i), {}, "shell")
                self.assertTrue(view["wall_runs"])
                self.assertFalse(wall_gaps(view["objects"], view["wall_runs"]))
                self.assertFalse(
                    any(
                        row[0] in {"door", "window", "glass", "frame"}
                        for row in view["objects"].values()
                    )
                )

    def test_plane_touching_face_survives_decimal_roundoff(self):
        panel = ["panel", 30, 0.014, 1.57, 2.2, 3.306, 0.12, 0, 0]
        runs = [["z", 1.51, 28.94, 31.06, 0.014, 2.868]]
        self.assertFalse(wall_gaps({"wall": panel}, runs))
        panel[3] += 0.0001
        self.assertTrue(wall_gaps({"wall": panel}, runs))

    def test_subpixel_seam_blocks_review_even_behind_another_surface(self):
        view = activate(observations(9), {}, "shell")
        view["objects"]["shell.porchFar"][4] -= 0.0005
        self.assertEqual(inspect_shell(view)["pixels"], 0)
        self.assertTrue(wall_gaps(view["objects"], view["wall_runs"]))
        self.assert_blocked(view)

    def test_dining_window_is_structural_wall(self):
        view = activate(observations(4), {}, "shell")
        self.assertEqual(inspect_shell(view)["pixels"], 0)
        del view["objects"]["shell.officeBack"]
        report = inspect_shell(view)
        self.assertGreater(report["pixels"], 0)
        self.assertTrue(report["wallGaps"])
        self.assert_blocked(view)

    def test_exposed_pixel_blocks_even_with_complete_walls(self):
        view = activate(observations(4), {}, "shell")
        del view["objects"]["main.roof1"]
        self.assertFalse(wall_gaps(view["objects"], view["wall_runs"]))
        self.assertGreater(inspect_shell(view)["pixels"], 0)
        self.assert_blocked(view)

    def assert_blocked(self, view):
        jobs = {"wall": {"flags": []}}
        answers = {
            "token": "test",
            "jobs": {
                "wall": {
                    "decision": "pass",
                    "reviewer": "test",
                    "evidence": "synthetic",
                }
            },
        }
        self.assertGreater(assess(view, jobs, "test", answers), 0)
        self.assertNotIn("shell", view["accepted"])

    def test_hidden_floor_requires_the_declared_wall(self):
        view = activate(observations(8), {}, "shell")
        key = "photo-08/kitchen.passage.floor"
        self.assertEqual(inspect_pieces(view)[key]["hiddenBy"], "shell.passage")
        mark = next(m for m in view["marks"] if m["agent"] == key)
        mark["behind"] = "shell.terraceN"
        self.assertIn("No visible surface", inspect_pieces(view)[key]["flags"])
