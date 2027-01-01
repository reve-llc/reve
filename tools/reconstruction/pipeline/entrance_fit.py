"""Fit the entrance roof to the bench shoulder, grille and both sets of seats."""

from math import atan, ceil, degrees, hypot

import numpy as np
from hip_fit import timber
from metrics import photo
from perspective import project
from roof_joints import beam_end
from scipy.optimize import least_squares
from shell_loop import apply_changes
from shell_quality import roof_disagreements


def gaps(views):
    return {
        f"{i}-{j}": float(abs(y - other))
        for name, i, j, _, y, other, *_ in roof_disagreements(views)
        if name == "entry.pitch"
    }


class Entrance:
    """One slope drives both roof cuts and all five dependent timbers."""

    def __init__(self, views, profile):
        self.profile = profile
        self.shape = photo(4).shape
        self.left, self.right = profile["extent_x"]
        self.near, self.far = profile["extent_z"]
        self.tie = profile["tie"]
        self.bearing = profile["bearing"]
        self.marks = np.array(profile["edge"])
        shoulder = views[4]["objects"]["p04.benchShoulder"]
        self.x = shoulder[1] + shoulder[4] / 2
        self.y = shoulder[2] + shoulder[5] - self.bearing
        self.gable = views[7]["objects"]["entry.gable"]
        # The measured foot stays on the Hall beam. Its high end must
        # reach the underside of the tie. A steeper pitch reduces depth.
        seat = views[7]["objects"]["entry.rafter"]
        self.foot, self.level, _ = beam_end(seat, 1, underside=True)
        high = beam_end(seat, -1, underside=True)[0]
        lower = (self.tie[2] + self.bearing - self.level) / (self.foot - high)
        upper = (self.y - self.level) / (self.foot - self.x)
        if not 0 < lower < upper:
            raise ValueError("No common pitch between tie and entrance beam")
        self.bounds = [(lower, upper)]

    def residual(self, poses, params):
        (slope,) = params
        edge = [
            [x, self.y + (self.x - x) * slope, self.near]
            for x in (self.left, self.right)
        ]
        return self.offsets(poses[4], edge)

    def errors(self, views):
        roof = views[4]["objects"]["entry.pitch"]
        edge = [beam_end(roof, sign, underside=True) for sign in (-1, 1)]
        for end in edge:
            end[2] -= roof[6] / 2
        return self.offsets(views[4]["pose"], edge)

    def offsets(self, pose, edge):
        (a, b), (c, d) = project(pose, self.shape, edge)
        if abs(c - a) < 1e-8:
            raise ValueError("Vertical projected entrance pitch")
        x, y, tolerance = self.marks.T
        return (b + (x - a) * (d - b) / (c - a) - y) / tolerance

    def fixed(self, views):
        poses = {i: v["pose"] for i, v in views.items()}
        result = least_squares(
            lambda x: self.residual(poses, x),
            np.mean(self.bounds, axis=1),
            bounds=np.asarray(self.bounds).T,
        )
        if not result.success:
            raise ValueError("No fixed-camera entrance fit")
        # A steeper pitch can buy a fraction of a pixel in Dining while
        # increasing an existing separation in Living. Try the bearing
        # limit as well and retain it only within the measured bands.
        best = self.rebuild(views, result.x)
        limit = self.rebuild(views, [self.bounds[0][0]])
        if max(abs(self.errors(limit))) <= 1 and (
            max(gaps(limit).values(), default=0) < max(gaps(best).values(), default=0)
        ):
            return limit
        return best

    def rebuild(self, views, params):
        # Round up the fall to keep the hidden tip inside the tie at the
        # lower limit. Quantize the slab depth to millimetres.
        slope = ceil(params[0] * 1000) / 1000
        h = round(self.y + (self.x - self.left) * slope, 3)
        scale = hypot(1, slope)

        def height(x):
            return h - slope * (x - self.left)

        def member(a, b, z, width, depth, roof=False):
            offset = 0 if roof else depth * scale
            low = [b, height(b) - offset, z]
            high = [a, height(a) - offset, z]
            row = timber(low, high, depth, width)
            # Align local +X downhill, preserving the underside endpoints.
            row[7:] = [0, -degrees(atan(slope))]
            if roof:
                row[0] = "roof"
            return [row[0], *(round(float(v), 12) for v in row[1:])]

        corner = self.gable[1] - self.gable[4] / 2
        thickness = self.gable[2] + self.profile["gable_overlap"] - height(corner)
        roof = member(
            self.left,
            self.right,
            (self.near + self.far) / 2,
            self.far - self.near,
            ceil(thickness * 1000 / scale) / 1000,
            True,
        )
        result = views.copy()
        for i, keys in self.profile["braces"].items():
            view = views[i]
            objects = view["objects"] | {"entry.pitch": roof, "entry.tie": self.tie}
            bearings = {row[0]: row for row in view["rafter_bearings"]}
            for key in keys:
                beam = objects[key]
                start = beam_end(beam, -1, underside=True)[0]
                end, depth = self.right, beam[5]
                if i == 7:
                    end = self.foot
                    # Use the actual toe, even when the brace depth changes.
                    depth = (height(end) - self.level) / scale
                objects[key] = member(start, end, beam[3], beam[6], depth)
                bearings[key] = [key, "entry.tie", "entry.beam"]
            result[i] = apply_changes(
                view | {"objects": objects, "rafter_bearings": list(bearings.values())},
                [],
            )
        return result
