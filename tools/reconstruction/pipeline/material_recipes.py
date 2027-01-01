"""Local surface treatments for the existing Villa Jambo construction pieces."""

import cv2 as cv
import numpy as np

SIZE = 512


def grain():
    y, x = np.mgrid[:SIZE, :SIZE] / SIZE
    rng = np.random.default_rng(1018)
    return y, x, rng.normal(size=x.shape)


def woven(quilt=False):
    y, x, noise = grain()
    cloth = 228 + noise * 9 + 6 * np.sin(x * 445) * np.cos(y * 465)
    if quilt:
        # Repeated scalloped medallions on the folded cover.
        u, v = x * 8, y * 6
        dx = (u + np.floor(v) * 0.5) % 1 - 0.5
        radius = np.hypot(dx, v % 1 - 0.5)
        angle = np.arctan2(v % 1 - 0.5, dx)
        cloth -= 34 * (np.cos(radius * 65 + np.sin(12 * angle) * 1.6) > 0.3)
        cloth -= 13 * (np.sin(angle * 16) > 0)
    return np.stack((cloth, cloth, cloth * 0.99), axis=2)


def frame(art):
    line = max(2, SIZE // 40)
    image = cv.resize(art, (SIZE, SIZE))
    cv.rectangle(image, (0, 0), (SIZE - 1, SIZE - 1), (29, 28, 28), line * 2)
    return image


def print_texture(image, outline):
    # These four measured vertices describe only the printed sheet, ordered
    # TL, TR, BR, BL. Use it as a UV map on the existing frame in world space.
    src = np.array(outline, dtype="f").reshape(4, 2) * np.array(
        [image.shape[1] / 400, image.shape[0] / 300], dtype="f"
    )
    if not cv.isContourConvex(src) or cv.contourArea(src) < 250:
        raise ValueError("Unusable print corners")
    dst = np.array([[0, 0], [SIZE, 0], [SIZE, SIZE], [0, SIZE]], dtype="f")
    sheet = cv.warpPerspective(
        image, cv.getPerspectiveTransform(src, dst), (SIZE, SIZE)
    )
    # Remove the photographed frame before adding the thin physical border.
    sheet = sheet[18:-18, 35:-35]
    return frame(np.clip(sheet.astype(float) * 1.19, 0, 255))


def textures(view, image):
    y, x, noise = grain()
    steel = (
        202
        + 14 * np.cos((x - 0.14) * np.pi * 3.5)
        + 44 * np.exp(-(((x - 0.71) / 0.052) ** 2))
        + noise * 1.5
        + 2 * noise[:, 0:1]
    )
    steel = np.repeat(steel[:, :, None], 3, axis=2)
    upper = steel.copy()
    upper[y > 0.966] = 54
    upper[(y > 0.942) & (x > 0.08) & (x < 0.92)] = 24
    lower = steel.copy()
    lower[y < 0.008] = 80
    lower[(y < 0.01) & (x > 0.08) & (x < 0.92)] = 18
    enamel = 235 + noise * 1.6
    # Pressed side panels with a folded lip below the lid.
    enamel -= np.where((y > 0.032) & (y < 0.041), 48, 0)
    border = np.maximum(np.abs(x - 0.5), np.abs(y - 0.5))
    panel = np.where(border > 0.46, 118, np.where(border > 0.445, 255, 232))
    panel = np.where(border > 0.48, 32, panel)
    # Subtle longitudinal grain in the island end panels and worktop.
    phase = x * 94 + 1.05 * np.sin(y * 6.3 + 4 * x) + 0.6 * np.cos(y * 11 - x)
    timber = (
        226
        + 5 * np.sin(phase)
        + 3 * np.sin(phase * 3.3)
        + 2 * np.cos(phase * 6.2)
        + noise * 2
    )
    data = {
        "ash": np.stack((timber * 0.87, timber * 0.945, timber * 1.06), axis=2),
        "linen": woven(),
        "quilt": woven(True),
        "freezer": upper,
        "steel": lower,
        "enamel": enamel,
        # Broad dark reflection and a narrow vertical glint on cylindrical trim.
        "chrome": 52
        + 158 * np.exp(-(((x - 0.283) / 0.047) ** 2))
        + 76 * np.exp(-(((x - 0.25) / 0.012) ** 2)),
        "panel": panel,
        "mirror": np.where(border > 0.466, 138, np.where(border > 0.44, 205, 239)),
        "weave": 185 + noise * 7 + 30 * np.sin(x * 350) * np.cos(y * 370),
        "leaf": np.where(
            (np.abs(x - 0.5) < 0.009)
            | (
                (np.abs(x - 0.5) < 0.22)
                & (np.abs((y * 9 - 5 * np.abs(x - 0.5)) % 1 - 0.5) < 0.032)
            ),
            245,
            142 + 55 * np.sin(y * 3.14) + noise * 5,
        ),
    }
    faces = np.stack((212 + noise * 1.5, 212 + noise * 1.5, 210 + noise * 1.5), axis=2)
    data["island"] = np.concatenate((data["ash"] * 1.1, faces), axis=1)
    for m in view["marks"]:
        key = m.get("id", "")
        if key.startswith("dining.print") and len(m["outline"]) == 8:
            data[key] = print_texture(image, m["outline"])
    return data


def recipe(key, kind, available, *, outside=False):
    """Select by physical role first. A cabinet and a fridge may both be boxes."""

    def layer(name=None, tone=1, **params):
        return {"tone": tone, **({"map": "object-" + name} if name else {}), **params}

    def surface(label, base, parts=None):
        return {"label": label, "base": base, "parts": parts or {}}

    if key == "entry.pull" and kind == "cylinder":
        return surface(
            "Polished pull",
            layer("chrome", 1.32, color=0xEEE8DF, roughness=0.2, metalness=0.15),
        )
    if key == "entry.door":
        # The exterior is dark, the interior is painted white. Keep the
        # existing slab, recessed panels and separate handle geometry.
        return surface(
            "Painted door and recessed panels",
            layer(tone=0.9, roughness=0.46),
            {
                i: layer(
                    "panel",
                    0.46 if outside and i in (2, 6, 10) else 1.49,
                    roughness=0.4,
                    relief=0.012,
                )
                for i in range(1, 11)
            },
        )
    if key.startswith("dining.print") and key in available:
        return surface(
            "Framed print from the original sheet",
            layer(key, 1.13, roughness=0.7, frontOnly=True),
        )
    if key == "kitchen.fridge.upper":
        return surface(
            "Brushed freezer door and recessed pull",
            layer("freezer", 1.52, metalness=0.08, roughness=0.34),
        )
    if key == "kitchen.fridge.lower":
        return surface(
            "Brushed refrigerator door and recessed pull",
            layer("steel", 1.52, metalness=0.08, roughness=0.34),
        )
    if key in (
        "kitchen.top",
        "kitchen.island.end",
        "kitchen.island.left",
    ):
        return surface(
            "Pale wood and vertical grain",
            layer("ash", 1.53, roughness=0.58, relief=0.0005),
        )
    if key == "kitchen.island":
        return surface(
            "Pale wood end panels and satin cabinetry",
            layer("island", 1.53, cabinet=True, roughness=0.56, relief=0.00045),
        )
    if key == "laundry.washer":
        return surface(
            "Enamel and lid seam", layer("enamel", 1.13, roughness=0.32, relief=0.008)
        )
    if kind == "blind":
        return surface(
            "Layered shade fabric",
            layer("linen", 1.35),
            {i: layer("linen", 3.1) for i in range(1, 9)},
        )
    if kind == "mirror" and key != "entry.mirror":
        return surface(
            "Mirror with inset trim",
            layer("mirror", 1.04, roughness=0.24, metalness=0.48, relief=0.005),
        )
    if key == "bedroom.coverlet":
        return surface("Patterned bedspread", layer("quilt", 1.12, relief=0.0006))
    if kind == "bed":
        return surface(
            "Headboard and quilt", None, {7: layer("quilt", 1.2, relief=0.0006)}
        )
    if kind in ("pillow", "sofa", "rug", "curtain"):
        return surface(
            "Woven upholstery" if kind in ("sofa", "pillow") else "Fabric weave",
            layer("weave", 1.7, relief=0.0005, roughness=0.96),
        )
    if kind == "plant":
        return surface(
            "Ceramic planter and veined leaves",
            layer("leaf", 1.3, roughness=0.63),
            {
                0: layer(color=0xB9A389),
                1: layer(color=0xC8B79C),
                2: layer(color=0x4A3C31),
                3: layer(color=0x385937),
            },
        )
    if kind in ("meshchair", "meshstool"):
        return surface(
            "Dark tubular frame and woven sling",
            None,
            {
                i: layer("weave", 2.0, roughness=0.9)
                for i in range(
                    17 if kind == "meshstool" else 13, 77 if kind == "meshstool" else 73
                )
            },
        )
    if kind == "basin":
        return surface(
            "Glazed ceramic and drain",
            layer(roughness=0.18),
            {1: layer(color=0x666263, metalness=0.22)},
        )
    if kind == "lamp":
        return surface(
            "Ribbed shade and metal stand",
            layer("linen", 1.74),
            {i: layer(color=0x756B60, metalness=0.3) for i in (0, 1)},
        )
