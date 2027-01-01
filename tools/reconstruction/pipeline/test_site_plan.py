"""Camera-first ordering, floor clearance, placement and bounded restarts."""

from copy import deepcopy
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch

import handoff
import site_plan
import yaml
from geometry import read, save
from geometry_first import run
from object_agent import activate, observations
from reconcile import lock_seal, verify


class Plan(TestCase):
    @classmethod
    def setUpClass(cls):
        cls.plan = site_plan.prepare()

    def test_plan_only_and_invalid_camera_stop_before_fitting(self):
        with (
            patch("geometry_first.independent", side_effect=AssertionError),
            patch("site_plan.export") as export,
            patch("handoff.write") as checkpoint,
        ):
            run(0)
            export.assert_called_once()
            self.assertEqual(checkpoint.call_args.args[1], "plan")
            with (
                patch("site_plan.camera_errors", return_value={"lens": "blocked"}),
                patch("site_plan.validate", side_effect=AssertionError),
                self.assertRaisesRegex(ValueError, "camera calibration"),
            ):
                run()
            self.assertEqual(checkpoint.call_count, 1)

    def test_calibration_requires_all_14(self):
        with self.assertRaisesRegex(ValueError, "per photo"):
            site_plan.cameras(self.plan, {1: activate(observations(1), {}, "shell")})
        p = deepcopy(self.plan)
        p["registered"][4][0] = 6
        with self.assertRaisesRegex(ValueError, "inside"):
            site_plan.cameras(
                p, {i: activate(observations(i), {}, "shell") for i in site_plan.PHOTOS}
            )

    def test_evidence_and_camera_frames(self):
        p = self.plan
        self.assertEqual(set(p["reviews"]), set(range(1, 15)))
        self.assertEqual(set(p["evidence"]["dining.table"]), {4, 8, 10})
        self.assertEqual(set(p["evidence"]["bathC.screen"]), {6, 14})
        for i, cam in p["cameras"].items():
            survey = p["registered"].get(i, cam["local"])
            offset = p["origins"].get(i, [0, 0, 0])
            self.assertEqual(
                cam["site"][:3],
                [a + b for a, b in zip(survey[:3], offset, strict=True)],
            )
            self.assertEqual(cam["site"][3:], survey[3:])
            self.assertLess(cam["edges"][0], cam["edges"][1])
        for k, (room, *_) in p["footprints"].items():
            self.assertEqual(not p["evidence"][k], room in p["estimated"])

    def test_missing_and_incorrect_review_stop_build(self):
        source = yaml.safe_load(site_plan.SOURCE.read_text())
        for k in ("bed2", "dining.table"):
            source["reviews"][1][0] = [k]
            with TemporaryDirectory() as tmp:
                path = Path(tmp) / "input.yaml"
                path.write_text(yaml.safe_dump(source))
                with (
                    patch("site_plan.SOURCE", path),
                    self.assertRaisesRegex(ValueError, "direct plan evidence"),
                ):
                    site_plan.prepare()

    def test_tour_contacts_extend_study_and_keep_camera_evidence(self):
        site = self.plan["site"]
        self.assertEqual(self.plan["revision"], site["studyRevision"])
        self.assertEqual(self.plan["cameras"], site["cameras"])
        for key, row in self.plan["footprints"].items():
            self.assertEqual(site["footprints"][key], row)
        for key in ("suite.ladder", "bedroom.bench", "office.lamp"):
            self.assertIn(key, site["footprints"])
            self.assertTrue(site["evidence"][key])
        for i, (keys, _) in site["reviews"].items():
            self.assertTrue(site["outlines"][keys[0]][i])
        self.assertFalse(
            any("office.lamp" in group for group in site["attachments"].values())
        )

    def test_reject_camera_turning_away_from_one_reviewed_piece(self):
        p = deepcopy(self.plan)
        p["cameras"][4]["edges"] = [-0.01, 0.01]
        with self.assertRaisesRegex(ValueError, "faces away"):
            site_plan.check_evidence(p, {i: observations(i) for i in site_plan.PHOTOS})

    def test_detect_known_collisions(self):
        for key, x, z, cause in [
            ("dining.south", 7.01, 4.98, "overlaps"),
            ("dining.west", 6.54, 4.17, "overlaps"),
            ("living.chair", 7.55, 1.2, "overlaps"),
            ("office.shelves", 9.65, -4.72, "wall"),
            ("bedroom.foliage", 7.3, -7.3, "passage"),
            ("kitchen.oven", 12.61, 5.81, "overlaps"),
            ("bathC.greenCabinet", 10.05, 11.41, "outside"),
            ("laundry.rack", 13.19, 5.77, "wall"),
        ]:
            plan = deepcopy(self.plan)
            plan["footprints"][key][1:3] = x, z
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, cause):
                site_plan.validate(plan)

    def test_rotated_rectangles_and_touching_edges(self):
        chair = site_plan.corners([0, 1, 0.4, 0.4, 0])
        table = site_plan.corners([0, 0, 2, 0.5, 0])
        self.assertFalse(site_plan.overlaps(chair, table))
        for yaw in (80, 90, -93):
            self.assertTrue(
                site_plan.overlaps(chair, site_plan.corners([0, 0, 2, 0.5, yaw]))
            )
        self.assertFalse(
            site_plan.overlaps(chair, site_plan.corners([0, 0, 1, 1.6, 0]))
        )
        for w in (-1, 0, float("nan"), float("inf")):
            with self.assertRaises(ValueError):
                site_plan.corners([0, 0, w, 1, 0])

    def test_attachments_follow_support_in_its_own_frame(self):
        plan = {
            "attachments": {"desk": ["lamp"]},
            "footprints": {"desk": ["Office", 2, 2, 2, 1, 90]},
        }
        rows = {
            "desk": ["box", 0, 0, 0, 1, 1, 1, 0, 0],
            "lamp": ["box", 0.2, 1, 0, 0.2, 0.3, 0.2, 0, 0],
        }
        base = deepcopy(rows)
        placed = site_plan.apply(plan, rows)
        self.assertEqual(rows, base)
        self.assertEqual(placed["lamp"][1:4], [2, 1, 1.6])
        self.assertEqual(placed["lamp"][7], 90)
        self.assertEqual(site_plan.apply(plan, placed), placed)

    def test_plan_changes_break_lock(self):
        lock = {
            "round": 8,
            "objects": {},
            "open": {},
            "offsets": {},
            "cameras": {},
            "plan": self.plan["revision"],
        }
        lock["seal"] = lock_seal(lock)
        verify(lock)
        lock["plan"] = "revised"
        with self.assertRaises(ValueError):
            verify(lock)

    def test_handoff_is_bounded_and_rejects_stale_work(self):
        with TemporaryDirectory() as tmp, patch("handoff.ROOT", Path(tmp)):
            views = {
                7: {
                    "deferred": {
                        "shell": {
                            "reason": "held",
                            "pieces": [
                                {"agent": str(n), "reasons": ["evidence"]}
                                for n in range(13)
                            ],
                        }
                    }
                }
            }
            handoff.write(self.plan, "shell", {"status": "blocked"}, views)
            first = handoff.packet_for(7)
            self.assertEqual(first["target"], 2)
            self.assertEqual(len(first["findings"]), 6)
            handoff.write(self.plan, "furniture", {"status": "provisional"})
            self.assertEqual(handoff.packet_for(7)["target"], 6)
            self.assertEqual(
                handoff.packet_for(7, "shell", 3)["findings"][0]["agent"], "12"
            )
            with (
                patch("handoff.source_id", return_value="changed"),
                self.assertRaisesRegex(ValueError, "Source changed"),
            ):
                handoff.packet_for(7)
            file = Path(tmp) / "furniture/07.json"
            save(file, read(file) | {"target": 10})
            with self.assertRaisesRegex(ValueError, "Incomplete"):
                handoff.packet_for(7)
