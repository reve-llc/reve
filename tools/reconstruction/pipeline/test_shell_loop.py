"""Exercise the Stage 1 comparison without a model or browser."""

import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import numpy as np
from shell_build import build
from shell_loop import check_geometry, check_reply, newly_hidden, run_loop
from shell_reviewer import CHECKS, request
from shell_trial import compare


def reply(key, iteration, edits=(), decision="pass"):
    return {
        **({k: "Independent visual evidence" for k in CHECKS} if key is None else {}),
        "reviewer": f"review-{key}-{iteration}",
        "decision": "fix" if edits else decision,
        "changes": [
            {"owner": k, "action": "update", "kind": "keep", "transform": row}
            for k, row in edits
        ],
        "evidence": "Synthetic contact check",
    }


class ShellLoop(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.view = {
            "phase": "shell",
            "round": 2,
            "pose": [0] * 7,
            "objects": {
                k: ["box", x, 0, 0, 1, 1, 1, 0, 0]
                for k, x in [("wall", 0), ("post", 1), ("far", 10)]
            },
        }
        self.source = self.folder / "source"
        self.source.write_text("source")
        self.start = self.capture(self.view, self.folder)
        self.enterContext(
            patch(
                "shell_loop.inventory",
                side_effect=lambda v: {
                    k: {
                        "geometry": row,
                        "scores": None,
                        "visible": [[1, 1]],
                        "flags": [],
                    }
                    for k, row in v["objects"].items()
                },
            )
        )
        self.coverage = {"pixels": 0, "wallGaps": [], "profileErrors": []}
        self.inspect = self.enterContext(
            patch("shell_loop.inspect_shell", return_value=self.coverage)
        )

    def capture(self, view, folder):
        path = self.folder / str(view["objects"]["wall"][1])
        path.write_text(str(view["objects"]))
        return path

    def trial(self, reviewer, mode="split"):
        return run_loop(
            self.view,
            [self.source, self.start],
            self.folder,
            mode,
            reviewer=reviewer,
            capture=self.capture,
            workers=1,
        )[0]

    def test_camera_hold_precedes_construction_and_review_in_either_mode(self):
        self.view.update(
            photo=8,
            pose=[0, 1, 0, 0, 0, 1, 0],
            shared_traces=[
                {
                    "label": "rear",
                    "kind": "corner",
                    "samples": [[30, 100, 1], [100, 600, 1]],
                }
            ],
        )
        for mode in ("whole", "split"):
            with self.assertRaisesRegex(ValueError, "Check camera"):
                build(self.view, self.source, self.folder, mode, 1)
            with self.assertRaisesRegex(ValueError, "Check camera"):
                self.trial(lambda *args: self.fail(), mode)

    def test_preserve_wall_at_slab_top_even_if_pixels_do_not_change(self):
        def jobs(base):
            return {
                k: {"geometry": row, "flags": [], "visible": [], "scores": None}
                for k, row in {
                    "floor": ["box", 30, -0.086, 0, 2.2, 0.1, 3.06, 0, 0],
                    "wall": ["panel", 28.9, base, 0, 0.08, 4.2, 3.06, 0, 0],
                }.items()
            }

        before = jobs(0.014)
        check_geometry(before, jobs(0.014))
        turned = jobs(0.014)
        turned["wall"]["geometry"][7] = -2.5
        check_geometry(before, turned)
        turned["wall"]["geometry"][1] += 5
        with self.assertRaisesRegex(ValueError, "lost flush contact"):
            check_geometry(before, turned)
        for base in (-0.036, 0.064):
            with self.assertRaisesRegex(ValueError, "lost flush contact"):
                check_geometry(before, jobs(base))

    def test_cannot_leave_a_strip_of_wall_hanging_over_a_slab(self):
        def jobs(width):
            return {
                key: {"geometry": row, "flags": []}
                for key, row in {
                    "floor": ["box", 0, -0.1, 0, width, 0.1, 2, 0, 0],
                    "wall": ["panel", 0, 0, 0, 2, 3, 0.1, 0, 0],
                }.items()
            }

        with self.assertRaisesRegex(ValueError, "wall lost full support"):
            check_geometry(jobs(2), jobs(1.9))

    def test_survey_beam_must_stay_seated_at_both_ends(self):
        def jobs(yaw):
            return {
                k: {"geometry": row, "flags": [], "visible": [], "scores": None}
                for k, row in {
                    "C01": ["roof", 0, 3, 0, 6, 0.1, 1, 0, 0],
                    "L15": ["beam", 0, 2.9, 0, 5, 0.1, 0.1, yaw, 0],
                }.items()
            }

        check_geometry(jobs(0), jobs(2.5))
        with self.assertRaisesRegex(ValueError, "L15 detached"):
            check_geometry(jobs(0), jobs(45))

    def test_covering_a_stationary_piece_needs_fresh_visual_evidence(self):
        def inventory(v):
            return {
                k: {
                    "geometry": row,
                    "flags": [],
                    "scores": None,
                    "visible": []
                    if k == "post" and v["objects"]["wall"][1]
                    else [[1, 1]],
                }
                for k, row in v["objects"].items()
            }

        def review(v, jobs, key, rejection, images, directory, n):
            if not n:
                return reply(key, n, [("wall", [0.25, 0, 0, 1, 1, 1, 0, 0])])
            self.assertEqual(v["occlusions"], {"post": ["wall"]})
            return reply(key, n) | {"occlusion_evidence": {"post": reason}}

        with (
            patch("shell_loop.inventory", side_effect=inventory),
            patch("shell_loop.newly_hidden", return_value={"post": ["wall"]}),
        ):
            for reason in [" ", "The post sits entirely behind the repaired wall."]:
                result = self.trial(review, "whole")
                self.assertEqual(result["verified"], bool(reason.strip()))
                self.assertIn("post", result["occlusions"])
        before = inventory(self.view)
        after = inventory(self.view)
        after["post"] = after["post"] | {
            "visible": [],
            "geometry": ["box", 99, 0, 0, 1, 1, 1, 0, 0],
        }
        with self.assertRaisesRegex(ValueError, "disappeared"):
            check_geometry(before, after)

    def test_occlusion_identifies_the_actual_covering_piece(self):
        v = {
            "photo": 4,
            "pose": [0, 1, 2, 0, 0, 1, 0],
            "objects": {
                "post": ["panel", 0, 0.5, -2, 0.5, 1, 0.2, 0, 0],
                "partition": ["panel", 2, 0, 0, 1, 2, 0.2, 0, 0],
            },
        }
        candidate = v | {
            "objects": v["objects"] | {"partition": ["panel", 0, 0, 0, 1, 2, 0.2, 0, 0]}
        }
        before = {"post": {"visible": [[1, 1]]}}
        after = {"post": {"visible": []}}
        self.assertEqual(
            newly_hidden(v, candidate, before, after), {"post": ["partition"]}
        )

        replaced = candidate | {
            "objects": {
                "post": v["objects"]["post"],
                "new": candidate["objects"]["partition"],
            }
        }
        self.assertEqual(
            newly_hidden(candidate, replaced, after, after, {"post": ["partition"]}),
            {"post": ["new"]},
        )

    def test_piece_packet_limits_context_and_uses_native_coordinates(self):
        view = self.view | {"room": "Dining", "photo": 4, "wall_runs": []}
        jobs = {
            k: {"geometry": row, "visible": [[0, 0, 399, 299]], "flags": []}
            for k, row in view["objects"].items()
        }
        jobs["far"]["geometry"] = ["roof", 30, 0, 0, 2, 0.12, 1, 0, 0]
        data = request(view, jobs, "wall", None)
        self.assertEqual(set(data["inventory"]), {"wall", "post"})
        self.assertEqual(data["inventory"]["wall"][1], [0, 0, 1197, 959])
        self.assertEqual(data["editable"], ["wall"])
        self.assertIn("far", request(view, jobs, None, None)["inventory"])

    def test_concealed_corner_gets_local_plan_and_hip_gets_verified_supports(self):
        from object_agent import activate, observations

        view = activate(observations(4), {}, "shell")
        jobs = {
            k: {"geometry": row, "visible": [], "flags": []}
            for k, row in view["objects"].items()
        }
        corner = request(view, jobs, "shell.entryCorner", None)
        self.assertIn([13, 0.32, 13, -11.5], corner["plan_walls"])
        self.assertNotIn([6, -11.5, 6, -10.67], corner["plan_walls"])
        hip = request(view, jobs, "p07.officehip", None)
        self.assertEqual(len(hip["seated_beams"]), 10)  # Hip beam and nine rafters.
        self.assertIn(["p07.hiprafter3", "p07.officehip"], hip["seated_beams"])

    def test_change_returns_to_affected_objects_then_scene(self):
        def review(v, jobs, key, rejection, images, directory, n):
            if n == 1:
                self.assertIsNone(key)
                return reply(key, n, [("wall", [-0.1, 0, 0, 1, 1, 1, 0, 0])])
            if n >= 2:
                self.assertNotEqual(images[1], self.start)
            return reply(key, n)

        result = self.trial(review)
        self.assertTrue(result["verified"])
        self.assertEqual(
            [[r["target"] for r in w["reviews"]] for w in result["history"]],
            [["wall", "post", "far"], [None], ["wall", "post"], [None]],
        )
        self.assertEqual(self.view["objects"]["wall"][1], 0)

    def test_whole_only_rechecks_complete_scene(self):
        def review(v, jobs, key, rejection, images, directory, n):
            self.assertIsNone(key)
            return reply(
                key, n, [("wall", [0.1, 0, 0, 1, 1, 1, 0, 0])] if not n else []
            )

        result = self.trial(review, "whole")
        self.assertTrue(result["verified"])
        self.assertEqual(len(result["history"]), 2)
        self.assertFalse(result["pieces"])

    def test_pass_does_not_overrule_blocked_piece(self):
        def review(v, jobs, key, rejection, images, directory, n):
            return reply(key, n, decision="blocked" if key == "wall" else "pass")

        self.assertFalse(self.trial(review)["verified"])

    def test_repeated_photo_disagreement_returns_to_calibration_after_three_edits(self):
        self.coverage["profileErrors"] = [
            {"label": "Floor beneath landing", "pixels": 3}
        ]

        def review(v, jobs, key, rejection, images, directory, n):
            return reply(key, n, [("wall", [0.1 * (n + 1), 0, 0, 1, 1, 1, 0, 0])])

        result = self.trial(review, "whole")
        self.assertEqual(len(result["history"]), 3)
        self.assertEqual(result["calibrationReturn"], ["Floor beneath landing"])
        self.assertFalse(result["verified"])

    def test_distinct_owners_and_replayed_edits_do_not_accumulate_retries(self):
        self.coverage["profileErrors"] = [
            {"label": "Floor beneath landing", "pixels": 3}
        ]

        def review(v, jobs, key, rejection, images, directory, n):
            if n == 5:
                return reply(key, n, decision="blocked")
            owner = ["wall", "post", "far", "wall", "wall"][n]
            x = [0.1, 1.1, 10.1, 0.1, 0.2][n]
            return reply(key, n, [(owner, [x, 0, 0, 1, 1, 1, 0, 0])])

        result = self.trial(review, "whole")
        self.assertEqual(len(result["history"]), 6)
        self.assertEqual(result["calibrationReturn"], [])

    def test_scene_transaction_rolls_back_and_stops_after_five(self):
        def review(v, jobs, key, rejection, images, directory, n):
            self.assertEqual(bool(rejection), n > 0)
            return reply(
                key,
                n,
                [
                    ("wall", [0.1, 0, 0, 1, 1, 1, 0, 0]),
                    ("post", [1, 0, 0, 1, 1, 1, 0, 0]),
                ],
            )

        result = self.trial(review, "whole")
        self.assertFalse(result["verified"])
        self.assertEqual(result["objects"], self.view["objects"])
        self.assertEqual(sum("rejected" in w for w in result["history"]), 5)
        self.assertEqual(result["scene"]["decision"], "blocked")

    def test_partial_repair_can_close_holes_but_never_move_or_approve_them(self):
        def mask(v):
            offset = v["objects"]["wall"][1]
            return np.array([offset != 2, offset == 0, offset == 2])

        self.inspect.side_effect = lambda v: (
            self.coverage | {"pixels": int(mask(v).sum())}
        )

        def review(v, jobs, key, rejection, images, directory, n):
            return reply(
                key, n, [("wall", [n + 1, 0, 0, 1, 1, 1, 0, 0])] if n < 2 else []
            )

        with patch(
            "shell_loop.render_shell", side_effect=lambda v: (None, None, mask(v))
        ):
            result = self.trial(review, "whole")
        self.assertEqual(result["objects"]["wall"][1], 1)
        self.assertEqual(result["coverage"]["pixels"], 1)
        self.assertFalse(result["verified"])

    def test_hole_cannot_be_cleared_by_pass_on_unchanged_render(self):
        self.inspect.side_effect = lambda v: (
            self.coverage | {"pixels": int(bool(v["objects"]["wall"][1]))}
        )

        def review(v, jobs, key, rejection, images, directory, n):
            return reply(
                key, n, [("wall", [0.1, 0, 0, 1, 1, 1, 0, 0])] if not n else []
            )

        result = self.trial(review, "whole")
        self.assertFalse(result["verified"])
        self.assertEqual(result["objects"], self.view["objects"])

    def test_piece_cannot_edit_neighbour_or_approve_own_edit(self):
        change = reply("wall", 0, [("post", [1, 0, 0, 1, 1, 1, 0, 0])])
        with self.assertRaises(ValueError):
            check_reply(change, ["wall"])
        with self.assertRaises(ValueError):
            check_reply(change | {"decision": "pass"}, ["post"])
        with self.assertRaisesRegex(ValueError, "fresh"):
            self.trial(lambda *args: reply("same", 0))

    def test_object_can_move_and_shrink_without_magnitude_cap(self):
        def review(v, jobs, key, rejection, images, directory, n):
            return reply(
                key,
                n,
                [("wall", [2.5, 0, 0, 0.05, 3, 1, 0, 0])]
                if key == "wall" and n == 0
                else [],
            )

        result = self.trial(review)
        self.assertTrue(result["verified"])
        self.assertEqual(result["objects"]["wall"][1:6], [2.5, 0, 0, 0.05, 3])
        before = {"wall": {"visible": [1], "flags": [], "scores": {"iou": 1}}}
        after = {"wall": {"visible": [1], "flags": [], "scores": {"iou": 0}}}
        for job in (before, after):
            job["wall"]["geometry"] = self.view["objects"]["wall"]
        check_geometry(before, after)

    def test_scene_can_split_merge_and_revisit_new_parts_and_old_contacts(self):
        def review(v, jobs, key, rejection, images, directory, n):
            answer = reply(key, n)
            if not key and n in (1, 3):
                drop, add = (
                    (["post"], ["left", "right"])
                    if n == 1
                    else (["left", "right"], ["return"])
                )
                answer["decision"] = "fix"
                answer["changes"] = [
                    *[
                        {
                            "action": "remove",
                            "kind": "keep",
                            "owner": k,
                            "transform": [],
                        }
                        for k in drop
                    ],
                    *[
                        {
                            "action": "add",
                            "kind": "panel",
                            "owner": k,
                            "transform": [1 + i, 0, 0, 1, 1, 1, 0, 0],
                        }
                        for i, k in enumerate(add)
                    ],
                ]
            return answer

        result = self.trial(review)
        self.assertTrue(result["verified"])
        self.assertEqual(result["history"][1]["recheck"], ["left", "right", "wall"])
        self.assertEqual(result["history"][3]["recheck"], ["return", "wall"])
        self.assertEqual(result["added"], ["return"])
        self.assertEqual(result["removed"], ["post"])
        self.assertEqual(set(result["pieces"]), set(result["objects"]))

    def test_piece_may_remove_itself_but_cannot_add_other_objects(self):
        def review(v, jobs, key, rejection, images, directory, n):
            answer = reply(key, n)
            if key == "post":
                answer.update(
                    decision="fix",
                    changes=[
                        {
                            "owner": key,
                            "action": "remove",
                            "kind": "keep",
                            "transform": [],
                        }
                    ],
                )
            return answer

        result = self.trial(review)
        self.assertEqual(result["removed"], ["post"])
        self.assertTrue(result["verified"])
        answer = reply("wall", 0, [("extra", [1, 0, 0, 1, 1, 1, 0, 0])])
        answer["changes"][0].update(action="add", kind="panel")
        with self.assertRaisesRegex(ValueError, "scene reviewer"):
            check_reply(answer, ["wall"])

    def test_scene_requires_all_photo_checks_and_no_wall_profile_regression(self):
        with self.assertRaisesRegex(ValueError, "photo checks"):
            check_reply(reply(None, 0) | {"invented": " "}, ["wall"], scene=True)
        issue = {"label": "partition", "pixels": 1}
        self.inspect.side_effect = lambda v: (
            self.coverage
            | {"profileErrors": [issue] if v["objects"]["wall"][1] else []}
        )

        def review(v, jobs, key, rejection, images, directory, n):
            return reply(key, n, [("wall", [2, 0, 0, 1, 1, 1, 0, 0])] if not n else [])

        result = self.trial(review, "whole")
        self.assertFalse(result["verified"])
        self.assertEqual(result["objects"], self.view["objects"])
        self.assertIn("partition", result["history"][0]["rejected"][0][1])

    def test_prevent_repeated_round_trip_even_if_reviewer_renames_the_piece(self):
        def review(v, jobs, key, rejection, images, directory, n):
            answer = reply(key, n)
            if n == 1:
                answer.update(
                    decision="fix",
                    changes=[
                        {
                            "owner": "cross",
                            "action": "remove",
                            "kind": "keep",
                            "transform": [],
                        }
                    ],
                )
            if n in (0, 2):
                answer.update(
                    decision="fix",
                    changes=[
                        {
                            "owner": "cross" if not n else "alias",
                            "action": "add",
                            "kind": "panel",
                            "transform": [5, 0, 0, 1, 1, 1, 0, 0],
                        }
                    ],
                )
            return answer

        result = self.trial(review, "whole")
        self.assertFalse(result["verified"])
        self.assertEqual(result["objects"], self.view["objects"])
        self.assertIn("already led back", result["history"][2]["rejected"][0][1])

    def test_blind_votes_reverse_order_and_are_bound_to_images(self):
        for mode in ("split", "whole"):
            folder = self.folder / mode
            folder.mkdir()
            (folder / "final.webp").write_text(mode)
        with patch(
            "shell_trial.review", return_value={"winner": "A", "evidence": "First"}
        ) as ask:
            for _ in range(2):
                self.assertEqual(compare(self.source, self.folder), ["split", "whole"])
            self.assertEqual(ask.call_count, 2)
            (self.folder / "whole/final.webp").write_text("split")
            self.assertEqual(compare(self.source, self.folder), ["tie", "tie"])
            self.assertEqual(ask.call_count, 2)


class SurveyTrial(unittest.TestCase):
    def test_survey_isolates_inventory_and_uses_separate_builders(self):
        floor = ["box", 30, -0.086, 0, 2.2, 0.1, 3.06, 0, 0]
        view = {
            "photo": 11,
            "room": "Bath B",
            "pose": [0, 1, 0, 0, 0, 1, 0],
            "phase": "shell",
            "round": 2,
            "wall_runs": [],
            "exterior": False,
            "objects": {"private.floor": floor},
        }
        plan = [{"owner": k, "kind": "box", "description": k} for k in ("base", "wall")]

        def generate(packet, images, prompt, schema):
            self.assertNotIn("private.floor", str(packet))
            self.assertAlmostEqual(packet["floor_top"], 0.014)
            if "requested" in packet:
                return {"objects": [packet["requested"] | {"transform": floor[1:]}]}
            if (
                "transform"
                not in schema["properties"]["objects"]["items"]["properties"]
            ):
                return {"objects": plan}
            return {
                "objects": [k | {"transform": floor[1:], "owner": "room"} for k in plan]
            }

        with (
            tempfile.TemporaryDirectory() as temp,
            patch("shell_build.review", side_effect=generate) as agent,
        ):
            root = Path(temp)
            photo = root / "photo"
            photo.write_text("source")
            a = build(view, photo, root / "whole", "whole", 1)
            self.assertEqual(list(a["objects"]), ["01 base", "02 wall"])
            self.assertEqual(agent.call_count, 1)
            for _ in range(2):
                b = build(view, photo, root / "split", "split", 2)
                self.assertEqual(list(b["objects"]), ["base", "wall"])
                self.assertEqual(b["marks"], [])
                self.assertEqual(agent.call_count, 4)
