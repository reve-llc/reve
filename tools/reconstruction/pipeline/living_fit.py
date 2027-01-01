def fit_round(objects):
    """Refine shared furnishings after adopting the measured Living camera."""
    from cycles_living import fit_living

    fit_living(objects)
    # Extend the visible fascia down from the fixed 1.865 m shelf top.
    objects["kitchen.shelf"][2] = 1.78
    objects["kitchen.shelf"][5] = 0.085
    # The solid cabinet face and microwave are visible in both rear views.
    objects["dining.hutch"] = ["drawers", 6.89, 0.11, 7.7, 0.94, 1.04, 0.5, 180, 0]
    objects["dining.microwave"][1:4] = [6.89, 1.15, 7.7]
    objects["dining.basket"][1:4] = [6.89, 1.47, 7.7]

    # Both arm ends, the return and the two near cushions are visible in Hall.
    objects["living.sofa"][1:7] = [8.795, 0.11, 0.005, 2.69, 0.755, 0.83]
    objects["living.southarm"][1:7] = [8.875, 0.442, 1.287, 0.67, 0.256, 0.256]
    objects["living.northprint"][1:4] = [8.75, 0.465, -0.626]
    objects["living.northcream"][1:4] = [8.604, 0.465, -0.762]
    objects["living.chaise"][1:7] = [7.77, 0.11, -0.7825, 0.695, 0.35, 1.22]
    objects["living.arm"][1:7] = [8.495, 0.11, -1.235, 0.21, 0.62, 1.43]
    objects["living.coffee"][1:7] = [7.619, 0.126, 0.423, 1.214, 0.3125, 0.75]
    objects["living.tableplant"][2] = 0.4385
    # Leave a gap at the coffee table and clear the kitchen sight line.
    objects["living.chair"][3] = 1.2
    # Fan canopy meets the underside of the sloped main roof at Y=3.6671.
    objects["living.fan"][1:7] = [8.1463, 2.4234, 0.4, 1.614, 1.2437, 1.614]
    return objects
