"""Resolve photo survey descriptions against the separate parts of each object."""

import re
from collections import defaultdict

# Base shader, roughness, metallic fraction, procedural pattern scale in metres.
# Values describe plausible appearances, not measured optical constants.
PROFILES = {
    "Open weave sling": ("linen", 0.72, 0, 0.0048),
    "Coated tubular metal": ("metal", 0.395, 0.46, 0),
    "Woven upholstery": ("linen", 0.92, 0, 0.0032),
    "Looped towelling": ("linen", 0.96, 0, 0.004),
    "Short pile textile": ("linen", 0.96, 0, 0.005),
    "Basket weave": ("cane", 0.87, 0, 0.009),
    "Woven linen": ("linen", 0.86, 0, 0.0025),
    "Brushed steel": ("steel", 0.33, 0.84, 0.0012),
    "Polished metal": ("steel", 0.14, 0.9, 0),
    "Glazed ceramic": ("ceramic", 0.18, 0, 0),
    "Satin paint": ("paint", 0.43, 0, 0),
    "Gloss enamel": ("paint", 0.22, 0.03, 0),
    "Grained wood": ("timber", 0.45, 0, 0.014),
    "Wood plank flooring": ("floor", 0.36, 0, 0.15),
    "Honed stone": ("stone", 0.54, 0, 0.17),
    "Pool mosaic": ("tile", 0.22, 0, 0.046),
    "Fine plaster": ("plaster", 0.85, 0, 0),
    "Waxed foliage": ("leaf", 0.42, 0, 0),
}
# Connected shell names sometimes replace the individual survey keys.
ALIASES = {"entry.door": "entrance", "entry.pull": "pull", "main.floor": "house"}


def observations(study, plan, objects):
    aliases = {**plan["aliases"], **ALIASES}
    by_key = defaultdict(list)
    for view, v in study["views"].items():
        for mark in v["marks"]:
            keys = list(dict.fromkeys(aliases.get(k, k) for k in mark["keys"]))
            for key in keys:
                if key in objects:
                    by_key[key].append((int(view), keys, mark))
    return by_key


def identify(key, finish, hints):
    """Prefer the evidence specific to this component, preserving unrelated parts."""
    text = " ".join(hints).lower()
    if (
        not text
        or finish in {"glass", "sheer", "frost", "water", "screen", "paisley"}
        or finish.startswith("art")
    ):
        return None

    def has(pattern):
        return re.search(pattern, text) is not None

    seating = has(
        r"mesh|open weave|stretched.*fabric|fine weave|sunlit fabric back"
    ) and key.startswith(("kitchen.stool", "living.chair", "dining.", "terrace."))
    if finish == "linen" and seating:
        return "Open weave sling"
    if finish == "metal" and seating:
        return "Coated tubular metal"
    if finish == "leaf" and has("plant|leaves|foliage|leaf"):
        return "Waxed foliage"
    if finish == "cane" and has("basket|woven|fibre|weave"):
        return "Basket weave"
    if finish in ("linen", "matte"):
        if has("terry|towel|looped|folded cloth") and (
            "towel" in key.lower() or ".fold" in key
        ):
            return "Looped towelling"
        if finish == "linen" and has("upholster"):
            return "Woven upholstery"
        if finish == "linen" and has("pile|short neutral textile"):
            return "Short pile textile"
        if finish == "linen" and has("cloth|fabric|linen|textile|woven"):
            return "Woven linen"
        if finish == "matte" and has("straw|braided"):
            return "Basket weave"
    if finish in ("metal", "steel", "paint", "matte"):
        if finish in ("metal", "steel") and has("brushed|satin metal"):
            return "Brushed steel"
        if has(
            "polished metal|mirror finish metal|reflective metal|flexible metal|perforated metal"
        ) and (finish in ("metal", "steel") or key in ("p06.arm", "bathC.showerHead")):
            return "Polished metal"
    if finish == "ceramic" and has("glazed|ceramic|porcelain"):
        return "Glazed ceramic"
    if finish == "ceramic" and has("coated metal"):
        return "Gloss enamel"
    if finish == "tile":
        if has("mosaic"):
            return "Pool mosaic"
        if has("stone"):
            return "Honed stone"
        if has("rendered wall"):
            return "Fine plaster"
    if finish == "floor" and has("plank|wood|floorboard"):
        return "Wood plank flooring"
    if finish in ("matte", "timber", "paint", "marble"):
        if has("lacquer|enamel"):
            return "Gloss enamel"
        if has("painted|satin panel") and (
            finish != "timber" or "shelf boards" in text
        ):
            return "Satin paint"
        if has(r"wood|timber|grained") and (
            finish == "timber"
            or key.startswith(
                (
                    "entry.leg",
                    "entry.bench",
                    "suite.ladder",
                    "p13.cabinet",
                    "office.guitar",
                    "kitchen.island",
                )
            )
        ):
            return "Grained wood"
    return None


def infer(key, finish, marks):
    evidence = [
        (i, keys, m)
        for i, keys, m in marks
        if m["material"] and m["material"].lower() != "unconfirmed"
    ]
    direct = [m["material"] for i, keys, m in evidence if len(keys) == 1]
    hints = direct or [m["material"] for _, _, m in evidence]
    family = identify(key, finish, hints)
    if not family:
        return None
    base, roughness, metalness, pitch = PROFILES[family]
    return {
        "material": family,
        "base": base,
        "roughness": roughness,
        "metalness": metalness,
        "pitch": pitch,
        "vertical": "vertical grain" in " ".join(hints).lower()
        or key.startswith("entry.leg"),
        "evidence": "individual" if direct else "group",
    }


def fitted(profile, texture, highlights):
    """Bound changes within the visually identified family.

    The two residuals compare source and rendered texture and highlight
    contrast on the training tiles. This is a hypothesis for an actual render.
    """
    step = -0.105 if highlights > 0 else 0.105
    pitch = 1.32 if texture > 0 else 0.73
    return {
        **profile,
        "pitch": round(profile["pitch"] * pitch, 6),
        "roughness": round(max(0.08, min(0.98, profile["roughness"] + step)), 3),
    }
