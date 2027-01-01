"""The shared plane can be recovered without approving all three ceilings."""

import unittest
from copy import deepcopy
from unittest.mock import patch

import numpy as np
import yaml
from entrance_fit import Entrance, gaps
from geometry import PROP
from geometry_quality import rafter_fits
from object_agent import activate, observations
from shell_quality import inspect_shell, rafter_bears_on
from shell_reconcile import entrance_trial


class EntranceFit(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.views = {i: activate(observations(i), {}, "shell") for i in (4, 7, 8, 10)}
        cls.profile = yaml.safe_load(
            (PROP / "architecture/entrance-pitch.yaml").read_text()
        )

    def test_recover_shared_pitch_and_keep_living_dispute(self):
        views = deepcopy(self.views)
        # Original independent slopes. The Hall high ends lacked a bearing.
        views[4]["objects"]["entry.pitch"] = [
            "roof",
            11.4625,
            3.139,
            0.7115,
            2.3519696,
            0.07,
            0.683,
            0,
            -29.104292766,
        ]
        hall = views[7]["objects"]
        hall["entry.pitch"] = [
            "roof",
            11.4275,
            3.175,
            0.79,
            2.378303,
            0.1,
            0.85,
            0,
            -33.422801,
        ]
        del hall["entry.tie"]
        views[7]["rafter_bearings"] = [
            r for r in views[7]["rafter_bearings"] if r[1] != "entry.tie"
        ]
        for key in self.profile["braces"][7]:
            hall[key] = [
                "beam",
                11.406335867352,
                3.052667261598,
                hall[key][3],
                2.327587917144,
                0.115,
                0.057,
                0,
                -33.422801,
            ]
        original = deepcopy(views)
        fit = Entrance(views, self.profile)
        trial = fit.fixed(views)
        self.assertEqual(views, original)
        self.assertAlmostEqual(gaps(views)["4-7"], 0.134, places=5)
        self.assertEqual(set(gaps(trial)), {"4-10", "7-10"})
        self.assertLessEqual(max(abs(fit.errors(trial))), 1)
        for i, keys in self.profile["braces"].items():
            self.assertLess(gaps(trial)[f"{i}-10"], gaps(views)[f"{i}-10"])
            self.assertEqual(views[i]["pose"], trial[i]["pose"])
            self.assertFalse(inspect_shell(trial[i])["profileErrors"])
            objects = trial[i]["objects"]
            for key in ["entry.pitch", "entry.tie", *keys]:
                expected = self.views[i]["objects"][key]
                self.assertEqual(objects[key][0], expected[0])
                np.testing.assert_allclose(
                    objects[key][1:], expected[1:], atol=1e-8, rtol=0
                )
            for key in keys:
                self.assertTrue(rafter_fits(objects[key], objects["entry.pitch"]))
                self.assertTrue(
                    rafter_bears_on(objects[key], objects["entry.tie"], high=True)
                )
                self.assertTrue(rafter_bears_on(objects[key], objects["entry.beam"]))
                self.assertIn(
                    [key, "entry.tie", "entry.beam"], trial[i]["rafter_bearings"]
                )

    def test_reject_incompatible_tie(self):
        profile = deepcopy(self.profile)
        profile["tie"][2] += 0.5
        with self.assertRaisesRegex(ValueError, "No common pitch"):
            Entrance(self.views, profile)

    def test_rejected_cameras_cannot_displace_a_local_fit(self):
        proposed = deepcopy(self.views)
        proposed[4]["pose"][1] += 1
        rejected = {4: ["Island foot beside stools"]}
        with (
            patch(
                "cross_calibration.read_links",
                return_value=[{"photos": {4: [], 8: []}}, {"photos": {8: [], 10: []}}],
            ),
            patch("cross_calibration.propose", return_value=proposed) as solve,
            patch(
                "cross_calibration.validate", return_value=({}, rejected, {})
            ) as check,
        ):
            result = entrance_trial(self.views, None, False)
        self.assertEqual(set(solve.call_args.args[0]), set(self.views))
        self.assertIsInstance(solve.call_args.kwargs["structure"], Entrance)
        self.assertTrue(check.call_args.kwargs["cameras_only"])
        self.assertEqual(result["cameraRejection"], rejected)
        self.assertEqual(result["mode"], "fixed")
        self.assertTrue(result["locallySupported"], result["rejected"])
        self.assertEqual(result["before"], result["after"])
        self.assertFalse(result["affected"][4])
