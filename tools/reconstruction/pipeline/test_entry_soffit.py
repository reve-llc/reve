"""Photographed rafter creases and the shared plane over the entrance."""

import unittest
from copy import deepcopy

import numpy as np
from geometry_quality import rafter_fits
from object_agent import activate, observations
from roof_joints import frame
from shell_quality import (
    beam_joins,
    beam_traces,
    conflicting_edges,
    face_edges,
    inspect_shell,
    member_face,
    rafter_bears_on,
    render_shell,
    roof_surface,
    shared_member_conflicts,
    shared_roof_conflicts,
)


class EntrySoffit(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.views = {i: activate(observations(i), {}, "shell") for i in (4, 7)}

    def test_independent_trims_follow_one_plane_without_approving_the_beam(self):
        a, b = [v["objects"]["entry.soffit"] for v in self.views.values()]
        self.assertNotEqual(a[6], b[6])
        p, f, _ = roof_surface(a)
        q, g, _ = roof_surface(b)
        vertices = np.vstack([p, q]).astype(float)
        np.testing.assert_allclose(f(vertices), g(vertices), atol=1e-7, rtol=0)
        beams = shared_member_conflicts(self.views)
        for i, issues in shared_roof_conflicts(self.views).items():
            self.assertNotIn("entry.soffit", issues)
            self.assertIn("X 22.2 cm", beams[i]["entry.beam"][0])
        old = deepcopy(self.views)
        old[4]["objects"]["entry.soffit"] = [
            "roof",
            12.78,
            2.415,
            1.2735,
            0.6,
            0.1,
            1.807,
            0,
            -37.3181,
        ]
        self.assertIn("entry.soffit", shared_roof_conflicts(old)[4])

    def test_both_ends_and_full_length_of_each_tail(self):
        for i, view in self.views.items():
            coverage = inspect_shell(view)
            self.assertFalse(coverage["profileErrors"])
            objects = view["objects"]
            for n in range(1, 8):
                k = f"entry.short{n}"
                self.assertTrue(rafter_fits(objects[k], objects["entry.soffit"]))
                ends = coverage["rafterEnds"][k]
                for side in ("low", "high"):
                    self.assertTrue(ends[side]["bearing"], (i, k, side))
                    self.assertLessEqual(ends[side]["exposed"], 1)

    def test_previous_lintel_misses_the_underside_and_both_diagonals(self):
        view = deepcopy(self.views[4])
        o = view["objects"]
        o["entry.beam"] = ["beam", 12.49, 2.41, 1.2735, 1.807, 0.166, 0.14, 90, 0]
        for key, z in (("entry.short2", 0.752530242), ("entry.short3", 1.025766129)):
            o[key] = [
                "beam",
                12.754449024,
                2.312100331,
                z,
                0.564,
                0.09,
                0.052,
                0,
                -37.3181,
            ]
        camera, ids, _ = render_shell(view)
        errors, _ = beam_traces(ids, view)
        self.assertTrue(errors)
        _, faces = face_edges(ids, view, camera)
        for face in faces.values():
            if face.get("edge") == "rafter":
                self.assertTrue(
                    all(actual is None for _, _, actual, _ in face["samples"])
                )

    def test_an_unchanged_silhouette_cannot_supply_a_missing_crease(self):
        v = self.views[4]
        camera, ids, _ = render_shell(v)
        errors, faces = face_edges(ids, v, camera)
        self.assertFalse(errors)
        for label, n in (
            ("Entrance tail beside bench", 12),
            ("Entrance tail beside return", 10),
        ):
            face = faces[label]
            self.assertEqual(face["edge"], "rafter")
            self.assertEqual(len(face["samples"]), n)
            key = face["owners"][0]
            underside = member_face(camera, key, 1, -1)
            for y, x, actual, last in face["samples"]:
                self.assertLessEqual(abs(actual - y), 2)
                self.assertTrue(underside[actual : last + 1, x].all())
            _, x, y, last = face["samples"][0]
            # Replace just the underside triangles with the same beam's
            # side. Its first-hit object ID and outer outline stay identical.
            camera.hits[y : last + 1, x] = camera.hits[y - 1, x]
            errors, _ = face_edges(ids, v, camera)
            self.assertIn(f"{label} at column {x}", [e["label"] for e in errors])
        with self.assertRaises(ValueError):
            face_edges(ids, v)

    def test_different_camera_projections_of_the_same_beam_end(self):
        issues = shared_member_conflicts(self.views)
        for i, expected in [(4, 12.7), (7, 27.1)]:
            view = self.views[i]
            rows = conflicting_edges(view, self.views, issues[i])
            end = next(r for r in rows if r["beamEnd"][2] < 0.4)
            self.assertEqual(end["key"], "entry.beam")
            self.assertAlmostEqual(end["millimetres"], 224.1, delta=0.1)
            self.assertAlmostEqual(end["pixels"], expected, delta=0.1)
            self.assertEqual(len(end["lines"]), 2)
        matched = deepcopy(self.views)
        matched[7]["objects"]["entry.beam"] = matched[4]["objects"]["entry.beam"]
        self.assertNotIn("entry.beam", shared_member_conflicts(matched)[4])
        self.assertEqual(
            {r["key"] for r in conflicting_edges(matched[4], matched, issues[4])},
            {"p07.hipbeam"},
        )

    def test_hidden_overhang_is_caught_even_when_the_image_is_identical(self):
        v = deepcopy(self.views[7])
        o = v["objects"]
        _, ids, _ = render_shell(v)
        self.assertFalse(beam_joins(ids, v)[0])
        for key in ("entry.rafter", "hall.brace1", "hall.brace2"):
            self.assertTrue(rafter_bears_on(o[key], o["entry.beam"]))
            # Extend 2 cm past the seat without moving the upper end.
            beam = o[key]
            beam[1:4] = (beam[1:4] + 0.01 * frame(beam)[1][0]).tolist()
            beam[4] += 0.02
            self.assertTrue(rafter_fits(o[key], o["entry.pitch"]))
            self.assertFalse(rafter_bears_on(o[key], o["entry.beam"]))
        _, old, _ = render_shell(v)
        np.testing.assert_array_equal(ids, old)
        errors, _ = beam_joins(old, v)
        self.assertEqual(len(errors), 3)
        self.assertTrue(all(e["observed"] == "Missing rafter seat" for e in errors))

    def test_top_trace_rejects_deep_beam_with_an_unchanged_lower_edge(self):
        v = deepcopy(self.views[7])
        row = inspect_shell(v)
        current = row["beamTraces"]["entry.beam"]
        self.assertEqual(current["edge"], "top")
        self.assertEqual(len(current["samples"]), 12)
        self.assertTrue(all(abs(a - b) <= 2 for _, a, b in current["samples"]))
        v["objects"]["entry.beam"][5] = 0.18
        old = inspect_shell(v)
        self.assertEqual(old["measuredBeams"], row["measuredBeams"])
        self.assertTrue(
            all(b is None for _, _, b in old["beamTraces"]["entry.beam"]["samples"])
        )
