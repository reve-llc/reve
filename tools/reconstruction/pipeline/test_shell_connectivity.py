"""Stage 1 needs a continuous three-dimensional shell even outside the crop."""

import unittest

import numpy as np
from geometry_stages import assess
from object_agent import activate, observations
from shell_connectivity import (
    connections,
    contact,
    contact_flags,
    disconnected,
    floor_contacts,
    floor_coverage,
    lost_support,
    solid,
)
from shell_loop import check_coverage, coverage_faults
from shell_quality import (
    inspect_shell,
    render_shell,
    roof_crossings,
    shared_wall_conflicts,
)
from solid import triangles


class ShellConnectivity(unittest.TestCase):
    floor = ("box", 0, -0.1, 0, 4, 0.1, 4, 0, 0)

    def test_all_fitted_pieces_reach_one_ground_slab_per_view(self):
        for i in range(1, 15):
            with self.subTest(photo=i):
                objects = activate(observations(i), {}, "shell")["objects"]
                paths, detached = connections(objects)
                self.assertFalse(detached)
                self.assertEqual(paths.keys(), objects.keys())
                self.assertEqual(len({path[-1] for path in paths.values()}), 1)
                for key, path in paths.items():
                    self.assertEqual(key, path[0])
                    self.assertEqual(len(path), len(set(path)))

    def test_hidden_pier_removal_breaks_approval_with_identical_image(self):
        view = activate(observations(9), {}, "shell")
        objects = view["objects"]
        pier, eave = "porch.oppositePier", "porch.oppositeEave"
        self.assertEqual(connections(objects)[0][eave], [eave, pier, "porch.approach"])
        before = inspect_shell(view)
        original = render_shell(view)[1]
        number = list(objects).index(pier) + 1
        self.assertFalse((original == number).any())
        removed = objects.pop(pier)
        after = inspect_shell(view)
        np.testing.assert_array_equal(
            render_shell(view)[1], original - (original > number)
        )
        self.assertFalse(after["pixels"] or after["wallGaps"] or after["profileErrors"])
        (group,) = after["detached"]
        self.assertEqual(group["members"], [eave])
        self.assertAlmostEqual(group["gap"], 0.416)
        self.assertIn(eave, contact_flags(objects))
        with self.assertRaisesRegex(ValueError, "Disconnected"):
            check_coverage(view, before, view, after)

        # Even unanimous reviews cannot override a failed physical check.
        jobs = {"agent": {"flags": []}}
        passed = {"decision": "pass", "reviewer": "piece", "evidence": "fixture"}
        answers = {
            "token": "test",
            "jobs": {"agent": passed},
            "scene": dict(
                passed,
                reviewer="scene",
                missing="none",
                invented="none",
                relationships="ok",
            ),
        }
        objects[pier] = removed
        self.assertEqual(assess(view, jobs, "test", answers, before), 0)
        del objects[pier]
        self.assertEqual(assess(view, jobs, "test", answers, after), 1)
        self.assertNotIn("shell", view["accepted"])

    def test_disconnected_roof_assembly_cannot_support_itself(self):
        pieces = {
            "site": self.floor,
            "wall": ("panel", 0, 0, 0, 1, 2.999, 0.2, 35, 0),
            "tie": ("beam", 0, 3, 0, 2, 0.1, 0.1, 35, 0),
            "roof": ("roof", 0, 3.1, 0, 8, 0.1, 8, 35, 0),
            "ceiling": ("panel", 0, 3.2, 0, 8, 0.1, 8, 35, 0),
        }
        paths, groups = connections(pieces)
        self.assertEqual(paths["wall"], ["wall", "site"])
        self.assertEqual(groups[0]["members"], ["ceiling", "roof", "tie"])
        self.assertEqual(groups[0]["gap"], 0.001)
        faults = coverage_faults({"pixels": 5, "wallGaps": [], "detached": groups})
        self.assertIn("5 exposed pixels", faults)
        self.assertIn("ceiling", faults)
        pieces["wall"] = ("panel", 0, 0, 0, 1, 3, 0.2, 35, 0)
        self.assertFalse(disconnected(pieces))
        del pieces["site"]
        self.assertEqual(disconnected(pieces), set(pieces))

    def test_roof_crossing_blocks_even_though_the_solids_touch(self):
        level = ("roof", 0, 3, 0, 4, 0.1, 4, 0, 0)
        hip = ("roof", 0, 3, 0, 3, 0.1, 2, 35, 25)
        self.assertTrue(contact(level, hip)[0])
        objects = {"level": level, "hip": hip}
        self.assertEqual(roof_crossings(objects), {"level": ["hip"], "hip": ["level"]})
        # Each roof stops at the ridge. A short overlap within the thickness
        # of the two slabs also leaves their vertical order unchanged.
        for end in (2, 1.99, 4):
            other = ("roof", end, 3, 0, 4, 0.1, 4, 0, 25)
            left = ("roof", -end, 3, 0, 4, 0.1, 4, 0, -25)
            self.assertFalse(roof_crossings({"a": left, "b": other}))
        self.assertFalse(
            roof_crossings({"a": level, "b": ("roof", 0, 3.5, *level[3:])})
        )

        view = {"phase": "shell", "objects": objects}
        jobs = {key: {"owner": key, "flags": []} for key in objects}
        passed = {"decision": "pass", "reviewer": "piece", "evidence": "fixture"}
        answers = {
            "token": "test",
            "jobs": dict.fromkeys(jobs, passed),
            "scene": dict(
                passed,
                reviewer="scene",
                missing="none",
                invented="none",
                relationships="ok",
            ),
        }
        self.assertEqual(
            assess(view, jobs, "test", answers, {"pixels": 0, "wallGaps": []}), 2
        )
        self.assertIn("hip", jobs["level"]["surveyIssues"][0])
        self.assertNotIn("shell", view["accepted"])

    def test_floating_or_buried_slabs_cannot_be_the_ground(self):
        for y in (-0.201, 0.001):
            slab = ("panel", 0, y, 0, 20, 0.1, 20, 0, 0)
            self.assertIn("datum", contact_flags({"slab": slab})["slab"][0])
            self.assertEqual(disconnected({"site": self.floor, "slab": slab}), {"slab"})

    def test_line_and_corner_contact_provide_no_bearing_area(self):
        for z in (0, 2.5):
            wall = ("box", 2.5, 0, z, 1, 2, 1, 0, 0)
            self.assertEqual(contact(self.floor, wall), (False, 0.0))
        wall = ("box", 2.49, 0, 2.49, 1, 2, 1, 0, 0)
        self.assertTrue(contact(self.floor, wall)[0])

    def test_separating_axes_use_actual_rotated_and_triangular_faces(self):
        gable = ("gable", 0, 0, 0, 2, 2, 0.2, 0, 0)
        block = ("box", 0.8, 1.6, 0, 0.2, 0.2, 0.2, 0, 0)
        self.assertFalse(contact(gable, block)[0])
        self.assertTrue(contact(gable, ("box", -0.8, *block[2:]))[0])
        beam = ("beam", 0, 1, 0, 3, 0.1, 0.1, 37, 25)
        other = ("beam", 0, 1.2, *beam[3:])
        self.assertFalse(contact(beam, other)[0])
        for kind in ("gable", "beam", "panel", "box", "roof"):
            row = (kind, *beam[1:])
            vertices = solid(row)[0]
            rendered = np.unique(triangles(row).reshape(-1, 3), axis=0)
            self.assertEqual(len(vertices), len(rendered))
            for point in rendered:
                self.assertLess(np.linalg.norm(vertices - point, axis=1).min(), 1e-6)

    def test_laundry_post_is_present_even_though_the_walls_fill_the_image(self):
        view = activate(observations(5), {}, "shell")
        objects = view["objects"]
        post = "laundry.cornerpost"
        self.assertIn((post, "laundry.floor"), floor_contacts(objects))
        ids = render_shell(view)[1]
        self.assertEqual(ids[240, 350], list(objects).index(post) + 1)
        self.assertFalse(inspect_shell(view)["profileErrors"])
        del objects[post]
        coverage = inspect_shell(view)
        self.assertFalse(
            coverage.get("detached") or coverage["pixels"] or coverage["wallGaps"]
        )
        self.assertTrue(coverage["profileErrors"])

    def test_slab_bearings_even_when_the_wall_has_side_contacts(self):
        required = {
            5: {
                "laundry.floor": [
                    "laundry.leftwall",
                    "laundry.sinkwall",
                    "laundry.rearwall",
                ]
            },
            6: {
                "p06.showerFloor": ["p06.tiles", "p06.leftwall", "p06.woodRight"],
                "bathB.floor": ["p06.vanityWall", "p06.leftReturn"],
            },
            9: {
                "porch.ground": ["porch.sillwall", "porch.boundarywall"],
                "porch.gravel": ["porch.boundarywall"],
                "porch.floor": [
                    "porch.returnwall",
                    "porch.leftwall",
                    "porch.rightwall",
                    "shell.porchFront",
                ],
                "porch.approach": ["porch.oppositePier"],
            },
        }
        for photo, supports in required.items():
            objects = activate(observations(photo), {}, "shell")["objects"]
            contacts = floor_contacts(objects)
            for slab, walls in supports.items():
                for wall in walls:
                    self.assertIn((wall, slab), contacts)
        objects["porch.ground"][3] = -10.36
        objects["porch.ground"][6] = 3.12
        self.assertFalse(disconnected(objects))
        self.assertNotIn(("porch.sillwall", "porch.ground"), floor_contacts(objects))

    def test_base_across_two_slabs_needs_the_middle_as_well_as_the_ends(self):
        objects = {
            "wall": ["panel", 0, 0, 0, 0.12, 3, 3, 90, 0],
            "left": ["box", -1, -0.1, 0, 2, 0.1, 4, 0, 0],
            "right": ["box", 1, -0.1, 0, 2, 0.1, 4, 0, 0],
        }
        self.assertEqual(floor_coverage(objects), {"wall": 1})
        gap = objects | {"right": ["box", 1.3, -0.1, 0, 2, 0.1, 4, 0, 0]}
        self.assertEqual(floor_contacts(objects), floor_contacts(gap))
        self.assertAlmostEqual(floor_coverage(gap)["wall"], 0.9, places=5)
        self.assertEqual(lost_support(objects, gap), {"wall"})
        self.assertFalse(disconnected(gap))
        duplicate = gap | {"extra": objects["left"]}
        self.assertEqual(floor_coverage(duplicate), floor_coverage(gap))

    def test_bathroom_wall_bases_fit_even_past_the_crop(self):
        for i in (2, 3, 6, 11, 14):
            objects = activate(observations(i), {}, "shell")["objects"]
            self.assertEqual(set(floor_coverage(objects).values()), {1}, i)
        old = objects | {"bathC.floor": ["box", 49.3, -0.11, 0, 3.8, 0.11, 3.38, 0, 0]}
        self.assertEqual(lost_support(objects, old), {"bathC.eastWall"})

    def test_opposite_en_suite_views_include_both_end_walls(self):
        a, b = [activate(observations(i), {}, "shell") for i in (2, 3)]
        self.assertEqual(a["objects"], b["objects"])
        self.assertEqual(a["wall_runs"], b["wall_runs"])
        for view, key in ((a, "suite.farwall"), (b, "suite.backwall")):
            before = render_shell(view)[1]
            del view["objects"][key]
            np.testing.assert_array_equal(before, render_shell(view)[1])
            self.assertTrue(inspect_shell(view)["wallGaps"])

    def test_two_crops_of_same_slab_can_have_different_aspects(self):
        views = {i: activate(observations(i), {}, "shell") for i in (6, 11)}
        key = "bathB.floor"
        self.assertEqual(shared_wall_conflicts(views), {6: {}, 11: {}})
        slab = views[6]["objects"][key]
        slab[0] = "box"
        slab[2] += 0.002
        self.assertIn("y=", shared_wall_conflicts(views)[11][key][0])
        slab[2] -= 0.002
        for axis in (1, 2, 3):
            slab[axis] += 4
            self.assertIn(key, shared_wall_conflicts(views)[11])
            slab[axis] -= 4
