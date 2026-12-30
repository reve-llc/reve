"""Exercise the Stage 1 comparison without a model or browser."""

import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from shell_build import build
from shell_loop import check_geometry, check_reply, run_loop
from shell_trial import compare


def reply(key, iteration, edits=(), decision="pass"):
    return {
        "reviewer": f"review-{key}-{iteration}",
        "decision": "fix" if edits else decision,
        "changes": [{"owner": k, "transform": row} for k, row in edits],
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
        self.unsafe = self.enterContext(patch("shell_loop.unsafe", return_value=None))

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
        check_geometry(before, jobs(0.014), before)
        for base in (-0.036, 0.064):
            with self.assertRaisesRegex(ValueError, "lost flush contact"):
                check_geometry(before, jobs(base), before)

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

    def test_scene_transaction_rolls_back_and_stops_after_five(self):
        def review(v, jobs, key, rejection, images, directory, n):
            self.assertEqual(bool(rejection), n > 0)
            return reply(
                key,
                n,
                [
                    ("wall", [0.1, 0, 0, 1, 1, 1, 0, 0]),
                    ("post", [1, 0, 0, 0.1, 1, 1, 0, 0]),
                ],
            )

        result = self.trial(review, "whole")
        self.assertFalse(result["verified"])
        self.assertEqual(result["objects"], self.view["objects"])
        self.assertEqual(sum("rejected" in w for w in result["history"]), 5)
        self.assertEqual(result["scene"]["decision"], "blocked")

    def test_hole_cannot_be_cleared_by_pass_on_unchanged_render(self):
        self.unsafe.side_effect = lambda v: "gap" if v["objects"]["wall"][1] else None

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
            "pose": [0] * 7,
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
