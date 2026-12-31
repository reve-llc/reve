// Run against a Vite preview with scripts/owner-browser/node_modules on NODE_PATH.
const assert = require("node:assert/strict");
const { chromium } = require("playwright-core");
const baseURL = process.env.SITE || "http://127.0.0.1:4173";

async function check(browser, width) {
  const page = await browser.newPage({ baseURL, viewport: { width, height: width === 320 ? 640 : 900 },
    isMobile: width < 600, hasTouch: width < 600 });
  page.setDefaultTimeout(10000);
  const dialog = page.getByRole("dialog");
  const open = () => page.getByRole("button", { name: "Filters", exact: true }).click();
  const kind = dialog.locator('[name="kind"]');
  const beds = dialog.locator('[name="beds"]');
  const price = dialog.locator('[name="max"]');
  const show = dialog.locator(".primary");
  const sort = page.getByLabel("Sort properties");
  const card = page.locator("#listing-1009");

  await page.goto("/properties?sort=low");
  await open();
  await kind.selectOption("Houses & villas");
  await dialog.locator('[name="area"]').selectOption("El Cosón");
  await beds.selectOption("4");
  await price.fill("724999");
  assert.equal(await show.isDisabled(), true);
  await price.fill("725,000");
  assert.equal(await show.innerText(), "Show 1 property");
  assert.match(await kind.locator("option:checked").innerText(), /\(1\)/);
  assert.equal(await kind.locator('[value="Commercial"]').isDisabled(), true);
  assert.ok(await dialog.evaluate(d => d.scrollWidth <= d.clientWidth));
  await show.click();
  await card.getByText("4 bedrooms").waitFor();
  assert.equal(await page.locator(".grid article").count(), 1);
  assert.match(await card.innerText(), /4 bedrooms[\s\S]*370 m²[\s\S]*From US\$725,000/);
  assert.match(await page.getByRole("status").innerText(), /El Cosón.*4\+ beds.*725,000/);
  assert.ok(await page.locator(".tools").evaluate(el => el.offsetHeight <= 50));
  await card.locator("h2").click();
  assert.match(await page.locator(".detail .duo").innerText(), /From US\$725,000[\s\S]*4 bedrooms/);
  await page.getByText("Back to properties").click();
  await open();
  assert.equal(await price.inputValue(), "725,000");
  await kind.selectOption("Land");
  assert.equal(await beds.count(), 0);
  await show.click();
  await page.locator("#listing-1013").waitFor();
  assert.ok(!new URL(page.url()).searchParams.has("beds"));

  // A known code bypasses the current search. Back restores the land search.
  await open();
  await dialog.getByText("Find by code").click();
  await dialog.getByLabel("Property code").fill("#1008");
  await show.click();
  assert.match(await page.locator(".detail h2").innerText(), /From US\$649,900/);
  await page.getByText("Back to properties").click();
  await page.locator("#listing-1013").waitFor();
  await page.getByRole("button", { name: "Clear filters" }).click();
  await page.locator("#listing-1011").waitFor();
  assert.equal(await sort.inputValue(), "low");
  await page.goto("/properties?kind=Villa");
  await page.locator("#listing-1011").waitFor();
  await page.goto("/properties?kind=Apartment");
  await page.locator("#listing-1021").waitFor();
  await page.close();
  console.log("Sale filters passed at", width);
}

(async () => {
  const browser = await chromium.launch({ channel: "chrome" });
  try {
    for (const width of [320, 390, 1280]) await check(browser, width);
  } finally {
    await browser.close();
  }
})();
