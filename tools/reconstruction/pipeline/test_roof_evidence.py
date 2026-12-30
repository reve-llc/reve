"""Cross-view roof diagnostics must not turn extrapolations into observations."""

import unittest
from unittest.mock import patch

import numpy as np
from geometry_stages import add_disputed_view
from object_agent import activate, observations
from roof_evidence import RoofFace, roof_comparisons
from shell_quality import render_shell, shared_roof_conflicts


class RoofEvidence(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.views = {
            i: activate(observations(i), {}, "shell") for i in (1, 4, 7, 8, 10)
        }
        cls.rows = roof_comparisons(cls.views)

    def pair(self, photo, peer, key="main.roof1"):
        return next(
            row
            for row in self.rows[photo]
            if row["owner"] == key and row["peer"] == peer
        )

    def test_budget_uses_the_finished_slope_not_unused_stock_or_ridge_length(self):
        views = {
            i: {"objects": {"slope": ["roof", 0, y, 0, 10, 0.02, 20, 0, 0]}}
            for i, y in ((1, 3), (2, 3.10))
        }
        self.assertFalse(shared_roof_conflicts(views)[1])
        other = views[2]["objects"]["slope"]
        other[2] += 0.001
        self.assertIn("slope", shared_roof_conflicts(views)[1])
        # Remove half the stock. Five centimetres remains within the budget.
        other.extend([1, 0, 0, 0])
        other[2] = 3.05
        self.assertFalse(shared_roof_conflicts(views)[1])
        other[2] += 0.001
        self.assertIn("slope", shared_roof_conflicts(views)[1])

    def test_pool_and_kitchen_expose_opposite_sides_away_from_the_maximum(self):
        row = self.pair(1, 8)
        self.assertAlmostEqual(row["allowance"], 0.050, places=3)
        maximum = row["maximum"]
        self.assertAlmostEqual(maximum["gap"], 0.609, places=3)
        self.assertEqual(
            [v["status"] for v in maximum["views"]],
            ["first hit pool.eave", "behind camera"],
        )
        sample = row["sample"]
        self.assertAlmostEqual(sample["gap"], 0.378, places=3)
        self.assertEqual(sample, self.pair(8, 1)["sample"])
        self.assertEqual(sample["radiusPx"], 1)
        self.assertEqual(row["interior"]["radiusPx"], 4)
        self.assertAlmostEqual(row["interior"]["gap"], 0.26, delta=0.01)
        self.assertNotIn("interior", self.pair(1, 10))
        self.assertEqual([v["face"] for v in sample["views"]], ["top", "underside"])
        for point in sample["views"]:
            self.assertEqual(point["status"], "exposed")
            view = self.views[point["photo"]]
            _, ids, _ = render_shell(view)
            x, y = point["pixel"]
            owner = list(view["objects"]).index(row["owner"]) + 1
            self.assertTrue((ids[y - 1 : y + 2, x - 1 : x + 2] == owner).all())

    def test_hidden_and_disjoint_runs_still_block(self):
        conflicts = shared_roof_conflicts(self.views)
        for a, b, key in ((1, 7, "main.roof1"), (4, 8, "main.roof2")):
            self.assertIsNone(self.pair(a, b, key)["sample"])
            for i in (a, b):
                self.assertIn(key, conflicts[i])

    def test_one_pixel_glimpse_is_not_a_shared_patch(self):
        view = self.views[8]
        camera, ids, _ = render_shell(view)
        roof = RoofFace(view, "main.roof1", camera, ids)
        y, x = np.argwhere(roof.radius >= 1)[0]
        hit = camera.hits[y, x]
        camera.hits.fill(-1)
        camera.hits[y, x] = hit
        roof = RoofFace(view, "main.roof1", camera, ids)
        self.assertEqual(roof.face.sum(), 1)
        self.assertFalse(len(roof.samples))

    def test_common_station_outranks_larger_silhouette(self):
        key = "main.roof2"
        views = {i: self.views[i] for i in (4, 7, 8)}
        inventory = {
            i: {key: {"visible": [[0, 0, w, w]]}} for i, w in [(7, 5), (8, 250)]
        }
        packet = {"editable": [key]}
        with patch("geometry_stages.peer_view", return_value={"photo": 7}) as peer:
            add_disputed_view(packet, 4, views, inventory, {}, None, self.rows[4])
        self.assertEqual(peer.call_args.args[0], 7)
        self.assertEqual(packet["disputed_view"]["roof"], self.pair(4, 7, key))
