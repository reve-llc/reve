"""Measurement uncertainty for Stage 1. Physical contacts are checked separately."""

import numpy as np

RELATIVE_ERROR = 0.01
PIXEL_ERROR = 1


def allowance(*lengths):
    """Use the shorter measured extent, never the size of the entire scene."""
    if not lengths or any(not np.isfinite(x) or x <= 0 for x in lengths):
        return 0.0
    return RELATIVE_ERROR * min(lengths)


def same_member(a, b):
    """Compare parallel stock along its own axes. Check the actual cuts elsewhere."""
    if a[0] != b[0] or a[7:9] != b[7:9]:
        return False
    if a[:9] == b[:9]:
        return True
    from roof_joints import frame

    centre, axes = frame(a)
    other, _ = frame(b)
    shift = np.abs(axes @ (centre - other))
    for delta, first, second in zip(shift, a[4:7], b[4:7], strict=True):
        # A change of length and a translation can move the same end.
        limit = allowance(max(first, second)) + 1e-9
        if max(abs(first - second), delta + abs(first - second) / 2) > limit:
            return False
    return True


def compare_intervals(ranges, ends, spans):
    """Compare the measured bands and each actual end in one coordinate."""
    if any(lo > hi + 1e-7 for lo, hi in ranges.values()) or any(
        e["missing"] or e.get("offColumn") or e.get("occluded") for e in ends.values()
    ):
        return True, None
    lower = max(lo for lo, _ in ranges.values())
    upper = min(hi for _, hi in ranges.values())
    values = [e["value"] for e in ends.values()]
    spread = max([lower, *values]) - min([upper, *values])
    if spread <= 1e-7:
        return False, None
    limit = allowance(*spans) if len(spans) == len(ranges) else 0
    if not limit:
        return True, None
    return bool(spread > limit + 1e-7), {
        "spread": float(spread),
        "allowance": float(limit),
        "fraction": float(spread / min(spans)),
    }
