// Run against a built Vite preview with Chrome.
// NODE_PATH=scripts/owner-browser/node_modules node scripts/check-photo-zoom.cjs
const { chromium } = require("playwright-core");
const assert = require("node:assert/strict");
const baseURL = process.env.SITE || "http://127.0.0.1:4173";

async function check(browser, code, fullScreen = false) {
  const page = await browser.newPage({
    baseURL,
    viewport: { width: 1440, height: 920 },
  });
  page.setDefaultTimeout(5000);
  await page.goto(code ? "/properties/property/" + code : "/contacto");
  if (fullScreen) await page.locator(".main-photo").click();
  const selector = fullScreen ? ".photo-viewer img" : code ? ".main-photo img" : ".office-map img";
  const image = page.locator(selector);
  await image.evaluate(async img => {
    await img.decode();
    img.scrollIntoView({ block: "center" });
  });
  const fit = await image.boundingBox();
  const controls = page.locator(fullScreen ? ".photo-viewer .row" : code ? ".gallery > .row" : ".office-map button");
  const initialControls = await controls.boundingBox();
  const marker = page.locator(".office-map span");
  const initialMarker = code ? null : await marker.boundingBox();

  // The same point should stay under the pointer, even when it moves between steps.
  async function wheel(fx, fy, delta) {
    const x = Math.round(fit.x + fit.width * fx);
    const y = Math.round(fit.y + fit.height * fy);
    const before = await image.boundingBox();
    await page.mouse.move(x, y);
    await page.mouse.wheel(0, delta);
    await page.waitForFunction(({ selector, width }) =>
      document.querySelector(selector).getBoundingClientRect().width !== width, { selector, width: before.width });
    const after = await image.boundingBox();
    const ratio = after.width / before.width;
    assert.ok(delta < 0 ? ratio > 1 : ratio < 1);
    assert.ok(Math.abs(after.x + (x - before.x) * ratio - x) < 0.1);
    assert.ok(Math.abs(after.y + (y - before.y) * ratio - y) < 0.1);
    if (initialMarker) {
      const label = await marker.boundingBox();
      assert.ok(Math.abs(label.width - initialMarker.width) < 0.1);
      assert.ok(Math.abs(label.x + label.width / 2 - after.x - after.width / 2) < 0.1);
      assert.ok(Math.abs(label.y + label.height + 18 - after.y - after.height / 2) < 0.1);
    }
  }

  await wheel(.35, .32, -120);
  await wheel(.6, .59, -120);
  await wheel(.6, .59, 120);
  await wheel(.35, .32, 120);
  assert.deepEqual(await image.boundingBox(), fit);
  await wheel(.35, .32, -3000);
  assert.equal((await image.boundingBox()).width, fit.width * 5);
  assert.deepEqual(await controls.boundingBox(), initialControls);
  if (code) {
    const src = await image.getAttribute("src");
    await controls.getByRole("button", { name: "Next photo" }).click();
    assert.notEqual(await image.getAttribute("src"), src);
  } else {
    await page.getByRole("button", { name: "Zoom out" }).click();
  }
  assert.deepEqual(await image.boundingBox(), fit);
  await image.evaluate(img => img.decode());
  await wheel(.45, .48, -120);
  if (code && !fullScreen) {
    // A zoomed listing photo must still open the viewer with one click.
    assert.equal(await page.locator(".main-photo svg").count(), 0);
    await page.locator(".main-photo").click();
    const viewer = page.getByRole("dialog");
    await viewer.waitFor();
    assert.equal(await viewer.locator("img").getAttribute("src"), await image.getAttribute("src"));
    await viewer.getByRole("button", { name: "Close photo viewer" }).click();
    await viewer.waitFor({ state: "hidden" });
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.waitForFunction(selector => getComputedStyle(document.querySelector(selector)).scale === "none", selector);
  await page.close();
  console.log("Wheel zoom passed", code ?? "office map", fullScreen ? "full screen" : "in place");
}

async function checkCollection(browser) {
  const page = await browser.newPage({ baseURL });
  page.setDefaultTimeout(5000);
  await page.goto("/properties");
  const viewer = page.locator(".photo-viewer");
  const featured = page.locator(".panorama");
  const original = await featured.getAttribute("src");
  await page.locator(".scene").dblclick({ position: { x: 500, y: 160 } });
  await viewer.waitFor();
  assert.equal(await viewer.locator("img").getAttribute("src"), original);
  await page.keyboard.press("ArrowRight");
  assert.notEqual(await viewer.locator("img").getAttribute("src"), original);
  await page.keyboard.press("Escape");
  await viewer.waitFor({ state: "hidden" });
  assert.equal(await featured.getAttribute("src"), original);

  const card = page.locator("#listing-1009 img");
  await card.evaluate(img => img.scrollIntoView({ block: "center" }));
  const scroll = await page.evaluate(() => scrollY);
  const url = page.url();
  await card.dblclick();
  await viewer.waitFor();
  assert.equal(page.url(), url);
  assert.equal(await viewer.locator("img").getAttribute("src"), await card.getAttribute("src"));
  await page.goBack();
  await viewer.waitFor({ state: "hidden" });
  assert.equal(await page.evaluate(() => scrollY), scroll);
  await card.click();
  await page.waitForURL("**/properties/property/1009");
  await page.locator(".main-photo").click();
  await viewer.waitFor();
  await page.goBack();
  await viewer.waitFor({ state: "hidden" });
  assert.ok(page.url().endsWith("/properties/property/1009"));
  await page.close();
  console.log("Collection double-click, listing click and Back passed");
}

async function checkMobile(browser) {
  const page = await browser.newPage({
    baseURL, viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true,
  });
  page.setDefaultTimeout(5000);
  await page.goto("/properties");
  await page.locator("#listing-1009 img").tap();
  const photo = page.locator(".main-photo img");
  await photo.tap();
  const viewer = page.locator(".photo-viewer");
  await viewer.waitFor();
  assert.equal(await viewer.locator("img").getAttribute("src"), await photo.getAttribute("src"));
  await viewer.getByRole("button", { name: "Close photo viewer" }).tap();
  await viewer.waitFor({ state: "hidden" });
  await page.close();
  console.log("Mobile tap to open and close passed");
}

(async () => {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    await check(browser, 1009); // Landscape
    await check(browser, 1014); // Portrait
    await check(browser, 1009, true);
    await check(browser);
    await checkCollection(browser);
    await checkMobile(browser);
  } finally {
    await browser.close();
  }
})();
