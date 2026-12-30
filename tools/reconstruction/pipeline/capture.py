import os
import shutil
from base64 import b64decode
from urllib.parse import urlparse

import cv2
import numpy as np
from geometry import OUT
from playwright.sync_api import sync_playwright


class Browser:
    def __enter__(self):
        self.play = sync_playwright().start()
        flags = ["--disable-dev-shm-usage", "--ignore-gpu-blocklist"]
        if os.getenv("SOFTWARE"):
            flags += ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"]
        else:
            flags += [
                "--use-angle=vulkan",
                "--enable-features=Vulkan",
                "--disable-vulkan-surface",
            ]
        self.browser = self.play.chromium.launch(
            executable_path=shutil.which("google-chrome") or shutil.which("chromium"),
            args=flags,
        )
        self.page = self.browser.new_page(viewport={"width": 1280, "height": 853})
        p = self.page
        p.on("pageerror", lambda e: print("Browser:", e))
        p.on("console", lambda m: print(m.text[:400]) if m.type == "error" else None)
        p.route(
            "http://localhost/**",
            lambda route: route.fulfill(
                path=OUT / urlparse(route.request.url).path.lstrip("/")
            ),
        )
        p.goto("http://localhost/walk.html?capture")
        p.wait_for_function("window.engine || window.failure", timeout=90000)
        if p.evaluate("window.failure"):
            raise RuntimeError(p.evaluate("window.failure"))
        self.last = None
        return self

    def __exit__(self, *args):
        self.browser.close()
        self.play.stop()

    def shot(self, state, pose, w, h):
        change = self.last != state
        image = self.page.evaluate(
            """([state,pose,w,h])=>{
      if(state)engine.update(state)
      engine.size(w,h)
      engine.draw(...pose.slice(0,6),0,pose[6])
      return document.querySelector('canvas').toDataURL().split(',')[1]
    }""",
            [state if change else None, pose, w, h],
        )
        self.last = state
        return cv2.imdecode(np.frombuffer(b64decode(image), "u1"), 1)

    def pixels(self, w, h, id=0):
        b = self.page.evaluate("args=>engine.pixels(...args)", [w, h, id])
        a = np.frombuffer(b64decode(b), "<u2").reshape(h, w, 2)[::-1].copy()
        return a[:, :, 0], a[:, :, 1]
