"""Seat a full-height frame in its archived Stage 1 opening."""

import yaml
from geometry import PROP


def fit_openings(view):
    slots = yaml.safe_load((PROP / "architecture/opening-seats.yaml").read_text())
    objects = view["objects"].copy()
    for key, owner in slots.get(view["photo"], {}).items():
        if key not in objects and owner not in view["wall_sections"]:
            continue
        frame = objects[key]
        panel = view["wall_sections"][owner]
        if (
            frame[0] not in ("window", "frame")
            or panel[0] != "panel"
            or (frame[7] - panel[7]) % 90
            or frame[8]
            or panel[8]
        ):
            raise ValueError(f"Invalid opening seat for {key}")
        width = panel[4] if (frame[7] - panel[7]) % 180 == 0 else panel[6]
        objects[key] = [frame[0], *panel[1:4], width, panel[5], *frame[6:]]
    # The jamb and sill share the frame datum. The pane must stay between
    # both uprights, even when the shell moves the reveal.
    if "bedroom.window" in objects:
        _, x, y, z, w, h, d, *_ = objects["bedroom.window"]
        jamb, sill = objects["p13.jamb"], objects["p13.sill"]
        objects["p13.jamb"] = [jamb[0], x + d / 2, y, z - w / 2, jamb[4], h, *jamb[6:]]
        objects["p13.sill"] = [
            sill[0],
            x + d / 2,
            y - sill[5],
            z,
            w + 2 * jamb[4],
            *sill[5:],
        ]
    if "bathC.window" in objects:
        _, x, y, z, w, h, d, *_ = objects["bathC.window"]
        pane, sill = objects["bathC.pane"], objects["bathC.sill"]
        objects["bathC.pane"] = [pane[0], x, y + (h - pane[5]) / 2, z, *pane[4:]]
        objects["bathC.sill"] = [sill[0], x, y, z - d / 2, w, *sill[5:]]
    return view | {"objects": objects}
