"""Regression checks confined to the structural shell."""

import unittest
from types import SimpleNamespace

import numpy as np
import yaml
from geometry import PROP
from geometry_quality import physical_errors
from geometry_stages import assess, inspect_pieces
from object_agent import ROOT, activate, observations
from perspective import initial, project
from shell_quality import (
    beam_traces,
    camera_errors,
    conflicting_edges,
    eave_errors,
    face_edges,
    floor_guides,
    gable_piercings,
    holes,
    inspect_shell,
    render_shell,
    roof_surface,
    shared_member_conflicts,
    shared_roof_conflicts,
    shared_wall_conflicts,
    wall_gaps,
    wall_top_guides,
)
from survey_camera import fit_survey, sightline_ranges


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

    def test_hip_at_first_rafter_must_match_both_views_along_its_length(self):
        hip = "bedroom.westHipRear"
        for i, count in ((12, 22), (13, 15)):
            v = activate(observations(i), {}, "shell")
            c = inspect_shell(v)
            trace = c["beamTraces"][hip]
            self.assertEqual(trace.get("axis", "y"), "y" if i == 12 else "x")
            self.assertEqual(len(trace["samples"]), count)
            self.assertTrue(
                all(
                    abs(pos - hit) <= trace["tolerance"]
                    for _, pos, hit in trace["samples"]
                )
            )
            end = c["rafterEnds"][hip]["low"]
            self.assertTrue(end["bearing"])
            self.assertEqual(end["support"], "p13.westAbove")
            if i == 12:
                near = [
                    (y, hit)
                    for x, y, hit, owner in c["measuredBeams"]
                    if owner == hip and 148 <= x <= 172
                ]
                self.assertEqual(len(near), 8)
                self.assertLessEqual(max(abs(y - hit) for y, hit in near), 1)
            # Identical visible coverage by a different timber must fail.
            _, ids, _ = render_shell(v)
            keys = list(v["objects"])
            ids[ids == keys.index(hip) + 1] = keys.index("bedroom.rafter1") + 1
            errors, _ = beam_traces(ids, v)
            self.assertEqual(len(errors), count)

    def test_visible_rafter_runs_are_independent_of_their_tips_and_hip(self):
        for i in (12, 13):
            v = activate(observations(i), {}, "shell")
            _, ids, _ = render_shell(v)
            keys = list(v["objects"])
            errors, edges = face_edges(ids, v)
            self.assertFalse(errors)
            first = edges["First rafter below hip"]
            self.assertEqual(first["owners"], ["bedroom.rafter1"])
            self.assertEqual(len(first["samples"]), 11)
            if i == 13:
                for side, count in (("near", 7), ("rear", 5)):
                    samples = edges[f"Window infill by {side} wall"]["samples"]
                    self.assertEqual(len(samples), count)
                    self.assertLessEqual(
                        max(abs(x - actual) for x, _, actual, _ in samples), 1
                    )
            # Keep the lower tip and all roof pixels. Hide the first
            # three sampled rows of the fourth timber behind the roof.
            top = ids[:41]
            top[top == keys.index("bedroom.rafter4") + 1] = (
                keys.index("bedroom.roof") + 1
            )
            if i == 12:
                errors, traces = beam_traces(ids, v)
                samples = traces["bedroom.rafter4"]["samples"]
            else:
                errors, edges = face_edges(ids, v)
                samples = edges["Fourth rafter above bath"]["samples"]
            self.assertEqual(len(samples), 11)
            self.assertEqual(len(errors), 3)
            self.assertEqual(
                [n for n, row in enumerate(samples) if row[2] is None], [0, 1, 2]
            )

    def test_right_edge_trace_uses_unique_rows_and_rejects_ambiguous_hits(self):
        ids = np.zeros((4, 12), dtype=int)
        ids[:, 5:9] = 1
        points = [[8, 0], [8, 3]]
        trace = ["hip", 1, points, "x"]
        v = {"objects": {"hip": ["beam"]}, "beam_traces": [trace]}
        self.assertFalse(beam_traces(ids, v)[0])
        ids[3, 8:10] = [0, 1]
        errors, measured = beam_traces(ids, v)
        self.assertEqual(errors[0]["observed"], [7, 9])
        self.assertEqual(measured["hip"]["samples"], [[0, 8, 8], [3, 8, None]])
        for samples, axis in [
            (points, "z"),
            ([[8, 0], [6, 0]], "x"),
            ([[8, 0], [11, 1]], "x"),
            ([[8, 0], [8, 4]], "x"),
        ]:
            v["beam_traces"] = [["hip", 1, samples, axis]]
            with self.assertRaisesRegex(ValueError, "Invalid beam trace"):
                beam_traces(ids, v)

    def test_return_outline_includes_both_cuts_with_separate_reviewers(self):
        view = activate(observations(13), {}, "shell")
        jobs = inspect_pieces(view)
        wall = jobs["photo-13/p13.return"]["scores"]
        self.assertFalse(wall["occluded"])
        self.assertGreater(wall["coverage"], 0.99)
        self.assertTrue(jobs["photo-13/bedroom.returnEnd"]["visible"])
        mark = next(m for m in view["marks"] if m.get("id") == "p13.return")
        mark["include"] = []
        self.assertTrue(
            inspect_pieces(view)["photo-13/p13.return"]["scores"]["occluded"]
        )

    def test_bedroom_corner_tracks_headwall_and_east_wall_at_nine_heights(self):
        v = activate(observations(12), {}, "shell")
        label = "Headwall beside the bath"
        samples = inspect_shell(v)["faceEdges"][label]["samples"]
        self.assertEqual(len(samples), 9)
        self.assertTrue(all(abs(x - actual) <= 1 for x, _, actual, _ in samples))
        # The old corner still formed a closed room but missed the photo.
        v["objects"]["bedroom.eastWall"][1] = 10.45
        v["objects"]["bedroom.eastWall"][6] = 0.1
        v["objects"]["bedroom.headwall"][1] = 8.2625
        v["objects"]["bedroom.headwall"][4] = 4.275
        faults = inspect_shell(v)["profileErrors"]
        self.assertEqual(sum(f["label"].startswith(label) for f in faults), 9)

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
        views = {}
        for i in (1, 12, 13):
            v = activate(observations(i), {}, "shell")
            views[i] = v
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
        key = "bedroom.westRoof"
        _, exterior, _ = roof_surface(views[1]["objects"][key])
        for i in (12, 13):
            corners, ceiling, _ = roof_surface(views[i]["objects"][key])
            self.assertLess(max(abs(exterior(corners) - ceiling(corners))), 0.045)
        self.assertFalse(shared_roof_conflicts(views)[1])
        views[1]["objects"][key][8] = 22.05
        self.assertIn(key, shared_roof_conflicts(views)[1])

    def test_header_contact_does_not_excuse_a_detached_eave(self):
        v = activate(observations(1), {}, "shell")
        self.assertFalse(eave_errors(v))
        eave = v["objects"]["pool.eave"]
        # A vertical offset on a pitched strip opened a hidden 12 mm gap.
        eave[1:4] = [5.248640794987, 2.954515297581, -2.264442340927]
        result = inspect_shell(v)
        self.assertFalse(result.get("detached"))
        self.assertFalse(result["pixels"])
        faults = [e["label"] for e in result["profileErrors"]]
        for key in ("main.roof1", "bedroom.westRoof"):
            self.assertIn(f"Incomplete eave contact pool.eave with {key}", faults)

    def test_eave_rejects_short_or_missing_panels_and_a_trimmed_corner(self):
        v = activate(observations(1), {}, "shell")
        panel = v["objects"]["bedroom.westRoof"]
        panel[6] -= 0.01
        self.assertIn(
            "Incomplete run along pool.eave", [e["label"] for e in eave_errors(v)]
        )
        panel[6] += 0.01
        panel.extend([-1, 0, 0, 5.32])
        self.assertTrue(eave_errors(v))
        del v["objects"]["bedroom.westRoof"]
        self.assertTrue(eave_errors(v))
        v["eave_runs"] = [["pool.eave", "main.roof1", "main.roof1"]]
        with self.assertRaisesRegex(ValueError, "Invalid eave run"):
            eave_errors(v)

    def test_white_fascia_measurements_stop_where_the_soffit_starts(self):
        view = activate(observations(1), {}, "shell")
        camera, ids, _ = render_shell(view)
        errors, traces = face_edges(ids, view, camera)
        self.assertFalse(errors)
        top, lower = traces.values()
        self.assertEqual([len(row["samples"]) for row in [top, lower]], [35, 22])
        tops = {x: last for _, x, _, last in top["samples"]}
        for trace in traces.values():
            self.assertEqual(trace["owners"], ["pool.eave"])
            self.assertLessEqual(max(abs(a - b) for a, _, b, _ in trace["samples"]), 3)
        for _, x, y, _ in lower["samples"]:
            self.assertEqual(tops[x] + 1, y)
        # Both sides of the crease belong to the same object. Replace
        # just the front by underside triangles. An ID check would pass.
        x = 1000
        y = tops[x] + 1
        self.assertEqual(ids[y - 1, x], ids[y, x])
        camera.hits[:y, x][ids[:y, x] == ids[y, x]] = camera.hits[y, x]
        errors, _ = face_edges(ids, view, camera)
        self.assertEqual(
            [e["label"] for e in errors],
            [
                "Fascia below shingles at column 1000",
                "Fascia above soffit at column 1000",
            ],
        )
        with self.assertRaisesRegex(ValueError, "Invalid fascia"):
            face_edges(ids, view)

    def test_far_rake_needs_its_own_upper_silhouette_and_near_hip_needs_the_turn(self):
        v = activate(observations(1), {}, "shell")
        key = "pool.farRake"
        _, ids, _ = render_shell(v)
        errors, measured = beam_traces(ids, v)
        self.assertFalse(errors)
        self.assertEqual(measured[key]["edge"], "top")
        self.assertEqual(len(measured[key]["samples"]), 7)
        ids[ids == list(v["objects"]).index(key) + 1] = 0
        self.assertEqual(len(beam_traces(ids, v)[0]), 7)
        slope = v["objects"]["pool.upperSlope"]
        del slope[-4:]
        errors = inspect_shell(v)["profileErrors"]
        self.assertIn("Sky above near hip", {e["label"] for e in errors})

    def test_stacked_wall_sections_must_not_overlap_the_header(self):
        o = activate(observations(10), {}, "shell")["objects"]
        self.assertFalse(physical_errors(o))
        for key in ("dining.wall", "dining.corner", "terrace.pier", "terrace.pierM"):
            o[key][5] += 0.36
            self.assertEqual(set(physical_errors(o)), {key, "terrace.header"})
            o[key][5] -= 0.36
        o["p10.kitchenHead"][2] -= 0.04
        self.assertEqual(set(physical_errors(o)), {"kitchen.east", "p10.kitchenHead"})

    def test_shared_members_reject_collisions_unlocks_and_local_overrides(self):
        from unittest.mock import patch

        for case, message in (
            ("collision", "must lock"),
            ("unknown", "must lock"),
            ("unlock", "must lock"),
            ("override", "Local override"),
        ):
            spec = yaml.safe_load((ROOT / "10.yaml").read_text())
            shared = yaml.safe_load((ROOT / "shared/kitchen.yaml").read_text())
            if case == "collision":
                shared["aliases"][10]["p08.hip"] = "main.roof1"
            elif case == "unknown":
                shared["aliases"][10]["missing"] = "unmapped"
            elif case == "unlock":
                spec["stages"]["fixed"].remove("main.roof1")
            else:
                for row in spec["objects"].values():
                    if row[0] == "main.roof1":
                        row[1:] = shared["objects"]["main.roof1"]
            with (
                self.subTest(case=case),
                patch.object(yaml, "safe_load", side_effect=[spec, shared]),
                self.assertRaisesRegex(ValueError, message),
            ):
                observations(10)

    def test_upper_right_crop_requires_both_rafters_in_both_views(self):
        for i, first, counts in [
            (8, "p08.westNear", (8, 19)),
            (10, "view10.rafter6", (3, 2)),
        ]:
            view = activate(observations(i), {}, "shell")
            ids = render_shell(view)[1]
            errors, traces = beam_traces(ids, view)
            self.assertFalse(errors)
            keys = [first, "view10.rafter7"]
            for key, n in zip(keys, counts, strict=True):
                samples = traces[key]["samples"]
                self.assertEqual(len(samples), n)
                self.assertLessEqual(
                    max(abs(y - actual) for x, y, actual in samples), 2
                )
            # Even a filled silhouette cannot replace a missing member.
            a, b = [list(view["objects"]).index(k) + 1 for k in keys]
            ids[ids == b] = a
            errors, _ = beam_traces(ids, view)
            self.assertEqual(sum(e["expected"] == keys[1] for e in errors), counts[1])

    def test_ridge_reviewer_gets_finished_hip_endpoint_and_support_result(self):
        from shell_reviewer import piece_token, request

        view = activate(observations(8), {}, "shell")
        jobs = {j["owner"]: j for j in inspect_pieces(view).values()}
        ridge = "roof.ridge"

        def evidence():
            packet = request(view, jobs, ridge, None)
            (hip,) = [
                row for row in packet["supported_ends"] if row[0] == "p08.hipBeam2"
            ]
            return hip, piece_token("photo", packet)

        hip, token = evidence()
        self.assertEqual(hip[1], "high")
        self.assertTrue(hip[3])
        self.assertAlmostEqual(hip[2][2], 6.067, places=3)
        jobs[ridge]["geometry"][6] -= 0.05
        hip, moved = evidence()
        self.assertFalse(hip[3])
        self.assertNotEqual(token, moved)

    def test_both_owners_receive_the_same_underside_point(self):
        from shell_reviewer import add_joint_evidence, request

        view = activate(observations(8), {}, "shell")
        jobs = {j["owner"]: j for j in inspect_pieces(view).values()}
        for key, support in [
            ("view10.rafter7", "roof.ridge"),
            ("kitchen.crossbeam", "p10.kitchenTie"),
        ]:
            member = request(view, jobs, key, None)
            add_joint_evidence(member)
            high, low = member["underside_ends"]
            self.assertEqual(high[:2], ["high", support])
            self.assertTrue(high[3] and low[3])
            packet = request(view, jobs, support, None)
            self.assertIn([key, "high", *high[2:]], packet["supported_ends"])
            if key == "view10.rafter7":
                self.assertAlmostEqual(high[2][1], 4.626)
                self.assertAlmostEqual(
                    jobs[support]["geometry"][2] + jobs[support]["geometry"][5], 4.69631
                )

    def test_living_and_kitchen_share_finished_geometry_including_aliases(self):
        views = {i: activate(observations(i), {}, "shell") for i in (8, 10)}

        def shared(view):
            return {
                identity: view["objects"][key]
                for key, identity in view["shared_members"].items()
            }

        self.assertEqual(len(shared(views[8])), 46)
        self.assertEqual(shared_member_conflicts(views), {8: {}, 10: {}})
        # Hip and main roof cuts may be listed in either order. Compare the
        # actual assembled vertices as well as the transform and cut checks.
        from shell_connectivity import solid

        for identity, row in shared(views[8]).items():
            peer = shared(views[10])[identity]
            self.assertEqual(row[:9], peer[:9])
            np.testing.assert_allclose(
                sorted(map(tuple, solid(tuple(row))[0].round(8))),
                sorted(map(tuple, solid(tuple(peer))[0].round(8))),
                rtol=0,
                atol=1e-8,
                err_msg=identity,
            )
        self.assertEqual(
            views[8]["objects"]["p08.hip"], views[10]["objects"]["p10.rearHip"]
        )
        self.assertEqual(shared_roof_conflicts(views), {8: {}, 10: {}})
        hip = views[10]["objects"]["p10.rearHip"]
        hip[9:13], hip[13:17] = hip[13:17], hip[9:13]
        self.assertNotIn("p08.hip", shared_member_conflicts(views)[8])
        hip[12] += 0.015
        self.assertIn("p08.hip", shared_member_conflicts(views)[8])
        self.assertIn("p10.rearHip", shared_member_conflicts(views)[10])

    def test_different_bends_are_reported_even_when_both_faces_are_solid(self):
        from copy import deepcopy

        from reconcile import translated

        a, b = "kitchen.crossbeam", "p10.kitchenTie"
        first = activate(observations(8), {}, "shell")
        second = deepcopy(first)
        second["photo"] = 10
        second["beam_miters"] = [[b, a]]
        views = {8: first, 10: second}
        self.assertFalse(shared_member_conflicts(views)[8])
        for k in (a, b):
            second["objects"][k] = translated(second["objects"][k], [0, 0.1, 0])
        conflicts = shared_member_conflicts(views)
        for i, view in views.items():
            self.assertEqual(set(conflicts[i]), {a, b})
            (guide,) = conflicting_edges(view, views, conflicts[i])
            self.assertTrue(guide["joint"])
            self.assertAlmostEqual(guide["millimetres"], 100)
            self.assertGreater(guide["pixels"], 10)

    def test_living_header_cannot_expose_a_rear_rafter_between_samples(self):
        from shell_quality import beam_faces

        v = activate(observations(10), {}, "shell")
        ids = render_shell(v)[1]
        label = "Header above the oven"
        self.assertEqual(beam_faces(ids, v)[1][label]["wrong"], 0)
        ids[263, 600] = list(v["objects"]).index("p10.hipRafter4") + 1
        errors, measured = beam_faces(ids, v)
        self.assertEqual(measured[label]["wrong"], 1)
        self.assertEqual(errors[0]["first"], [600, 263])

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

    def test_kitchen_brace_crossbeam_and_short_rafters_need_support(self):
        o = activate(observations(8), {}, "shell")["objects"]
        self.assertFalse(physical_errors(o))
        for beam, support in [
            ("kitchen.crossbeam", "p10.kitchenTie"),
            ("p10.kitchenTie", "p08.hipRafter5"),
            ("p10.kitchenTie", "kitchen.crossbeam"),
            ("kitchen.crossbeam", "kitchen.east"),
            ("p08.hipBrace", "p08.hipRafter3"),
            ("p08.hipBrace", "kitchen.crossbeam"),
            ("p08.hipRafter1", "p08.hip"),
        ]:
            partial = o.copy()
            del partial[support]
            self.assertIn(beam, physical_errors(partial))
        o["p08.hipRafter1"][2] += 0.2
        self.assertIn("p08.hipRafter1", physical_errors(o))

    def test_kitchen_bar_must_turn_at_the_tie_and_end_behind_the_hip(self):
        from geometry_quality import beam_bearings
        from shell_connectivity import disconnected

        v = activate(observations(8), {}, "shell")
        o = v["objects"]
        result = inspect_shell(v)
        self.assertFalse(result["profileErrors"])
        self.assertEqual(
            [r[-1] for r in result["beamJoins"]], [76, 337, 451, 335, 176, 180, 177]
        )
        for key, count in (("kitchen.crossbeam", 8), ("p10.kitchenTie", 5)):
            samples = [abs(y - b) for _, y, b, k in result["measuredBeams"] if k == key]
            self.assertEqual(len(samples), count)
            self.assertLessEqual(max(samples), 2)
        # The original bar touched two solids yet projected a free end into
        # the dining slope. Both contact alone and a generic roof mask passed.
        del o["p10.kitchenTie"]
        cross = o["kitchen.crossbeam"] = [
            "beam",
            11.302,
            4.021,
            6.2589812,
            3.4173508,
            0.095,
            0.105,
            5.0812104,
            -3.9095435,
        ]
        o["p08.hipBrace"] = [
            "beam",
            11.063,
            4.0905,
            7.15,
            1.7436757,
            0.114,
            0.084,
            -89.8024291,
            3.7156929,
        ]
        self.assertFalse(disconnected(o))
        self.assertEqual(
            len(
                beam_bearings(
                    cross, {k: o[k] for k in ("kitchen.east", "kitchen.rafter7")}
                )
            ),
            2,
        )
        self.assertIn("kitchen.crossbeam", physical_errors(o))
        labels = {e["label"] for e in inspect_shell(v)["profileErrors"]}
        self.assertTrue({"Crossbeam to angled tie", "Tie behind dining hip"} <= labels)

    def test_tie_needs_a_second_bearing_and_a_matching_lower_edge(self):
        v = activate(observations(10), {}, "shell")
        key = "p10.kitchenTie"
        rows = inspect_shell(v)["measuredBeams"]
        offsets = [abs(y - b) for _, y, b, k in rows if k == key]
        self.assertEqual(len(offsets), 5)
        self.assertLessEqual(max(offsets), 1)
        # The previous tie reached the crossbeam but stopped between rafters.
        v["objects"][key][1:] = [9.567, 3.778, 6.16, 2.54, 0.215, 0.1, 0, 13.36]
        self.assertEqual(set(physical_errors(v["objects"])), {key, "kitchen.crossbeam"})
        self.assertTrue(inspect_shell(v)["profileErrors"])

    def test_living_return_and_office_caps_meet_the_common_roof(self):
        v = activate(observations(10), {}, "shell")
        objects = v["objects"]
        self.assertFalse(wall_gaps(objects, v["wall_runs"]))
        for k in (
            "p04.returnGable",
            "p10.benchTop",
            "p10.officeTop",
            "view10.consolewall",
            "entry.gable",
            "p10.officeGable",
        ):
            partial = objects.copy()
            del partial[k]
            self.assertTrue(wall_gaps(partial, v["wall_runs"]), k)
        objects["p04.returnGable"][8] = 180
        self.assertTrue(wall_gaps(objects, v["wall_runs"]))

    def test_hidden_rafters_must_stay_on_their_side_of_the_return(self):
        v = activate(observations(8), {}, "shell")
        baseline = inspect_shell(v)
        for key in ("roof.east-2", "roof.east-1"):
            beam = v["objects"][key]
            original = beam.copy()
            beam[4], beam[7], beam[8] = 2.5929532, -17.9523243, -6.6730407
            self.assertEqual(inspect_shell(v), baseline)
            self.assertEqual(
                set(physical_errors(v["objects"])), {key, "p04.returnGable"}
            )
            beam[:] = original

    def test_rafter_seats_need_the_lower_end_and_a_visible_transition(self):
        from shell_connectivity import contact, disconnected
        from shell_quality import beam_joins

        v = activate(observations(8), {}, "shell")
        o = v["objects"]
        ids = render_shell(v)[1]
        self.assertFalse(beam_joins(ids, v)[0])
        # A single intervening surface interrupts the join in projection.
        for label, x, _, _, key, support, mode in v["beam_joins"][-3:]:
            self.assertEqual(mode, "inferred_seat")
            gap = ids.copy()
            y = next(row[-1] for row in beam_joins(ids, v)[1] if row[0] == label)
            gap[y, x] = list(o).index("main.roof2") + 1
            self.assertEqual([e["label"] for e in beam_joins(gap, v)[0]], [label])
        # The last rafter can still graze the bar while its foot misses.
        o[key][3] -= 0.04
        self.assertTrue(contact(tuple(o[key]), tuple(o[support]))[0])
        self.assertFalse(disconnected(o))
        self.assertEqual(beam_joins(ids, v)[0][0]["observed"], "Missing rafter seat")

    def test_kitchen_needs_all_five_east_runs_above_the_bar(self):
        from shell_connectivity import disconnected

        v = activate(observations(8), {}, "shell")
        c = inspect_shell(v)
        runs = [f"roof.east{i}" for i in range(1, 5)] + ["p08.eastEnd"]
        samples = [s for k in runs for s in c["beamTraces"][k]["samples"]]
        self.assertEqual(len(samples), 39)
        self.assertLessEqual(max(abs(y - projected) for _, y, projected in samples), 2)
        del v["objects"]["p08.eastEnd"]
        self.assertFalse(disconnected(v["objects"]))
        c = inspect_shell(v)
        self.assertEqual(c["pixels"], 0)
        self.assertIn(
            "Crossbeam below short rafter", [e["label"] for e in c["profileErrors"]]
        )

    def test_header_hides_rear_rafters_even_between_edge_probes(self):
        from shell_quality import beam_faces, beam_joins

        v = activate(observations(8), {}, "shell")
        o = v["objects"]
        ids = render_shell(v)[1]
        label, owners, points = v["beam_faces"][0]
        self.assertEqual(beam_faces(ids, v)[1][label]["wrong"], 0)
        # This ray hit the fourth rear rafter through the old shallow header.
        # End and edge samples alone still pass when the hole reopens.
        self.assertNotIn(379, [x for x, _, _ in points])
        self.assertIn(list(o)[ids[143, 379] - 1], owners)
        ids[143, 379] = list(o).index("p08.hipRafter4") + 1
        self.assertFalse(beam_joins(ids, v)[0])
        errors, measured = beam_faces(ids, v)
        self.assertEqual(measured[label]["wrong"], 1)
        self.assertEqual(errors[0]["first"], [379, 143])
        self.assertEqual(errors[0]["observed"], "p08.hipRafter4")

    def test_invalid_beam_face_bands_are_rejected(self):
        from shell_quality import beam_faces

        for columns in (
            [[0, 0, 0]],
            [[0, 0, 0], [0, 1, 2]],
            [[0, 0, 0], [2, 2, 1]],
            [[0, 0, 1], [3, 1, 2]],
        ):
            with self.assertRaisesRegex(ValueError, "Invalid beam face"):
                beam_faces(
                    np.ones((3, 3)),
                    {"objects": {}, "beam_faces": [["header", ["a"], columns]]},
                )

    def test_short_east_rafter_needs_both_contact_and_a_continuous_projection(self):
        from shell_connectivity import contact
        from shell_quality import beam_joins

        v = activate(observations(8), {}, "shell")
        o = v["objects"]
        key, support = "p08.eastEnd", "kitchen.crossbeam"
        label = "Short east rafter above header"
        self.assertTrue(contact(tuple(o[key]), tuple(o[support]))[0])
        ids = render_shell(v)[1]
        self.assertFalse(beam_joins(ids, v)[0])
        gap = ids.copy()
        gap[152, 335] = list(o).index("main.roof2") + 1
        self.assertEqual([e["label"] for e in beam_joins(gap, v)[0]], [label])
        # Keep the same apparent joint but move the solid off its support.
        o[key][3] -= 0.2
        self.assertFalse(contact(tuple(o[key]), tuple(o[support]))[0])
        self.assertEqual(beam_joins(ids, v)[0][0]["observed"], "Missing 3D contact")

    def test_third_rear_rafter_cannot_stop_short_behind_the_header(self):
        from shell_connectivity import contact

        v = activate(observations(8), {}, "shell")
        o = v["objects"]
        key, support = "p08.hipRafter3", "kitchen.crossbeam"
        self.assertTrue(contact(tuple(o[key]), tuple(o[support]))[0])
        # A shortened rafter can still pass the roof check. Even a closed
        # projection cannot excuse a gap between the two named solids.
        o[key] = [
            "beam",
            11.04,
            4.274159498,
            7.407269641,
            1.2914599,
            0.13,
            0.072,
            -90,
            -13.4957333,
        ]
        self.assertFalse(physical_errors(o))
        self.assertFalse(contact(tuple(o[key]), tuple(o[support]))[0])
        self.assertEqual(
            [e["label"] for e in inspect_shell(v)["profileErrors"]],
            [f"{key} high end"],
        )

    def test_first_short_rafter_reaches_behind_crossbeam(self):
        v = activate(observations(8), {}, "shell")
        o = v["objects"]
        key = "p08.hipRafter1"
        self.assertFalse(inspect_shell(v)["profileErrors"])
        o[key] = [
            "beam",
            12.4027565,
            4.28977,
            7.706807,
            0.7033408,
            0.118,
            0.072,
            -71.8405095,
            -11.9094194,
        ]
        self.assertFalse(physical_errors(o))
        errors = inspect_shell(v)["profileErrors"]
        self.assertEqual(
            {e["label"] for e in errors},
            {
                "p08.hipRafter1 high end",
                "Beam edge at (244, 193)",
                "Beam edge at (247, 200)",
                "p08.hipRafter1 edge at (244, 193)",
                "p08.hipRafter1 edge at (247, 200)",
            },
        )

    def test_brace_trace_requires_the_assigned_timber_in_both_photos(self):
        for i, n, max_error in ((8, 8, 1), (10, 7, 1)):
            view = activate(observations(i), {}, "shell")
            owner = f"p{i:02}.hipBrace"
            _, ids, _ = render_shell(view)
            errors, traces = beam_traces(ids, view)
            self.assertFalse(errors)
            rows = traces[owner]["samples"]
            self.assertEqual(len(rows), n)
            self.assertEqual(max(abs(y - actual) for _, y, actual in rows), max_error)
            # Another timber in exactly the same pixels must fail.
            index = list(view["objects"]).index
            ids[ids == index(owner) + 1] = index("kitchen.crossbeam") + 1
            errors, traces = beam_traces(ids, view)
            self.assertEqual(sum(e["expected"] == owner for e in errors), n)
            if i == 10:
                # Merging IDs also erases the last surveyed crossbeam edge.
                self.assertIn(
                    "kitchen.crossbeam edge at (609, 276)", [e["label"] for e in errors]
                )
            self.assertTrue(
                all(actual is None for _, _, actual in traces[owner]["samples"])
            )

    def test_short_kitchen_rafters_follow_their_full_visible_edges(self):
        v = activate(observations(8), {}, "shell")
        c = inspect_shell(v)
        self.assertFalse(c["profileErrors"])
        hits = {x: key for x, _, _, key in c["measuredBeams"]}
        for x in (244, 247, 250, 253, 255, 268):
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

    def test_wc_edges_report_actual_floor_visibility_to_the_return_reviewer(self):
        from shell_reviewer import request

        view = activate(observations(14), {}, "shell")
        cov = inspect_shell(view)
        view["measured_faces"] = cov["faceEdges"]
        jobs = {j["owner"]: j for j in inspect_pieces(view).values()}
        for key in ["bathC.westWall", "bathC.cistern", None]:
            packet = request(view, jobs, key, None)
            edge = packet["measured_faces"]["WC partition beside floor"]
            self.assertEqual(edge["owners"], ["bathC.cistern", "bathC.floor"])
            for x, y in [(630, 590), (605, 640)]:
                (sample,) = [p for p in edge["samples"] if p[1] == y]
                self.assertLessEqual(sample[2], x)
                self.assertGreaterEqual(sample[3], x)

    def test_wc_face_band_rejects_a_protruding_base_and_intervening_wall(self):
        from shell_quality import face_edges

        view = activate(observations(14), {}, "shell")
        ids = render_shell(view)[1]
        self.assertFalse(face_edges(ids, view)[0])
        wall = list(view["objects"]).index("bathC.westWall") + 1
        ids[590, 623] = wall
        errors, edges = face_edges(ids, view)
        self.assertEqual(edges["WC partition beside floor"]["samples"][2][-1], 622)
        # The partition edge is still correct, but the separate floor
        # profile also checks every ray through to the right-hand crop.
        self.assertFalse(errors)
        ids[590, 599:610] = wall
        self.assertEqual(
            face_edges(ids, view)[0][0]["label"], "WC partition beside floor at row 590"
        )
        panel = view["objects"]["bathC.westWall"]
        saved = panel[3:5]
        panel[3:5] = [0.83, 1.62]
        blocked = {e["label"] for e in inspect_shell(view)["profileErrors"]}
        self.assertIn("Floor beyond west return", blocked)
        self.assertIn("Floor beside WC base", blocked)
        panel[3:5] = saved
        view["objects"]["bathC.plinth"] = [
            "box",
            49.03,
            0,
            0.6825,
            1.035,
            0.09,
            0.38,
            90,
            0,
        ]
        labels = [e["label"] for e in inspect_shell(view)["profileErrors"]]
        self.assertIn("WC base beside floor at row 655", labels)

    def test_diagonal_face_can_cross_several_surfaces_but_not_a_hole(self):
        from shell_quality import face_edges

        ids = np.array([[1, 1, 3, 3], [2, 2, 2, 3]])
        view = {
            "objects": {"roof": [], "rafter": [], "wall": []},
            "face_edges": [["slope", None, "wall", 0, [[2, 0], [3, 1]]]],
        }
        errors, edges = face_edges(ids, view)
        self.assertFalse(errors)
        self.assertEqual(edges["slope"]["owners"], ["wall"])
        for invalid in (0, 3):
            ids[1, 2] = invalid
            self.assertEqual(face_edges(ids, view)[0][0]["label"], "slope at row 1")

    def test_dining_partition_matches_both_edges_down_to_the_skirting(self):
        view = activate(observations(4), {}, "shell")
        c = inspect_shell(view)
        samples = c["faceEdges"]["Bench shoulder above office"]["samples"]
        self.assertEqual(len(samples), 9)
        self.assertTrue(all(abs(u - x) <= 2 for x, _, u, _ in samples))
        for trace in c["sharedTraces"]:
            self.assertGreaterEqual(len(trace["samples"]), 3)
            for x, _, tolerance, u, seen in trace["samples"]:
                self.assertTrue(seen)
                self.assertLessEqual(abs(x - u), tolerance)
        # Replaying the previous camera shifts both wall faces by one
        # thickness. Coverage still looks plausible in isolation.
        view["pose"][2] += 0.177
        labels = {r["label"] for r in inspect_shell(view)["profileErrors"]}
        self.assertIn("Bench wall facing the office", labels)
        self.assertIn("Bench wall facing the entrance", labels)

    def test_face_edges_require_one_transition_per_row(self):
        from shell_quality import face_edges

        ids = np.array([[1, 2, 1, 2], [1, 1, 2, 2]])
        view = {
            "objects": {"left": [], "right": []},
            "face_edges": [["edge", "left", "right", 1, [[2, 0], [2, 1]]]],
        }
        errors, edges = face_edges(ids, view)
        self.assertEqual(errors[0]["observed"], [1, 3])
        self.assertEqual(edges["edge"]["samples"], [[2, 0, None, None], [2, 1, 2, 3]])
        view["face_edges"][0][-1][1][1] = 0
        with self.assertRaisesRegex(ValueError, "Invalid face edge"):
            face_edges(ids, view)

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
        # Replay that camera as well as the original recess.
        view["pose"] = initial([6.24, 1.34, 6.614, 8.58298, 1.11685, 2.19694, 74.622])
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
        # Keep both false piers at their original depth relative to the
        # lens after the Dining survey moved by one wall thickness.
        for width in (1.02, 0.16):
            view["objects"]["phantom"] = [
                "panel",
                11.28,
                0.11,
                3.52 - 0.177,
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

    def test_hidden_dining_peak_cannot_pierce_the_hip(self):
        v = activate(observations(4), {}, "shell")
        o = v["objects"]
        gable = o["entry.upper"]
        cap = o["p04.officeCap"]
        crown = o["p04.officeCrown"]
        self.assertAlmostEqual(gable[3] - gable[4] / 2, crown[3] + crown[4] / 2)
        self.assertAlmostEqual(crown[3] - crown[4] / 2, cap[3] + cap[4] / 2)
        for row in (gable, cap):
            self.assertAlmostEqual(row[2] + row[5], crown[2] + crown[5])
        self.assertFalse(gable_piercings(o))
        cap[5] += 0.095
        self.assertFalse(inspect_shell(v)["profileErrors"])
        self.assertIn("46.6 mm", gable_piercings(o)["p04.officeCap"][0])

    def test_gable_must_cross_both_faces_inside_the_finished_roof(self):
        gable = ["gable", 0, 1, 0, 2, 2.05, 0.1, 0, 0]
        roof = ["roof", 0, 2.9, 0, 4, 0.1, 3, 0, 0]
        objects = {"peak": gable, "slope": roof}
        self.assertIn("50.0 mm", gable_piercings(objects)["peak"][0])
        gable[5] = 1.95
        self.assertFalse(gable_piercings(objects))
        gable[5] = 2.05
        roof[1] = 1.5
        self.assertFalse(gable_piercings(objects))
        roof[1] = 0
        roof.extend([-1, 0, 0, 0])
        self.assertFalse(gable_piercings(objects))

    def test_pool_rear_silhouette_needs_both_ends_at_different_heights(self):
        v = activate(observations(1), {}, "shell")
        o = v["objects"]
        self.assertFalse(inspect_shell(v)["profileErrors"])
        base = o["yard.rearBuilding"]
        cap = o.pop("yard.rearCap")
        self.assertAlmostEqual(base[2] + base[5], cap[2])
        self.assertEqual(
            [base[j] for j in (1, 3, 4, 6)], [cap[j] for j in (1, 3, 4, 6)]
        )
        # A flat roof through the midpoint passes the central facade probe.
        base[5] += cap[5] / 2
        errors = {e["label"] for e in inspect_shell(v)["profileErrors"]}
        self.assertIn("Sky at rear facade left", errors)
        self.assertIn("Rear facade right", errors)
        self.assertNotIn("Stepped rear facade", errors)

    def test_pool_lower_wing_silhouette_and_liner_fit(self):
        v = activate(observations(1), {}, "shell")
        o = v["objects"]
        liner = o["pool.tileS"]
        for side, sign in (("pool.tileW", -1), ("pool.tileE", 1)):
            wall = o[side]
            self.assertAlmostEqual(
                liner[1] + sign * liner[4] / 2, wall[1] - sign * wall[4] / 2
            )
        self.assertFalse(inspect_shell(v)["profileErrors"])
        wing_height = o["yard.rearWing"][5]
        o["yard.rearWing"][5] = 5.7
        errors = {e["label"] for e in inspect_shell(v)["profileErrors"]}
        self.assertIn("Lower wing left end", errors)
        self.assertIn("Lower wing by tall facade", errors)
        o["yard.rearWing"][5] = wing_height + 0.18
        errors = {e["label"] for e in inspect_shell(v)["profileErrors"]}
        self.assertIn("Sky above lower wing", errors)

    def test_garden_wall_cannot_borrow_the_facade_behind_it(self):
        view = activate(observations(1), {}, "shell")

        def samples():
            return inspect_shell(view)["beamTraces"]["yard.wall"]["samples"]

        self.assertEqual(len(samples()), 7)
        self.assertLessEqual(max(abs(y - actual) for x, y, actual in samples()), 1)
        view["objects"]["yard.wall"][5] = 2.1
        self.assertTrue(all(actual is None for x, y, actual in samples()))

    def test_pool_waterline_preserves_tiles_along_both_sides(self):
        v = activate(observations(1), {}, "shell")
        self.assertFalse(inspect_shell(v)["profileErrors"])
        v["objects"]["pool.water"][2] += 0.055
        errors = {e["label"] for e in inspect_shell(v)["profileErrors"]}
        self.assertIn("Far tile at x180", errors)
        self.assertIn("Side tile at x650", errors)

    def test_grille_needs_full_contact_even_when_soffit_closes_the_image(self):
        v = activate(observations(7), {}, "shell")
        o = v["objects"]
        self.assertFalse(wall_gaps(o, v["wall_runs"]))
        for key, field, delta in [
            ("entry.beam", 8, 0.15),
            ("entry.beam", 2, -0.005),
            ("shell.grilleBase", 4, -0.01),
            ("shell.grilleBase", 7, 180),
            ("shell.grille", 6, -0.01),
        ]:
            with self.subTest(key=key, field=field):
                old = o[key][field]
                o[key][field] += delta
                self.assertEqual(wall_gaps(o, v["wall_runs"])[0][-1], "beam")
                o[key][field] = old
        del o["shell.grilleBase"]
        coverage = inspect_shell(v)
        self.assertFalse(coverage["pixels"] or coverage.get("detached"))
        self.assertEqual(coverage["wallGaps"][0][-1], "beam")

    def test_entrance_rafters_have_opposite_signed_offsets(self):
        v = activate(observations(7), {}, "shell")
        rows = inspect_shell(v)["measuredBeams"]
        self.assertEqual(len(rows), 28)
        hip = [
            (x, abs(actual - y)) for x, y, actual, key in rows if key == "p07.hipbeam"
        ]
        self.assertEqual(len(hip), 14)
        self.assertEqual((min(x for x, _ in hip), max(x for x, _ in hip)), (4, 240))
        self.assertLessEqual(max(error for _, error in hip), 4)
        by_owner = {key: actual - y for _, y, actual, key in rows}
        self.assertGreater(by_owner["entry.short2"], 0)
        self.assertLess(by_owner["entry.short6"], 0)

    def test_only_incompatible_vertical_bands_require_new_camera_survey(self):
        view = activate(observations(8), {}, "shell")
        trace = view["shared_traces"][0]
        view["shared_traces"] = [trace]
        view["pose"] = initial([0, 1, 0, 0, 1, -1, 60])
        # Level camera, touching intervals. Survey location is irrelevant.
        trace["samples"] = [[40, 40, 3], [46, 690, 3]]
        self.assertFalse(camera_errors(view))
        trace["xz"] = [30, 100]
        trace["samples"].insert(1, [48, 280, 3])
        # One pixel of sampling uncertainty at either band admits x=44.
        self.assertFalse(camera_errors(view))
        trace["samples"][1][0] = 49
        self.assertIn("40 and 280", camera_errors(view)[trace["label"]])
        trace["samples"] = [[40, 40, 0], [40, 610, 0]]
        view["pose"][6] = 0.01
        self.assertTrue(camera_errors(view))
        view["pose"][4] = np.pi / 2
        self.assertIn("vanishing point", camera_errors(view)[trace["label"]])
        trace["kind"] = "strip"
        self.assertFalse(camera_errors(view))

    def test_survey_intersects_pixel_bands_on_common_plane(self):
        pose = initial([0, 1, 0, 0, 1, -1, 90])
        views = {i: {"pose": pose} for i in (8, 10)}
        check = {
            "label": "Corner",
            "plane": ["z", -4],
            "coordinate": "x",
            "photos": {8: [[630, 400], [640, 400]], 10: [[650, 420], [640, 420]]},
        }
        result = sightline_ranges(views, [check])
        self.assertFalse(result[8][0]["conflict"])
        self.assertAlmostEqual(result[8][0]["ranges"][10][0], 0)
        views[10] = {"pose": [0.01, *pose[1:]]}
        result = sightline_ranges(views, [check])
        self.assertTrue(result[8][0]["conflict"])
        self.assertEqual(result[8][0]["ranges"], result[10][0]["ranges"])
        check["plane"] = ["z", 4]
        with self.assertRaisesRegex(ValueError, "cannot see"):
            sightline_ranges(views, [check])

    def test_sightline_follows_the_actual_end_even_behind_infill(self):
        pose = initial([0, 1, 0, 0, 1, -1, 90])
        views = {i: {"pose": pose, "objects": {}} for i in (8, 10)}
        check = {
            "label": "End",
            "plane": ["z", -4],
            "coordinate": "x",
            "photos": {8: [[630, 400], [650, 400]], 10: [[640, 405], [645, 405]]},
            "positive_end": {8: "panel"},
        }

        def result():
            return sightline_ranges(views, [check])[8][0]

        self.assertTrue(result()["end"]["missing"])
        panel = ["panel", -1, 0, -4.05, 0.1, 3, 2, 90, 0]
        views[8]["objects"]["panel"] = panel
        self.assertFalse(result()["conflict"])
        self.assertEqual(result()["end"]["pixel"], [640.0, 400.0])
        panel[1] += 0.2
        self.assertTrue(result()["conflict"])
        panel[2] += 2
        self.assertTrue(result()["end"]["missing"])

    def test_rafter_survey_checks_the_finite_underside_at_the_wall(self):
        pose = initial([0, 1, 0, 0, 1, -1, 90])
        row = ["beam", 0, 1, -4, 2, 0.2, 0.08, 90, 0]
        views = {i: {"pose": pose, "objects": {"r": row.copy()}} for i in (8, 10)}
        check = {
            "label": "Rafter",
            "plane": ["z", -4],
            "coordinate": "y",
            "photos": {8: [[640, 424], [640, 429]], 10: [[640, 424], [640, 429]]},
            "column_tolerance": 4,
            "rafter": {8: "r", 10: "r"},
        }

        def result():
            return sightline_ranges(views, [check])[10][0]

        self.assertFalse(result()["conflict"])
        self.assertAlmostEqual(result()["end"]["value"], 1)
        beam = views[10]["objects"]["r"]
        beam[8] = 14
        beam[1] += 0.2
        self.assertTrue(result()["end"]["offColumn"])
        self.assertTrue(result()["conflict"])
        beam[1] -= 0.2
        beam[3] -= 0.5
        self.assertTrue(result()["conflict"])
        self.assertFalse(result()["end"]["missing"])
        beam[3] -= 1
        self.assertTrue(result()["end"]["missing"])
        beam[7] = 0
        self.assertTrue(result()["end"]["missing"])
        del check["rafter"][8]
        with self.assertRaisesRegex(ValueError, "Invalid rafter"):
            result()

    def test_joint_inside_local_band_must_also_fit_other_photo(self):
        pose = initial([0, 1, 0, 0, 1, -1, 90])
        views = {i: {"pose": pose, "objects": {}} for i in (8, 10)}
        views[8]["objects"]["wall"] = ["panel", -0.54, 0, -4, 1, 3, 0.1, 0, 0]
        check = {
            "label": "Edge",
            "plane": ["z", -4],
            "coordinate": "x",
            "photos": {8: [[630, 400], [650, 400]], 10: [[640, 405], [645, 405]]},
            "positive_end": {8: "wall"},
        }
        row = sightline_ranges(views, [check])[8][0]
        self.assertFalse(row["end"]["missing"])
        self.assertLess(row["ranges"][8][0], row["end"]["value"])
        self.assertLess(row["end"]["value"], row["ranges"][10][0])
        self.assertTrue(row["conflict"])

    def test_kitchen_rafters_and_passage_joint_in_both_views(self):
        views = {i: activate(observations(i), {}, "shell") for i in (8, 10)}
        checks = [
            c
            for c in yaml.safe_load(
                (PROP / "architecture/shell-sightlines.yaml").read_text()
            )
            if set(c["photos"]) == set(views)
        ]
        self.assertEqual(sum("rafter" in c for c in checks), 6)
        ranges = sightline_ranges(views, checks)
        for a, b in zip(ranges[8], ranges[10], strict=True):
            self.assertFalse(a["conflict"] or b["conflict"], a["label"])
            self.assertAlmostEqual(a["end"]["value"], b["end"]["value"], delta=0.001)
        for i, view in views.items():
            ids = render_shell(view)[1]
            for c in checks:
                if "rafter" not in c:
                    self.assertEqual(c["label"], "Floor behind the passage")
                    continue
                (x, y), (_, bottom) = c["photos"][i]
                dx = c["column_tolerance"]
                n = list(view["objects"]).index(c["rafter"][i]) + 1
                self.assertTrue(np.any(ids[y : bottom + 1, x - dx : x + dx + 1] == n))
        rows = inspect_shell(views[10])["measuredBeams"]
        offsets = [
            abs(y - b) for _, y, b, k in rows if k.startswith("p10.officeRafter")
        ]
        self.assertEqual(len(offsets), 15)
        self.assertLessEqual(max(offsets), 1)
        # Keep the model endpoints fixed but conceal them from the camera.
        views[8]["objects"]["screen"] = ["panel", 10, 0, 7, 20, 8, 0.1, 0, 0]
        blocked = sightline_ranges(views, checks)
        self.assertTrue(
            all(
                r["end"].get("occluded") and r["conflict"]
                for r in blocked[8]
                if "rafter" in r["label"]
            )
        )
        self.assertTrue(
            all(r["conflict"] for r in blocked[10] if "rafter" in r["label"])
        )

    def test_rear_passage_checks_both_edges_before_dispatch(self):
        labels = {
            "Rear passage facing the kitchen",
            "Rear passage facing the dining room",
        }
        for i in (8, 10):
            v = activate(observations(i), {}, "shell")
            coverage = inspect_shell(v)
            traces = [t for t in coverage["sharedTraces"] if t["label"] in labels]
            self.assertEqual(
                {tuple(t["xz"]) for t in traces}, {(7.82, 8.02), (8.695, 8.02)}
            )
            self.assertEqual(
                sum(len(t["samples"]) for t in traces), 13 if i == 8 else 14
            )
            self.assertTrue(all(row[4] for t in traces for row in t["samples"]))
            self.assertFalse(coverage["pixels"] or coverage["wallGaps"])
            self.assertFalse(coverage.get("cameraErrors") or coverage["profileErrors"])
            if i == 10:
                v["objects"]["shell.passage"][4] -= 0.025
                v["objects"]["kitchen.rear"][1] -= 0.045
                self.assertIn(
                    "Rear passage facing the kitchen",
                    [e["label"] for e in inspect_shell(v)["profileErrors"]],
                )
            # Replay the old Kitchen tilt even after a future recalibration.
            else:
                v["pose"] = initial(
                    [
                        7.478378,
                        1.3582629,
                        0.0546942,
                        8.1831638,
                        1.8863623,
                        5.9897079,
                        56.4267439,
                    ]
                )
                v["pose"][6] = np.deg2rad(-2.2184485)
                self.assertEqual(set(camera_errors(v)), labels)
                self.assertIn(
                    "7.91 px", camera_errors(v)["Rear passage facing the kitchen"]
                )
                self.assert_blocked(v)
                controls = yaml.safe_load((ROOT / "08.yaml").read_text())[
                    "camera_survey"
                ]
                centred = fit_survey(v, controls, shifted=False)
                # Sampling allows a vertical somewhere in the bands. The
                # measured 3D passage still misses the kitchen edge by 5.55 px.
                trial = inspect_shell(v | {"pose": centred})
                self.assertFalse(trial.get("cameraErrors"))
                self.assertIn(
                    "Rear passage facing the kitchen",
                    [e["label"] for e in trial["profileErrors"]],
                )
                shifted = fit_survey(v, controls, shifted=True)
                np.testing.assert_allclose(shifted, observations(8)["pose"], atol=0.001)
                restored = inspect_shell(v | {"pose": shifted})
                self.assertFalse(
                    restored.get("cameraErrors") or restored["profileErrors"]
                )
                self.assertEqual(len(v["pose"]), 7)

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

    def test_recess_behind_office_wall_must_close_at_adjacent_heights(self):
        view = activate(observations(4), {}, "shell")
        self.assertFalse(inspect_shell(view)["wallGaps"])
        # Restore both the incomplete wall and its old declared extent.
        # The source view and every declared wall run still look closed.
        view["objects"]["shell.entryCorner"][3:5] = [-0.245, 1.07]
        view["wall_runs"][-1][2] = -0.78
        self.assertFalse(wall_gaps(view["objects"], view["wall_runs"]))
        pose = list(view["pose"])
        c = inspect_shell(view)
        self.assertEqual(view["pose"], pose)
        self.assertEqual(c["pixels"], 0)
        self.assertEqual(c["wallGaps"][0]["offsetY"], 0.12)
        self.assertGreater(c["wallGaps"][0]["pixels"], 0)
        self.assert_blocked(view)

    def test_exposed_pixel_blocks_even_with_complete_walls(self):
        view = activate(observations(4), {}, "shell")
        roof = view["objects"].pop("main.roof1")
        self.assertTrue(wall_gaps(view["objects"], view["wall_runs"]))
        # Open the ceiling near the camera while retaining the bench gable seat.
        roof[3] -= 4.3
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

    def test_whole_floor_spans_must_survive_behind_infill(self):
        # The old slab ended at X=8.745 m. These counts come from intersecting
        # each native measurement ray with Y=0.11 at the current calibration.
        for i, missed in ((8, [11, 6]), (10, [3, 9, 11, 7])):
            v = activate(observations(i), {}, "shell")
            o = v["objects"]
            before = inspect_shell(v)
            self.assertFalse(before["profileErrors"])
            # The earlier slab touched the main floor and showed through a
            # small part of the annotation. Only the hidden strip was missing.
            key = "kitchen.passage.floor"
            o[key] = ["box", 8.22, 0, 9.69, 1.05, 0.11, 3.10, 0, 0]
            self.assertEqual(
                inspect_pieces(v)[f"photo-{i:02}/{key}"]["hiddenBy"], "shell.passage"
            )
            after = inspect_shell(v)
            self.assertFalse(after["pixels"])
            self.assertEqual([e["pixels"] for e in after["profileErrors"]], missed)
            self.assertTrue(
                all(
                    e["label"].startswith("Passage floor")
                    for e in after["profileErrors"]
                )
            )

    def test_floor_behind_infill_must_have_correct_level_owner_and_foreground(self):
        v = activate(observations(8), {}, "shell")
        o = v["objects"]
        span = v["wall_profiles"][0]
        self.assertEqual(len(span), 8)
        v["wall_profiles"] = [span]
        for field, wrong in [(5, 0.12), (6, "kitchen.rear"), (7, "main.floor")]:
            original = span[field]
            span[field] = wrong
            self.assertEqual(
                inspect_shell(v)["profileErrors"][0]["pixels"], span[3] - span[2] + 1
            )
            span[field] = original
        del o["shell.passage"]
        self.assertIn(span[0], {e["label"] for e in inspect_shell(v)["profileErrors"]})
        with self.assertRaisesRegex(ValueError, "Invalid floor"):
            floor_guides(v, [span[:-1]])

    def test_hidden_floor_requires_the_declared_wall(self):
        view = activate(observations(8), {}, "shell")
        key = "photo-08/kitchen.passage.floor"
        self.assertEqual(inspect_pieces(view)[key]["hiddenBy"], "shell.passage")
        mark = next(m for m in view["marks"] if m["agent"] == key)
        mark["behind"] = "shell.terraceN"
        self.assertIn("No visible surface", inspect_pieces(view)[key]["flags"])
