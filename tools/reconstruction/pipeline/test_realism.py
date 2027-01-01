import copy
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory

import numpy as np
from daylight import bake, unpack
from geometry import save
from realism import choose, freeze
from walk_quality import PHOTOS, check_bounds, inspect_mark, visibility


class WalkReview(unittest.TestCase):
    def test_freeze_requires_complete_registration(self):
        plan = {
            "revision": "p",
            "cameras": {str(i): {} for i in PHOTOS},
            "footprints": {"seat": []},
        }
        site = {"plan": "p", "studyRevision": "s", "objects": {"seat": []}}
        study = {
            "lock": {"plan": "s", "seal": "source"},
            "quality": {"status": "blocked"},
        }
        self.assertEqual(freeze(study, site, plan)["quality"], study["quality"])
        for key in ("plan", "studyRevision", "objects"):
            with self.assertRaises(ValueError):
                freeze(study, site | {key: {}}, plan)
        plan["cameras"].pop("13")
        with self.assertRaises(ValueError):
            freeze(study, site, plan)

    def test_presets_must_improve_fit_and_hold_validation(self):
        control = {"fit": 0.2, "validation": 0.21}
        scores = {
            "coastal": control,
            "clear": {"fit": 0.19, "validation": 0.23},
            "diffuse": {"fit": 0.21, "validation": 0.19},
        }
        self.assertEqual(choose(scores), "coastal")
        scores["indirect"] = {"fit": 0.19, "validation": 0.21}
        self.assertEqual(choose(scores), "indirect")

    def test_each_mesh_stays_in_its_envelope(self):
        objects = {"chair": ["seat", 4, 0, 5, 0.5, 1, 0.5, 90, 0, 0, "contents"]}
        rows = [
            {"name": n, "triangles": 5, "extents": [-0.25, 0, -0.25, 0.25, 1, 0.25]}
            for n in ("chair", "garden", "infill")
        ]
        check_bounds(objects, rows)
        with self.assertRaises(ValueError):
            check_bounds(objects, list(reversed(rows)))
        for axis in range(6):
            changed = copy.deepcopy(rows)
            changed[0]["extents"][axis] += 0.02 if axis >= 3 else -0.02
            with self.assertRaises(ValueError):
                check_bounds(objects, changed)

    def test_unmapped_and_occluded_evidence_never_pass(self):
        ids = np.zeros((30, 40), "i")
        rgb = np.zeros((30, 40, 3), "uint8")
        mark = {"number": 1, "name": "bed", "outline": [0, 0, 400, 300]}

        def test(keys):
            return inspect_mark(mark, keys, ids, rgb, rgb)["status"]

        self.assertEqual(test([None]), "unmapped")
        self.assertEqual(test([]), "unmapped")
        self.assertEqual(test([1]), "insufficient overlap")
        self.assertEqual(test([0]), "inspect")
        ids[:20] = 1
        self.assertEqual(test([0]), "placement")

    def test_closest_opaque_id_and_background(self):
        v = np.zeros((3, 12), "f")
        v[:, :3] = [[-0.5, -0.5, -2], [0.5, -0.5, -2], [0, 0.5, -2]]
        v[:, 5] = 1
        v[:, 11] = 8
        idx = np.array([[0, 1, 2]], "i")
        front = v.copy()
        front[:, 2] = -1
        front[:, 11] = 2
        batches = [
            ({"group": "fixed", "finish": "wood"}, v, idx),
            ({"group": "fixed", "finish": "glass"}, front, idx),
        ]
        trace, _geom = visibility(batches, {}, False)
        labels = trace([0, 0, 0, 0, 0, 1.5, 0], (99, 99), (3, 3))
        self.assertEqual(labels[1, 1], 8)
        self.assertEqual(labels[0, 0], -1)
        self.assertTrue(np.isfinite(bake(v, idx, 8)).all())

    def test_reject_corrupt_binary(self):
        with TemporaryDirectory() as temp:
            folder = Path(temp)
            save(folder / "mesh.json", {"draws": []})
            (folder / "mesh.bin").write_bytes(b"x")
            with self.assertRaises(ValueError):
                unpack(folder)
