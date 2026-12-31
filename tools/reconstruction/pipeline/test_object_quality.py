"""Surface evidence, held-out measurements and rollback of joint edits."""

import unittest
from copy import deepcopy
from unittest.mock import patch

import numpy as np
from construction import parts
from material_recipes import print_texture, recipe
from object_quality import (
    choose,
    conflicts,
    evidence,
    fit,
    improves,
    placement,
    score,
    trial,
)


def result(error, surface=10):
    return {"error": error, "surface": surface}


def sample(view):
    return {
        "key": "desk",
        "group": "desk",
        "view": view,
        "kind": "box",
        "_coords": None,
        "pixels": 100,
        "before": result(20),
        "detail": result(12),
        "color": result(15),
    }


class ObjectQuality(unittest.TestCase):
    def test_keep_worst_view_and_surface_protected(self):
        a, b = sample("2"), sample("3")
        options = {k: {"desk": k} for k in ("detail", "color")}
        b["detail"] = result(19, 11)
        self.assertEqual(choose([a, b], options), {"desk": "color"})
        a["color"] = result(20)
        self.assertEqual(choose([a, b], options), {})
        self.assertFalse(improves(a, "color"))

    def test_large_clear_observation_guides_choice_after_every_camera_passes(self):
        near, far = sample("4"), sample("10")
        near["pixels"] = 50000
        far["detail"] = result(19)
        options = {k: {"desk": k} for k in ("detail", "color")}
        self.assertEqual(choose([near, far], options), {"desk": "detail"})
        far["detail"] = result(21)
        self.assertEqual(choose([near, far], options), {"desk": "color"})

    def test_whole_room_can_veto_individual_passes(self):
        a, b = sample("2"), sample("3")
        for r in (a, b):
            r.update(winner="detail", after=result(10))
        selected = {"desk": {}}
        self.assertEqual(
            conflicts([a, b], selected, {"2": 25, "3": 28}, {"2": 23, "3": 29}),
            {"desk"},
        )
        b["after"] = result(22)
        self.assertEqual(
            conflicts([a, b], selected, {"2": 25, "3": 28}, {"2": 23, "3": 25}),
            {"desk"},
        )

    def test_cannot_hide_a_regression_in_a_nearby_reflection(self):
        a, b = sample("2"), sample("2")
        a.update(winner="color", after=result(12))
        b.update(group="mirror", winner="before", after=result(22))
        self.assertEqual(
            conflicts([a, b], {"desk": {}}, {"2": 25}, {"2": 23}), {"desk"}
        )

    def test_hold_invisible_and_tiny_surfaces(self):
        marks = [
            {"id": k, "name": k, "phase": "details", "outline": [0, 0, 400, 300]}
            for k in ("desk", "lamp", "book")
        ]
        view = {
            "pose": [],
            "objects": {m["id"]: ["box"] for m in marks},
            "marks": marks,
        }
        ids = np.ones((60, 80), dtype="uint16")
        ids[1:3, 1:3] = 2
        with (
            patch("object_quality.photo", return_value=np.zeros((60, 80, 3), "uint8")),
            patch("object_quality.Camera") as cam,
        ):
            cam.return_value.render.return_value = ids
            rows = evidence({"views": {"2": view}, "parts": {}})
        self.assertEqual([r["status"] for r in rows], ["tested", "held", "held"])
        self.assertIn("desk", rows[-1]["placement"][-1])
        self.assertFalse(placement(ids == 1, ids == 1, ids, ["desk", "lamp"]))

    def test_tint_uses_only_fitting_samples(self):
        y, x = np.indices((32, 32))
        row = sample("2")
        row.update(
            _coords=(y.ravel(), x.ravel()),
            _surface=(y.ravel(), x.ravel()),
            _train=(x.ravel() < 16),
        )
        target = np.full((32, 32, 3), 128, "uint8")
        target[:, 16:] = 5
        base = np.full_like(target, 100)
        score({"2": target}, [row], "original")
        score({"2": base}, [row], "before")
        self.assertEqual(row["before"]["color"], 95)
        self.assertEqual(
            fit({"finishes": {"desk": [0x646464, None]}}, [row], {})["desk"]["color"],
            0x808080,
        )

    def test_study_leaves_input_immutable_and_skips_unmeasured_views(self):
        s = {"views": {"2": {"objects": {"desk": ["box"]}}, "3": {}}}
        old = deepcopy(s)
        rows = [sample("2"), {"view": "3", "group": "desk"}]
        with patch("object_quality.capture") as capture:
            trial(s, rows, {"desk": {"color": 0}}, "color", {})
        self.assertEqual(s, old)
        v = capture.call_args.args[0]["views"]
        self.assertFalse(v["3"]["styles"])
        self.assertEqual(v["2"]["styles"]["desk"]["color"], 0)

    def test_stool_shadows_do_not_turn_the_top_black(self):
        row = sample("8")
        row.update(
            key="kitchen.top",
            group="kitchen.top",
            kind="panel",
            _correction=np.array([-200] * 3),
        )
        result = fit({"finishes": {"kitchen.top": [0xD9BCA5, None]}}, [row], {})[
            "kitchen.top"
        ]
        self.assertEqual(result["color"], 0xC5A891)
        self.assertEqual(result["detail"]["base"]["map"], "object-ash")

    def test_surface_assignments_refer_to_existing_parts(self):
        for kind in (
            "door",
            "meshchair",
            "meshstool",
            "plant",
            "blind",
            "lamp",
            "basin",
            "bed",
        ):
            entry = recipe("entry.door" if kind == "door" else "item", kind, {})
            self.assertLess(max(entry["parts"]), len(parts(kind)))
        self.assertIsNone(recipe("unrelated", "box", {}))
        with self.assertRaises(ValueError):
            print_texture(np.zeros((100, 100, 3), "uint8"), [1, 1] * 4)
