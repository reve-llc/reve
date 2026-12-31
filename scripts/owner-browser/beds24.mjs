// Started by TestBedsClients. All data comes from the disposable Go server.
import { chromium } from "playwright-core";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const [, , base] = process.argv;
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/);
const browser = await chromium.launch({ channel: "chrome" });
try {
  const context = await browser.newContext({ viewport: { width: 390, height: 840 } });
  const page = await context.newPage();
  const failures = [];
  page.setDefaultTimeout(8000);
  page.on("pageerror", error => failures.push(error.message));
  page.on("response", r => { if (r.status() >= 500) failures.push(r.status()); });
  await context.route("**/*", route => {
    const url = new URL(route.request().url());
    if (url.origin === base) return route.continue();
    failures.push(url.origin);
    return route.abort();
  });
  const path = base + "/workspace/properties/booking-accounts";
  await page.goto(path);
  await page.locator("input[name=email]").fill("manager@example.test");
  await page.locator("input[name=password]").fill(readFileSync(0, "utf8"));
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await page.waitForURL("**/workspace/**");
  await page.goto(path);
  const accounts = page.getByLabel("Channel account").first();
  await accounts.waitFor();
  const labels = (await accounts.locator("option").allTextContents()).filter(s => s.includes("production"));
  assert.equal(labels.length, 2);
  for (const label of labels) {
    const casa = label.includes("Test Casa");
    const name = casa ? "Casa Maré" : "Villa Jacaranda";
    const price = casa ? "EUR 23.00" : "EUR 28.00";
    await accounts.selectOption({ label });
    const panel = page.locator("details").filter({ has: page.locator("summary").filter({hasText:"Beds24 · Off · " + name}) }).last();
    await panel.locator("summary").first().click();
    await page.getByRole("heading", {name:price}).waitFor();
    const stopped = page.getByText(/Stopped notification · ABC/);
    await stopped.click();
    await page.getByLabel("Confirm booking reference").fill("ABC");
    await page.getByLabel("Channel receipt or status reference").fill("fixture-" + name);
    await page.getByRole("button", {name:"Record matching channel check"}).click();
    await stopped.waitFor({state:"detached"});
    const enable = page.getByRole("button", {name:"Approve and enable Beds24"});
    await enable.click();
    await page.getByLabel("Check bookings and recover changes").check();
    await page.getByLabel("Receive booking webhooks").check();
    if (casa) await page.getByLabel("Automatically close protected nights").check();
    await page.getByLabel("I approve " + price).check();
    await enable.click();
    await page.getByText("Beds24 · Enabled · " + name).waitFor();
    const selected = await page.getByText(/Approved routes · Booking checks/).innerText();
    assert.equal(selected.includes("Automatic closure"), casa);
    assert(selected.includes("Webhooks"));
    await page.getByText(/instant bookings may still arrive/).waitFor();
    await page.getByRole("button", {name:"Refresh Beds24"}).click();
    for (const width of [1280, 390]) {
      await page.setViewportSize({width,height:840});
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    }
    await page.getByRole("button", {name:"Disable Beds24"}).click();
    await enable.waitFor();
    assert.equal(await page.getByLabel("Check bookings and recover changes").isChecked(),false);
    await page.getByText("Recent approval history").click();
    await page.getByText(/Admin approved the current terms/).first().waitFor();
    await page.getByText(/Disabled by Admin/).last().waitFor();
    await page.getByText("2096-05-01 to 2096-05-05").first().waitFor();
  }
  assert.deepEqual(failures, []);
} finally {
  await browser.close();
}
