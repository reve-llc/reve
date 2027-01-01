import unittest

import numpy as np
from item_materials import identify, infer, observations
from surface_study import calibrate, describe, features, masks, select


class MaterialStudy(unittest.TestCase):
    def test_one_chair_different_materials(self):
        hints = ["Fine woven mesh on a tubular frame"]
        self.assertEqual(identify("dining.west", "linen", hints), "Open weave sling")
        self.assertEqual(
            identify("dining.west", "metal", hints), "Coated tubular metal"
        )
        self.assertIsNone(identify("dining.west", "plastic", hints))

    def test_observation_can_override_flat_shader(self):
        self.assertEqual(
            identify("entry.bench", "matte", ["Timber slab"]), "Grained wood"
        )
        self.assertEqual(
            identify("suite.yellowTowel", "matte", ["Looped terry cloth"]),
            "Looped towelling",
        )
        self.assertEqual(
            identify("kitchen.fridge", "steel", ["Brushed metal"]), "Brushed steel"
        )
        self.assertEqual(
            identify("suite.toilet", "ceramic", ["Glazed ceramic"]), "Glazed ceramic"
        )
        self.assertIsNone(identify("bathC.screen", "glass", ["Reflective metal"]))
        self.assertIsNone(identify("room", "matte", []))

    def test_alias_and_specific_evidence(self):
        study = {
            "views": {
                "4": {
                    "marks": [
                        {
                            "keys": ["board", "pot"],
                            "material": "Painted frame and wood",
                        },
                        {"keys": ["board"], "material": "Wood shelf"},
                    ]
                }
            }
        }
        source = observations(
            study, {"aliases": {"board": "entry.bench"}}, {"entry.bench": 1}
        )
        result = infer("entry.bench", "matte", source["entry.bench"])
        self.assertEqual(result["material"], "Grained wood")
        self.assertEqual(result["evidence"], "individual")

    def test_edge_and_texture_change_even_when_mean_is_identical(self):
        flat = np.full((48, 48, 3), 120, "uint8")
        textured = flat.copy()
        textured[::4] = 200
        textured[2::4] = 40
        self.assertEqual(flat.mean(), textured.mean())
        a, b = [describe(features(im).reshape(-1, 7)) for im in (flat, textured)]
        for key in ["texture", "highlight", "gradient", "contrast"]:
            self.assertLess(a[key], b[key])

    def test_occlusion_and_disjoint_patches(self):
        ids = np.zeros((64, 64), "i")
        ids[:, 36:] = 1
        marks = [
            (["bench"], {"outline": [0, 0, 400, 300], "number": 2, "material": "wood"})
        ]
        row = masks(0, {"bench": [0]}, ids, ids == 0, marks)
        self.assertTrue(row["eligible"])
        self.assertLess(row["_coords"][1].max(), 35)
        self.assertFalse(
            set(zip(*row["_coords"], strict=True)) & set(zip(*row["_fit"], strict=True))
        )
        self.assertIsNone(masks(0, {}, ids, ids == 0, marks))
        self.assertIsNone(masks(0, {"bench": [0]}, ids, ids == 2, marks))

    def test_material_fit_retains_family_and_needs_all_views(self):
        base = {"material": "Woven upholstery", "pitch": 0.003, "roughness": 0.8}
        a = {
            "part": 5,
            "eligible": True,
            "fit": {"highlight": 50, "texture": 6},
            "baselineFit": {"highlight": 30, "texture": 2},
            "standard": {"loss": 5, "rgb": 20, "whole": 4},
            "fitted": {"loss": 4, "rgb": 20, "whole": 3},
        }
        changed = calibrate([a], {5: base})[5]
        self.assertEqual(changed["material"], base["material"])
        self.assertLess(changed["roughness"], base["roughness"])
        self.assertGreater(changed["pitch"], base["pitch"])
        self.assertEqual(select([a], {5: base})[5], "fitted")
        b = {**a, "fitted": dict(a["fitted"], whole=5)}
        self.assertEqual(select([a, b], {5: base})[5], "standard")
        self.assertEqual(select([], {5: base})[5], "unmeasured")
