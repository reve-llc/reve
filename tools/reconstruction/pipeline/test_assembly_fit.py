"""Reconciled geometry must preserve the original survey observations."""

import unittest
from copy import deepcopy

import numpy as np
from assembly_fit import bound_view, validate_inventory
from geometry_quality import physical_errors
from metrics import photo, polygon
from object_agent import masks_for, measure, observations
from reconcile import lock_seal, verify
from solid import Camera


class SharedObservations(unittest.TestCase):
    def test_member_mapping_is_local_and_locked(self):
        mark = {"id": "rafter", "keys": ["rafter"], "include": ["brace", "rafter"]}
        local = {"photo": 8, "marks": [mark]}
        original = deepcopy(local)
        lock = {
            "round": 8,
            "objects": {"rafter": [], "beam": [], "strut": []},
            "bindings": {"8": {"rafter": ["beam"], "brace": ["strut"]}},
            "open": {},
            "cameras": {},
        }
        lock["seal"] = lock_seal(lock)
        verify(lock)
        target = bound_view(local, lock)["marks"][0]
        self.assertEqual(target["keys"], ["beam"])
        self.assertEqual(target["include"], ["strut", "beam"])
        self.assertEqual(bound_view(local | {"photo": 10}, lock)["marks"], [mark])
        self.assertEqual(local, original)
        lock["bindings"]["8"]["rafter"] = ["strut"]
        with self.assertRaises(ValueError):
            verify(lock)

    def test_one_observation_can_have_several_reviewed_parts(self):
        views = {1: {"objects": {"deck": []}}, 12: {"objects": {"deck": []}}}
        lock = {
            "objects": {"deck": [], "skin": [], "eave": []},
            "bindings": {"1": {"deck": ["skin", "eave"]}},
        }
        validate_inventory(views, lock)
        for candidate in (
            [],
            ["skin"],
            ["skin", "eave", "phantom"],
            ["skin", "skin", "eave"],
        ):
            lock["bindings"]["1"]["deck"] = candidate
            with self.assertRaises(ValueError):
                validate_inventory(views, lock)

    def test_mirror_door_has_only_a_reflected_silhouette(self):
        from vanity_fit import vanity_fit

        v = observations(11)
        lock = {"objects": {}, "cameras": {}}
        vanity_fit({11: v}, lock)
        o = lock["objects"]
        mark = next(m for m in v["marks"] if m.get("id") == "p11.reflectedDoor")
        self.assertEqual(mark["reflected_by"], "bathB.mirror")
        shape = (300, 400)
        camera = Camera(v["pose"], shape, photo(11).shape)
        primary = camera.render(o)
        hits = camera.hits.copy()
        mask = next(masks_for({"marks": [mark]}, o, camera))
        np.testing.assert_array_equal(camera.hits, hits)
        ids = list(o)
        self.assertFalse(np.any(primary == ids.index(mark["id"]) + 1))
        self.assertTrue(np.all(primary[mask] == ids.index("bathB.mirror") + 1))
        self.assertGreater(measure(polygon(shape, mark["outline"]), mask)["iou"], 0.75)
        blocked = o | {"screen": ["panel", 29.4, 0, 0.16, 1, 2.5, 0.02, 90, 0]}
        shielded = next(masks_for({"marks": [mark]}, blocked, camera))
        self.assertFalse(shielded.any())

    def test_laundry_parts_rest_on_their_supports(self):
        from laundry_fit import placements

        objects = observations(5)["objects"]
        original = deepcopy(objects)
        placements(objects)
        self.assertEqual(set(objects), set(original))
        self.assertEqual(objects["laundry.rearwall"], original["laundry.rearwall"])
        self.assertFalse(physical_errors(objects))
        for top, base in (("lid", "washer"), ("controls", "lid"), ("sink", "support")):
            row = objects["laundry." + base]
            self.assertAlmostEqual(objects["laundry." + top][2], row[2] + row[5])
