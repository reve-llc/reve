"""Cross-camera Stage 1 trials cannot approve or overwrite the source shell."""

import tempfile
import unittest
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

import return_fit
import yaml
from geometry import PROP, save
from object_agent import activate, observations
from scene import digest
from shell_connectivity import floor_coverage
from shell_loop import inventory
from shell_quality import inspect_shell, shared_wall_conflicts
from shell_reconcile import combine, experiment, lost_joints, proposals, snapshot, stock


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
