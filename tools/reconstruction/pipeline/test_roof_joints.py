"""The visible and concealed edges of a Stage 1 roof must meet in 3D."""

import unittest
from collections import Counter
from typing import ClassVar

import numpy as np
from geometry_quality import physical_errors, rafter_fits
from object_agent import activate, observations
from perspective import widest_chord
from reconcile import blend, translated
from roof_joints import (
    beam_end,
    clipped_solid,
    cuts,
    frame,
    full_depth_joint,
    miter_plane,
    seated_face,
    section,
    topside_plane,
    underside_plane,
    wall_plane,
)
from shell_connectivity import contact, floor_coverage, solid, trim_roofs
from shell_loop import apply_changes
from shell_quality import (
    eave_errors,
    gable_roofs,
    inspect_shell,
    miter_profiles,
    roof_crossings,
    wall_gaps,
)
from solid import triangles


class RoofJoints(unittest.TestCase):
    slabs: ClassVar = {
        "left": ("roof", 0, 3, 0, 4, 0.1, 4, 0, 20),
        "right": ("roof", 0, 3, 0, 4, 0.2, 4, 0, -30),
    }
    pair: ClassVar = [["left", "right"]]

    def test_both_skins_join_and_each_mesh_is_closed(self):
        result = trim_roofs(self.slabs, self.pair)
        left, right = map(tuple, result.values())
        self.assertTrue(contact(left, right)[0])
        self.assertTrue(full_depth_joint(left, right))
        np.testing.assert_allclose(cuts(left), -cuts(right))
        for level in (-0.5, 0.5):
            ends = []
            for row in (left, right):
                profile = section(row, level * row[5])
                plane = cuts(row)[0]
                edge = profile[np.abs(profile @ plane[:3] + plane[3]) < 1e-8]
                self.assertEqual(len(edge), 2)
                ends.append(edge[edge[:, 2].argsort()])
            np.testing.assert_allclose(*ends, atol=1e-8)
        for row in (left, right):
            points, _, _, mesh = clipped_solid(row)
            np.testing.assert_array_equal(points, solid(row)[0])
            np.testing.assert_array_equal(mesh.astype("f"), triangles(row))
            edges = Counter()
            for a, b, c in mesh:
                self.assertGreater(np.cross(b - a, c - a) @ (a - points.mean(0)), 0)
                for u, v in ((a, b), (b, c), (c, a)):
                    edges[tuple(u), tuple(v)] += 1
            for (u, v), count in edges.items():
                self.assertEqual(count, 1)
                self.assertEqual(edges[v, u], 1)

    def test_terrace_pitch_change_has_one_continuous_cut_on_both_faces(self):
        v = activate(observations(1), {}, "shell")
        objects = v["objects"]
        upper = objects["pool.upperSlope"]
        self.assertEqual(len(cuts(upper)), 2)
        for key in ("bedroom.westRoof", "main.roof1", "pool.nearHip"):
            self.assertTrue(full_depth_joint(objects[key], upper), key)
        # Verify that both lower panels reach exactly the same point at
        # the change of pitch, including on the concealed underside.
        for level in (-0.05, 0.05):
            edges = []
            for key in ("bedroom.westRoof", "main.roof1"):
                panel = objects[key]
                points = section(panel, level)
                normal = cuts(panel)[0]
                face = points[abs(points @ normal[:3] + normal[3]) < 1e-7]
                self.assertEqual(len(face), 2)
                edges.append(face[face[:, 2].argsort()])
            np.testing.assert_allclose(edges[0][1], edges[1][0], atol=1e-7)
        rebuilt = trim_roofs(objects, v["roof_hips"], seats=v["roof_seats"])
        self.assertEqual(rebuilt, objects)
        with self.assertRaisesRegex(ValueError, "Invalid roof hip"):
            trim_roofs(self.slabs, [["left", "right", "unknown"]])

    def test_partial_hip_contact_cannot_hide_short_stock_beyond_the_pool_crop(self):
        view = activate(observations(1), {}, "shell")
        panel, strip = (view["objects"][k] for k in ("main.roof1", "pool.eave"))
        self.assertFalse(eave_errors(view))
        # Remove 17 cm of raw stock from the eave side. Only the near
        # underside runs out before the end of the finished oblique cut.
        panel[4] -= 0.17
        panel[1:4] = (panel[1:4] + frame(panel)[1][0] * 0.085).tolist()
        self.assertTrue(contact(tuple(panel), tuple(strip))[0])
        self.assertTrue(full_depth_joint(panel, strip))
        self.assertEqual(
            [e["label"] for e in eave_errors(view)],
            ["Incomplete eave contact pool.eave with main.roof1"],
        )
        self.assertFalse(inspect_shell(view)["pixels"])

    def test_tapered_strip_must_cover_the_full_span_of_both_slopes(self):
        view = activate(observations(1), {}, "shell")
        objects = view["objects"]
        eave = objects["pool.eave"]
        self.assertEqual(len(cuts(eave)), 3)
        for side in (-0.5, 0.5):
            # The two panels have three different joint stations.
            plane = cuts(eave)[0]

            def seam(key, side=side, plane=plane):
                slab = objects[key]
                points = section(slab, side * slab[5])
                ends = points[abs(points @ plane[:3] + plane[3]) < 1e-7]
                self.assertEqual(len(ends), 2)
                return ends[ends[:, 2].argsort()]

            a, b = seam("bedroom.westRoof"), seam("main.roof1")
            outer = seam("pool.eave")
            np.testing.assert_allclose(a[0], outer[0], atol=1e-8)
            np.testing.assert_allclose(a[1], b[0], atol=1e-8)
            np.testing.assert_allclose(b[1], outer[1], atol=1e-8)
        # Losing the end cut leaves an overhanging offcut.
        del eave[-4:]
        self.assertTrue(eave_errors(view))

    def test_rake_is_cut_from_above_and_cannot_bridge_an_unsupported_end(self):
        v = activate(observations(1), {}, "shell")
        objects = v["objects"]
        rake = objects["pool.farRake"]
        self.assertTrue(seated_face(rake, objects["bedroom.westRoof"], above=True))
        for sign, key in [(-1, "pool.eave"), (1, "pool.upperSlope")]:
            roof = objects[key]
            self.assertTrue(seated_face(rake, roof, above=True))
            self.assertFalse(seated_face(rake, roof))
            contact_point = beam_end(rake, sign, underside=True)
            self.assertAlmostEqual(topside_plane(roof) @ np.r_[contact_point, 1], 0)
        self.assertFalse(physical_errors(objects))
        roof = objects["bedroom.westRoof"]
        roof[6] -= 0.05
        self.assertTrue(contact(tuple(rake), tuple(roof))[0])
        self.assertFalse(seated_face(rake, roof, above=True))
        self.assertIn("pool.farRake", physical_errors(objects))
        with self.assertRaisesRegex(ValueError, "Incomplete roof seat"):
            trim_roofs(objects, v["roof_hips"], seats=v["roof_seats"])

    def test_bedroom_ridge_is_closed_through_the_full_depth_in_both_views(self):
        for i in (12, 13):
            v = activate(observations(i), {}, "shell")
            o = v["objects"]
            self.assertFalse(physical_errors(o))
            self.assertEqual(len(miter_profiles(v)), 3)
            for joint in miter_profiles(v):
                self.assertEqual(joint["stepMm"], 0)
                faces = []
                for key in joint["members"]:
                    vertices = clipped_solid(tuple(o[key]))[0]
                    face = vertices[np.abs(vertices[:, 2] + 9.225) < 1e-7]
                    self.assertGreaterEqual(len(face), 4)
                    faces.append(face)
                for a, b in (faces, faces[::-1]):
                    for point in a:
                        self.assertLess(np.linalg.norm(b - point, axis=1).min(), 1e-7)
            report = inspect_shell(v)
            self.assertFalse(report["profileErrors"])
            pitched = {k for k, r in o.items() if r[0] == "beam" and r[8]}
            self.assertEqual(set(report["rafterEnds"]), pitched)
            for ends in report["rafterEnds"].values():
                for end in ends.values():
                    self.assertTrue(end["bearing"])
                    self.assertLessEqual(end["exposed"], 1)

    def test_concealed_entrance_jamb_reaches_both_slopes_and_both_hip_cuts(self):
        v = activate(observations(13), {}, "shell")
        o = v["objects"]
        key = "bedroom.leftJamb"
        for roof in ("p13.nearroof", "bedroom.westRoof"):
            self.assertTrue(seated_face(o[key], o[roof]))
        for beam, side in (("bedroom.hipTail", 1), ("bedroom.westHipNear", -1)):
            edge = beam_end(o[beam], side, underside=True)
            self.assertAlmostEqual(edge[0], o[key][1] - side * o[key][6] / 2)
        # The previous flat top still bore on the floor, but left the upper
        # corners of both hip cuts exposed above the jamb.
        o[key] = o[key][:9]
        o[key][5] = 3.305
        self.assertEqual(
            set(physical_errors(o)), {"bedroom.hipTail", "bedroom.westHipNear"}
        )
        del o[key]
        self.assertTrue(wall_gaps(o, v["wall_runs"]))

    def test_ridge_requires_collinear_opposing_runs_with_enough_stock(self):
        for yaw in (0, -90):
            a = ["beam", 0, 2, 0, 2.4, 0.18, 0.1, yaw, 20]
            b = a.copy()
            b[1 if yaw == 0 else 3] = 2
            with self.assertRaisesRegex(ValueError, "Parallel"):
                miter_plane(a, b)
            b[8] = -20
            np.testing.assert_allclose(miter_plane(a, b), -miter_plane(b, a))
            for pos, delta in [(3 if yaw == 0 else 1, 0.002), (4, -0.3), (6, 0.01)]:
                moved = b.copy()
                moved[pos] += delta
                with self.assertRaises(ValueError):
                    miter_plane(a, moved)
            a[8], b[8] = -20, 20
            with self.assertRaisesRegex(ValueError, "opposing rising"):
                miter_plane(a, b)

    def test_return_top_reaches_the_clipped_beam_only_within_its_footprint(self):
        v = activate(observations(13), {}, "shell")
        o = v["objects"]
        tip, wall, beam = (
            o[k] for k in ("bedroom.returnEnd", "p13.return", "bedroom.nearRafter4")
        )
        self.assertAlmostEqual(tip[1] + tip[4] / 2, wall[1] - wall[4] / 2)
        centre, axes = frame(beam)
        cross = (clipped_solid(tuple(tip))[0] - centre) @ axes[2]
        self.assertAlmostEqual(min(cross), -beam[6] / 2)
        self.assertLessEqual(max(cross), beam[6] / 2)
        self.assertTrue(seated_face(wall, o["p13.nearroof"]))
        self.assertTrue(seated_face(tip, beam))
        self.assertFalse(seated_face(tip, o["p13.nearroof"]))
        # A sliver projecting beyond the beam no longer has a full seat.
        tip[1] += 0.002
        self.assertFalse(seated_face(tip, beam))
        self.assertIn("bedroom.returnEnd", physical_errors(o))

    def test_partial_contact_cannot_hide_gap_at_top(self):
        slopes = {
            "left": ("roof", -1, 3, 0, 2 / np.cos(np.deg2rad(20)), 0.1, 4, 0, 20),
            "right": ("roof", 1, 3, 0, 2 / np.cos(np.deg2rad(20)), 0.1, 4, 0, -20),
        }
        self.assertTrue(contact(*slopes.values())[0])
        with self.assertRaisesRegex(ValueError, "Incomplete roof joint"):
            trim_roofs(slopes, self.pair)

    def test_missing_parallel_duplicate_or_edge_only_rejected(self):
        with self.assertRaisesRegex(ValueError, "Parallel"):
            trim_roofs(self.slabs | {"right": self.slabs["left"]}, self.pair)
        with self.assertRaisesRegex(ValueError, "Invalid roof hip"):
            trim_roofs(self.slabs, self.pair + [["right", "left"]])
        with self.assertRaisesRegex(ValueError, "Missing wall"):
            trim_roofs(self.slabs, [], [["left", "wall", "x", 1]])
        moved = translated(self.slabs["right"], [0, 0, 4])
        with self.assertRaisesRegex(ValueError, "No common"):
            trim_roofs(self.slabs | {"right": moved}, self.pair)

    def test_changes_regenerate_both_sides_and_registration_moves_planes(self):
        original = trim_roofs(self.slabs, self.pair)
        view = {"objects": original, "roof_hips": self.pair}
        edit = {
            "action": "update",
            "owner": "left",
            "kind": "keep",
            "transform": [*original["left"][1:8], 25],
        }
        changed = apply_changes(view, [edit])["objects"]
        self.assertNotEqual(changed["right"], original["right"])
        np.testing.assert_allclose(cuts(changed["left"]), -cuts(changed["right"]))
        with self.assertRaisesRegex(ValueError, "Invalid roof hip"):
            apply_changes(view, [edit | {"action": "remove"}])
        delta = [1, -2, 3]
        row = changed["right"]
        np.testing.assert_allclose(
            section(translated(row, delta)), section(row) + delta
        )
        self.assertEqual(blend([(2, 1, row), (1, 2, row[:9])]), row)

    def test_uncut_roof_crossings(self):
        for i, count in [
            (2, 1),
            (3, 1),
            # The common untrimmed office slab now spans both main slopes.
            # Both crossings must disappear when the hip is cut.
            (4, 2),
            (7, 2),
            (8, 2),
            (10, 5),
            (11, 1),
            (12, 2),
            (13, 2),
        ]:
            with self.subTest(photo=i):
                objects = activate(observations(i), {}, "shell")["objects"]
                before = {k: row[:9] for k, row in objects.items()}
                if i == 10:
                    before["p10.officeHip"] = [
                        "roof",
                        10.39,
                        3.5776946,
                        -0.41,
                        3.3930589,
                        0.1,
                        2.62,
                        -139.9113964,
                        60.3217789,
                    ]
                self.assertEqual(
                    sum(map(len, roof_crossings(before).values())), count * 2
                )
                self.assertFalse(roof_crossings(objects))

    def test_gable_across_a_hip_needs_both_slopes(self):
        for i in (2, 3, 12, 13):
            objects = activate(observations(i), {}, "shell")["objects"]
            if i < 4:
                gable = objects["suite.westGable"]
            else:
                # The current return ends before the seam. Its previous
                # position straddled both slopes of this same roof.
                self.assertEqual(
                    gable_roofs(objects["bedroom.returnCap"], objects),
                    ["bedroom.westRoof"],
                )
                gable = [
                    "gable",
                    6.51712688,
                    3.46,
                    -7.90155725,
                    0.78425375,
                    0.22,
                    0.08,
                    180,
                    0,
                ]
            roofs = gable_roofs(gable, objects)
            self.assertEqual(len(roofs), 2)
            for k in roofs:
                self.assertFalse(gable_roofs(gable, {k: objects[k]}))

    def test_entrance_rafters_end_at_the_diagonal(self):
        objects = activate(observations(7), {}, "shell")["objects"]
        for j in range(1, 7):
            for key, roof in [
                (f"p07.westrafter{j}", "main.roof1"),
                (f"p07.hiprafter{j + 1}", "p07.officehip"),
            ]:
                beam = objects[key]
                self.assertTrue(rafter_fits(beam, objects[roof]), key)
                self.assertTrue(
                    contact(tuple(beam), tuple(objects["p07.hipbeam"]))[0], key
                )

    def test_span_is_the_widest_continuous_chord_of_a_cut_slab(self):
        points = np.array([[0, 0, 0], [3, 0, 1], [4, 0, 3], [1, 0, 3]])
        a, b = widest_chord(points, points[:, 2], np.array([1, 0, 0]))
        np.testing.assert_allclose(a, [1, 0, 3])
        np.testing.assert_allclose(b, [4, 0, 3])

    def test_rafter_cannot_rest_on_discarded_part_of_slab(self):
        slab = ("roof", 0, 3, 0, 6, 0.1, 4, 0, 0)
        rafter = ("beam", 0, 2.9, 0, 5, 0.1, 0.1, 0, 0)
        self.assertTrue(rafter_fits(rafter, slab))
        self.assertFalse(rafter_fits(rafter, (*slab, 1, 0, 0, -2)))

    def test_dining_shoulder_reaches_the_roof_without_a_free_cap(self):
        view = activate(observations(4), {}, "shell")
        o = view["objects"]
        cap = o["p04.benchCap"]
        self.assertTrue(seated_face(cap, o["main.roof1"]))
        for key in ("office.rafter1", "p04.benchShoulder", "entry.tie"):
            self.assertTrue(contact(tuple(cap), tuple(o[key]))[0], key)
        self.assertTrue(
            contact(tuple(o["p04.valley1"]), tuple(o["shell.entryCorner"]))[0]
        )
        short = [*cap[:5], 0.13, *cap[6:9]]
        with self.assertRaisesRegex(ValueError, "Incomplete roof seat"):
            trim_roofs(
                o | {"p04.benchCap": short}, view["roof_hips"], seats=view["roof_seats"]
            )

    def test_office_ceiling_stops_at_both_walls(self):
        objects = activate(observations(10), {}, "shell")["objects"]
        row = tuple(objects["p10.officeHip"])
        self.assertEqual(len(cuts(row)), 2)
        for key in ("entry.upper", "p04.benchCap"):
            self.assertTrue(contact(row, tuple(objects[key]))[0])
        vertices = solid(row)[0]
        np.testing.assert_allclose(vertices[:, [0, 2]].max(0), [10.435, 0.193])

    def test_kitchen_roof_terminates_on_the_full_wall_footprint(self):
        for i, hip, east in (
            (8, "p08.hip", "kitchen.east"),
            (10, "p10.rearHip", "p10.kitchenHead"),
        ):
            with self.subTest(photo=i):
                v = activate(observations(i), {}, "shell")
                objects = v["objects"]
                self.assertTrue(all(p == 1 for p in floor_coverage(objects).values()))
                self.assertFalse(physical_errors(objects))
                self.assertFalse(wall_gaps(objects, v["wall_runs"]))
                for k in (hip, "main.roof1"):
                    vertices = solid(tuple(objects[k]))[0]
                    self.assertAlmostEqual(vertices[:, 2].max(), 8.14)
                self.assertAlmostEqual(solid(tuple(objects[hip]))[0][:, 0].max(), 13.05)
                for k in ("dining.gable", "kitchen.gable"):
                    self.assertTrue(gable_roofs(objects[k], objects))
                for member, roof in v["roof_seats"]:
                    row = tuple(objects[member])
                    self.assertTrue(seated_face(row, objects[roof]))
                    np.testing.assert_array_equal(
                        triangles(row), clipped_solid(row)[3].astype("f")
                    )
                    self.assertTrue(contact(row, tuple(objects[roof]))[0])
                # The old rectangular wall would have passed through the hip.
                row = tuple(objects[east])
                plane = underside_plane(objects[hip])

                def excess(g, plane=plane):
                    return (solid(g)[0] @ plane[:3] + plane[3]).max()

                self.assertGreater(excess(row[:9]), 0.04)
                self.assertAlmostEqual(excess(row), 0)
                self.assertTrue(wall_gaps(objects, [["x", 13, 8.08, 8.14, 0.11, 4.40]]))
                objects["main.floor"][4] -= 0.01
                self.assertIn("main.floor", physical_errors(objects))

    def test_cut_rafter_needs_both_finite_roof_faces(self):
        v = activate(observations(8), {}, "shell")
        o = v["objects"]
        beam = o["p08.hipRafter1"]
        for key in ("p08.hip", "main.roof2"):
            self.assertTrue(rafter_fits(beam, o[key]))
            partial = o.copy()
            del partial[key]
            self.assertIn("p08.hipRafter1", physical_errors(partial))
        # A slope touching only part of the rafter cannot carry this cut.
        self.assertFalse(rafter_fits(beam, [*o["p08.hip"], 0, 0, 1, -7.95]))
        with self.assertRaisesRegex(ValueError, "Incomplete roof seat"):
            trim_roofs(o, v["roof_hips"], v["roof_stops"], v["roof_seats"][:-1])

    def test_outer_wall_face_is_opposite_partition_stop(self):
        wall = ("panel", 13, 0, 5.15, 5.98, 4.31, 0.1, -90, 0)
        self.assertEqual(wall_plane(wall, "x", 1), [1, 0, 0, -12.95])
        self.assertEqual(wall_plane(wall, "x", 1, "outer"), [1, 0, 0, -13.05])
        self.assertEqual(wall_plane(wall, "z", -1, "outer"), [0, 0, -1, 2.16])
        with self.assertRaisesRegex(ValueError, "Invalid roof stop"):
            wall_plane(wall, "x", 1, "unknown")
