"""Regression checks confined to the structural shell."""

import unittest
from types import SimpleNamespace

import numpy as np
from geometry_quality import physical_errors
from geometry_stages import assess, inspect_pieces
from object_agent import activate, observations
from perspective import initial, project
from shell_quality import (
    conflicting_edges,
    floor_guides,
    holes,
    inspect_shell,
    shared_roof_conflicts,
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

    def test_wall_alternatives_use_the_current_camera_and_common_end(self):
        # Replay the original dispute even after the shared fit changes.
        views = {
            i: {
                "photo": i,
                "pose": initial([6.24, 1.34, 6.614, 8.58298, 1.11685, 2.19694, 74.622]),
            }
            for i in (4, 7)
        }
        views[4]["objects"] = {
            "view10.consolewall": ["panel", 12.17, 0.11, 2.61, 1.56, 3.47, 0.17, 180, 0]
        }
        views[7]["objects"] = {
            "view10.consolewall": [
                "panel",
                11.825,
                0.11,
                3.292,
                2.25,
                3.63,
                0.184,
                180,
                0,
            ]
        }
        conflicts = shared_wall_conflicts(views)
        v = views[4]
        guides = conflicting_edges(v, views, conflicts[4])
        self.assertEqual(len(guides), 1)
        g = guides[0]
        self.assertEqual((g["key"], g["photo"]), ("view10.consolewall", 7))
        self.assertAlmostEqual(g["pixels"], 74, delta=1)
        first, second = g["lines"]
        self.assertEqual([p[1] for p in first], [p[1] for p in second])
        # Projection uses the Dining camera even if the other camera moves.
        views[7]["pose"][0] += 1
        self.assertEqual(conflicting_edges(v, views, conflicts[4]), guides)
        views[7]["objects"]["view10.consolewall"][1] += 0.1
        self.assertFalse(conflicting_edges(v, views, conflicts[4]))

    def test_both_bedroom_cameras_render_the_complete_same_structure(self):
        a, b = [activate(observations(i), {}, "shell") for i in (12, 13)]
        self.assertNotEqual(a["pose"], b["pose"])
        self.assertEqual(a["objects"], b["objects"])
        self.assertEqual(a["wall_runs"], b["wall_runs"])
        for v, expected in ((a, 9), (b, 4)):
            c = inspect_shell(v)
            self.assertFalse(c["profileErrors"])
            self.assertEqual(
                sum(row[3] == "bedroom.hipRafter1" for row in c["measuredBeams"]),
                expected,
            )
        # A return that fits the doorway view can obscure the reverse view.
        for v in (a, b):
            v["objects"]["bedroom.rightReturn"] = [
                "panel",
                8.922,
                0.11,
                -7.37,
                3.156,
                3.1484,
                0.1,
                0,
                0,
            ]
        self.assertTrue(inspect_shell(b)["profileErrors"])

    def test_exterior_sky_probe_detects_raised_silhouette(self):
        v = activate(observations(1), {}, "shell")
        self.assertFalse(inspect_shell(v)["profileErrors"])
        v["objects"]["pool.mainRidgeCap"][2] += 0.1
        self.assertTrue(
            any(e.get("expected") == "sky" for e in inspect_shell(v)["profileErrors"])
        )

    def test_same_ridge_height_can_hide_a_conflicting_eave(self):
        def roof(x, y, yaw, pitch):
            return {"objects": {"r": ["roof", x, y, 0, 4, 0.1, 6, yaw, pitch]}}

        views = {1: roof(0, 3, 0, 20), 2: roof(0, 3, 180, -20)}
        self.assertEqual(shared_roof_conflicts(views), {1: {}, 2: {}})
        views[2] = roof(0, 3, 0, 10)
        issues = shared_roof_conflicts(views)
        self.assertIn("photo 02", issues[1]["r"][0])
        self.assertIn("photo 01", issues[2]["r"][0])
        views[2] = roof(0, 3.3, 0, 20)
        self.assertIn("r", shared_roof_conflicts(views)[2])
        views[2] = roof(6, 2, 0, 20)
        self.assertEqual(shared_roof_conflicts(views), {1: {}, 2: {}})

    def test_office_and_bench_caps_must_follow_their_own_slopes(self):
        for i in (4, 7):
            v = activate(observations(i), {}, "shell")
            keys = ["p07.benchCap", "entry.gable"]
            if i == 7:
                keys.append("p07.officegable")
            for key in keys:
                objects = v["objects"].copy()
                del objects[key]
                self.assertTrue(wall_gaps(objects, v["wall_runs"]), key)
            v["objects"]["entry.gable"][5] += 0.12
            self.assertTrue(wall_gaps(v["objects"], v["wall_runs"]))

    def test_pool_and_bedroom_compare_the_same_west_facing_slope(self):
        for i in (1, 12, 13):
            v = activate(observations(i), {}, "shell")
            g = v["objects"]["bedroom.westRoof"]
            # Both estimates rise from the pool toward the interior (+X).
            # The roof over the headboard instead rises along Z.
            pitch = np.deg2rad(g[8])
            yaw = np.deg2rad(g[7])
            self.assertGreater(
                np.tan(pitch) * np.cos(yaw), abs(np.tan(pitch) * np.sin(yaw))
            )
            if i == 1:
                self.assertNotIn("bedroom.roof", v["objects"])
            else:
                self.assertIn(1, v["reference_photos"])
                self.assertIn("bedroom.roof", v["objects"])

    def test_stacked_wall_sections_must_not_overlap_the_header(self):
        o = activate(observations(10), {}, "shell")["objects"]
        self.assertFalse(physical_errors(o))
        for key in ("dining.wall", "dining.corner", "terrace.pier", "terrace.pierM"):
            o[key][5] += 0.36
            self.assertEqual(set(physical_errors(o)), {key, "terrace.header"})
            o[key][5] -= 0.36
        o["p10.kitchenHead"][2] -= 0.04
        self.assertEqual(set(physical_errors(o)), {"kitchen.east", "p10.kitchenHead"})

    def test_living_crossbeam_reaches_tie_and_wall_and_matches_photo(self):
        v = activate(observations(10), {}, "shell")
        key = "kitchen.crossbeam"
        o = v["objects"]
        self.assertFalse(physical_errors(o))
        samples = [
            abs(y - b) for _, y, b, k in inspect_shell(v)["measuredBeams"] if k == key
        ]
        self.assertEqual(len(samples), 15)
        self.assertLessEqual(max(samples), 1)
        for support in ("p10.kitchenTie", "p10.kitchenHead"):
            partial = o.copy()
            del partial[support]
            self.assertIn(key, physical_errors(partial))
        o[key][2:] = [4.05, 6.16, 2.22, 0.215, 0.1, 0, 0]
        self.assertTrue(inspect_shell(v)["profileErrors"])

    def test_short_kitchen_rafters_follow_their_full_visible_edges(self):
        v = activate(observations(8), {}, "shell")
        c = inspect_shell(v)
        self.assertFalse(c["profileErrors"])
        hits = {x: key for x, _, _, key in c["measuredBeams"]}
        for x in (250, 253, 255, 268):
            self.assertEqual(hits[x], "p08.hipRafter1")
        for x in (299, 302, 304, 307, 310, 325):
            self.assertEqual(hits[x], "p08.hipRafter2")
        v["objects"]["p08.hipRafter2"][1:] = [
            11.79,
            4.3303332,
            7.7930385,
            0.5640692,
            0.133,
            0.072,
            -90,
            -25.1735245,
        ]
        self.assertTrue(inspect_shell(v)["profileErrors"])

    def test_office_hip_cannot_hide_a_rafter_inside_the_wall(self):
        v = activate(observations(4), {}, "shell")
        o = v["objects"]
        self.assertFalse(physical_errors(o))
        c = inspect_shell(v)
        self.assertFalse(c["profileErrors"])
        hits = {(x, y): key for x, y, _, key in c["measuredBeams"]}
        for x in ((524, 316), (518, 329), (503, 359), (498, 368)):
            self.assertEqual(hits[x], "p07.hiprafter1")
        for x in ((498, 321), (493, 330), (486, 344), (478, 364), (473, 374)):
            self.assertEqual(hits[x], "p07.hiprafter2")
        del o["p04.officeCap"]
        self.assertTrue(wall_gaps(o, v["wall_runs"]))
        wall = ["panel", 10.5, 0.11, -4.785, 4.33, 3.65, 0.13, 90, 0]
        beam = [
            "beam",
            10.51,
            3.204491,
            -4.862193,
            4.388796,
            0.218,
            0.075,
            -90,
            17.931437,
        ]
        old = {"wall": wall, "timber": beam}
        self.assertEqual(set(physical_errors(old)), set(old))
        beam[7] = -90.1
        self.assertEqual(set(physical_errors(old)), set(old))
        beam[7] = 0
        self.assertFalse(physical_errors(old))
        beam[7], beam[3] = -90, -2.62
        self.assertFalse(physical_errors(old))

    def test_terrace_header_must_stop_under_the_office_hip(self):
        v = activate(observations(4), {}, "shell")
        objects, runs = v["objects"], v["wall_runs"]
        self.assertFalse(wall_gaps(objects, runs))
        for key in ("p04.terraceEnd", "p04.terraceRake"):
            partial = objects.copy()
            del partial[key]
            self.assertTrue(wall_gaps(partial, runs), key)
        # Extending the level header through the hip is invisible from Dining.
        objects["terrace.header"][3:5] = [0.575, 15.05]
        self.assertTrue(
            any(g[-1] == "above gable base" for g in wall_gaps(objects, runs))
        )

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

    def test_floor_must_reach_beyond_wc_inset_at_the_surveyed_level(self):
        v = activate(observations(14), {}, "shell")
        spans = floor_guides(v, v["wall_profiles"])
        label = "Visible floor under cabinet"
        span = next(s for s in spans if s["label"] == label)
        self.assertLess(span["world"][1][0], 48.8)
        self.assertFalse(inspect_shell(v)["profileErrors"])
        v["objects"]["bathC.floor"][2] += 0.02
        self.assertIn(label, [e["label"] for e in inspect_shell(v)["profileErrors"]])
        v["objects"]["bathC.floor"] = ["box", 50, -0.11, 0, 2.4, 0.11, 3.38, 0, 0]
        self.assertIn(label, [e["label"] for e in inspect_shell(v)["profileErrors"]])
        for row in [["wall", 300, 10, 11, "x", 0], ["sky", 0, 10, 11, "floor", 0]]:
            with self.assertRaises(ValueError):
                floor_guides(v, [row])

    def test_bathroom_reverse_view_preserves_floor_below_ladder(self):
        v = activate(observations(3), {}, "shell")
        self.assertFalse(inspect_shell(v)["profileErrors"])
        # An apparently plausible survey put the camera over the cistern
        # and erased the last 80 columns of floor.
        v["pose"] = initial([10.6408, 1.7627, -11.35, 11.9159, 0.8336, -8.7984, 75.29])
        self.assertIn(
            "Floor beneath the ladder",
            [e["label"] for e in inspect_shell(v)["profileErrors"]],
        )

    def test_rear_wall_contacts_the_finite_pitched_ceiling_at_both_ends(self):
        roof = ["roof", 0, 2.9, 0, 5, 0.1, 4, 90, 30]
        wall = ["panel", 0, 0, -1.85, 4, 2.9, 0.1, 0, 0]
        pieces = {"laundry.rearwall": wall, "laundry.ceiling": roof}
        self.assertIn("laundry.rearwall", physical_errors(pieces))
        wall[5] = 2.95 + (1.8 * 0.5 - 0.05) / np.cos(np.pi / 6)
        self.assertFalse(physical_errors(pieces))
        roof[1] += 0.06
        self.assertIn("laundry.rearwall", physical_errors(pieces))
        roof[1] = 0
        roof[4] = 3
        self.assertIn("laundry.rearwall", physical_errors(pieces))

    def test_hidden_far_wall_must_stop_inside_its_roof(self):
        v = activate(observations(3), {}, "shell")
        objects, runs = v["objects"], v["wall_runs"]
        self.assertFalse(wall_gaps(objects, runs))
        old = objects.copy()
        del old["suite.farGable"]
        old["suite.farwall"] = ["panel", 11.75, 0.11, -7.01, 2.5, 3.905, 0.12, 0, 0]
        self.assertTrue(wall_gaps(old, runs))
        for key, index, change in [
            ("suite.farGable", 4, -0.001),
            ("suite.farGable", 5, -0.06),
            ("suite.farGable", 5, 0.15),
            ("suite.farGable", 7, 180),
            ("suite.farwall", 5, 0.25),
            ("suite.eastRoof", 6, -0.01),
            ("suite.eastRoof", 2, 0.03),
        ]:
            with self.subTest(key=key, index=index, change=change):
                piece = list(objects[key])
                piece[index] += change
                self.assertTrue(wall_gaps(objects | {key: piece}, runs))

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

    def test_dining_appliance_corner_catches_old_recess_depth(self):
        view = activate(observations(4), {}, "shell")
        self.assertFalse(inspect_shell(view)["profileErrors"])
        # The old corner met both broad face checks despite a 13 px offset.
        view["objects"]["view10.consolewall"] = [
            "panel",
            12.17,
            0.11,
            2.61,
            1.56,
            3.47,
            0.17,
            180,
            0,
        ]
        issues = {e["label"] for e in inspect_shell(view)["profileErrors"]}
        self.assertNotIn("Kitchen return face", issues)
        self.assertNotIn("Appliance wall", issues)
        self.assertIn("Appliance side at row 415", issues)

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
        # The forward section reaches the visible corner beyond the rear gable.
        view["objects"]["entry.partition"][5] = 4.02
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
        by_owner = {key: actual - y for _, y, actual, key in rows}
        self.assertGreater(by_owner["entry.short2"], 0)
        self.assertLess(by_owner["entry.short6"], 0)

    def test_shared_wall_faces_constrain_three_cameras(self):
        for i in [4, 7, 10]:
            with self.subTest(photo=i):
                v = activate(observations(i), {}, "shell")
                result = inspect_shell(v)
                self.assertFalse(result["profileErrors"])
                self.assertEqual(
                    {
                        tuple(t["xz"])
                        for t in result["sharedTraces"]
                        if t["label"].startswith("Bench wall")
                    },
                    {(10.435, 0.193), (10.435, 0.37)},
                )
        # A wrong survey can still produce a continuous frame.
        v["pose"][2] -= 0.20
        result = inspect_shell(v)
        self.assertEqual(result["pixels"], 0)
        self.assertIn(
            "Bench wall facing the office",
            [e["label"] for e in result["profileErrors"]],
        )

    def test_kitchen_return_projects_from_the_same_short_end_in_three_views(self):
        for i in [7, 8, 10]:
            with self.subTest(photo=i):
                v = activate(observations(i), {}, "shell")
                result = inspect_shell(v)
                self.assertFalse(result["profileErrors"])
                corners = {
                    tuple(t["xz"])
                    for t in result["sharedTraces"]
                    if t["label"].startswith("Kitchen return")
                }
                expected = {(10.55, 3.2)}
                if i != 7:
                    expected.add((10.55, 3.384))
                self.assertEqual(corners, expected)
                # Lengthening the return can cover the hall beam without opening a hole.
                v["objects"]["kitchen.pier"][4] += 0.4
                revised = inspect_shell(v)
                self.assertIn(
                    "Kitchen return facing the entrance",
                    [e["label"] for e in revised["profileErrors"]],
                )

    def test_shared_floor_strip_requires_position_and_visibility(self):
        for i in [2, 3]:
            v = activate(observations(i), {}, "shell")
            self.assertFalse(inspect_shell(v)["profileErrors"])
            strip = v["objects"].pop("suite.divider")
            v["objects"]["renamed"] = strip
            self.assertFalse(inspect_shell(v)["profileErrors"])
            # Even a shift within the strip width loses the surveyed centre.
            strip[1] += 0.006
            self.assertIn(
                "En suite floor strip",
                [e["label"] for e in inspect_shell(v)["profileErrors"]],
            )
            strip[1] -= 0.006
            v["objects"]["cover"] = [
                "box",
                strip[1],
                0.11,
                strip[3],
                0.1,
                0.02,
                4.3,
                0,
                0,
            ]
            result = inspect_shell(v)
            self.assertEqual(result["pixels"], 0)
            self.assertIn(
                "En suite floor strip", [e["label"] for e in result["profileErrors"]]
            )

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
        roof = view["objects"].pop("main.roof1")
        self.assertTrue(wall_gaps(view["objects"], view["wall_runs"]))
        # Open the ceiling near the camera while retaining the bench gable seat.
        roof[3] -= 4
        view["objects"]["main.roof1"] = roof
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
