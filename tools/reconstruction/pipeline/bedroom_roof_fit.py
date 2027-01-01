"""Fit the exposed shingle deck to the bedroom's surveyed ceiling."""

import numpy as np
from roof_joints import eave_span, frame, full_depth_joint, topside_plane
from shell_connectivity import contact, trim_roofs


def bedroom_roof_fit(views, lock):
    """Keep all three surveyed undersides and the finished exterior plane."""
    objects = lock["objects"]
    west = "bedroom.westRoof"
    deck = "pool.bedroomDeck"
    eave = "pool.bedroomEave"
    middle = "pool.bedroomMiddle"
    upper = "pool.upperSlope"
    slope = "pool.bedroomSlope"
    # The 3.5-degree skew of the exterior deck consumes up to 42 mm of
    # the nominal 100 mm roof zone. The 40 mm lining thickness is inferred.
    layers = {}
    for name in (west, "bedroom.roof", "p13.nearroof"):
        row = objects[name][:9]
        normal = frame(row)[1][1]
        row[1:4] = (row[1:4] + (normal - [0, 1, 0]) * (0.04 - row[5]) / 2).tolist()
        row[5] = 0.04
        layers[name] = row
    objects.update(trim_roofs(layers, views[13]["roof_hips"]))

    # Keep the original overhang under the rake and along the fascia.
    # Use the exterior survey's local run so each seam stays plumb.
    stock = objects[deck]
    axis, ((rear, front),) = eave_span([stock])
    shoulder = -11.75

    def section(lo, hi):
        centre = frame(stock)[0]
        location = stock[1:4] + axis * ((lo + hi) / 2 - axis @ centre)
        return [stock[0], *location.tolist(), *stock[4:6], hi - lo, *stock[7:]]

    lining = objects[west]
    centre, axes = frame(lining)
    end = np.r_[axes[0], -axes[0] @ centre + lining[4] / 2]
    seat = topside_plane(lining).tolist()
    objects[deck] = section(rear, shoulder)
    objects[eave] = section(shoulder, front) + end.tolist()
    objects[middle] = section(shoulder, front) + (-end).tolist() + seat
    # Trim only the bedroom portion of the upper sheet. The other side
    # retains its full-depth valley with the main west slope.
    split = np.r_[axis, -front]
    objects[slope] = objects[upper] + split.tolist() + seat
    objects[upper] = objects[upper] + (-split).tolist()
    local = lock["bindings"]["1"]
    local[west] = [deck, eave, middle]
    local[upper] = [upper, slope]
    for left, right in [
        (deck, "pool.eave"),
        (eave, "pool.eave"),
        (deck, slope),
        (middle, slope),
        (upper, "pool.westDeck"),
    ]:
        if not full_depth_joint(objects[left], objects[right]):
            raise ValueError(f"Open bedroom roof joint at {left}/{right}")
    for left, right in [
        (middle, west),
        (middle, eave),
        (deck, eave),
        (deck, middle),
        (slope, upper),
    ]:
        if not contact(tuple(objects[left]), tuple(objects[right]))[0]:
            raise ValueError(f"Unseated bedroom roof at {left}/{right}")
