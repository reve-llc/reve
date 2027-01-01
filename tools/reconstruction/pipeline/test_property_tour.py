"""The experimental site remains separate from the fixed camera studies."""

from copy import deepcopy
from unittest import TestCase, skipUnless

import numpy as np
import site_plan
from geometry import OUT, read
from photo_match import CHECKS, SHARED_VIEWS
from property_tour import ROOMS, layout
from scipy.ndimage import label


class PropertyTour(TestCase):
    def test_all_photos_are_reachable(self):
        self.assertEqual(set(CHECKS), set(range(1, 15)))
        self.assertEqual(set(SHARED_VIEWS), {4, 8, 10})
        self.assertEqual({i for *_, photos in ROOMS for i in photos}, set(CHECKS))
        for keys in CHECKS.values():
            self.assertEqual(len(set(keys)), 5)

    @skipUnless(
        (OUT / "geometry-draft/comparison.json").exists(),
        "Build the geometry draft first",
    )
    def test_walk_starts_share_one_connected_space(self):
        source = read(OUT / "geometry-draft/comparison.json")
        original = deepcopy(source["views"])
        locked = deepcopy(source["lock"])
        site = layout(source)
        self.assertEqual(original, source["views"])
        self.assertEqual(locked, source["lock"])
        if "bindings" in locked:
            items = site["objects"]
            plan = site_plan.prepare()["site"]
            self.assertEqual(site["plan"], plan["revision"])
            for key, (_, x, z, w, depth, angle) in plan["footprints"].items():
                row = items[key]
                projected = row[4] * np.cos(np.deg2rad(row[8])) + row[5] * abs(
                    np.sin(np.deg2rad(row[8]))
                )
                np.testing.assert_allclose(
                    [row[1], row[3], projected, row[6], row[7]],
                    [x, z, w, depth, angle],
                    err_msg=key,
                )
            if "plan" in locked:
                for key in (
                    "living.chair",
                    "dining.table",
                    "living.coffee",
                    "kitchen.island",
                ):
                    self.assertEqual(items[key][:9], locked["objects"][key][:9])
            self.assertNotIn("p11.reflectedDoor", items)
            self.assertIn("p06.rainHead", items)
            self.assertIn("bathC.basinNear", items)
            self.assertNotIn("p06.basin", items)
        self.assertEqual(len(site["eyes"]), len(site["rooms"]))
        for i, keys in CHECKS.items():
            self.assertTrue(set(keys) <= source["views"][str(i)]["objects"].keys())
        # Sample in five-centimetre steps with the viewer's wall clearance.
        # Treat the hinged doors and both terrace sliders as open.
        z, x = np.mgrid[-12.3:12.6:0.05, -4.55:19.2:0.05]
        free = np.ones(z.shape, dtype=bool)
        for key, row in site["objects"].items():
            kind, cx, _, cz, w, h, d, yaw, _, _, layer = row
            self.assertIn(kind, site["parts"])
            self.assertGreater(min(w, h, d), 0)
            if (
                layer != "wall"
                and kind != "window"
                or key in ("window.2.52", "window.6.42")
            ):
                continue
            if yaw:
                w, d = d, w
            free &= (abs(x - cx) >= w / 2 + 0.12) | (abs(z - cz) >= d / 2 + 0.12)
        regions, _ = label(free)
        starts = [
            regions[round((z + 12.3) * 20), round((x + 4.55) * 20)]
            for x, z in site["eyes"]
        ]
        self.assertNotIn(0, starts)
        self.assertEqual(len(set(starts)), 1)
