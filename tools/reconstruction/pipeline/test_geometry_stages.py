"""Structural gates, per-piece ownership and checkpoint isolation."""

import tempfile
import unittest
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

from geometry_first import independent, run
from geometry_quality import physical_errors
from geometry_stages import (
    assess,
    individual_inventory,
    inspect_pieces,
    require_previous,
    seal,
)
from object_agent import PHASES, Coordinator, activate, observations, temporary
from perspective import fit_camera
from shell_reviewer import piece_token, request


class Stages(unittest.TestCase):
    def test_group_outline_does_not_make_hidden_member_visible(self):
        for i, key in ((7, "main.roof1"), (10, "entry.partition"), (13, "p13.return")):
            view = activate(observations(i), {}, "shell")
            jobs = inspect_pieces(view)
            group = jobs[f"photo-{i:02}/{key}"]
            self.assertTrue(group["visible"])
            pieces = individual_inventory(view, jobs)
            target = request(view, pieces, key, None)
            self.assertEqual(pieces[key]["scores"], group["scores"])
            self.assertTrue(group["visible"])
            self.assertNotEqual(
                piece_token("base", target),
                piece_token(
                    "base", {k: v for k, v in target.items() if k != "individual"}
                ),
            )
            self.assertEqual(
                target["inventory"][key][1], target["individual"]["bounds"]
            )
            if i == 13:
                self.assertEqual(
                    target["individual"], {"pixels": 15, "bounds": [637, 951, 639, 959]}
                )
            else:
                self.assertEqual(target["individual"], {"pixels": 0, "bounds": []})
                self.assertFalse(pieces[key]["visible"])
                self.assertNotEqual(
                    piece_token("base", target),
                    piece_token("base", target | {"reverse_view": {"photo": 8}}),
                )
                self.assertFalse(request(view, pieces, None, None)["inventory"][key][1])

    def test_all_inventory_has_one_owner(self):
        identities = set()
        for i in range(1, 15):
            seed = observations(i)
            view = {}
            for phase in PHASES:
                earlier = deepcopy(view.get("objects", {}))
                view = activate(seed, view, phase)
                agents = Coordinator(view).agents
                self.assertEqual(
                    {a.key for a in agents}, set(view["objects"]) - set(earlier)
                )
                fitted = view["objects"] | view["wall_sections"]
                self.assertEqual({k: fitted[k] for k in earlier}, earlier)
                if phase == "shell":
                    shell_seal = seal(view, "shell")
                else:
                    self.assertEqual(seal(view, "shell"), shell_seal)
                    self.assertFalse(
                        any(temporary(view["photo"], k) for k in view["objects"])
                    )
                for a in agents:
                    self.assertNotIn(a.mark["agent"], identities)
                    identities.add(a.mark["agent"])
                    kind = view["objects"][a.key][0]
                    if kind in ("door", "window", "frame") or ".step" in a.key:
                        self.assertEqual(phase, "openings")
                    if (
                        kind == "roof"
                        or a.key.startswith("pool.")
                        and ".step" not in a.key
                    ):
                        self.assertEqual(phase, "shell")
            self.assertEqual(set(fitted), set(seed["objects"]))
            self.assertEqual(
                view["marks"],
                [m for m in seed["marks"] if m.get("id") not in view["wall_sections"]],
            )

    def test_coordinator_cannot_move_a_second_object(self):
        v = activate(observations(7), {}, "openings")
        c = Coordinator(v)
        a = next(a for a in c.agents if a.key == "entry.door")
        original = deepcopy(v["objects"])
        c.accept(a, 3)
        self.assertGreater(a.mark["history"][-1]["trials"], 0)
        for key, row in v["objects"].items():
            if key != a.key:
                self.assertEqual(row, original[key])
        with self.assertRaises(ValueError):
            c.accept(a, 5)

    def test_fit_camera_only_once_and_respect_locked_survey(self):
        with (
            tempfile.TemporaryDirectory() as path,
            patch("geometry_first.fit_camera", wraps=fit_camera) as fit,
        ):
            view = independent(4, 2, Path(path))
            fit.assert_not_called()
            self.assertEqual(view["pose"], observations(4)["pose"])
            # Exercise the calibration path even after every room is surveyed.
            seed = observations(4) | {"shell_landmarks": [0, 1, 2]}
            with patch("geometry_first.observations", return_value=seed):
                independent(4, 2, Path(path))
            fit.assert_called_once()

    def test_shell_gate_precedes_cache_and_review_is_piece_specific(self):
        with tempfile.TemporaryDirectory() as path:
            folder = Path(path)
            view = independent(4, 2, folder)
            self.assertNotIn("dining.table", view["objects"])
            self.assertNotIn("entry.door", view["objects"])
            self.assertTrue(
                all(
                    [h["round"] for h in m["history"]] == [1, 2]
                    for m in view["marks"]
                    if m.get("id")
                )
            )
            with self.assertRaises(ValueError):
                independent(4, 3, folder, view)
            view["objects"]["main.floor"][1] += 0.15
            self.assertIn("main.floor", physical_errors(view["objects"]))

            # Use a shell without through-crossing roof planes to isolate the
            # verdict and seal checks from the remaining Dining hip dispute.
            view = independent(5, 2, folder)
            jobs = {m["agent"]: {"flags": []} for m in view["marks"] if m.get("id")}
            answer = {
                "decision": "pass",
                "reviewer": "test",
                "evidence": "Synthetic fixture",
            }
            packet = {"token": "current", "jobs": dict.fromkeys(jobs, answer)}
            self.assertEqual(assess(view, jobs, "stale", packet), len(jobs))
            key = next(iter(jobs))
            del packet["jobs"][key]
            self.assertEqual(assess(view, jobs, "current", packet), 1)
            packet["jobs"][key] = answer
            jobs[key]["flags"] = ["No overlap"]
            self.assertEqual(assess(view, jobs, "current", packet), 1)
            jobs[key]["flags"] = []
            self.assertEqual(assess(view, jobs, "current", packet), 1)
            self.assertNotIn("shell", view["accepted"])
            packet["scene"] = answer | {"reviewer": "scene"}
            self.assertEqual(assess(view, jobs, "current", packet), 1)
            packet["scene"].update(
                missing="Checked walls",
                invented="Checked roof",
                relationships="Checked junctions",
            )
            self.assertEqual(
                assess(view, jobs, "current", packet, sightlines=[{"conflict": True}]),
                1,
            )
            self.assertNotIn("shell", view["accepted"])
            self.assertEqual(assess(view, jobs, "current", packet), 0)
            require_previous(view, "openings", 5)
            view["objects"]["laundry.floor"][1] += 0.15
            with self.assertRaises(ValueError):
                independent(5, 3, folder, view)

    def test_order_and_early_stop(self):
        with (
            patch("geometry_first.independent", return_value={}) as step,
            patch("site_plan.export"),
            patch("handoff.write"),
            patch("geometry_stages.check_stage", return_value={"status": "blocked"}),
        ):
            self.assertEqual(run()["status"], "blocked")
            self.assertEqual([call.args[1] for call in step.call_args_list], [2] * 14)

    def test_synthetic_four_layer_resume(self):
        seed = observations(4)
        keep = {"main.floor", "entry.door", "dining.table", "dining.south"}
        seed["objects"] = {k: v for k, v in seed["objects"].items() if k in keep}
        seed["marks"] = [m for m in seed["marks"] if m.get("id") in keep]
        seed["parents"] = {}
        with (
            tempfile.TemporaryDirectory() as temp,
            patch("geometry_first.observations", side_effect=lambda _: deepcopy(seed)),
        ):
            view = {}
            for phase, rounds in PHASES.items():
                view = independent(4, rounds[-1], Path(temp), view)
                view.setdefault("accepted", {})[phase] = seal(view, phase)
                self.assertEqual(view["phase"], phase)
            view = independent(4, 7, Path(temp), view)
            require_previous(view, "merge", 4)
