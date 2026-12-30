import gzip
import json
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import numpy as np
from cli import job
from geometry import OUT, PROP, WORK, read
from metrics import evidence, family
from optimize import Coordinator, allows, apply, cameras, stopped
from scene import baseline, order, state
from specialists import dispatch


class Acceptance(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.reg = read(WORK / "registry.json")
        cls.report = read(OUT / "survey.json")
        cls.cfg = job(PROP / "targets/balanced.json", cls.reg)

    def test_evidence(self):
        poses = read(OUT / "poses.json")
        self.assertEqual(set(order), set(range(1, 15)))
        for i, p in enumerate(poses, 1):
            title, issue, obs, _ = evidence[str(i)]
            self.assertTrue(title and issue and obs)
            self.assertLessEqual(obs.keys(), self.reg.keys())
            view = self.report["after"][str(i)]
            self.assertTrue(view["visible"])
            c = view["camera"]
            self.assertEqual(
                c["position"] + [c["yaw"], c["pitch"], c["vertical"], c["roll"]], p
            )
            self.assertGreater(c["equivalent_mm"], 0)
            self.assertTrue((OUT / f"after/{i}-ids.png").exists())

    def test_index(self):
        ids = np.frombuffer(gzip.decompress((OUT / "ids.gz").read_bytes()), "<u2")
        self.assertEqual(len(ids), sum(row[1] for row in read(OUT / "layout.json")))
        self.assertLessEqual(
            set(np.unique(ids)), {o["number"] for o in self.reg.values()}
        )
        for key, r in self.reg.items():
            if r["parent"]:
                self.assertIn(key, self.reg[r["parent"]]["children"])
        self.assertIn(
            self.reg["kitchen.island.drawer-01.handle"]["number"],
            family(self.reg, "kitchen.island"),
        )

    def test_scopes(self):
        cfg = dict(
            scope=dict(
                mode="strict", locked=["lighting", "camera.08", "kitchen.island"]
            ),
            targets=dict(
                parameters=[
                    "lighting.sun",
                    "camera.08.yaw",
                    "kitchen.island.width",
                    "living-room.sectional.x",
                ]
            ),
        )
        for key in [
            "lighting.sun",
            "camera.08.yaw",
            "kitchen.island.width",
            "camera.07.x",
            "living-room.sectional.y",
        ]:
            self.assertFalse(allows(cfg, key))
        self.assertTrue(allows(cfg, "living-room.sectional.x"))
        self.assertEqual(
            cameras(["guest-bath.toilet.width"], self.reg, self.report["after"]),
            [6, 11],
        )
        self.assertTrue(
            {4, 7, 8, 10}.issubset(
                cameras(["kitchen.island.x"], self.reg, self.report["after"])
            )
        )
        original = baseline()
        trial = apply(original, {"kitchen.island.x": 0.1})
        self.assertFalse(original["objects"])
        self.assertAlmostEqual(
            state(trial, self.reg)["transforms"]["kitchen.island.drawer-01.handle"][12],
            0.1,
        )

    def test_stop_conditions(self):
        high = dict(ssim=0.99, objects={"sofa": {"ssim": 0.95}})
        bad = dict(ssim=0.99, objects={"sofa": {"ssim": 0.45}})
        for key, value, reason in [
            ("maximum_agent_tokens", 500, "agent budget"),
            ("maximum_cycles_per_stage", 2, "cycle limit"),
            ("convergence", dict(patience=2), "convergence"),
            ("similarity", dict(ssim=0.9), "similarity"),
        ]:
            self.assertEqual(stopped({key: value}, [high], 2, 2, 500), reason)
        self.assertIsNone(
            stopped(dict(similarity=dict(ssim=0.9)), [high, bad], 1, 1, 0)
        )
        self.assertEqual(
            stopped(self.cfg["stop"], [], 8, 3, 58000, 4096), "agent budget"
        )
        self.assertEqual(
            stopped(self.cfg["stop"], [self.report["before"]["4"]["metrics"]], 8, 0, 0),
            "cycle limit",
        )

    def test_agent_reservations(self):
        run = dict(tokens=100)
        jobs = [
            dict(parameters=["x"], stage="geometry", object=k)
            for k in ["one", "two", "three"]
        ]
        with (
            tempfile.TemporaryDirectory() as d,
            patch(
                "specialists.subprocess.run",
                return_value=SimpleNamespace(
                    stdout=json.dumps(dict(tokens=60, changes={}))
                ),
            ) as mock,
        ):
            dispatch("test", jobs, run, Path(d) / "run.json", 300, 100)
            self.assertEqual(mock.call_count, 2)
            self.assertEqual(run["tokens"], 220)

    def test_resume_and_rollback(self):
        views = self.report["before"]
        calls = []

        def evaluate(scene, i):
            calls.append(i)
            m = views[str(i)]["metrics"]
            return dict(m, ssim=0) if scene["objects"] else m

        fake = SimpleNamespace(reg=self.reg, evaluate=evaluate, version="test")
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "checkpoint.json"
            c = Coordinator(fake, self.cfg, views, path)
            with self.assertRaises(ValueError):
                c.optimize("lighting")
            c.optimize("evidence")
            calls.clear()
            c = Coordinator(fake, self.cfg, views, path)
            c.optimize("evidence")
            self.assertFalse(calls)
            c.trial([{"guest-bath.toilet.x": 0.05}])
            self.assertEqual(calls, [6, 11])
            self.assertEqual(c.run["scene"], baseline())
            self.assertEqual(c.run["history"], [])
            c.run["completed"] = [
                "evidence",
                "calibration",
                "architecture",
                "placement",
                "geometry",
            ]
            c.review = {}
            with self.assertRaises(ValueError):
                c.optimize("materials")


if __name__ == "__main__":
    unittest.main()
