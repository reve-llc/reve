"""Production Stage 1 assignments are independent of experimental trials."""

import fcntl
import subprocess
import tempfile
import unittest
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from threading import Event
from unittest.mock import patch

from geometry import read, save
from geometry_stages import add_disputed_view, add_reverse_view, local_review_allowed
from scene import digest
from shell_assignments import StaleAssignment, process, process_photos
from shell_reviewer import (
    CHECKS,
    add_joint_evidence,
    locate_unsampled_beam,
    piece_token,
    truss_bearings,
)
from visual_review import fingerprint


class Assignments(unittest.TestCase):
    def setUp(self):
        self.folder = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.pool = self.enterContext(ThreadPoolExecutor(max_workers=1))
        self.review = self.enterContext(patch("shell_assignments.review"))
        self.enterContext(patch("builtins.print"))
        self.work = self.folder / "current"
        self.work.mkdir()
        self.images = {}
        for name in ("photo.webp", "render.webp", "reference.webp"):
            path = self.folder / name
            path.write_text(name)
            self.images[name] = fingerprint(path)
        self.base = {
            "images": {k: v for k, v in self.images.items() if k != "reference.webp"},
            "token": "current",
        }
        jobs = {}
        for n, owner in enumerate(["wall", "roof"]):
            agent = f"photo-02/{owner}"
            jobs[agent] = {"number": n, "owner": owner}
            save(
                self.work / f"piece-{n}.json",
                self.base
                | {
                    "agent": agent,
                    "job": jobs[agent],
                    "context": {"editable": [owner]},
                },
            )
        save(
            self.work / "queue.json",
            self.base | {"jobs": jobs, "phase": "shell", "photo": 2},
        )

    def run_queue(self, *pieces):
        process(self.folder, 2, "current", self.pool, pieces)

    def reply(self, owner):
        return {
            "decision": "pass",
            "evidence": "Test only",
            "changes": [],
            "reviewer": owner,
        }

    def test_concurrent_restart_reuses_the_first_review(self):
        started, waiting = Event(), Event()
        flock = fcntl.flock

        def lock(file, mode):
            if started.is_set():
                waiting.set()
            flock(file, mode)

        def review(*args):
            started.set()
            self.assertTrue(waiting.wait(5))
            return self.reply("wall") | {"decision": "blocked"}

        self.review.side_effect = review
        with (
            patch("shell_assignments.fcntl.flock", side_effect=lock),
            ThreadPoolExecutor(max_workers=2) as callers,
            ThreadPoolExecutor(max_workers=1) as other,
        ):
            first = callers.submit(self.run_queue, "wall")
            self.assertTrue(started.wait(5))
            second = callers.submit(process, self.folder, 2, "current", other, ["wall"])
            first.result()
            second.result()
        self.review.assert_called_once()
        self.assertEqual(read(self.work / "verdict-0.json")["decision"], "revise")

    def test_late_answer_cannot_replace_a_new_review_on_an_unchanged_render(self):
        def supersede(*args):
            path = self.work / "piece-0.json"
            save(path, read(path) | {"token": "new-evidence"})
            save(self.work / "verdict-0.json", {"token": "new-evidence"})
            return self.reply("wall")

        self.review.side_effect = supersede
        with self.assertRaises(StaleAssignment):
            self.run_queue("wall")
        self.assertEqual(read(self.work / "verdict-0.json")["token"], "new-evidence")

    def test_stale_photo_retries_after_other_photos_using_current_manifest(self):
        manifest = self.folder / "stages.json"
        data = {"2": {"token": "current"}, "3": {"token": "other"}}
        save(manifest, data)
        calls = []

        def run(folder, photo, token, pool, pieces):
            calls.append((photo, token))
            if token == "current":
                save(manifest, data | {"2": {"token": "rebuilt"}})
                raise StaleAssignment("Photo changed")

        with patch("shell_assignments.process", side_effect=run):
            process_photos(self.folder, manifest, [2, 3], self.pool)
        self.assertEqual(calls, [(2, "current"), (3, "other"), (2, "rebuilt")])
        with patch(
            "shell_assignments.process", side_effect=StaleAssignment("changed")
        ) as blocked:
            with self.assertRaisesRegex(StaleAssignment, "photos .2."):
                process_photos(self.folder, manifest, [2], self.pool)
            self.assertEqual(blocked.call_count, 2)

    def test_cross_calibration_hold_prevents_dispatch_even_for_one_piece(self):
        path = self.work / "queue.json"
        save(path, read(path) | {"survey": {"calibration": {"hold": True}}})
        self.run_queue("wall")
        self.review.assert_not_called()

    def test_local_review_never_dispatches_a_scene_after_failed_joint_fit(self):
        path = self.work / "queue.json"
        calibration = {
            "hold": True,
            "localOnly": True,
            "accepted": False,
            "checkpoint": "key",
            "candidate": [{}],
        }
        q = read(path) | {
            "survey": {"calibration": calibration},
            "coverage": {"pixels": 0, "wallGaps": [], "profileErrors": []},
        }
        save(path, q)
        for n in range(2):
            f = self.work / f"piece-{n}.json"
            job = read(f)
            job["context"]["local_only"] = True
            save(f, job)
        self.review.side_effect = [self.reply("wall"), self.reply("roof")]
        self.run_queue()
        replies = {
            f"photo-02/{k}": read(self.work / f"verdict-{n}.json")
            for n, k in enumerate(("wall", "roof"))
        }
        save(
            self.work / "scene.json",
            self.base
            | {
                "agent": "photo-02/scene",
                "token": digest({"token": "current", "jobs": replies}),
                "context": {"editable": ["wall", "roof"]},
            },
        )
        self.run_queue()
        self.assertEqual(self.review.call_count, 2)
        self.assertFalse((self.work / "verdict-scene.json").exists())
        self.assertTrue(local_review_allowed(calibration, q["coverage"]))
        for key in ("pixels", "wallGaps", "profileErrors", "detached", "cameraErrors"):
            self.assertFalse(
                local_review_allowed(calibration, q["coverage"] | {key: 1})
            )
        for key in ("checkpoint", "candidate", "accepted", "hold"):
            self.assertFalse(
                local_review_allowed(calibration | {key: None}, q["coverage"])
            )
        q["coverage"]["pixels"] = 4
        save(path, q)
        with self.assertRaisesRegex(StaleAssignment, "no longer reviewable"):
            self.run_queue("wall")

    def test_isolated_withheld_point_requires_two_independently_checked_features(self):
        failed = {"group": "fan", "conflict": True, "checkOnly": True}
        checks = [
            {"group": group, "conflict": False, "checkOnly": withheld}
            for group in ("wall", "shelf")
            for withheld in (False, True)
        ]
        record = {"hold": True, "checks": [*checks, failed]}
        coverage = {"pixels": 0, "profileErrors": [], "wallGaps": []}
        self.assertTrue(local_review_allowed(record, coverage))
        for altered in (
            {"checks": [*checks[:-1], failed]},
            {"checks": [*checks, failed, failed]},
            {"checks": [*checks, failed | {"checkOnly": False}]},
            {"stalled": ["roof"]},
        ):
            self.assertFalse(local_review_allowed(record | altered, coverage))

    def test_new_compromise_changes_only_the_assigned_piece_token(self):
        token = piece_token("current", {"provisional_end": {"target": 12.13}})
        self.assertNotEqual(token, "current")
        self.assertNotEqual(
            token, piece_token("current", {"provisional_end": {"target": 12.14}})
        )
        self.assertEqual(piece_token("current", {"local_only": True}), "current")

    def test_camera_hold_stops_all_visual_calls(self):
        path = self.work / "queue.json"
        save(path, read(path) | {"coverage": {"cameraErrors": {"rear": "tilt"}}})
        self.run_queue()
        self.run_queue("wall")
        self.review.assert_not_called()
        self.assertFalse(list(self.work.glob("verdict-*.json")))

    def test_changed_peer_conflict_reopens_only_its_own_review(self):
        self.review.side_effect = [
            self.reply("wall"),
            self.reply("roof"),
            self.reply("roof2"),
        ]
        self.run_queue()
        path = self.work / "piece-1.json"
        packet = read(path)
        packet["context"]["flags"] = {"roof": ["different elevation in photo 3"]}
        packet["token"] = piece_token("current", packet["context"])
        save(path, packet)
        self.run_queue()
        self.assertEqual(self.review.call_count, 3)
        self.assertEqual(read(self.work / "verdict-0.json")["reviewer"], "wall")
        self.assertEqual(read(self.work / "verdict-1.json")["reviewer"], "roof2")

    def test_retry_process_failure_once_without_repeating_other_reviews(self):
        failure = subprocess.CalledProcessError(1, ["codex"])
        self.review.side_effect = [self.reply("wall"), failure, self.reply("roof")]
        self.run_queue()
        self.run_queue()
        self.assertEqual(self.review.call_count, 3)
        self.assertEqual(
            [c.args[0]["editable"] for c in self.review.call_args_list],
            [["wall"], ["roof"], ["roof"]],
        )

    def test_repeated_process_failure_leaves_no_verdict(self):
        self.review.side_effect = subprocess.TimeoutExpired(["codex"], 180)
        with self.assertRaises(subprocess.TimeoutExpired):
            self.run_queue("wall")
        self.assertEqual(self.review.call_count, 2)
        self.assertFalse((self.work / "verdict-0.json").exists())

    def test_fresh_scene_requires_all_current_piece_answers(self):
        self.review.side_effect = [
            self.reply("wall"),
            self.reply("roof"),
            self.reply("scene") | dict.fromkeys(CHECKS, "Checked"),
        ]
        self.run_queue("wall")
        self.run_queue()
        self.assertEqual(self.review.call_count, 2)
        answers = {
            r["agent"]: r
            for r in (read(self.work / f"verdict-{i}.json") for i in range(2))
        }
        assignment = self.base | {
            "agent": "photo-02/scene",
            "token": "stale",
            "referenceImages": {"reference.webp": self.images["reference.webp"]},
            "context": {"editable": ["wall", "roof"]},
        }
        save(self.work / "scene.json", assignment)
        self.run_queue()
        self.assertEqual(self.review.call_count, 2)
        assignment["token"] = digest({"token": "current", "jobs": answers})
        save(self.work / "scene.json", assignment)
        self.run_queue()
        self.assertEqual(self.review.call_count, 3)
        self.assertEqual(
            self.review.call_args.args[1], [self.folder / k for k in self.images]
        )
        self.assertEqual(read(self.work / "verdict-scene.json")["reviewer"], "scene")

    def test_web_contacts_use_rotated_chords_and_both_ends(self):
        packet = {
            "editable": ["web"],
            "inventory": {
                "web": [
                    [
                        "beam",
                        11.8845,
                        3.363609,
                        1.23,
                        0.545355,
                        0.069,
                        0.081,
                        0,
                        64.241467,
                    ],
                    [],
                ],
                "low": [
                    ["beam", 11.57, 3.201, 1.23, 2.325443, 0.134, 0.082, 0, -37.697785],
                    [],
                ],
                "high": [
                    ["beam", 11.825, 3.6605, 1.23, 2.445, 0.177, 0.075, 0, -14.2],
                    [],
                ],
            },
        }
        contacts = truss_bearings(packet)
        self.assertEqual([c["inside"] for c in contacts], ["low", "high"])
        self.assertAlmostEqual(contacts[0]["margin"], 0.0385, places=4)
        self.assertAlmostEqual(contacts[1]["margin"], 0.0301, places=4)
        self.assertNotEqual(
            piece_token("current", {"truss_bearings": contacts}), "current"
        )
        packet["inventory"]["low"][0][3] += 0.13
        self.assertFalse(truss_bearings(packet))

    def test_widening_the_header_survey_invalidates_its_review(self):
        columns = [[120, 170, 185], [180, 160, 181]]
        packet = {"beam_faces": [["Header", ["beam", "rafter"], columns]]}
        current = piece_token("photo", packet)
        self.assertNotEqual(current, "photo")
        columns[0][1] -= 5
        self.assertNotEqual(piece_token("photo", packet), current)

    def test_named_edge_change_invalidates_the_beam_review(self):
        packet = {
            "beam_trace": {
                "samples": [[244, 193, 193], [247, 200, 199]],
                "tolerance": 2,
            }
        }
        current = piece_token("photo", packet)
        self.assertNotEqual(current, "photo")
        packet["beam_trace"]["samples"][1][2] = None
        self.assertNotEqual(piece_token("photo", packet), current)

    def test_separated_support_stays_in_the_rafter_review(self):
        from shell_reviewer import local_inventory

        jobs = {
            name: {"geometry": ["beam", x, 4, 0, 1, 0.15, 0.1, 0, 0]}
            for x, name in enumerate(
                ("rafter", "peer1", "peer2", "other", "support"), 1
            )
        }
        join = ["Upper end", 118, 301, 329, "support", "rafter", "inferred_contact"]
        view = {"beam_joins": [join]}
        self.assertNotIn("support", local_inventory({}, jobs, "rafter"))
        self.assertIn("support", local_inventory(view, jobs, "rafter"))
        self.assertNotIn("other", local_inventory(view, jobs, "rafter"))

    def test_inferred_contact_invalidates_a_projection_only_review(self):
        join = ["Third rafter", 118, 301, 329, "roof.east4", "p08.hipRafter3"]
        context = {"beam_joins": [join]}
        original = piece_token("photo", context)
        join.append("inferred_contact")
        self.assertNotEqual(piece_token("photo", context), original)

    def test_base_fraction_is_bound_to_the_individual_review(self):
        half = piece_token("photo", {"base_coverage": 0.5})
        self.assertNotEqual(half, piece_token("photo", {}))
        self.assertNotEqual(half, piece_token("photo", {"base_coverage": 0.75}))

    def test_beam_review_uses_its_photo_band_and_keeps_other_members_separate(self):
        packet = {
            "editable": ["rafter"],
            "inventory": {"rafter": [["beam", 0, 1, 0, 2, 0.14, 0.08, 0, 0], []]},
            "beam_edges": [[400, 4, [245, 300]], [420, 2, [245]]],
            "measured_beams": [
                [400, 245, 242, "rafter"],
                [400, 300, 303, "other"],
                [420, 245, 244, "rafter"],
            ],
        }
        add_joint_evidence(packet)
        self.assertEqual(
            packet["edge_residuals"],
            [
                {
                    "x": 400,
                    "photoY": 245,
                    "renderY": 242,
                    "errorPx": -3,
                    "tolerancePx": 4,
                    "withinBand": True,
                }
            ],
        )
        self.assertNotEqual(piece_token("camera", packet), "camera")
        packet.pop("edge_residuals")
        packet["beam_edges"][0][1] = 2
        add_joint_evidence(packet)
        residual = packet["edge_residuals"][0]
        self.assertFalse(residual["withinBand"])
        self.assertTrue(residual["samplingAccepted"])
        self.assertEqual(residual["errorPx"], -3)
        packet.pop("edge_residuals")
        packet["beam_edges"][0][1] = 1
        add_joint_evidence(packet)
        self.assertNotIn("samplingAccepted", packet["edge_residuals"][0])

    def test_overlapping_bounds_do_not_assign_another_rafters_edge(self):
        packet = {
            "editable": ["rafter"],
            "inventory": {
                "rafter": [["beam", 0, 1, 0, 2, 0.14, 0.08, 0, 0], [0, 0, 2, 2]]
            },
            "beam_edges": [[1, 4, [2]]],
            "measured_beams": [],
        }
        original = piece_token("photo", packet)

        def mask(key):
            self.assertEqual(key, "rafter")
            return [[1, 0, 0], [1, 1, 0], [0, 0, 1]]

        for measured in ([], [[1, 2, 2, "rafter"]]):
            locate_unsampled_beam(packet, measured, mask)
            self.assertEqual(packet["beam_edges"], [[1, 4, [2]]])
            self.assertEqual(piece_token("photo", packet), original)
        locate_unsampled_beam(packet, [[1, 2, 2, "outside"]], mask)
        self.assertFalse(packet["beam_edges"])
        self.assertEqual(
            packet["rendered_run"]["columns"], [[0, 0, 1], [1, 1, 1], [2, 2, 2]]
        )
        self.assertNotEqual(piece_token("photo", packet), original)

    def test_cut_wall_evidence_reaches_both_owners_only(self):
        from object_agent import activate, observations

        v = activate(observations(12), {}, "shell")
        pair = ["bedroom.returnEnd", "bedroom.nearRafter4"]
        inventory = {k: [r, []] for k, r in v["objects"].items()}
        for owner in [*pair, "bedroom.floor"]:
            packet = {"editable": [owner], "inventory": inventory}
            add_joint_evidence(packet)
            if owner in pair:
                self.assertEqual(packet["panel_bearings"], [pair])
                self.assertNotEqual(piece_token("current", packet), "current")
            else:
                self.assertNotIn("panel_bearings", packet)

    def test_computed_joint_evidence_is_local_and_invalidates_the_verdict(self):
        from object_agent import activate, observations

        view = activate(observations(10), {}, "shell")
        key = "kitchen.gable"
        inventory = {k: [row, []] for k, row in view["objects"].items()}
        packet = {"editable": [key], "inventory": inventory}
        survey = [
            {
                "end": {"owner": "kitchen.passage.floor"},
                "ranges": {8: [11, 12], 10: [10, 12]},
            },
            {"end": None},
        ]
        add_joint_evidence(packet, survey)
        self.assertEqual(packet["gable_roofs"], ["p10.rearHip"])
        self.assertNotIn("joint_survey", packet)
        self.assertNotEqual(piece_token("current", packet), "current")
        del inventory["p10.rearHip"]
        packet = {"editable": [key], "inventory": inventory}
        add_joint_evidence(packet, survey)
        self.assertNotIn("gable_roofs", packet)
        packet["editable"] = ["kitchen.passage.floor"]
        add_joint_evidence(packet, survey)
        self.assertEqual(len(packet["joint_survey"]), 1)
        path = self.work / "joint.json"
        save(path, packet)
        self.assertEqual(
            piece_token("current", packet), piece_token("current", read(path))
        )
        self.assertNotEqual(piece_token("current", packet), "current")

    def test_hidden_piece_only_gets_a_visible_identical_reverse_view(self):
        path = self.work / "piece-0.json"
        assignment = read(path)
        packet = assignment["context"]
        packet["inventory"] = {"wall": [[], []]}
        view = {"objects": {"wall": [1]}, "reference_photos": [3]}
        peer = {"objects": {"wall": [2]}, "pose": [0] * 7}
        job = {"visible": [[0, 20, 39, 29]]}
        surveys = {3: {"measuredBeams": [[1, 2, 3, "other"]]}}
        paths = [self.folder / name for name in ("photo-3.webp", "independent-3.webp")]
        for image in paths:
            image.write_text(image.name)

        def attach():
            add_reverse_view(
                packet, view, {3: peer}, {3: {"wall": job}}, surveys, self.folder
            )

        attach()
        self.assertNotIn("reverse_view", packet)
        peer["objects"] = view["objects"]
        packet["inventory"]["wall"][1] = [10, 20, 30, 40]
        attach()
        self.assertNotIn("reverse_view", packet)
        packet["inventory"]["wall"][1] = []
        attach()
        self.assertEqual(packet["reverse_view"]["measured_beams"], [])
        self.assertEqual(packet["reverse_view"]["bounds"], [0, 64, 63, 95])
        save(path, assignment)
        self.review.return_value = self.reply("wall")
        self.run_queue("wall")
        self.assertEqual(self.review.call_args.args[1][-2:], paths)
        paths[1].write_text("changed")
        with self.assertRaisesRegex(ValueError, "changed"):
            self.run_queue("wall")

    def test_overlapping_landings_need_review_when_the_front_edges_disagree(self):
        key = "entry.landing"
        views = {
            i: {
                "objects": {key: ["box", x, 0.11, 1.5, 1.5, 0.11, 2, 0, 0]},
                "pose": [0] * 7,
            }
            for i, x in [(7, 12.4), (10, 12.85)]
        }
        jobs = {10: {key: {"visible": [[0, 20, 39, 29]]}}}
        for name in ("photo-10.webp", "independent-10.webp"):
            (self.folder / name).write_text(name)
        survey = {
            "plane": ["y", 0.22],
            "ranges": {"7": [11.87, 11.98], "10": [12.65, 12.88]},
        }
        for conflict in (False, True):
            packet = {
                "editable": [key],
                "joint_survey": [survey | {"conflict": conflict}],
            }
            add_disputed_view(
                packet, 7, views, jobs, {10: {"measuredBeams": []}}, self.folder
            )
            if conflict:
                self.assertEqual(packet["disputed_view"]["photo"], 10)
            else:
                self.assertNotIn("disputed_view", packet)

    def test_conflicting_placement_gets_one_visible_alternative_and_fresh_review(self):
        path = self.work / "piece-0.json"
        assignment = read(path)
        packet = assignment["context"]
        views = {
            i: {
                "objects": {"wall": ["panel", 0, 0, z, 3, 2, 0.1, 0, 0]},
                "pose": [0] * 7,
            }
            for i, z in [(2, 0), (3, 1), (4, 0), (7, 2)]
        }
        # The larger view 4 agrees with 2, and the disagreement in 7 is hidden.
        jobs = {
            i: {"wall": {"visible": shape}}
            for i, shape in [(3, [[0, 20, 39, 29]]), (4, [[0, 0, 399, 299]]), (7, [])]
        }
        paths = [self.folder / name for name in ("photo-3.webp", "independent-3.webp")]
        for image in paths:
            image.write_text(image.name)
        self.review.side_effect = [
            self.reply("before"),
            self.reply("after"),
            self.reply("moved"),
        ]
        self.run_queue("wall")
        add_disputed_view(
            packet, 2, views, jobs, {3: {"measuredBeams": []}}, self.folder
        )
        peer = packet["disputed_view"]
        self.assertEqual(peer["photo"], 3)
        self.assertEqual(peer["geometry"], views[3]["objects"]["wall"])
        self.assertNotIn("reverse_view", packet)
        for value in [1, 1.2]:
            peer["geometry"][3] = value
            assignment["token"] = piece_token("current", packet)
            save(path, assignment)
            self.run_queue("wall")
            self.run_queue("wall")
            self.assertEqual(self.review.call_args.args[1][-2:], paths)
        self.assertEqual(self.review.call_count, 3)
        paths[0].write_text("changed")
        with self.assertRaisesRegex(ValueError, "changed"):
            self.run_queue("wall")

    def test_repair_is_saved_as_revision_and_resumed_without_reapproval(self):
        change = {"owner": "wall", "action": "remove", "transform": [], "kind": "keep"}
        self.review.return_value = self.reply("independent") | {
            "decision": "fix",
            "changes": [change],
        }
        self.run_queue("wall")
        self.run_queue("wall")
        self.review.assert_called_once()
        result = read(self.work / "verdict-0.json")
        self.assertEqual(result["decision"], "revise")
        self.assertEqual(result["changes"], [change])

    def test_changed_photo_and_out_of_scope_edit_never_create_verdict(self):
        change = {"owner": "roof", "action": "remove", "transform": [], "kind": "keep"}
        self.review.return_value = self.reply("wall") | {
            "decision": "fix",
            "changes": [change],
        }
        with self.assertRaisesRegex(ValueError, "scope"):
            self.run_queue("wall")
        (self.folder / "photo.webp").write_text("new")
        with self.assertRaisesRegex(ValueError, "changed"):
            self.run_queue("wall")
        self.assertFalse((self.work / "verdict-0.json").exists())
