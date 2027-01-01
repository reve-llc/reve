"""Contact, ownership and reprojection checks for the Living render."""

from copy import deepcopy
from unittest import TestCase
from unittest.mock import patch

import numpy as np
from cycles_living import ASSEMBLIES, fit_living
from cycles_sling import profile, rear, sling
from perspective import project
from photo_bundle import assembly, fit_pair
from test_photo_bundle import fixture


def objects():
    extras = (
        "living.fan",
        "view10.drape",
        "view10.curtain",
        "living.light",
        "view10.switch",
        "view10.outlet",
        "living.chest",
        "view10.chestplant",
        "living.orchidstand",
        "living.orchid",
    )
    pieces = {k for _, _, keys in ASSEMBLIES for k in keys}
    rows = {k: ["box", 0, 0.11, 0, 1, 1, 1, 0, 0] for k in pieces.union(extras)}
    rows["main.floor"] = ["box", 9.495, 0, 0.595, 7.11, 0.11, 15.09, 0, 0]
    rows["view10.consolewall"] = [
        "panel",
        11.825,
        0.11,
        3.292,
        2.25,
        4.291,
        0.184,
        180,
        0,
    ]
    return rows


class LivingStudy(TestCase):
    def test_owners_and_stack_contacts(self):
        rows = objects()
        seen = set()
        for fit, _, keys in ASSEMBLIES:
            prev = deepcopy(rows)
            fit(rows)
            self.assertFalse(seen.intersection(keys))
            seen.update(keys)
            self.assertEqual({k for k in rows if rows[k] != prev[k]}, set(keys))
        fit_living(rows)
        for parent, child in (
            ("living.rug", "living.coffee"),
            ("living.coffee", "living.tableplant"),
            ("living.media", "living.tv"),
            ("living.media", "living.mediaplant"),
            ("entry.console", "entry.consolelamp"),
            ("entry.console", "view10.vase"),
            ("living.chest", "view10.chestplant"),
            ("living.orchidstand", "living.orchid"),
        ):
            self.assertAlmostEqual(rows[parent][2] + rows[parent][5], rows[child][2])
        for k in (
            "living.sofa",
            "living.arm",
            "living.chaise",
            "living.chair",
            "living.media",
            "living.rug",
            "entry.console",
        ):
            self.assertAlmostEqual(rows[k][2], 0.11)
        table = rows["living.coffee"]
        lower, upper = table[3] - table[4] / 2, table[3] + table[4] / 2
        chaise = rows["living.chaise"]
        chair = rows["living.chair"]
        self.assertLess(chaise[3] + chaise[4] / 2, lower)
        self.assertGreater(chair[3] - chair[6] / 2, upper)
        prev = deepcopy(rows)
        fit_living(rows)
        self.assertEqual(rows, prev)

    def test_measured_ceiling_bearing_and_console(self):
        rows = objects()
        fit_living(rows)
        _, _, living = fixture()
        fan = rows["living.fan"]
        mirror = rows["entry.mirror"]
        anchors = [
            [fan[1], fan[2] + fan[5], fan[3]],
            [mirror[1], mirror[2] + mirror[5] / 2, mirror[3]],
        ]
        uv = project(living["pose"], (853, 1280), anchors)
        np.testing.assert_allclose(uv, [[611, 63], [436, 439]], atol=5)

    def test_sling_contact_and_envelopes(self):
        for stool in (False, True):
            feet = set()
            for label, path, radii, axes in profile(stool):
                extent = np.zeros(3)
                extent[list(axes)] = radii
                self.assertLessEqual(np.max(np.abs(path) + extent), 0.5)
                if label in ("upright", "front"):
                    self.assertEqual(path[0][1], -0.5)
                    feet.add(path[0])
            self.assertEqual(len(feet), 4)
            for back in (False, True):
                samples = np.array(list(sling(stool, back)))
                self.assertLess(np.max(np.abs(samples)), 0.5)
                for x, y, z in samples[::33]:
                    self.assertLess(abs(x + 0.465), 0.02)
                    if back:
                        self.assertAlmostEqual(rear(0.16 if stool else -0.008, y), z)

    def test_test_camera_is_excluded_from_refit(self):
        p, views, living = fixture()
        views[10] = deepcopy(views[8]) | living
        original = deepcopy(views)
        with patch(
            "photo_bundle.solve", return_value=(views[4]["pose"], assembly(p), 0)
        ) as solver:
            trial, r = fit_pair(views, living)
            self.assertEqual(set(solver.call_args.args[0]), {4, 8})
            self.assertEqual(views, original)
            self.assertEqual(trial[10]["pose"], living["pose"])
            self.assertEqual(r["rooms"]["10"]["after"], r["holdout"]["joint"])
            views[10]["pose"] = list(living["pose"])
            views[10]["pose"][0] += 0.05
            with self.assertRaisesRegex(ValueError, "camera moved"):
                fit_pair(views, living)
