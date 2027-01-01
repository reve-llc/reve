"""A clear photograph in isolation can still be incompatible with another camera."""

import tempfile
import unittest
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

import numpy as np
from cross_calibration import (
    calibration_checkpoint,
    check_links,
    progress,
    propose,
    read_links,
    stalled,
    triangulate,
    validate,
)
from geometry_stages import assess, check_cameras
from metrics import photo
from object_agent import activate, observations
from perspective import initial, project
from shell_quality import (
    NEAR,
    camera_errors,
    clipped_pieces,
    near_corners,
    render_shell,
)


class CrossCalibration(unittest.TestCase):
    def setUp(self):
        self.cache = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.views = {
            i: {
                "photo": i,
                "pose": initial([x, 1.4, 4, 0, 1.2, 0, 65]) + [10, -3],
                "shared_traces": [],
                "objects": {"floor": ["box", 0, 0, 0, 2, 0.1, 2, 0, 0]},
            }
            for i, x in [(4, -1), (7, 1)]
        }
        self.poses = {i: v["pose"] for i, v in self.views.items()}
        self.shapes = {i: photo(i).shape for i in self.views}
        self.links = [
            {
                "label": str(j),
                "group": str(j // 2),
                "check_only": j == 4,
                "photos": {
                    i: [*project(p, self.shapes[i], xyz).tolist(), 1]
                    for i, p in self.poses.items()
                },
            }
            for j, xyz in enumerate(
                [[0, 0.1, 0.5], [1, 1, 0], [-1, 2, -1], [0, 2, 1], [0, 1.5, 0]]
            )
        ]

    def test_bedroom_cameras_agree_beyond_the_headwall(self):
        views = {i: observations(i) for i in (4, 7, 8, 10, 12, 13)}
        links = read_links(views)
        checks = check_links(views, links)
        for i in (12, 13):
            self.assertFalse(any(c["conflict"] for c in checks[i]))
            held = {c["group"] for c in checks[i] if c["checkOnly"]}
            self.assertTrue({"rear hip", "headwall", "shelf", "lamps", "hat"} <= held)
            fan = next(c for c in checks[i] if c["group"] == "fan")
            self.assertFalse(fan["checkOnly"])
            np.testing.assert_allclose(fan["projected"], fan["sample"][:2], atol=1.5)
            marginal = [c["group"] for c in checks[i] if c.get("withinPixel")]
            self.assertEqual(marginal, ["footboard"] * 3)
        # The previous pair fit all four rafter feet but disagreed at
        # the ceiling and the foreground, well beyond pixel rounding.
        for i, camera, roll in (
            (
                12,
                [
                    7.1046143,
                    1.0135109,
                    -7.06,
                    9.0227279,
                    -0.0739459,
                    -12.6401683,
                    108.9750903,
                ],
                -0.35081613,
            ),
            (
                13,
                [
                    9.5836664,
                    1.2351567,
                    -7.1199312,
                    6.2708769,
                    0.4129869,
                    -12.0544487,
                    104.1586063,
                ],
                1.59024469,
            ),
        ):
            pose = initial(camera)
            pose[6] = np.deg2rad(roll)
            views[i]["pose"] = pose
        old = check_links(views, links)
        for i in (12, 13):
            self.assertEqual(
                {c["group"] for c in old[i] if c["conflict"]}, {"fan", "footboard"}
            )

    def test_intersection_in_native_pixels_requires_positive_depth_and_parallax(self):
        marks = self.links[0]["photos"]
        point, ok = triangulate(self.poses, marks, self.shapes)
        self.assertTrue(ok)
        np.testing.assert_allclose(point, [0, 0.1, 0.5], atol=1e-8)
        poses = {4: self.poses[4], 7: self.poses[4]}
        self.assertFalse(
            triangulate(
                poses, {i: marks[4] for i in poses}, {i: self.shapes[4] for i in poses}
            )[1]
        )
        poses = {i: initial([x, 1, 0, x, 1, -2, 60]) for i, x in [(4, -1), (7, 1)]}
        marks = {
            i: [self.shapes[i][1] / 2 + x, self.shapes[i][0] / 2, 1]
            for i, x in [(4, -200), (7, 200)]
        }
        self.assertFalse(triangulate(poses, marks, self.shapes)[1])

    def test_reprojection_is_independent_of_fitted_walls_and_held_out_samples(self):
        v = deepcopy(self.views)
        v[4]["objects"].clear()
        self.assertFalse(any(c["conflict"] for c in check_links(v, self.links)[4]))
        v[4]["pose"][4] += 0.03
        before = check_links(v, self.links)
        self.assertTrue(all(c["conflict"] for c in before[4]))
        first = propose(v, self.links, [])
        self.assertFalse(any(c["conflict"] for c in check_links(first, self.links)[4]))
        self.links[-1]["photos"][4][1] += 35
        second = propose(v, self.links, [])
        self.assertEqual(first, second)
        self.assertTrue(check_links(second, self.links)[4][-1]["conflict"])

    def test_an_unchanged_result_does_not_consume_attempts(self):
        state = {}
        for x in [0, 1, 1, 0, 2]:
            state = progress(state, {"landing": ("camera", x), "roof": ("camera", 1)})
            self.assertEqual(stalled(state), [])
        self.assertEqual(
            stalled(progress(state, {"landing": ("camera", 3)})), ["landing"]
        )
        self.assertEqual(stalled(progress(state, {"landing": ("new camera", 3)})), [])
        self.assertEqual(progress(state, {}), {})

    def test_three_changed_floor_estimates_reopen_once_without_blindly_moving_camera(
        self,
    ):
        conflicts = {
            4: {"floor": ["conflicts with photo 07"]},
            7: {"floor": ["conflicts with photo 04"]},
        }
        ranges = {4: [], 7: []}
        with (
            patch("cross_calibration.read_links", return_value=self.links),
            patch("cross_calibration.propose", return_value=None) as fit,
        ):
            for attempt in [0, 1, 2, 2, 3, 3]:
                self.views[4]["objects"]["floor"][1] = 3 + attempt
                result, trial = calibration_checkpoint(
                    self.views, ranges, conflicts, [], self.cache
                )
                self.assertIsNone(trial)
                self.assertEqual(result[4]["hold"], attempt == 3)
                self.assertEqual(result[7]["hold"], attempt == 3)
                self.assertEqual(fit.call_count, int(attempt == 3))
            result, _ = calibration_checkpoint(
                self.views, ranges, {4: {}, 7: {}}, [], self.cache
            )
            self.assertFalse(result[4]["hold"])

    def test_repeated_marks_on_one_fixture_do_not_move_a_camera(self):
        self.views[4]["pose"][4] += 0.03
        with (
            patch("cross_calibration.read_links", return_value=self.links[:2]),
            patch("cross_calibration.propose") as fit,
        ):
            result, trial = calibration_checkpoint(
                self.views, {4: [], 7: []}, {4: {}, 7: {}}, [], self.cache
            )
            self.assertTrue(result[4]["hold"])
            self.assertIsNone(trial)
            fit.assert_not_called()

    def test_failed_refit_rolls_back_the_entire_group(self):
        baseline = deepcopy(self.views)
        candidate = deepcopy(self.views)
        candidate[4]["pose"][1] += 0.1
        for failing in (True, False):
            reports = {i: {"hold": True, "checkpoint": "trial"} for i in self.views}
            (self.cache / "calibration").mkdir(exist_ok=True)
            (self.cache / "calibration" / "trial.json").write_text("{}")
            with (
                patch("geometry_stages.shared_evidence", return_value=({}, {})),
                patch("geometry_stages.yaml.safe_load", return_value=[]),
                patch(
                    "geometry_stages.calibration_checkpoint",
                    return_value=(reports, [candidate]),
                ),
                patch("geometry_stages.read_links", return_value=[]),
                patch(
                    "geometry_stages.validate",
                    return_value=(
                        {4: [], 7: []},
                        {4: ["lost roof edge"]} if failing else {},
                        {},
                    ),
                ),
                patch(
                    "geometry_first.independent",
                    side_effect=lambda i, *a, **kw: candidate[i],
                ) as refit,
            ):
                check_cameras(self.views, self.cache)
                self.assertEqual(self.views, baseline if failing else candidate)
                self.assertEqual(reports[7]["hold"], failing)
                self.assertEqual(refit.call_count, 2)

    def test_hold_overrides_local_pass(self):
        view = {"phase": "shell", "objects": {}, "accepted": {"shell": "old"}}
        scene = dict.fromkeys(("missing", "invented", "relationships"), "Checked")
        scene.update(decision="pass", reviewer="scene", evidence="all clear")
        answers = {"token": "v", "jobs": {}, "scene": scene}
        coverage = {"pixels": 0, "wallGaps": []}
        self.assertTrue(assess(view, {}, "v", answers, coverage, camera_hold=True))
        self.assertNotIn("shell", view["accepted"])

    def test_a_foot_must_belong_to_the_measured_wall_edge(self):
        views = {i: observations(i) for i in (4, 7, 8, 10, 12, 13)}
        link = next(link for link in read_links(views) if "corner" in link)
        self.assertFalse(check_links(views, [link])[4][0]["conflict"])
        trace = next(
            t for t in views[4]["shared_traces"] if t["label"] == link["corner"]
        )
        # The old trace follows the office side. Even an exact cross-view
        # match of the foot cannot repair a mislabeled local vertical.
        trace["samples"] = [[665, 350, 2], [665, 430, 2], [664, 540, 3]]
        for checks in check_links(views, [link]).values():
            if checks:
                self.assertTrue(checks[0]["conflict"])
                self.assertEqual(checks[0]["cornerMismatch"], [4])
        trace["samples"] = [[675, 350, 2]]
        self.assertTrue(check_links(views, [link])[4][0]["conflict"])
        with self.assertRaisesRegex(ValueError, "Invalid corner witness"):
            check_links(views, [link | {"check_only": False}])

    def test_actual_photographs_have_independent_checks(self):
        views = {i: observations(i) for i in (4, 7, 8, 10, 12, 13)}
        links = read_links(views)
        checks = check_links(views, links)
        for rows in checks.values():
            self.assertTrue(any(c["checkOnly"] for c in rows))
            self.assertTrue(any(not c["checkOnly"] for c in rows))
        self.assertEqual(
            len({c["group"] for c in checks[4] if c["label"].startswith("Oven")}), 1
        )

    def test_wall_landmark_cannot_float_in_front_of_its_survey_plane(self):
        link = self.links[0] | {"plane": ["z", 0.5]}
        rows = check_links(self.views, [link])[4]
        self.assertFalse(rows[0]["conflict"])
        self.assertEqual(rows[0]["plane"], ["z", 0.5])
        # The rays still intersect perfectly in free space.
        link["plane"][1] = 0
        self.assertTrue(check_links(self.views, [link])[4][0]["conflict"])
        fit = propose(self.views, [link], [])
        self.assertFalse(check_links(fit, [link])[4][0]["conflict"])
        for bad in (["w", 0], ["z", float("nan")], [0]):
            with self.assertRaisesRegex(ValueError, "survey plane"):
                check_links(self.views, [link | {"plane": bad}])

    def test_clipped_dining_trial_passed_the_original_ray_test(self):
        view = activate(observations(4), {}, "shell")
        self.assertFalse(camera_errors(view))
        view["pose"] = [
            6.060001,
            1.63745754,
            6.6527867,
            0.464765934,
            -0.025174426,
            1.402069394,
            0.014565764,
            -8.608923,
            -26.863908,
        ]
        self.assertFalse(render_shell(view)[2].any())
        self.assertLess(near_corners(view["pose"], self.shapes[4])[:, 0].min(), 6.06)
        self.assertIn("shell.diningSouth", camera_errors(view)["Lens clearance"])
        renderer = (
            Path(__file__).resolve().parents[1] / "studio/geometry-first/renderer.js"
        )
        self.assertIn(f"camera.near = {NEAR};", renderer.read_text())

    def test_near_plane_checks_between_corner_rays_and_excludes_outside(self):
        v = self.views[4]
        v["pose"] = initial([0, 0, 0, 0, 0, -1, 90])
        v["objects"] = {
            name: ["box", x, 0, z, 0.0005, 0.0005, 0.0005, 0, 0]
            for name, x, z in [
                ("inside", 0.004, -0.012),
                ("beside", 0.014, -0.001),
                ("beyond", 0, -0.03),
                ("behind", 0, 0.001),
            ]
        }
        self.assertEqual(clipped_pieces(v), ["inside"])

    def test_held_out_return_rejects_pose_fitting_both_near_edges(self):
        v = activate(observations(4), {}, "shell")
        v["pose"] = [
            6.07208471,
            1.68734732,
            7.53359546,
            0.28265897,
            0.02267673,
            1.24076274,
            0.02953782,
            -107.4441,
            -78.796,
        ]
        rows, rejects, _ = validate({4: v}, [], [], cameras_only=True)
        self.assertEqual(len(rows[4]), 3)
        self.assertEqual(rejects[4], [r["label"] for r in rows[4]])
        self.assertEqual(len({r["group"] for r in rows[4]}), 1)
        for row in rows[4]:
            self.assertTrue(row["checkOnly"] and not row["peers"])
            self.assertGreater(row["projected"][0] - row["sample"][0], 130)
        v["camera_survey"]["check_verticals"][0]["samples"] *= 2
        with self.assertRaisesRegex(ValueError, "survey edge"):
            check_links({4: v}, [])

    def test_joint_camera_sampling_does_not_relax_the_fit(self):
        view = self.views[4]
        view["pose"] = initial([0, 1, 0, 0, 1, -1, 90])
        view["objects"] = {}
        h, w = self.shapes[4][:2]
        sample = [w / 2 + 4, h // 2, 3]
        view["camera_survey"] = {
            "verticals": [],
            "feet": [],
            "floor_lines": [],
            "offset_sigma_px": 60,
            "joint_verticals": [[0, -3, *sample]],
            "check_verticals": [
                {
                    "label": "Held edge",
                    "xz": [0, -3],
                    "samples": [sample, [w / 2, h // 2 + 10, 3]],
                }
            ],
        }
        rows, rejects, _ = validate({4: view}, [], [], cameras_only=True)
        self.assertFalse(rejects)
        self.assertTrue(rows[4][0]["withinPixel"])
        sample[0] += 0.01
        view["camera_survey"]["joint_verticals"][0][2] += 0.01
        rows, rejects, _ = validate({4: view}, [], [], cameras_only=True)
        self.assertEqual(
            rejects[4], [rows[4][0]["label"], "Surveyed corner or floor contact"]
        )

    def test_camera_only_sampling_checks_a_common_position_without_moving_the_bands(
        self,
    ):
        views = {
            i: {"pose": initial([0, 1, 0, 0, 1, -1, 90]), "photo": i} for i in (8, 10)
        }
        line = {
            "label": "Corner",
            "plane": ["z", -4],
            "coordinate": "x",
            "photos": {8: [[635, 400], [639, 400]], 10: [[646, 420], [641, 420]]},
        }
        _, failures, rows = validate(views, [], [line], cameras_only=True)
        self.assertFalse(failures)
        limits = rows[8][0]["ranges"]
        self.assertLess(limits[8][1], limits[10][0])
        line["photos"][10][1][0] += 0.01
        _, failures, _ = validate(views, [], [line], cameras_only=True)
        self.assertEqual(failures, {8: ["Corner"], 10: ["Corner"]})
