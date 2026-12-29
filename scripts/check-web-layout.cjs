// Run against a built Vite preview with Chrome and playwright-core on NODE_PATH.
// NODE_PATH=scripts/owner-browser/node_modules node scripts/check-web-layout.cjs
const { chromium } = require("playwright-core");
const assert = require("node:assert/strict");

const baseURL = process.env.SITE || "http://127.0.0.1:4173";
const user = { id: "test", role: "manager", name: "Test", properties: ["villa"], jobs: [] };

// Hold the response until the browser has painted the initial state.
async function check(browser, width, path, delayed, before, after, response) {
  const page = await browser.newPage({ baseURL, viewport: { width, height: 920 }, isMobile: width < 600 });
  page.setDefaultTimeout(8000);
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  const gate = Promise.withResolvers();
  const replies = {
    session: path === "/sign-in" ? { status: 401, json: {} } : { json: { user } },
    workspace: { json: { profiles: [user], sections: ["jobs"], favorites: ["jobs"] } },
    "workspace/jobs": { json: [] },
    "booking/alerts": { json: [] },
    "direct/listings": { json: {} },
  };
  await page.route("**/api/v1/**", async route => {
    const key = new URL(route.request().url()).pathname.slice("/api/v1/".length);
    if (key === delayed) {
      await gate.promise;
      return route.fulfill({ json: response });
    }
    return route.fulfill(replies[key] ?? { status: 404 });
  });
  await page.route("**/*.woff2", async route => { await gate.promise; await route.continue(); });
  if (delayed === "sales") {
    await page.route("**/assets/sales-*.js", async route => { await gate.promise; await route.continue(); });
  }
  await page.addInitScript(() => {
    window.shifts = [];
    new PerformanceObserver(list => {
      for (const shift of list.getEntries()) {
        if (!shift.hadRecentInput) window.shifts.push(shift.sources.map(s => s.node?.nodeName));
      }
    }).observe({ type: "layout-shift", buffered: true });
  });
  try {
    await page.goto(path, { waitUntil: "domcontentloaded" });
    await page.locator(before).first().waitFor();
    await page.waitForTimeout(250);
    if (delayed === "sales") assert.equal(await page.locator("footer").count(), 0);
    const boxes = () => page.locator(".inquiry input, .inquiry textarea, .inquiry button").evaluateAll(
      elements => elements.map(el => el.getBoundingClientRect().toJSON()));
    const initial = await boxes();
    gate.resolve();
    await page.locator(after).first().waitFor();
    await page.waitForLoadState("networkidle");
    assert.deepEqual(await boxes(), initial, "Contact form moved");
    if (delayed === "contact") {
      const name = response.enabled ? "Send message" : "Continue in email";
      assert.ok(await page.getByRole("button", { name, exact: true }).isEnabled());
    }
    assert.deepEqual(errors, []);
    assert.deepEqual(await page.evaluate(() => window.shifts), [], path + " shifted at " + width);
    console.log("Stable", width, path, delayed);
  } finally {
    gate.resolve();
    await page.close();
  }
}

(async () => {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    for (const width of [390, 1440]) {
      for (const enabled of [true, false]) {
        await check(browser, width, "/contacto", "contact", ".inquiry button:disabled", ".inquiry button:enabled", { enabled });
      }
      await check(browser, width, "/properties", "sales", "[role=status]", ".scene");
      await check(browser, width, "/stays", "session", ".rentals-grid", ".rentals-sign-in", { user });
      await check(browser, width, "/sign-in", "session/google", ".auth-link", ".google-sign-in", { enabled: true });
      await check(browser, width, "/workspace/jobs", "schedule-notifications", ".workspace-nav", ".workspace-content h1", []);
    }
  } finally {
    await browser.close();
  }
})();
