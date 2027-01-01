import assert from "node:assert/strict";
import { chromium } from "playwright";
import { existsSync, readFileSync } from "node:fs";
const browser = await chromium.launch({
  executablePath: ["/usr/bin/google-chrome", "/usr/bin/chromium"].find(
    existsSync,
  ),
  args: [
    "--ignore-gpu-blocklist",
    "--disable-dev-shm-usage",
    ...(process.env.SOFTWARE
      ? ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"]
      : [
          "--use-angle=vulkan",
          "--enable-features=Vulkan",
          "--disable-vulkan-surface",
        ]),
  ],
});
const errors = [];
try {
  for (const [width, height, hasTouch] of [
    [1440, 960, false],
    [390, 844, true],
  ]) {
    const p = await browser.newPage({ viewport: { width, height }, hasTouch });
    p.on("pageerror", (e) => {
      console.error(e);
      errors.push(e.message);
    });
    p.on("console", (m) => {
      if (m.type() === "error") errors.push(m.text().slice(0, 200));
    });
    await p.route("http://localhost/**", (route) =>
      route.fulfill({ path: "dist" + new URL(route.request().url()).pathname }),
    );
    await p.goto("http://localhost/index.html");
    await p.waitForSelector("#tags .partPin");
    const reviews = JSON.parse(readFileSync("dist/parts.json"));
    for (let i = 1; i <= 14; i++) {
      await p
        .locator("#film button")
        .nth(i - 1)
        .click();
      assert.equal(
        await p.locator("#tags .partPin").count(),
        reviews[i].parts.length,
      );
      assert.equal(
        await p.locator("#partsList button").count(),
        reviews[i].parts.length,
      );
      assert.match(await p.innerText("#rounds"), /10 rounds/);
      await p.locator("#sources button").last().click();
      assert.equal(
        await p.locator("#tags .partPin").count(),
        reviews[i].parts.filter((r) => r.render.length).length,
      );
      await p.locator("#sources button").first().click();
    }
    await p.locator("#film button").nth(3).click();
    await p.locator("#tags .partPin").first().click();
    assert.equal(await p.locator(".partChecks b").count(), 5);
    await p.selectOption("#partFilter", "missing");
    assert.equal(
      await p.locator("#partsList button").count(),
      reviews[4].parts.filter((v) => !v.render.length).length,
    );
    await p.selectOption("#partFilter", "all");
    await p.locator("#partsList button").first().click();
    await p.click(".inspectPart");
    await p.waitForSelector("#map .pin");
    assert.equal(await p.locator(".pin").count(), 14);
    assert.ok(
      await p.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    for (const name of [
      "Split",
      "Overlay",
      "Difference",
      "Render",
      "Original",
    ]) {
      await p.getByRole("button", { name, exact: true }).click();
      assert.equal(
        await p.locator("#modes [aria-pressed=true]").innerText(),
        name,
      );
    }
    const photo = p.locator("#photo");
    await photo.scrollIntoViewIfNeeded();
    const { x, y, width: w, height: h } = await photo.boundingBox();
    await p.mouse.click(x + w * 0.36, y + h * 0.78);
    assert.equal(await p.inputValue("#objects"), "dining.chairs.south");
    assert.match(await p.innerText("#object"), /Local W × H × D/);
    assert.match(await p.innerText("#object"), /Yaw/);
    assert.ok(await p.locator('[data-key="bedroom.nightstands.left"]').count());
    assert.ok(await p.locator('[data-key="window-bath.window"]').count());
    await p.locator('[data-key="kitchen.island"]').click();
    assert.equal(await p.inputValue("#objects"), "kitchen.island");
    assert.ok(await p.locator("#matches").count());
    await p.locator('[data-shot="8"]').click();
    assert.match(await p.innerText("#title"), /Kitchen/);
    await p.click("#draw");
    await photo.scrollIntoViewIfNeeded();
    const a = await photo.boundingBox();
    await p.mouse.move(a.x + 20, a.y + 30);
    await p.mouse.down();
    await p.mouse.move(a.x + 90, a.y + 92);
    await p.mouse.up();
    await p.fill("#text", "Check alignment");
    await p.click("button[value=save]");
    await p.waitForSelector("#flags p", { timeout: 2500 });
    await p.reload();
    await p.waitForSelector("#flags p");
    await p.click("#settings");
    await p.click("#target");
    const file = p.waitForEvent("download");
    await p.click("#form .primary");
    const data = JSON.parse(readFileSync(await (await file).path()));
    assert.equal(data.flags[0].note, "Check alignment");
    assert.equal(data.targets.regions[8].length, 4);
    await p.click("#results");
    assert.equal(await p.locator("#table article").count(), 14);
    const room = p.locator("#table article").first();
    await room.locator("summary").click();
    await room.locator('[data-observation="kitchen.island"]').click();
    assert.equal(await p.inputValue("#objects"), "kitchen.island");
    assert.equal(await p.locator("#regions polygon").count(), 2);
    assert.equal(await p.locator("#object .sample").count(), 2);
    await p.locator('[data-shot="8"]').click();
    await p.click("#walk");
    await p.waitForSelector("body:not(.loading) #tour", { timeout: 90000 });
    assert.match(p.url(), /shot=8/);
    if (hasTouch) {
      const j = await p.locator("#joy").boundingBox();
      const cdp = await p.context().newCDPSession(p);
      for (const [type, dy] of [
        ["touchStart", 0],
        ["touchMove", -32],
        ["touchEnd", 0],
      ]) {
        await cdp.send("Input.dispatchTouchEvent", {
          type,
          touchPoints:
            type === "touchEnd"
              ? []
              : [{ x: j.x + j.width / 2, y: j.y + j.height / 2 + dy }],
        });
        await p.waitForTimeout(180);
      }
    } else {
      await p.keyboard.down("w");
      await p.waitForTimeout(400);
      await p.keyboard.up("w");
    }
    assert.doesNotMatch(p.url(), /shot=/);
    await p.selectOption("#light select", { label: "Night" });
    await p.click("nav button:last-child");
    await p.click("#tour");
    await p.waitForTimeout(850);
    assert.match(await p.innerText("#tour"), /Stop tour/);
    const ms = await p.evaluate(async () => {
      const start = performance.now();
      for (let i = 0; i < 8; i++) await new Promise(requestAnimationFrame);
      return (performance.now() - start) / 8;
    });
    assert.ok(Number.isFinite(ms) && ms > 0);
    console.log(width, height, "night tour ms/frame", Math.round(ms));
    await p.close();
  }
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}
