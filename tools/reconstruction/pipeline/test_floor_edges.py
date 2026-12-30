"""Raised floors must survive wall infill and agree in depth across cameras."""

import unittest

import numpy as np
import yaml
from geometry import PROP
from geometry_quality import physical_errors, rafter_fits
from object_agent import activate, observations
from shell_connectivity import base_coverage, contact, floor_coverage
from shell_quality import (
    bearing_errors,
    face_edges,
    floor_edges,
    inspect_shell,
    render_shell,
    shared_wall_conflicts,
)
from shell_reviewer import request
from survey_camera import sightline_ranges


def shell(i):
    return activate(observations(i), {}, "shell")


class FloorEdges(unittest.TestCase):
    def test_floor_contact_requires_the_correct_wall_above_each_column(self):
        for i, label, count, maximum in (
            (12, "Left return at floor", 10, 4),
            (13, "Window wall at floor", 9, 2),
        ):
            v = shell(i)
            _, ids, _ = render_shell(v)
            errors, measured = face_edges(ids, v)
            self.assertFalse(errors)
            edge = measured[label]
            self.assertEqual(edge["axis"], "y")
            samples = edge["samples"]
            self.assertEqual(len(samples), count)
            for photo, x, y, last in samples:
                self.assertLessEqual(abs(photo - y), maximum)
                self.assertEqual(last, ids.shape[0] - 1)
            photo, x, y, _ = samples[0]
            # Keep the same continuous floor outline, substitute another wall.
            ids[y - 1, x] = list(v["objects"]).index("bedroom.headwall") + 1
            errors, measured = face_edges(ids, v)
            self.assertEqual([e["label"] for e in errors], [f"{label} at column {x}"])
            self.assertEqual(measured[label]["samples"][0], [photo, x, None, None])

    def test_vertical_face_edge_still_takes_native_xy_pairs(self):
        row = ["Foot", "wall", "floor", 1, [[0, 1], [1, 2]], "y"]
        view = {"objects": {"wall": [], "floor": []}, "face_edges": [row]}
        ids = np.array([[1, 1], [2, 1], [2, 2], [1, 2]])
        errors, measured = face_edges(ids, view)
        self.assertFalse(errors)
        self.assertEqual(measured["Foot"]["samples"], [[1, 0, 1, 2], [2, 1, 2, 3]])
        for xy in ([0, 2], [1, 4], [2, 1], [1, 0]):
            row[4][1] = xy
            with self.assertRaisesRegex(ValueError, "Invalid face edge"):
                face_edges(ids, view)
        row[4][1] = [1, 2]
        row[5] = "diagonal"
        with self.assertRaisesRegex(ValueError, "Invalid face edge"):
            face_edges(ids, view)

    def test_infill_keeps_the_landing_but_excludes_stairs_and_door_sill(self):
        for i in (4, 7, 10):
            with self.subTest(photo=i):
                view = shell(i)
                objects = view["objects"]
                self.assertIn("entry.landing", objects)
                self.assertNotIn("entry.threshold", objects)
                self.assertFalse(any(k.startswith("entry.step") for k in objects))
                self.assertNotIn("entry.door", objects)
                floor = tuple(objects["main.floor"])
                landing = tuple(objects["entry.landing"])
                self.assertTrue(contact(landing, floor)[0])
                self.assertAlmostEqual(landing[2], floor[2] + floor[5])
                self.assertEqual(base_coverage(landing, (floor,)), 1)
                self.assertAlmostEqual(landing[2] + landing[5], 0.22)
                self.assertFalse(physical_errors(objects))

    def test_landing_requires_both_visible_edges_above_the_named_floor(self):
        for i, n in ((7, 10), (10, 5)):
            view = shell(i)
            camera, ids, _ = render_shell(view)
            errors, measured = floor_edges(camera, view)
            self.assertFalse(errors)
            points = measured[0]["samples"]
            self.assertEqual(len(points), n)
            self.assertLessEqual(max(abs(top - u) for x, top, foot, u, v in points), 1)
            self.assertLessEqual(max(abs(foot - v) for x, top, foot, u, v in points), 3)
            x, _, _, u, v = points[0]
            # A different face of the correct slab also has the same object ID.
            self.assertEqual(ids[u - 1, x], ids[u, x])
            camera.hits[u:v, x] = camera.hits[u - 1, x]
            errors, _ = floor_edges(camera, view)
            self.assertEqual(errors[0]["pixels"], 1)
            self.assertEqual(errors[0]["samples"][0][-2:], [None, None])

    def test_continuous_flat_floor_and_floating_landing_are_both_rejected(self):
        view = shell(7)
        o = view["objects"]
        raised = o.pop("entry.landing")

        def check():
            c = inspect_shell(view)
            self.assertFalse(c["pixels"] or c.get("detached"))
            self.assertIn("Entrance landing", [e["label"] for e in c["profileErrors"]])

        check()
        # The landing is still against two walls and the top stays put.
        o["entry.landing"] = raised.copy()
        o["entry.landing"][2] += 0.001
        o["entry.landing"][5] -= 0.001
        check()
        # The front still looks correct when a concealed portion overhangs.
        o["entry.landing"] = raised.copy()
        o["main.floor"][4] -= 0.25
        check()

    def test_facade_needs_a_wall_exposed_slab_and_adjacent_deck(self):
        view = shell(1)
        camera, ids, _ = render_shell(view)
        errors, measured = floor_edges(camera, view)
        self.assertFalse(errors)
        (edge,) = measured
        self.assertEqual(edge["wall"], "terrace.pier")
        self.assertEqual(len(edge["samples"]), 7)
        for x, top, foot, y, z in edge["samples"]:
            self.assertLessEqual(abs(y - top), 1)
            self.assertLessEqual(abs(z - foot), 2)
            self.assertEqual(len({ids[y - 1, x], ids[y, x], ids[z, x]}), 3)
        # Occlude only the wall at one sample.
        camera.hits[y - 1, x] = camera.hits[z, x]
        errors, _ = floor_edges(camera, view)
        self.assertEqual(errors[0]["samples"], [[x, top, foot, None, None]])

    def test_unchanged_image_cannot_hide_a_gap_or_overlap_at_the_deck(self):
        view = shell(1)
        cam = render_shell(view)[0]
        o = view["objects"]
        for key, idx, delta in (
            ("terrace.deck", 1, -0.001),
            ("terrace.deck", 1, 0.001),
            ("terrace.deck", 3, 12),
            ("terrace.pier", 1, 0.001),
            ("terrace.pier", 2, -0.055),
        ):
            with self.subTest(key=key, index=idx, delta=delta):
                r = o[key].copy()
                r[idx] += delta
                errors, measured = floor_edges(cam, view | {"objects": o | {key: r}})
                self.assertFalse(measured)
                self.assertEqual(errors[0]["label"], "Terrace at facade")
        for suffix in [[""], ["main.floor"], ["a", "b"]]:
            with self.assertRaisesRegex(ValueError, "Invalid floor edge"):
                floor_edges(
                    cam, view | {"floor_edges": [view["floor_edges"][0][:6] + suffix]}
                )

    def test_hidden_wall_bases_require_full_named_bearing(self):
        for i, key, delta in [
            (1, "shell.terraceFar", 0.06),
            (12, "p13.westSillWall", 0.015),
            (13, "p13.westSillWall", 0.015),
        ]:
            view = shell(i)
            self.assertFalse(bearing_errors(view))
            o = view["objects"]
            slab, *walls = view["floor_bearings"][0]
            self.assertIn(key, walls)
            self.assertEqual(len(walls), 8 if i == 1 else 1)
            # Preserve the other connections and remove a strip under the exterior face.
            o[slab][1] += delta / 2
            o[slab][4] -= delta
            self.assertAlmostEqual(
                floor_coverage(o)[key],
                1 - delta / o[key][6 if i != 1 else 4],
                delta=0.0001,
            )
            self.assertIn(
                f"Incomplete base of {key} on {slab}",
                [e["label"] for e in inspect_shell(view)["profileErrors"]],
            )
            o[key][2] += 0.001
            self.assertNotIn(key, floor_coverage(o))
            self.assertTrue(bearing_errors(view))
            o.pop(slab)
            self.assertTrue(bearing_errors(view))

    def test_coping_rejects_a_hidden_slot_at_either_end_of_the_liner(self):
        for side in ("pool.tileW", "pool.tileE"):
            view = shell(1)
            self.assertFalse(bearing_errors(view))
            o = view["objects"]
            tile = o[side]
            # Keep the north end fixed. The liner covers only the water width.
            tile[3] -= 0.005
            tile[6] -= 0.01
            c = inspect_shell(view)
            self.assertFalse(c.get("detached") or c["pixels"])
            self.assertEqual(
                [e["label"] for e in c["profileErrors"]],
                ["Incomplete support under pool.lipS"],
            )
        for row in [["pool.lipS"], ["pool.lipS", "pool.face", "pool.face"]]:
            with self.assertRaisesRegex(ValueError, "Invalid cap_bearings"):
                bearing_errors(view | {"cap_bearings": [row]})

    def test_exterior_slab_aligns_with_the_bedroom_and_dining(self):
        for i in (1, 4, 8, 10, 12, 13):
            o = shell(i)["objects"]
            slab = o["bedroom.floor" if i in (12, 13) else "main.floor"]
            self.assertAlmostEqual(slab[1] - slab[4] / 2, 5.94)
            self.assertAlmostEqual(slab[2] + slab[5], 0.11)

    def test_piece_reviews_keep_the_named_supports_after_a_move(self):
        view = shell(1)
        jobs = {
            k: {"geometry": row, "visible": [], "flags": []}
            for k, row in view["objects"].items()
        }
        # Place the slab and the opposite course outside the neighbourhood.
        for key in ("main.floor", "pool.tileE"):
            jobs[key]["geometry"][1] += 50
        pier = request(view, jobs, "terrace.pier", None)
        self.assertEqual(pier["floor_bearings"], [["main.floor", "terrace.pier"]])
        self.assertEqual(pier["floor_edges"], view["floor_edges"])
        self.assertTrue({"main.floor", "terrace.deck"} <= pier["inventory"].keys())
        self.assertNotIn("cap_bearings", pier)
        side = request(view, jobs, "pool.tileW", None)
        self.assertIn("pool.tileE", side["inventory"])
        self.assertEqual(side["editable"], ["pool.tileW"])
        self.assertEqual(len(side["cap_bearings"]), 2)
        scene = request(view, jobs, None, None)
        for field in ("floor_bearings", "cap_bearings", "floor_edges"):
            self.assertEqual(scene[field], view[field])

    def test_bad_landing_samples(self):
        view = shell(7)
        cam = render_shell(view)[0]
        row = view["floor_edges"][0]
        for idx, invalid in [
            (2, row[1]),
            (3, -1),
            (4, 0.3),
            (5, [[911, 2, 3]] * 2),
            (5, [[1, 2, 3], [2, 5, 4]]),
        ]:
            revised = row.copy()
            revised[idx] = invalid
            with self.assertRaisesRegex(ValueError, "Invalid floor edge"):
                floor_edges(cam, view | {"floor_edges": [revised]})

    def test_front_disagrees_even_with_equal_elevations_and_overlapping_plans(self):
        views = {i: shell(i) for i in (7, 10)}
        key = "entry.landing"
        self.assertNotIn(key, shared_wall_conflicts(views)[7])
        check = next(
            row
            for row in yaml.safe_load(
                (PROP / "architecture/shell-sightlines.yaml").read_text()
            )
            if row["label"] == "Entrance landing front"
        )
        ranges = sightline_ranges(views, [check])
        for i in views:
            row = ranges[i][0]
            self.assertTrue(row["conflict"])
            self.assertEqual(row["end"]["measurement"]["basis"], "band")
            self.assertFalse(row["end"]["missing"])
            self.assertLess(row["ranges"][7][1], row["ranges"][10][0])
            a = views[i]["objects"][key]
            self.assertAlmostEqual(row["end"]["value"], a[1] - a[4] / 2)
            lo, hi = row["ranges"][i]
            self.assertTrue(lo <= row["end"]["value"] <= hi)
        # A short sample can match while the foot at the far end misses.
        centre_only = check.copy()
        del centre_only["floor_profile"]
        single = sightline_ranges(views, [centre_only])[7][0]["ranges"]
        self.assertLess(ranges[7][0]["ranges"][7][1], single[7][1])
        views[7]["floor_edges"][0][-1][0][-1] += 25
        damaged = sightline_ranges(views, [check])[7][0]
        low, high = damaged["ranges"][7]
        self.assertGreater(low, high)
        self.assertTrue(damaged["conflict"])
        self.assertEqual(damaged["end"]["measurement"]["basis"], "outside")
        self.assertGreater(damaged["end"]["measurement"]["missPx"], 15)
        self.assertEqual(sightline_ranges(views, [centre_only])[7][0]["ranges"], single)
        with self.assertRaisesRegex(ValueError, "Conflicting end"):
            sightline_ranges(views, [check | {"positive_end": check["negative_end"]}])

    def test_office_window_and_entrance_rest_fully_on_the_slab(self):
        for i, keys in [
            (4, ["p04.officebase", "shell.entryEast", "dining.wall"]),
            (7, ["shell.officeback", "shell.entryeast", "p07.valleyWall"]),
        ]:
            objects = shell(i)["objects"]
            coverage = floor_coverage(objects)
            self.assertTrue(all(coverage[k] == 1 for k in keys))
            self.assertTrue(all(f == 1 for f in coverage.values()))
            objects["main.floor"][1:7] = [9.5, 0, 0.575, 7, 0.11, 15.05]
            self.assertIn("main.floor", physical_errors(objects))
            self.assertTrue(all(0.49 < floor_coverage(objects)[k] < 0.51 for k in keys))

    def test_office_tip_row_matches_without_losing_roof_or_wall_support(self):
        view = shell(4)
        o = view["objects"]
        hits = [
            (x, y, actual, k)
            for x, y, actual, k in inspect_shell(view)["measuredBeams"]
            if 312 <= x <= 438 and y >= 384
        ]
        self.assertEqual(len(hits), 6)
        for n, (_, y, actual, key) in enumerate(hits):
            self.assertEqual(key, f"p07.hiprafter{8 - n}")
            self.assertLessEqual(abs(y - actual), 1)
            self.assertTrue(rafter_fits(o[key], o["p07.officehip"]))
            for support in ("p07.hipbeam", "p04.officeback" if n else "p04.officehead"):
                self.assertTrue(contact(tuple(o[key]), tuple(o[support]))[0])
