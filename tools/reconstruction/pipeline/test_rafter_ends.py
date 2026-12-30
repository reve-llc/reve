"""Both contacts and end faces of rafters and angled beams constrain the fit."""

import unittest

import numpy as np
from object_agent import activate, observations
from roof_joints import frame
from shell_connectivity import disconnected
from shell_quality import inspect_shell, rafter_ends, render_shell
from shell_reviewer import local_inventory
from solid import triangles


class RafterEnds(unittest.TestCase):
    def setUp(self):
        self.view = activate(observations(10), {}, "shell")
        self.objects = self.view["objects"]

    def test_all_eight_rafters_bear_at_both_ends(self):
        result = inspect_shell(self.view)
        self.assertFalse(result["profileErrors"])
        self.assertEqual(len(result["beamJoins"]), 8)
        hall = [
            k
            for k, r in result["rafterEnds"].items()
            if r["high"]["support"] == "p10.hallTie"
        ]
        self.assertEqual(len(hall), 8)
        self.assertEqual(len(result["rafterEnds"]), 48)
        for key, ends in result["rafterEnds"].items():
            self.assertEqual(set(ends), {"high", "low"})
            for end in ends.values():
                self.assertTrue(end["bearing"], key)
                self.assertEqual(end["exposed"], 0)
            if key in hall and key != "roof.east-6":
                self.assertIn(key, result["beamTraces"])

    def test_dining_ridge_seats_both_slopes_and_the_hip(self):
        view = activate(observations(4), {}, "shell")
        result = inspect_shell(view)
        self.assertFalse(result["profileErrors"])
        self.assertEqual(len(result["rafterEnds"]), 67)
        for pair in result["rafterEnds"].values():
            for end in pair.values():
                self.assertTrue(end["bearing"])
                self.assertLessEqual(end["exposed"], 1)
        ridge = view["objects"]["roof.ridge"]
        ridge[2], ridge[5] = 3.975, 0.17
        report = inspect_shell(view)
        self.assertEqual(report["pixels"], 0)
        self.assertFalse(report.get("detached"))
        ends = report["rafterEnds"]
        self.assertFalse(ends["office.rafter1"]["high"]["bearing"])
        self.assertGreater(ends["p04.rafter"]["high"]["exposed"], 1)

    def test_dining_braces_need_the_tie_above_the_entrance(self):
        view = activate(observations(4), {}, "shell")
        tie = view["objects"]["entry.tie"]
        ends = inspect_shell(view)["rafterEnds"]
        tie[2], tie[4], tie[5] = 3.748, 0.089, 0.212
        damaged = inspect_shell(view)
        self.assertFalse(damaged.get("detached"))
        for key in ("hall.brace0", "hall.brace4"):
            self.assertEqual(ends[key]["high"]["support"], "entry.tie")
            self.assertTrue(ends[key]["high"]["bearing"])
            self.assertFalse(damaged["rafterEnds"][key]["high"]["bearing"])

    def test_dining_short_rafters_need_more_than_an_upper_corner_contact(self):
        view = activate(observations(4), {}, "shell")
        for n in range(1, 8):
            rafter = view["objects"][f"entry.short{n}"]
            rafter[1], rafter[2], rafter[4] = 12.729, 2.3315, 0.5
        report = inspect_shell(view)
        self.assertFalse(report.get("detached"))
        for n in range(1, 8):
            ends = report["rafterEnds"][f"entry.short{n}"]
            self.assertTrue(ends["high"]["bearing"])
            self.assertFalse(ends["low"]["bearing"])

    def test_single_row_outside_band_requires_unique_supported_member(self):
        from shell_quality import beam_profile

        view = activate(observations(4), {}, "shell")
        camera, ids, _ = render_shell(view)
        _, bearings = rafter_ends(camera, view)
        view["beam_edges"] = [[438, 2, [401]]]
        errors, measured = beam_profile(ids, view, bearings)
        self.assertFalse(errors)
        self.assertEqual(measured, [[438, 401, 398, "p07.hiprafter3"]])
        self.assertTrue(beam_profile(ids, view, {})[0])
        view["beam_edges"] = [[438, 2, [402]]]
        self.assertTrue(beam_profile(ids, view, bearings)[0])

    def test_previous_stub_is_connected_but_exposes_the_high_end(self):
        key = "roof.east-5"
        self.objects[key] = [
            "beam",
            11.7425,
            3.6628062,
            1.013,
            2.549169,
            0.12,
            0.075,
            0,
            -16.4360592,
        ]
        self.assertFalse(disconnected(self.objects))
        result = inspect_shell(self.view)
        self.assertFalse(result["pixels"])
        high = result["rafterEnds"][key]["high"]
        self.assertFalse(high["bearing"])
        self.assertGreater(high["exposed"], 90)
        self.assertIn(f"{key} high end", [e["label"] for e in result["profileErrors"]])

    def test_hiding_an_end_does_not_establish_support(self):
        camera, ids, _ = render_shell(self.view)
        key = "roof.east-6"
        self.assertFalse(np.any(ids == list(self.objects).index(key) + 1))
        self.view["rafter_bearings"] = [[key, "p10.hallTie", "kitchen.east"]]
        errors, ends = rafter_ends(camera, self.view)
        self.assertEqual([e["label"] for e in errors], [f"{key} low end"])
        self.assertFalse(ends[key]["low"]["exposed"])
        self.assertTrue(ends[key]["high"]["bearing"])

    def test_one_sample_is_advisory_only_with_both_contacts(self):
        camera, _, _ = render_shell(self.view)
        key = "p10.consoleRafter"
        row = self.objects[key]
        mesh = triangles(tuple(row))
        centre, axes = frame(row)
        face = np.isclose((mesh - centre) @ axes[0], -row[4] / 2).all(axis=1)
        camera.hits[0, 0] = camera.ends[key] - len(mesh) + np.flatnonzero(face)[0]
        errors, ends = rafter_ends(camera, self.view)
        self.assertFalse(errors)
        self.assertEqual(
            ends[key]["high"], {"bearing": True, "exposed": 1, "support": "p10.hallTie"}
        )
        camera.hits[0, 1] = camera.hits[0, 0]
        errors, _ = rafter_ends(camera, self.view)
        self.assertEqual([e["label"] for e in errors], [f"{key} high end"])

    def test_duplicate_and_self_support_are_invalid(self):
        camera, _, _ = render_shell(self.view)
        row = self.view["rafter_bearings"][0]
        for rows in [[row, row], [[row[0], row[0], row[2]]]]:
            with self.assertRaisesRegex(ValueError, "Invalid rafter bearings"):
                rafter_ends(camera, self.view | {"rafter_bearings": rows})

    def test_support_stays_in_review_after_an_endpoint_moves_away(self):
        key, high, low = self.view["rafter_bearings"][0]
        jobs = {k: {"geometry": r.copy()} for k, r in self.objects.items()}
        # Move the support together with its world-space cuts.
        row = jobs[high]["geometry"]
        row[1] += 10
        for i in range(9, len(row), 4):
            row[i + 3] -= row[i] * 10
        self.assertNotIn(high, local_inventory({}, jobs, key))
        self.assertIn(high, local_inventory(self.view, jobs, key))
        self.assertIn(low, local_inventory(self.view, jobs, key))

    def test_previous_shoulder_exposes_the_wrong_face(self):
        self.objects["p04.benchShoulder"][2:6] = [3.43, 0.2815, 0.48, 0.5]
        self.objects["p04.benchCap"][2:6] = [3.93, 0.2815, 0.48, 0.867089]
        errors = inspect_shell(self.view)["profileErrors"]
        self.assertEqual(
            sum(e["label"].startswith("Bench shoulder") for e in errors), 3
        )


class KitchenJoints(unittest.TestCase):
    def setUp(self):
        self.view = activate(observations(8), {}, "shell")
        self.objects = self.view["objects"]
        self.cross, self.tie = self.view["beam_miters"][0]

    def test_only_solid_half_of_gable_can_support_an_end(self):
        from roof_joints import beam_end
        from shell_quality import rafter_bears_on

        r = self.objects["p08.hipRafter1"]
        gable = self.objects["kitchen.gable"].copy()
        self.assertTrue(rafter_bears_on(r, gable))
        # Reflect the rake while keeping its bounding box unchanged.
        gable[7] -= 180
        c, axes = frame(gable)
        self.assertTrue(
            np.all(
                np.abs((beam_end(r, 1, underside=True) - c) @ axes.T)
                < np.array(gable[4:7]) / 2
            )
        )
        self.assertFalse(rafter_bears_on(r, gable))

    def test_all_pitched_kitchen_beams_have_no_free_ends(self):
        c = inspect_shell(self.view)
        self.assertFalse(c["profileErrors"])
        pitched = {k for k, row in self.objects.items() if row[0] == "beam" and row[8]}
        self.assertEqual(len(pitched), 30)
        self.assertEqual(set(c["rafterEnds"]), pitched)
        for key, ends in c["rafterEnds"].items():
            for end in ends.values():
                self.assertTrue(end["bearing"], key)
                self.assertEqual(end["exposed"], 0, key)

    def test_old_connected_fourth_rafter_misses_ridge_at_underside(self):
        from shell_connectivity import contact

        k = "roof.east4"
        self.objects[k][1:9] = [
            11.4484454947,
            4.1982499637,
            6.0094895088,
            1.7706914029,
            0.5377884935,
            0.053,
            -4.3464843422,
            -15.7870017619,
        ]
        self.objects["roof.ridge"][2:6] = [4.54631, -0.4323125, 0.099, 0.15]
        self.assertTrue(
            contact(tuple(self.objects[k]), tuple(self.objects["roof.ridge"]))[0]
        )
        self.assertFalse(disconnected(self.objects))
        c = inspect_shell(self.view)
        end = c["rafterEnds"][k]["high"]
        self.assertFalse(end["bearing"])
        self.assertGreater(end["exposed"], 0)
        self.assertIn(f"{k} high end", [r["label"] for r in c["profileErrors"]])

    def test_miter_and_wall_stop_are_checked_independently(self):
        from geometry_quality import physical_errors
        from roof_joints import beam_end, miter_cut, wall_bearing
        from shell_quality import miter_points, rafter_bears_on

        for i, wall in [(8, "kitchen.east"), (10, "p10.kitchenHead")]:
            view = activate(observations(i), {}, "shell")
            obj = view["objects"]
            beam = obj[self.cross]
            wall_cut = miter_cut(beam, 1)
            np.testing.assert_allclose(wall_cut, [1, 0, 0, -12.95])
            self.assertTrue(wall_bearing(beam, wall_cut, obj[wall]))
            bend = miter_points(view)[self.cross, self.tie]
            np.testing.assert_allclose(bend, beam_end(beam, -1, underside=True))
            # Leave the centre and underside midpoint supported, but expose
            # the outside corner by shortening the wall in plan.
            mid = beam_end(beam, 1)
            obj[wall][3] = mid[2] + obj[wall][4] / 2 - 0.04
            self.assertTrue(rafter_bears_on(beam, obj[wall]))
            self.assertFalse(wall_bearing(beam, wall_cut, obj[wall]))
            self.assertIn(
                "Missing or incomplete wall bearing", physical_errors(obj)[self.cross]
            )

    def test_wall_stop_rejects_partial_stock_and_duplicate_end_cuts(self):
        from shell_connectivity import trim_roofs

        wall = ["panel", 1.05, 0, 0, 2, 4, 0.1, 90, 0]
        # A sloping square end can reach the plane with just its top half.
        rafter = ["beam", 0, 2.5, 0, 2.04, 0.5, 0.08, 0, -12]
        objects = {"wall": wall, "rafter": rafter}
        stop = ["rafter", "wall", "x", 1]
        with self.assertRaisesRegex(ValueError, "Incomplete wall bearing"):
            trim_roofs(objects, [], beam_stops=[stop])
        rafter[4] = 2.4
        self.assertEqual(
            trim_roofs(objects, [], beam_stops=[stop])["rafter"][9:], [1, 0, 0, -1]
        )
        rebuilt = trim_roofs(objects, [], beam_stops=[stop])
        self.assertEqual(trim_roofs(rebuilt, [], beam_stops=[stop]), rebuilt)
        with self.assertRaisesRegex(ValueError, "Invalid beam stop"):
            trim_roofs(objects, [], beam_stops=[stop, stop])

    def test_rebuild_recomputes_both_plumb_cuts_after_wall_motion(self):
        from roof_joints import miter_cut
        from shell_loop import apply_changes

        wall = self.objects["kitchen.east"][1:9]
        wall[0] += 0.01
        edited = apply_changes(
            self.view,
            [
                {
                    "owner": "kitchen.east",
                    "action": "replace",
                    "kind": "keep",
                    "transform": wall,
                }
            ],
        )
        for key in (self.cross, "roof.east2"):
            self.assertAlmostEqual(miter_cut(edited["objects"][key], 1)[3], -12.96)
            self.assertAlmostEqual(miter_cut(self.objects[key], 1)[3], -12.95)

    def test_both_views_measure_the_same_step_at_the_miter_corners(self):
        from shell_quality import miter_profiles

        (shared,) = miter_profiles(self.view)
        self.assertEqual(shared["stepMm"], 1.31)
        self.assertEqual(shared["underside"], [11.0399, 4.2462, 6.5717])
        living = activate(observations(10), {}, "shell")
        self.assertEqual(miter_profiles(living), [shared])

    def test_miter_centres_meet_at_finished_face(self):
        from roof_joints import beam_end, miter_cut, seated_face
        from shell_connectivity import contact

        a, b = (self.objects[k] for k in (self.cross, self.tie))
        plane = miter_cut(a, -1)
        np.testing.assert_allclose(plane, -miter_cut(b, 1))
        self.assertTrue(seated_face(a, self.objects["main.roof2"]))
        self.assertTrue(seated_face(b, self.objects["main.roof1"]))
        for row in (a, b):
            self.assertTrue(seated_face(row, self.objects["p08.hip"]))
        for bottom in (False, True):
            np.testing.assert_allclose(
                beam_end(a, -1, underside=bottom),
                beam_end(b, 1, underside=bottom),
                atol=1e-8,
                rtol=0,
            )
        touching, gap = contact(tuple(a), tuple(b))
        self.assertTrue(touching)
        self.assertEqual(gap, 0)
        camera, _, _ = render_shell(self.view)
        mesh = triangles(tuple(a))
        face = np.all(abs(mesh @ plane[:3] + plane[3]) < 1e-5, axis=1)
        camera.hits[0, :2] = (
            camera.ends[self.cross] - len(mesh) + np.flatnonzero(face)[0]
        )
        errors, _ = rafter_ends(camera, self.view)
        self.assertEqual([e["label"] for e in errors], [f"{self.cross} high end"])

    def test_shallow_cut_on_one_side_leaves_a_step_at_the_miter(self):
        from roof_joints import cuts, matching_miter
        from shell_connectivity import contact

        cross, tie = (self.objects[k].copy() for k in (self.cross, self.tie))
        # The end planes still coincide, but one roof seat is 2 cm lower.
        from roof_joints import underside_plane

        hip = underside_plane(self.objects["p08.hip"])
        index = next(
            i for i, plane in enumerate(cuts(cross)) if np.allclose(plane, hip)
        )
        cross[12 + 4 * index] += 0.02
        self.assertTrue(contact(tuple(cross), tuple(tie))[0])
        self.assertFalse(matching_miter(cross, [tie]))
        self.assertFalse(matching_miter(tie, [cross]))

    def test_miter_cannot_survive_a_moved_or_shortened_beam(self):
        from geometry_quality import physical_errors
        from shell_connectivity import trim_roofs

        # Remove enough stock to uncover the joint despite the miter overrun.
        for dimension, delta in [(2, 0.04), (4, -0.4), (6, 0.01)]:
            with self.subTest(dimension=dimension):
                objs = {k: self.objects[k].copy() for k in (self.cross, self.tie)}
                objs[self.cross][dimension] += delta
                with self.assertRaisesRegex(ValueError, "[Mm]iter"):
                    trim_roofs(objs, [], miters=self.view["beam_miters"])
                errors = physical_errors(self.objects | objs)
                self.assertIn("Missing or incomplete beam miter", errors[self.tie])
