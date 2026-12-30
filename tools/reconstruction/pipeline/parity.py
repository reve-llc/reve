"""Check the published PNGs against a fresh frozen Three.js instance."""

import cv2
from capture import Browser
from geometry import OUT, read


def verify():
    poses = read(OUT / "poses.json")
    data = read(OUT / "survey.json")
    state = read(OUT / "state.json")
    with Browser() as browser:
        for i, pose in enumerate(poses, 1):
            image = cv2.imread(str(OUT / f"after/{i}.png"))
            h, w = image.shape[:2]
            live = browser.shot(state, pose, w, h)
            delta = cv2.absdiff(live, image).mean()
            print(i, round(delta, 3), "mean absolute RGB difference")
            assert delta < 2, f"Live view {i} differs"
            grid = data["after"][str(i)]["grid"]
            codes, _ = browser.pixels(*grid)
            saved = cv2.imread(str(OUT / f"after/{i}-ids.png"), -1)
            assert (codes == saved).mean() > 0.999, f"View {i} ID mismatch"


if __name__ == "__main__":
    verify()
