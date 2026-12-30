"""Cross-camera Stage 1 trials cannot approve or overwrite the source shell."""

import tempfile
import unittest
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

import hip_fit
import return_fit
import yaml
from geometry import PROP, save
from object_agent import activate, observations
from scene import digest
from shell_connectivity import floor_coverage
from shell_loop import inventory
from shell_quality import inspect_shell, shared_wall_conflicts
from shell_reconcile import (
    SEAM_CONFLICT,
    combine,
    experiment,
    hip_profile,
    lost_joints,
    proposals,
    rebuild,
    snapshot,
    stock,
)


class Reconciliation(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.views = {i: activate(observations(i), {}, "shell") for i in (4, 7, 8, 10)}
        cls.groups = yaml.safe_load(
            (PROP / "architecture/shell-groups.yaml").read_text()
        )
        cls.wall = cls.groups["return"]
        cls.samples = return_fit.measurements(cls.views, cls.wall)

    def test_office_and_pool_are_different_walls(self):
        hall = self.views[7]
        pool = activate(observations(1), {}, "shell")
        self.assertNotIn("shell.terraceEnd", hall["objects"])
        self.assertIn("shell.terraceEnd", pool["objects"])
        self.assertFalse(shared_wall_conflicts({1: pool, 7: hall})[7])
        for key in ("shell.officeWest", "shell.terraceWest"):
            self.assertEqual(floor_coverage(hall["objects"])[key], 1)
            missing = deepcopy(hall)
            del missing["objects"][key]
            self.assertTrue(inspect_shell(missing)["wallGaps"])

    def test_recover_common_office_plane_without_approving_the_seam(self):
        views = {i: self.views[i] for i in (4, 7)}
        initial = deepcopy(views)
        # Independent roof estimates before the coupled fit.
        initial[4]["objects"][hip_fit.HIP] = [
            "roof",
            8.305,
            3.45211618,
            -4.79572862,
            4.528512,
            0.1,
            4.73,
            -90,
            17.931437,
        ]
        initial[7]["objects"][hip_fit.HIP] = [
            "roof",
            8.325,
            3.56947425,
            -5.51315461,
            3.527026,
            0.1,
            4.7,
            -90,
            35.436054,
        ]
        planes = hip_fit.alternatives(initial, hip_profile())
        self.assertEqual(next(planes), hip_fit.hip_stock(hip_profile(), 2.64, 0.52))
        plane = next(planes)
        self.assertEqual(plane, hip_fit.hip_stock(hip_profile(), 2.61, 0.535))
        result, trial = experiment(
            views,
            {i: inventory(v) for i, v in views.items()},
            {hip_fit.HIP: plane},
            [],
            [],
        )
        self.assertEqual(result["rejected"], {4: [SEAM_CONFLICT], 7: [SEAM_CONFLICT]})
        self.assertNotEqual(
            trial[4]["objects"][hip_fit.HIP][9:], trial[7]["objects"][hip_fit.HIP][9:]
        )
        for i, v in trial.items():
            self.assertEqual(v["pose"], views[i]["pose"])
            self.assertEqual(v["objects"][hip_fit.HIP][:9], plane)
            probes = [
                (x, y, end, k)
                for x, y, end, k in inspect_shell(v)["measuredBeams"]
                if k.startswith("p07.hip")
            ]
            self.assertEqual(len(probes), 15 if i == 4 else 18)
            self.assertLessEqual(max(abs(y - end) for _, y, end, _ in probes), 2)
            self.assertEqual(
                [(x, y, k) for x, y, _, k in probes],
                [
                    (x, y, k)
                    for x, y, _, k in inspect_shell(views[i])["measuredBeams"]
                    if k.startswith("p07.hip")
                ],
            )

    def test_office_outline_cannot_be_supplied_by_an_unrelated_beam(self):
        measured = inspect_shell(self.views[4])["measuredBeams"]
        self.assertFalse(list(hip_fit.edge_issues(4, measured, hip_profile())))
        for mark in measured:
            if mark[:2] == [312, 384]:
                mark[3] = "p07.hiprafter7"
            elif mark[:2] == [524, 316]:
                mark[3] = "entry.beam"
            elif mark[:2] == [518, 329]:
                mark[3] = hip_fit.TIMBER
        self.assertEqual(len(list(hip_fit.edge_issues(4, measured, hip_profile()))), 3)

    def test_hall_rafters_can_hit_the_foot_and_miss_the_whole_run(self):
        v = deepcopy(self.views[7])
        coverage = inspect_shell(v)
        samples = [
            sample
            for k, trace in coverage["beamTraces"].items()
            if k.startswith("p07.hiprafter")
            for sample in trace["samples"]
        ]
        self.assertEqual(len(samples), 38)
        self.assertLessEqual(max(abs(y - x) for _, x, y in samples), 1)
        # Previous skew still fits the measured tip and both 3D bearings.
        key = "p07.hiprafter5"
        v["objects"][key] = [
            "beam",
            8.93062035437,
            3.14519063494,
            -5.65435488088,
            2.94977128801,
            0.14823200756,
            0.066,
            -81.7489954967,
            27.89952567899,
        ]
        failed = inspect_shell(v)
        self.assertIn([67, 223, 224, key], failed["measuredBeams"])
        self.assertTrue(
            all(end["bearing"] for end in failed["rafterEnds"][key].values())
        )
        errors = [e for e in failed["profileErrors"] if e["label"].startswith(key)]
        self.assertEqual(len(errors), 8)
        self.assertEqual(errors[0]["observed"], [120])

    def test_change_of_pitch_moves_neighbouring_members(self):
        view = deepcopy(self.views[4])
        plane = hip_fit.hip_stock(hip_profile(), 2.64, 0.545)
        w = rebuild(view, {hip_fit.HIP: plane}, ())
        self.assertEqual(view, self.views[4])
        for key in (hip_fit.TIMBER, "p07.hiprafter3", "p04.west20", "p04.officeCap"):
            self.assertNotEqual(view["objects"][key][:9], w["objects"][key][:9])
        self.assertEqual(view["objects"]["entry.beam"], w["objects"]["entry.beam"])
        ends = inspect_shell(w)["rafterEnds"]["p04.west20"]
        self.assertTrue(ends["high"]["bearing"] and ends["low"]["bearing"])

    def test_kitchen_return_moves_only_the_attached_ends(self):
        v = self.views[4]
        rows = stock(self.views[10], self.wall)
        members = return_fit.move_bearings(v, rows)
        self.assertEqual(set(members), {"entry.landing", "entry.soffit", "entry.beam"})
        for key in ("entry.landing", "entry.soffit"):
            g = members[key]
            self.assertAlmostEqual(g[3] - g[6] / 2, 0.37)
            self.assertAlmostEqual(g[3] + g[6] / 2, 3.2)
        old, new = v["objects"]["entry.beam"], members["entry.beam"]
        for a, b in zip(
            hip_fit.beam_end(old, 1), hip_fit.beam_end(new, 1), strict=True
        ):
            self.assertAlmostEqual(a, b)
        self.assertAlmostEqual(hip_fit.beam_end(new, -1)[2], 3.2)
        self.assertNotIn(
            "entry.beam", return_fit.move_bearings(v, rows | {"entry.beam": old})
        )

    def test_held_out_edge_does_not_steer_joint_fit(self):
        shape = return_fit.fit(self.views, self.samples)
        controls = [s for s in self.samples if s[1] != 2]
        self.assertEqual(shape, return_fit.fit(self.views, controls))
        errors = return_fit.residuals(self.views, self.samples, shape)
        self.assertGreater(errors[4]["withheld"], 100)
        self.assertAlmostEqual(
            max(
                e for row in errors.values() for k, e in row.items() if k != "withheld"
            ),
            16.25,
            places=2,
        )
        consensus = return_fit.fit(self.views, self.samples, skip=4)
        self.assertEqual(return_fit.outside(self.views, self.samples, consensus), [4])
        self.assertAlmostEqual(consensus[0], 10.55, places=2)

    def test_pixel_and_length_allowances_do_not_stack(self):
        with patch(
            "return_fit.trace_projection",
            side_effect=lambda p, s, t, y: (t["xz"][0] * 100, 0),
        ):

            def fails(u):
                return return_fit.outside(
                    self.views, [(4, 0, u, 300, 2)], [1, 2, 0.2, 11]
                )

            self.assertFalse(fails(112))
            self.assertEqual(fails(112.5), [4])

    def test_fixed_supports_and_unchanged_roof_disputes(self):
        before = deepcopy(self.views)
        rows = stock(self.views[10], self.wall)
        jobs = {i: inventory(v) for i, v in self.views.items()}
        result, trial = experiment(
            self.views, jobs, rows, self.samples, [], self.wall["members"]
        )
        self.assertEqual(self.views, before)
        self.assertEqual(set(result["rejected"]), {4, 7})
        self.assertTrue(any("above main.roof" in e for e in result["rejected"][7]))
        self.assertEqual(result["affected"][10], [])
        for i, v in trial.items():
            self.assertEqual(v["pose"], self.views[i]["pose"])
            self.assertEqual(stock(v, self.wall), rows)
            self.assertNotIn("accepted", v)

    def test_replacing_a_contact_with_a_different_path_is_detected(self):
        a = ["panel", 0, 0, 0, 2, 2, 0.15, 0, 0]
        b = ["beam", 0, 2, 0, 2, 0.2, 0.2, 0, 0]
        moved = b.copy()
        moved[2] += 0.01
        self.assertEqual(
            lost_joints({"wall": a, "beam": b}, {"wall": a, "beam": moved}, {"wall"}),
            ["beam"],
        )

    def test_combine_before_trimming_and_reject_overlapping_owners(self):
        reports = {}
        for name in ("entrance", "roof"):
            rows = next(proposals(self.views, self.groups[name], []))[1]
            reports[name] = {
                "photos": list(self.views),
                "trials": [{"source": "first", "stock": rows}],
            }
        with patch(
            "shell_reconcile.rebuild", side_effect=ValueError("lost seat")
        ) as call:
            result = combine(self.views, self.groups, reports)
            self.assertEqual(set(result[0]["rejected"]), set(self.views))
            for args in call.call_args_list:
                self.assertIn("entry.pitch", args.args[1])
                self.assertIn("main.roof2", args.args[1])
        with self.assertRaisesRegex(ValueError, "same member"):
            combine(self.views, self.groups, reports | {"duplicate": reports["roof"]})

    def test_pose_change_invalidates_snapshot(self):
        with tempfile.TemporaryDirectory() as root:
            folder = Path(root)
            (folder / "revision").mkdir()
            path = folder / "revision/shell.json"
            v = deepcopy(self.views[4])
            entry = {"photo": 4, "token": "revision", "reconciliationInput": digest(v)}
            save(path, v)
            self.assertEqual(snapshot(entry, folder)["pose"], v["pose"])
            v["pose"][0] += 0.05
            save(path, v)
            with self.assertRaisesRegex(ValueError, "Rebuild"):
                snapshot(entry, folder)
