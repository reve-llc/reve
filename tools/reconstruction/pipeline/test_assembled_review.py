"""Visual verdicts apply only to the exact draft images shown to the reviewer."""

from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch

import assembled_review as runner
from geometry import read, save
from reconcile import lock_seal
from scene import digest
from visual_review import fingerprint


class AssemblyReview(TestCase):
    def setUp(self):
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        self.enterContext(patch.multiple(runner, DRAFT=root, REVIEWS=root))
        files = {}
        for stage in ("photo", "independent", "reconciled", "final"):
            path = root / f"{stage}-7.webp"
            path.write_text(stage)
            files[path.name] = fingerprint(path)
        self.final = path
        panel = ["panel", 0, 0, 0, 1, 2, 0.1, 90, 0]
        lock = {
            "round": 8,
            "objects": {"door": panel},
            "open": {"door": [*panel[:7], 10, 0]},
            "cameras": {},
        }
        lock["seal"] = lock_seal(lock)
        mark = {
            "name": "Door",
            "keys": ["door"],
            "agent": "07/door",
            "outline": [1, 2, 3, 4],
        }
        jobs = runner.review_jobs([mark])
        token = digest([files, lock["seal"], jobs])
        folder = root / token
        folder.mkdir()
        self.record = folder / "verdicts.json"
        save(
            folder / "queue.json",
            {"photo": 7, "token": token, "files": files, "jobs": jobs},
        )
        self.data = {
            "lock": lock,
            "views": {"7": {"marks": [mark], "photo": 7, "review": {"token": token}}},
        }

    def units(self):
        return list(runner.assignments(self.data, ["7"]))

    def test_collection_rejects_a_partial_draft(self):
        with (
            patch("object_quality.load_study", return_value=(self.data, {})),
            self.assertRaisesRegex(runner.StaleAssignment, "fourteen"),
        ):
            runner.collect()

    def test_separate_verdicts_and_resume(self):
        scene, job = self.units()
        self.assertIsNone(scene[1])
        self.assertEqual(job[1]["07/door"]["objects"]["door"][7], 10)
        row = {"decision": "revise", "evidence": "The handle is missing."}
        with patch.object(
            runner, "review", return_value={"reviewer": "piece", "07/door": row}
        ):
            runner.inspect(job)
        self.assertEqual(self.units(), [scene])
        with patch.object(runner, "review", return_value={"reviewer": "scene", **row}):
            runner.inspect(scene)
        self.assertEqual(self.units(), [])
        record = read(self.record)
        self.assertEqual(record["jobs"]["07/door"]["reviewer"], "piece")
        self.assertEqual(record["scene"]["reviewer"], "scene")

    def test_changed_capture_cannot_receive_a_verdict(self):
        scene, _ = self.units()

        def swap(*args):
            self.final.write_text("different render")
            return {
                "decision": "pass",
                "reviewer": "scene",
                "evidence": "Handle is visible.",
            }

        with (
            patch.object(runner, "review", side_effect=swap),
            self.assertRaises(runner.StaleAssignment),
        ):
            runner.inspect(scene)
        self.assertFalse(self.record.exists())

    def test_changed_outline_invalidates_queue(self):
        self.data["views"]["7"]["marks"][0]["outline"][1] += 1
        with self.assertRaises(runner.StaleAssignment):
            self.units()

    def test_empty_reply_stays_pending(self):
        scene, _ = self.units()
        with (
            patch.object(
                runner,
                "review",
                return_value={"decision": "pass", "reviewer": "scene", "evidence": " "},
            ),
            self.assertRaises(ValueError),
        ):
            runner.inspect(scene)
        self.assertFalse(self.record.exists())
