// Run against a built Vite preview with Chrome.
// NODE_PATH=scripts/owner-browser/node_modules node scripts/check-photo-zoom.cjs
const { chromium } = require("playwright-core");
const assert = require("node:assert/strict");

async function check(browser, code) {
  const page = await browser.newPage({
    baseURL: process.env.SITE || "http://127.0.0.1:4173",
    viewport: { width: 1440, height: 920 },
  });
  page.setDefaultTimeout(5000);
  await page.goto("/properties/property/" + code);
  const open = page.locator(".main-photo");
  const viewer = page.locator(".photo-viewer");
  const photo = viewer.locator("img");
  await open.click();
  await photo.evaluate(img => img.decode());
  const fit = await photo.boundingBox();
  const controls = await viewer.locator(".row").boundingBox();

  // A point's fractional coordinates within the image must survive each step,
  // including when the pointer moves between steps.
  async function wheel(x, y, delta) {
    const before = await photo.boundingBox();
    await page.mouse.move(x, y);
    await page.mouse.wheel(0, delta);
    await page.waitForFunction(width =>
      document.querySelector(".photo-viewer img").getBoundingClientRect().width !== width, before.width);
    const after = await photo.boundingBox();
    const ratio = after.width / before.width;
    assert.ok(delta < 0 ? ratio > 1 : ratio < 1);
    assert.ok(Math.abs(after.x + (x - before.x) * ratio - x) < 0.1);
    assert.ok(Math.abs(after.y + (y - before.y) * ratio - y) < 0.1);
  }

  await wheel(550, 260, -120);
  await wheel(840, 510, -120);
  await wheel(840, 510, 120);
  await wheel(550, 260, 120);
  assert.deepEqual(await photo.boundingBox(), fit);
  await wheel(550, 260, -3000);
  assert.equal((await photo.boundingBox()).width, fit.width * 5);
  assert.deepEqual(await viewer.locator(".row").boundingBox(), controls);
  const src = await photo.getAttribute("src");
  await viewer.getByRole("button", { name: "Next photo" }).click();
  assert.notEqual(await photo.getAttribute("src"), src);
  assert.deepEqual(await photo.boundingBox(), fit);
  await photo.evaluate(img => img.decode());
  await wheel(810, 380, -120);
  await viewer.locator(".close").click();
  await viewer.waitFor({ state: "hidden" });
  await open.click();
  assert.deepEqual(await photo.boundingBox(), fit);
  await photo.evaluate(img => img.decode());
  await wheel(550, 260, -3000);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.waitForFunction(() => {
    const image = document.querySelector(".photo-viewer img");
    return image.getBoundingClientRect().width === image.clientWidth;
  });
  await page.close();
  console.log("Photo zoom passed", code);
}

(async () => {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    await check(browser, 1009); // Landscape
    await check(browser, 1014); // Portrait
  } finally {
    await browser.close();
  }
})();
