"""Geometry-first invariants. Run alongside the original studio tests."""

import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import numpy as np
from geometry_first import independent, run
from geometry_studio import finish
from object_agent import Coordinator, moved, observations
from perspective import fit_camera, initial, intersect, project, rays, survey
from reconcile import reconcile, scene, verify
from scene import digest
from solid import Camera


class Perspective(unittest.TestCase):
    def test_synthetic_camera_and_contact(self):
        pose = initial([1, 1.5, 4, 0, 0.9, 0, 65])
        pose[-1] = 0.03
        for shape in [(960, 640), (853, 1280)]:
            for world in ([1, 0, 0], [1.8, 0, 1], [0, 0, 0]):
                uv = project(pose, shape, world)
                point = intersect(pose[:3], rays(pose, shape, uv), [0, 0, 0], [0, 1, 0])
                np.testing.assert_allclose(point, world, atol=1e-9)
        self.assertIsNone(intersect([0, 1, 0], [1, 0, 0], [0, 0, 0], [0, 1, 0]))

    def test_off_centre_survey_keeps_physical_rays_and_offset(self):
        pose = observations(8)["pose"]
        self.assertEqual(len(pose), 9)
        shape = (853, 1280)
        point = [10.55, 0.11, 3.2]
        pixel = project(pose, shape, point)
        np.testing.assert_allclose(pixel - project(pose[:7], shape, point), pose[7:])
        hit = intersect(pose[:3], rays(pose, shape, pixel), [0, 0.11, 0], [0, 1, 0])
        np.testing.assert_allclose(hit, point)
        self.assertEqual(fit_camera(8, pose, shell=[])[7:], pose[7:])
        self.assertEqual(fit_camera(8, pose)[7:], pose[7:])

    def test_portrait_geometry_and_occlusion(self):
        pose = initial([0, 1, 0, 0, 1, -1, 90])
        camera = Camera(pose, (300, 400), (960, 640))
        objects = {
            "rear": ["box", 0, 0, -4, 2, 2, 0.02, 0, 0],
            "front": ["box", 0.3, 0.5, -2, 1, 1, 0.02, 0, 0],
        }
        solo = camera.render({"rear": objects["rear"]})
        # Two metres at 4 m project to 240 native px, 150 annotation px.
        self.assertAlmostEqual(int((solo[150] == 1).sum()), 150, delta=2)
        ids = camera.render(objects)
        self.assertEqual(ids[150, 200], 2)
        self.assertTrue(0 < (ids == 1).sum() < (solo == 1).sum())

    def test_clearances_follow_short_sloping_axis(self):
        plan = {"rooms": [["Room", 0, 0, 4, 8]]}
        roof = ["roof", 2, 3.5, -5, 4, 0.1, 8, 0, -30]
        rows = survey(
            4,
            initial([0, 1, 0, 0, 1, -1, 80]),
            plan,
            "Room",
            {"roof": roof},
            "Synthetic",
        )
        low, high = rows[-2:]
        self.assertAlmostEqual(high["value"] - low["value"], 2)
        self.assertEqual(rows[-3]["unit"], "°")


class Workflow(unittest.TestCase):
    def test_coverage_and_repeated_furniture(self):
        views = [observations(i) for i in range(1, 15)]
        self.assertEqual(sum(m["original"] for v in views for m in v["marks"]), 421)
        for v in views:
            agents = Coordinator(v).agents
            self.assertEqual({a.key for a in agents}, set(v["objects"]))
            self.assertTrue(all(a.mark["agent"] for a in agents))
        self.assertEqual(len({m["agent"] for m in views[7]["marks"][5:8]}), 3)

    def test_attachment_follows_support(self):
        rows = {
            "table": ["box", 0, 0, 0, 2, 1, 2, 0, 0],
            "cup": ["box", 0.5, 1, 0, 0.2, 0.2, 0.2, 0, 0],
        }
        trial = moved(
            rows, {"cup": "table"}, "table", ["box", 1, 0, 0, 2, 1.2, 2, 90, 0]
        )
        np.testing.assert_allclose(trial["cup"][1:4], [1, 1.2, -0.5])
        self.assertEqual(rows["cup"][1:4], [0.5, 1, 0])

    def test_reject_stray_proposal(self):
        view = observations(4)
        c = Coordinator(view)
        a = c.agents[0]
        saved = view["objects"].copy()
        invalid = ["box", 100, 0, 100, 1, 1, 1, 0, 0]
        with patch.object(a, "propose", return_value=[("move", invalid)]):
            c.accept(a, a.stage)
        self.assertEqual(view["objects"], saved)
        self.assertEqual(a.mark["history"][-1]["decision"], "retained")

    def test_invalid_camera_holds_numerical_agents_before_round_one(self):
        v = observations(8)
        v["shared_traces"][0]["samples"] = [[30, 20, 1], [790, 600, 1]]
        with (
            tempfile.TemporaryDirectory() as folder,
            patch("geometry_first.observations", return_value=v),
            patch("geometry_first.Coordinator", side_effect=AssertionError),
        ):
            result = independent(8, 2, Path(folder))
            self.assertEqual(result["round"], 0)
            self.assertTrue(all(not m["history"] for m in result["marks"]))

    def test_resume_interrupted_wave(self):
        with tempfile.TemporaryDirectory() as folder:
            original = Coordinator.accept
            calls = []

            def interrupt(c, a, r):
                calls.append(a.key)
                if len(calls) == 7:
                    raise InterruptedError
                original(c, a, r)

            with (
                patch.object(Coordinator, "accept", interrupt),
                self.assertRaises(InterruptedError),
            ):
                independent(4, 1, Path(folder))
            recovered = independent(4, 1, Path(folder))
            with patch.object(Coordinator, "accept", side_effect=AssertionError):
                self.assertEqual(recovered, independent(4, 1, Path(folder)))
            self.assertTrue(all(len(m["history"]) <= 1 for m in recovered["marks"]))

    def test_gates_and_door(self):
        with self.assertRaises(ValueError):
            run(11)
        with self.assertRaises(ValueError):
            reconcile({}, {})
        with self.assertRaises(ValueError):
            finish({}, {"round": 7})
        closed = observations(9)["objects"]["entry.door"]
        opened = observations(7)["objects"]["entry.door"]
        lock = {
            "objects": {"entry.door": closed},
            "open": {"entry.door": opened},
            "cameras": {},
            "round": 8,
        }
        lock["seal"] = digest([lock[k] for k in ("objects", "open", "cameras")])
        verify(lock)
        self.assertNotEqual(
            scene(lock, 7)["entry.door"][7], scene(lock, 9)["entry.door"][7]
        )
        lock["objects"]["entry.door"][1] += 1
        with self.assertRaises(ValueError):
            verify(lock)
