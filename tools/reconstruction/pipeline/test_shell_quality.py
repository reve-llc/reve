"""Regression checks confined to the structural shell."""

import unittest
from types import SimpleNamespace

import numpy as np
from geometry_quality import physical_errors
from geometry_stages import assess, inspect_pieces
from object_agent import activate, observations
from perspective import project
from shell_quality import (
    holes,
    inspect_shell,
    shared_wall_conflicts,
    wall_gaps,
    wall_top_guides,
)


class ShellQuality(unittest.TestCase):
    def test_disjoint_wall_planes_in_reverse_view_flag_both_assignments(self):
        def wall(z, yaw):
            return {"objects": {"w": ["panel", 10, 0, z, 2, 3, 0.16, yaw, 0]}}

        views = {4: wall(0.29, 0), 7: wall(0.29, 180)}
        self.assertEqual(shared_wall_conflicts(views), {4: {}, 7: {}})
        views[7]["objects"]["w"] = ["panel", 10, 0, 0.29, 0.16, 3, 2, 90, 0]
        self.assertEqual(shared_wall_conflicts(views), {4: {}, 7: {}})
        views[10] = wall(-1.4075, 180)
        problems = shared_wall_conflicts(views)
        self.assertIn("photo 10", problems[4]["w"][0])
        self.assertEqual(len(problems[10]["w"]), 2)
        views[10] = wall(0.29, 90)
        self.assertIn("w", shared_wall_conflicts(views)[7])

    def test_hall_requires_two_sections_above_side_door(self):
        v = activate(observations(7), {}, "shell")
        self.assertFalse(inspect_shell(v)["profileErrors"])
        v["objects"]["entry.upper"] = [
            "gable",
            10.5,
            2.51,
            -2.195,
            4.81,
            1.83,
            0.13,
            -90,
            0,
        ]
        del v["objects"]["p07.upperBase"], v["objects"]["p07.upperWest"]
        issues = inspect_shell(v)["profileErrors"]
        self.assertIn("Above the side door", [e["label"] for e in issues])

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

    def test_dining_rejects_phantom_pier_and_missing_partition_even_without_holes(self):
        view = activate(observations(4), {}, "shell")
        self.assertFalse(inspect_shell(view)["profileErrors"])
        # Both the original projection and its replacement by a thin post are wrong.
        for width in (1.02, 0.16):
            view["objects"]["phantom"] = [
                "panel",
                11.28,
                0.11,
                3.52,
                width,
                3.91,
                0.1,
                -90,
                0,
            ]
            report = inspect_shell(view)
            self.assertEqual(report["pixels"], 0)
            self.assertFalse(report["wallGaps"])
            self.assertIn(
                "Kitchen return face", [e["label"] for e in report["profileErrors"]]
            )
        del view["objects"]["phantom"]
        del view["objects"]["entry.benchwall"]
        self.assertTrue(inspect_shell(view)["wallGaps"])

    def test_office_wall_cannot_cover_the_hip_above_the_shelves(self):
        view = activate(observations(4), {}, "shell")
        view["objects"]["p04.officereturn"][5] = 4.02
        report = inspect_shell(view)
        self.assertEqual(report["pixels"], 0)
        self.assertFalse(report["wallGaps"])
        self.assertIn(
            "Over office corner", [e["label"] for e in report["profileErrors"]]
        )

    def test_wall_tops_backproject_both_ends_and_check_the_whole_slope(self):
        v = activate(observations(4), {}, "shell")
        guides = wall_top_guides(v)
        self.assertEqual(len(guides), 2)
        for guide in guides:
            projected = project(v["pose"], (960, 1198), guide["world"])
            np.testing.assert_allclose(projected, guide["line"], atol=0.001)
        self.assertFalse(inspect_shell(v)["profileErrors"])
        v["objects"]["entry.upper"][5] += 0.20
        result = inspect_shell(v)
        self.assertEqual(result["pixels"], 0)
        fault = next(
            e for e in result["profileErrors"] if e["label"] == "Office partition rake"
        )
        self.assertGreater(fault["pixels"], 0)
        self.assertIn("entry.upper", [s["atTarget"] for s in fault["samples"]])

    def test_wall_top_rejects_inverse_and_behind_camera_endpoints(self):
        v = activate(observations(4), {}, "shell")
        for a, b, plane in [([5, 50], [4, 51], 10), ([565, 300], [655, 332], 0)]:
            with self.assertRaises(ValueError):
                wall_top_guides(v | {"wall_tops": [["rake", "x", plane, 2, a, b]]})

    def test_entrance_rafters_have_opposite_signed_offsets(self):
        v = activate(observations(7), {}, "shell")
        rows = inspect_shell(v)["measuredBeams"]
        self.assertEqual(len(rows), 14)
        self.assertIn([995, 185, 188, "entry.short2"], rows)
        self.assertIn([1239, 148, 144, "entry.short6"], rows)

    def test_missing_rafter_fails_with_roof_still_in_place(self):
        view = activate(observations(4), {}, "shell")
        del view["objects"]["kitchen.rafter1"]
        report = inspect_shell(view)
        self.assertEqual(report["pixels"], 0)
        self.assertFalse(report["wallGaps"])
        self.assertIn(
            "Beam edge at (420, 147)", [e["label"] for e in report["profileErrors"]]
        )

    def test_bench_corner_must_meet_floor_at_photographed_height(self):
        view = activate(observations(4), {}, "shell")
        for dy, expected in [
            (0.09, "Floor below bench corner"),
            (-0.09, "Bench wall foot"),
        ]:
            shifted = view["pose"].copy()
            shifted[1] += dy
            report = inspect_shell(view | {"pose": shifted})
            self.assertEqual(report["pixels"], 0)
            self.assertFalse(report["wallGaps"])
            self.assertIn(expected, [e["label"] for e in report["profileErrors"]])

    def test_entry_soffit_support_and_office_roof_sightline(self):
        view = activate(observations(4), {}, "shell")
        self.assertFalse(physical_errors(view["objects"]))
        view["objects"]["entry.soffit"][3] += 3
        self.assertIn("entry.short1", physical_errors(view["objects"]))
        view["objects"]["entry.soffit"][3] -= 3
        upper = view["objects"]["entry.upper"]
        upper[0] = "panel"
        upper[5] = 1.4
        report = inspect_shell(view)
        self.assertEqual(report["pixels"], 0)
        self.assertIn(
            "Roof over office return", [e["label"] for e in report["profileErrors"]]
        )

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
