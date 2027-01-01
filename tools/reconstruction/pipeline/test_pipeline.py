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
from metrics import evidence, family, priority, landmarks, object_score
from optimize import (
    stages,
    fits_space,
    Coordinator,
    allows,
    apply,
    cameras,
    stopped,
    accept,
)
from scene import baseline, order, state
from specialists import dispatch
from photo_reviews import current, assignments, records, stamp, validate, observations
from finetune import tune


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

    def test_priority_coverage(self):
        progress = self.report["run"]["progress"]
        observed = set()
        for i, view in self.report["after"].items():
            self.assertTrue(landmarks[i]["points"])
            self.assertIn("photo." + i.zfill(2), progress)
            targets = priority.keys() & view["metrics"]["objects"].keys()
            self.assertTrue(targets)
            for name in targets:
                observed.add(name)
                m = view["metrics"]["objects"][name]
                self.assertAlmostEqual(m["score"], object_score(m))
                self.assertGreater(m["render_box"][2], 0, (name, i))
                self.assertGreater(m["reference_box"][3], 0)
        self.assertEqual(observed, priority.keys())
        previous = read(PROP / "revisions/detail.json")["progress"]
        for name in priority:
            self.assertTrue(previous["materials/" + name]["reason"])
            self.assertTrue(self.reg[name]["profile"]["finish"])
            self.assertTrue(all(x > 0 for x in self.reg[name]["profile"]["local_size"]))
        self.assertEqual(
            cameras(["window-bath.window.blue"], self.reg, self.report["after"]), [14]
        )

    def test_object_constraints(self):
        left = "bedroom.nightstands.left"
        right = "bedroom.nightstands.right"
        edited = state(apply(baseline(), {left + ".red": 1.25}), self.reg)
        self.assertEqual(edited["tints"][left + ".drawer"], [1.25, 1, 1])
        self.assertNotIn(right + ".drawer", edited["tints"])
        self.assertFalse(edited["transforms"])
        self.assertFalse(state(baseline(), self.reg)["tints"])
        for k in [left, right]:
            np.testing.assert_allclose(
                self.reg[k]["profile"]["local_size"], [0.567, 0.527, 0.493], atol=0.002
            )
        self.assertFalse(
            allows(
                dict(scope=dict(mode="related", locked=["materials"])), left + ".blue"
            )
        )
        self.assertFalse(allows(self.cfg, "living-room.door.width"))
        self.assertFalse(allows(self.cfg, "entrance.windows.x"))
        self.assertTrue(allows(self.cfg, "living-room.door.yaw"))
        params = state(apply(baseline(), {"living-room.door.yaw": 0.1}), self.reg)
        pivot = np.r_[priority["living-room.door"]["pivot"], 1]
        for part in ("slab", "pull", "panels", "lock"):
            matrix = np.reshape(
                params["transforms"]["living-room.door." + part], (4, 4)
            ).T
            np.testing.assert_allclose(matrix @ pivot, pivot, atol=1e-7)
        for name in ("living-room.door", "entrance.door"):
            self.assertAlmostEqual(self.reg[name + ".pull"]["size"][1], 1.02, places=2)
            self.assertAlmostEqual(self.reg[name + ".slab"]["size"][1], 2.29, places=2)

    def test_clearance(self):
        self.assertTrue(fits_space(baseline(), self.reg))
        self.assertFalse(
            fits_space(apply(baseline(), {"bedroom.bed.width": 1.06}), self.reg)
        )
        self.assertFalse(
            fits_space(
                apply(baseline(), {"bedroom.nightstands.left.x": 0.03}), self.reg
            )
        )
        self.assertTrue(
            fits_space(read(PROP / "revisions/accepted.json")["scene"], self.reg)
        )

    def test_refit_scope(self):
        views = self.report["before"]
        calls = []

        def evaluate(scene, i):
            calls.append(i)
            return views[str(i)]["metrics"]

        fake = SimpleNamespace(reg=self.reg, evaluate=evaluate, version="test")
        with tempfile.TemporaryDirectory() as d:
            cfg = dict(
                self.cfg,
                scope=dict(mode="strict", locked=["camera.09"]),
                targets=dict(photos=[9], parameters=["camera.09.pitch"]),
            )
            c = Coordinator(fake, cfg, views, Path(d) / "test.json")
            with self.assertRaises(ValueError):
                c.refit()
            c.run["completed"] = list(stages)
            c.run["scores"] = {"9": views["9"]["metrics"]}
            c.refit()
            self.assertEqual(
                c.run["progress"]["refit/camera.09"]["reason"], "no unlocked parameters"
            )
            self.assertFalse(calls)

    def test_detail_regression(self):
        old = self.report["before"]["9"]["metrics"]
        name = "entrance.door"
        detail = old["objects"][name]
        for field in [
            "width_error",
            "height_error",
            "orientation",
            "position",
            "finish_error",
        ]:
            with self.subTest(field=field):
                worse = dict(detail, **{field: detail[field] + 0.21})
                self.assertLess(object_score(worse), detail["score"])
                new = dict(old, ssim=1, objects={**old["objects"], name: worse})
                self.assertGreater(accept({"9": old}, {"9": new}, False), 0)
                self.assertEqual(accept({"9": old}, {"9": new}, True), 0)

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

    def test_photo_owners(self):
        published = read(OUT / "parts.json")
        self.assertEqual(set(published), set(map(str, order)))
        self.assertEqual(len({v["owner"] for v in published.values()}), 14)
        run = self.report["run"]
        accepted = 0
        for i, entry in published.items():
            self.assertEqual(entry["status"], "reviewed")
            parts = entry["parts"]
            self.assertTrue(parts)
            self.assertLessEqual(set(evidence[i][2]), {p["object"] for p in parts})
            for view in ("before", "after"):
                errors = self.report[view][i]["metrics"]["part_errors"]
                self.assertEqual({p["name"] for p in parts}, errors.keys())
            for p in parts:
                self.assertEqual(len(p["checks"]), 5)
                self.assertEqual(bool(p["render"]), bool(p["measure"]["colors"][1]))
            progress = run["progress"]["photo." + i.zfill(2)]
            self.assertEqual(progress["cycles"], len(progress["rounds"]))
            self.assertEqual(progress["cycles"], 10)
            accepted += sum(r["accepted"] for r in progress["rounds"])
        self.assertEqual(accepted, len(run["history"]))

    def test_invalid_photo_and_stale_render(self):
        r = records([4], self.reg)["4"]
        first = r["parts"][0]
        for bad in [
            dict(outline=[0, 0, 1, 301]),
            dict(checks=["match"]),
            dict(object="made.up"),
            dict(render=[], checks=["match"] * 5),
        ]:
            with self.assertRaises(ValueError):
                validate(
                    4, dict(r, parts=[dict(first, **bad), *r["parts"][1:]]), self.reg
                )
        stale = dict(r, review=dict(stamp(4, r), capture="different"))
        signed = stamp(4, r)
        self.assertTrue(current(signed, dict(signed, render="one-bit noise")))
        self.assertFalse(current(signed, dict(signed, ids="changed")))
        self.assertFalse(current(signed, dict(signed, source="different")))
        self.assertFalse(
            current(signed, dict(signed, sample="A" * len(signed["sample"])))
        )
        item = observations([4], self.reg, {"4": stale})["4"]
        self.assertEqual(item["status"], "recheck")
        self.assertNotIn("checks", item["parts"][0])
        self.assertNotIn("render", item["parts"][0])

    def test_all_owner_batches_and_resume(self):
        r = records(order, self.reg)
        run = dict(tokens=0)
        with (
            tempfile.TemporaryDirectory() as d,
            patch(
                "specialists.subprocess.run",
                return_value=SimpleNamespace(
                    stdout=json.dumps(dict(tokens=3, changes={}))
                ),
            ) as mock,
        ):
            for stage in ["mark", "mark", "check"]:
                dispatch(
                    "test",
                    assignments(stage, order, self.reg, r),
                    run,
                    Path(d) / "ledger.json",
                    1000,
                    12,
                )
            self.assertEqual(mock.call_count, 28)
            self.assertEqual(run["tokens"], 84)
            for i in order:
                name = f"photo-{i:02}"
                for step in ("mark", "check"):
                    self.assertIn(step + "/" + name, run["agents"])
            for call in mock.call_args_list:
                packet = json.loads(call.kwargs["input"])
                self.assertEqual(packet["previous"]["photo"], packet["photo"])
                self.assertEqual(packet["owner"], packet["object"])

    def test_round_limit_and_resume(self):
        run = dict(
            tokens=0,
            scene=baseline(),
            history=[],
            scores={i: r["metrics"] for i, r in self.report["before"].items()},
            progress={},
        )
        with tempfile.TemporaryDirectory() as d:
            fake = SimpleNamespace(
                run=run,
                config=self.cfg,
                stop={},
                ids=[4],
                review={"geometry": True, "materials": True},
                path=Path(d) / "job.json",
                e=SimpleNamespace(reg=self.reg),
                names=set(),
                trial=lambda *a, **kw: 0,
            )
            reports = records([4], self.reg)
            tune(fake, reports, 2)
            tune(fake, reports, 2)
            self.assertEqual(run["progress"]["photo.04"]["cycles"], 2)
            self.assertEqual(run["progress"]["photo.04"]["reason"], "round limit")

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
