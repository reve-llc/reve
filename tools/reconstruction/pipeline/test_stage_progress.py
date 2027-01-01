"""Regressions in signed layers, exhausted searches and visual retries."""

import tempfile
import unittest
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

from geometry import read, save
from geometry_stages import require_previous, seal
from layer_review import iterate, proposed
from object_agent import activate, observations
from opening_fit import fit_openings
from stage_progress import LIMIT, finish_stage, protect, record_search, review_key


class Progress(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.cache = Path(temp.name)
        self.view = activate(observations(4), {}, "shell")
        self.view["round"] = 2
        self.packet = {
            "token": "abc",
            "photo": 4,
            "phase": "shell",
            "blocked": 1,
            "jobs": {
                "photo-04/roof": {
                    "owner": "roof",
                    "flags": ["Angle mismatch"],
                    "decision": "revise",
                    "evidence": "High eave",
                }
            },
            "survey": {
                "calibration": {"hold": True, "localOnly": True, "attempts": {7: 2}}
            },
            "coverage": {},
        }
        (self.cache / "stages/shell/abc").mkdir(parents=True)
        self.reports = {
            "roof": {"review": {"evidence": "Contradictory eaves"}, "photos": [4]}
        }
        self.attempts = [
            {"sources": {"roof": str(n)}, "rejected": {"4": ["Unsupported"]}}
            for n in range(LIMIT)
        ]

    def publish(self):
        return finish_stage(
            "shell", {4: self.view}, {4: self.packet}, self.cache, self.cache
        )

    def record(self, attempts):
        save(self.cache / "persisted.json", {4: self.packet})
        stage = read(self.cache / "persisted.json")
        self.assertEqual(review_key(stage), review_key({4: self.packet}))
        record_search(self.cache, stage, self.reports, attempts)

    def test_exhaustion_carries_reasons_but_never_approval(self):
        self.record(self.attempts)
        self.assertEqual(self.publish()["status"], "provisional")
        self.assertNotIn("shell", self.view.get("accepted", {}))
        row = read(self.cache / "issues.json")["4"]["shell"]
        self.assertEqual(row["pieces"][0]["reasons"], ["Angle mismatch", "High eave"])
        self.assertEqual(row["evidence"], ["Contradictory eaves"])
        require_previous(self.view, "openings", 4)
        self.view["objects"]["main.floor"][1] += 0.001
        with self.assertRaisesRegex(ValueError, "Modified provisional"):
            require_previous(self.view, "openings", 4)

    def test_a_repeated_build_is_not_a_new_attempt(self):
        for attempts in (
            self.attempts[:-1],
            self.attempts[:1] * 6,
            self.attempts + [{"sources": {}, "rejected": {}}],
        ):
            self.record(attempts)
            self.assertEqual(self.publish()["status"], "blocked")
        self.record(self.attempts)
        self.packet["jobs"]["photo-04/roof"]["evidence"] = "Different observation"
        self.assertEqual(self.publish()["status"], "blocked")

    def test_pending_or_broken_shell_cannot_advance(self):
        self.packet["jobs"]["photo-04/roof"]["decision"] = "pending"
        self.record(self.attempts)
        self.assertEqual(self.publish()["status"], "blocked")
        self.packet["survey"]["calibration"]["localOnly"] = False
        self.packet["coverage"]["wallGaps"] = ["opening"]
        self.record(self.attempts)
        self.assertEqual(self.publish()["status"], "blocked")

    def test_replay_cannot_rewrite_an_earlier_layer(self):
        self.view["accepted"] = {"shell": seal(self.view, "shell")}
        original = activate(observations(4), self.view, "openings")
        protect(self.view, original)
        for change in (
            lambda v: v["pose"].__setitem__(0, 0),
            lambda v: v["objects"]["main.floor"].__setitem__(2, 0.2),
            lambda v: v["wall_sections"]["shell.officeBack"].__setitem__(2, 5),
            lambda v: v["parents"].__setitem__("main.floor", "entry.door"),
            lambda v: v["accepted"].clear(),
            lambda v: v["rafter_bearings"].pop(),
            lambda v: next(m for m in v["marks"] if m["phase"] == "shell").update(
                phase="details"
            ),
            lambda v: v["wall_sections"].update(other=["panel"]),
            lambda v: v["marks"].append(v["marks"][0]),
        ):
            damaged = deepcopy(original)
            change(damaged)
            with self.assertRaises(ValueError):
                protect(self.view, damaged)

    def test_only_infill_is_removed_and_frames_stay_seated(self):
        seed = observations(7)
        shell = activate(seed, {}, "shell")
        before = deepcopy(shell)
        current = fit_openings(activate(seed, shell, "openings"))
        from object_agent import temporary

        self.assertFalse(temporary(7, "shell.newPermanentWall"))
        self.assertIn("shell.officeback", current["objects"])
        self.assertNotIn("shell.grille", current["objects"])
        self.assertEqual(
            current["objects"]["entry.grille"][1:6],
            shell["objects"]["shell.grille"][1:6],
        )
        self.assertEqual(shell, before)
        protect(shell, current)
        for key in ("main.floor", "entry.grille"):
            move = deepcopy(current["objects"][key][1:9])
            move[0] += 1
            candidate, _ = proposed(
                current,
                [{"owner": key, "action": "update", "kind": "keep", "transform": move}],
            )
            self.assertIsNone(candidate)

    def test_a_better_projection_cannot_sink_the_oven(self):
        seed = observations(8)
        view = {}
        for phase in ("shell", "openings", "furniture"):
            view = activate(seed, view, phase)
        move = view["objects"]["kitchen.oven"][1:9]
        move[1] = 0
        trial, reason = proposed(
            view,
            [
                {
                    "owner": "kitchen.oven",
                    "action": "update",
                    "kind": "keep",
                    "transform": move,
                }
            ],
        )
        self.assertIsNone(trial)
        self.assertIn("support", reason)

    def test_later_geometry_cannot_erase_a_visible_observation(self):
        from stage_progress import check_visibility

        for iou, missing, rejected in (
            (0.33, False, False),
            (0, False, True),
            (0, True, True),
        ):
            scores = [
                {1: {"iou": 0.5, "missing": False}},
                {1: {"iou": iou, "missing": missing}},
            ]
            with patch("geometry_first.evaluate", side_effect=scores):
                if rejected:
                    with self.assertRaisesRegex(ValueError, "lost earlier observation"):
                        check_visibility(self.view, self.view)
                else:
                    check_visibility(self.view, self.view)

    def test_merge_does_not_create_rafters_or_infill(self):
        from geometry_quality import physical_errors
        from roof_fit import return_fit, roof_fit

        objects = {
            k: r for i in range(1, 15) for k, r in observations(i)["objects"].items()
        }
        self.assertGreater(len(objects["roof.east-2"]), 9)
        # Extra coordinates are cut planes. Reading them as rotations used
        # to crash a cross-camera trial with a trimmed return rafter.
        physical_errors(objects)
        patch = roof_fit(objects) | return_fit(objects)
        self.assertFalse(patch.keys() - objects.keys())
        self.assertNotIn("entry.gable", patch)

    def test_entrance_cap_follows_the_same_measured_wall(self):
        from reconcile import supported_cap

        wall, cap = "entry.benchwall", "entry.gable"
        photos = {i: observations(i)["objects"] for i in [4, 7]}
        options = {k: [(1, i, photos[i][k]) for i in photos] for k in (wall, cap)}
        combined = {wall: photos[7][wall], cap: photos[4][cap]}
        result = supported_cap(options, combined)
        self.assertEqual(result, photos[7][cap])
        self.assertAlmostEqual(result[2], combined[wall][2] + combined[wall][5])

    def test_draft_cannot_replace_last_studio(self):
        from stage_progress import publish_verified

        draft = self.cache / "draft"
        studio = self.cache / "studio"
        for folder, text in ((draft, "new"), (studio, "original")):
            folder.mkdir()
            (folder / "index.html").write_text(text)
        data = {"quality": {"status": "verified"}, "lock": {}}
        for change in (
            {"deferred": {"4": 1}},
            {"quality": {"status": "blocked"}},
            {"lock": {"physical": {"wall": ["gap"]}}},
            {"lock": {"regressions": {"4": ["lost"]}}},
        ):
            self.assertEqual(publish_verified(data | change, draft, studio), draft)
            self.assertEqual((studio / "index.html").read_text(), "original")
        self.assertEqual(publish_verified(data, draft, studio), studio)
        self.assertEqual((studio / "index.html").read_text(), "new")

    def test_details_cannot_move_their_supports(self):
        from geometry_quality import physical_errors, seat_details

        for i in (4, 8, 10, 12, 13):
            view = {}
            seed = observations(i)
            for phase in ("shell", "openings", "furniture"):
                view = activate(seed, view, phase)
            prior = deepcopy(view)
            current = activate(seed, view, "details")
            for k, row in current["objects"].items():
                if k.startswith("kitchen.stool"):
                    row[3] = current["objects"]["kitchen.island"][3]
                if k == "bedroom.pillows":
                    row[2] = 2.0
            self.assertTrue(physical_errors(current["objects"]))
            seat_details(current)
            protect(prior, current)
            self.assertFalse(physical_errors(current["objects"]))
            seated = deepcopy(current)
            seat_details(current)
            self.assertEqual(current, seated)

    def test_only_unaffected_detail_findings_can_be_carried(self):
        from layer_review import unchanged_issues

        names = (
            "changed",
            "touching",
            "child",
            "grouped",
            "visible",
            "approved",
            "outside",
        )
        jobs = {
            k: {"owner": k, "geometry": ["box", n, 0, 0, 0.5, 1, 0.5, 0, 0]}
            for n, k in enumerate(names)
        }
        packet = {"jobs": jobs, "token": "one"}
        changed = deepcopy(packet)
        changed["jobs"]["changed"]["geometry"][1] = 0.5
        changed["jobs"]["visible"]["visible"] = [[1, 2]]
        answers = {k: {"decision": "blocked", "changes": []} for k in jobs}
        answers["approved"]["decision"] = "pass"
        view = {
            "parents": {"child": "changed"},
            "marks": [{"keys": ["changed", "grouped"]}],
        }
        kept = unchanged_issues(packet, changed, answers, view)
        self.assertEqual(list(kept), ["outside"])
        self.assertEqual(kept["outside"]["sourceToken"], "one")
        self.assertEqual(kept["outside"]["decision"], "blocked")

    def test_last_check_cannot_apply_an_unreviewed_edit(self):
        packet = {"1": {"token": "test", "jobs": {"a": {}}}}
        save(self.cache / "stages.json", packet)
        reply = {
            "reviewer": "test",
            "decision": "fix",
            "changes": [{"owner": "chair"}],
            "evidence": "Move left",
        }

        def inspect(folder, packets, workers, scene=False):
            if not packets:
                return {}
            if scene:
                return {(1, None): reply | {"reviewer": "other"}}
            return {(1, "a"): reply}

        with (
            patch("geometry.OUT", self.cache),
            patch("geometry_stages.check_stage") as stage,
            patch("geometry.read", return_value=packet),
            patch("layer_review.read", return_value=packet),
            patch(
                "layer_review.proposed", return_value=({}, "Improved overlap")
            ) as apply,
            patch("layer_review.inspect_batch", side_effect=inspect),
        ):
            iterate("furniture", {1: {}}, self.cache, 2)
        self.assertEqual(apply.call_count, LIMIT - 1)
        result = stage.call_args.kwargs["reviewed"][1]
        self.assertEqual(len(result["cycles"]), LIMIT)
        self.assertEqual(result["scene"]["decision"], "revise")
        self.assertEqual(result["jobs"]["a"]["decision"], "revise")
