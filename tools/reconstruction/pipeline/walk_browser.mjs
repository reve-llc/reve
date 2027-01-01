// Test the same standalone package locally or through the published viewer.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { existsSync } from "node:fs";
const url = process.argv[2];
const browser = await chromium.launch({
  executablePath: ["/usr/bin/google-chrome", "/usr/bin/chromium"].find(
    existsSync,
  ),
  args: [
    "--enable-unsafe-swiftshader",
    "--use-angle=swiftshader",
    "--disable-dev-shm-usage",
  ],
});
try {
  for (const [width, height] of [
    [1440, 960],
    [390, 844],
  ]) {
    const page = await browser.newPage({
      viewport: { width, height },
      hasTouch: width < 500,
    });
    const errors = [];
    page.on("pageerror", (err) => errors.push(err.message));
    // Chrome probes the wrapper site's icon outside the artifact.
    const wrapperIcon = url ? new URL("/favicon.ico", url).href : null;
    page.on("console", (m) => {
      if (wrapperIcon && m.location().url === wrapperIcon) return;
      if (m.type() === "error") errors.push(m.text().slice(0, 200));
    });
    page.on("response", (r) => {
      if (r.status() >= 400 && r.url() !== wrapperIcon) errors.push(r.url());
    });
    if (!url)
      await page.route("http://villa.localhost/**", (r) =>
        r.fulfill({
          path: "dist/geometry-surfaces" + new URL(r.request().url()).pathname,
        }),
      );
    await page.goto(url || "http://villa.localhost/walk.html");
    const frame = url ? page.frameLocator("iframe") : page;
    const find = (s) => frame.locator(s);
    await find('body[data-ready="true"]')
      .waitFor({ timeout: 90000 })
      .catch((e) => {
        throw Error(errors.join("\n") || e.message);
      });
    assert.equal(await find("#walk").getAttribute("aria-pressed"), "true");
    assert.equal(await find("#rooms").inputValue(), "4");
    if (process.env.WALK_PREVIEW)
      await page.screenshot({
        path: process.env.WALK_PREVIEW + "/walk-" + width + ".png",
      });
    const canvas = find("canvas");
    const initial = await canvas.screenshot();
    if (width < 500) await find('[data-key="w"]').tap();
    else await canvas.press("w");
    assert.notDeepEqual(await canvas.screenshot(), initial);
    await find("#rooms").selectOption("10");
    assert.match(await find("#estimate").innerText(), /Estimate/);
    await find("#rooms").selectOption("6");
    assert.equal(
      await find("#photos a").first().getAttribute("href"),
      "walk-review.html?photo=8",
    );
    await find('#photos a[href="items.html?photo=8"]').waitFor();
    await find("#photos a").first().click();
    await find("#render").waitFor();
    await find("nav select").selectOption("before");
    for (let i = 1; i <= 14; i++) {
      await find("nav button")
        .nth(i - 1)
        .click();
      for (const selector of ["#photo", "#render"])
        await find(selector).evaluate((img) => img.decode());
      assert.equal(
        await find("#walk").getAttribute("href"),
        "walk.html?photo=" + i,
      );
    }
    for (const mode of await find("select option").evaluateAll((items) =>
      items.map((o) => o.value),
    )) {
      await find("nav select").selectOption(mode);
      await find("#render").evaluate((img) => img.decode());
      assert.equal(await find("#render").getAttribute("src"), mode + "/14.png");
    }
    if (process.env.WALK_PREVIEW)
      await page.screenshot({
        path: process.env.WALK_PREVIEW + "/comparison-" + width + ".png",
      });
    await find("#materials").click();
    await find("#item option").first().waitFor({ state: "attached" });
    assert.equal(await find("#item option").count(), 566);
    await find("#search").fill("chaise");
    await find("#item").selectOption("living.chaise");
    assert.equal(await find("#heading").innerText(), "Woven upholstery");
    assert.equal(await find("#frames svg").count(), 3);
    await find("#inspection summary").click();
    await find("#angles").evaluate(async (img) => {
      await img.decode();
      if (img.naturalWidth !== 960 || img.naturalHeight !== 640)
        throw Error("Expected all six inspection panels");
    });
    await find("#search").fill("");
    for (const [key, parent] of [
      ["fridge.upper", "fridge"],
      ["hob", "island"],
      ["ovenface", "oven"],
    ]) {
      await find("#item").selectOption("kitchen." + key);
      assert.equal(
        await find("#groupAngles").getAttribute("src"),
        "angles/assembly-kitchen." + parent + ".webp",
      );
      await find("#groupAngles").evaluate((img) => img.decode());
      assert.match(
        await find("#origin").textContent(),
        /review|correction|Missing inspection evidence/,
      );
    }
    await find("#item").selectOption("living.chaise");
    assert.equal(await find("#assembled").isVisible(), false);
    await find("#inspection summary").click();
    await find("#close").uncheck();
    assert.equal(await find("#frames path").count(), 3);
    await find("#search").fill("");
    await find("#filter").selectOption("Estimate");
    assert.equal(await find("#frames svg").count(), 0);
    await find("#filter").selectOption("");
    await find("#item").selectOption("bed2");
    assert.match(await find("#origin").textContent(), /Based on Bedroom/);
    await find("#angles").evaluate((img) => img.decode());
    assert.equal(await find("#frames path").count(), 0);
    await find("#filter").selectOption("revise");
    if (await find("#item option").count()) {
      assert.match(await find("#origin").textContent(), /Needs correction/);
      assert.equal(await find("#angles").isVisible(), true);
    }
    await find("#filter").selectOption("");
    await find("#item").selectOption("bathC.counter");
    await find("#view").selectOption("14");
    await find("#full").click();
    await find("#plan").click();
    await find('#tour[href="tour.html?photo=14"]').waitFor();
    await find('#compare[href="walk-review.html?photo=14"]').waitFor({
      state: "attached",
    });
    assert.deepEqual(errors, []);
    console.log(
      width,
      height,
      "walking, camera navigation, estimates and comparisons passed",
    );
    await page.close();
  }
} finally {
  await browser.close();
}
