// Run against Vite preview with the same Chrome setup as check-photo-zoom.
const assert = require("node:assert/strict");
const { chromium } = require("playwright-core");
const languages = require("../web/src/i18n/locales.json");

const baseURL = process.env.SITE || "http://127.0.0.1:4173";
async function check(browser) {
  const page = await browser.newPage({ baseURL, locale: "zh-TW", viewport: { width: 390, height: 844 } });
  const errors = [];
  page.on("pageerror", error => errors.push(error.message));
  let roles = [];
  const user = { id: "test", name: "Settings", role: "manager", email: "test@example.org" };
  const profiles = () => roles.map(role => ({
    id: role, role, properties: [], jobs: ["visit"], spending: [], income: [], conversations: [],
  }));
  await page.route("**/api/v1/**", async route => {
    const {pathname} = new URL(route.request().url());
    if (pathname.endsWith("/session")) {
      if (route.request().method() === "DELETE") { roles = []; return route.fulfill({ status: 204 }); }
      return roles.length ? route.fulfill({json:{user}}) : route.fulfill({status:401,json:{error:"Sign in to continue."}});
    }
    if (pathname.endsWith("/workspace")) {
      const sections = [...new Set(roles.flatMap(role => ({
        manager:["jobs","finance","properties"], worker:["jobs","claims"], owner:["properties","finance"], inspector:["inspections"],
      })[role]))];
      return route.fulfill({json:{loginId:user.id,profiles:profiles(),sections,favorites:sections.slice(0,3)}});
    }
    if (pathname.endsWith("/jobs/visit")) return route.fulfill({json:{
      id: "visit", title: "Arrival", propertyName: "Sunrise", workerName: "Ari", propertyId: "home",
    }});
    if (pathname.endsWith("/jobs/visit/work")) return route.fulfill({json:{
      visit: {}, supplies: {claims: []},
    }});
    if (pathname.endsWith("/finance")) return route.fulfill({json:{
      properties: [], items: [], entries: [], events: [], sources: [], bills: [], lines: [], terms: [], rules: [],
    }});
    if (pathname.endsWith("/direct/listings")) return route.fulfill({json:{
      published: {fields:{title:"Case",description:"Private pool",location:"Test",capacity:"2",nightly:"300",currency:"USD",amenities:"Pool"},
        translations:{es:{description:{text:"Piscina privada."}}},photos:["test"]},
    }});
    return route.fulfill({json:[]});
  });
  const picker = page.locator(".language-picker").first();
  const panel = page.locator(".language-dialog[open]");
  async function selectLanguage(id) {
    await picker.click();
    await panel.locator('button[value="' + id + '"]').click();
    await panel.waitFor({ state: "hidden" });
  }
  async function waitForLanguage(tag) {
    await page.waitForFunction(expected => document.documentElement.lang === expected, tag);
    await page.waitForFunction(expected => document.querySelector(".language-picker bdi")?.textContent === expected, languages[tag]);
    assert.equal(await page.locator("html").getAttribute("dir"), tag === "ar" ? "rtl" : "ltr");
  }
  async function choose(id) {
    await selectLanguage(id);
    await waitForLanguage(id);
  }
  await page.goto("/properties?kind=Villa");
  await waitForLanguage("zh-Hant");
  await picker.focus();
  await page.keyboard.press("Enter");
  await panel.waitFor();
  assert.equal(await panel.locator("button[aria-pressed]").count(), 16);
  assert.equal(await panel.locator('[aria-pressed="true"]').getAttribute("value"), "system");
  await page.keyboard.press("Escape");
  await panel.waitFor({ state: "hidden" });
  assert.equal(await picker.evaluate(el => el === document.activeElement), true);
  const count = await page.locator('[id^="listing-"]').count();
  assert.ok(count > 0);
  for (const id of Object.keys(languages)) {
    await choose(id);
    assert.equal(await page.locator('[id^="listing-"]').count(), count);
    assert.equal(new URL(page.url()).search, "?kind=Villa");
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true, id);
  }
  await choose("es");
  await page.reload();
  await waitForLanguage("es");
  await page.getByRole("button", { name: "Filtros", exact: true }).click();
  const kind = page.locator('.sale-search [name="kind"]');
  assert.equal(await kind.inputValue(), "Houses & villas");
  assert.match(await kind.locator("option:checked").innerText(), /Casas y villas/);
  await page.locator('.sale-search [name="max"]').fill("725.000");
  await page.locator(".sale-search .primary").click();
  assert.equal(new URL(page.url()).searchParams.get("max"), "725000");
  await choose("de");
  assert.match(await page.getByRole("status").innerText(), /Häuser und Villen.*725\.000/);
  await choose("es");
  await page.goto("/properties/property/1022");
  const gallery = page.locator(".main-photo img");
  await page.locator(".gallery .row button").last().click();
  const src = await gallery.getAttribute("src");
  await choose("de");
  assert.equal(await gallery.getAttribute("src"), src);
  await page.getByText("Original anzeigen", {exact:true}).click();
  assert.match(await page.locator("main h1").innerText(), /Dos locales/);
  await page.goto("/contacto");
  const message = page.locator('[name="message"]');
  await message.fill("Settings");
  await choose("ar");
  assert.equal(await message.inputValue(), "Settings");
  await page.goto("/stays/property/published");
  await choose("es");
  await page.getByText("Piscina privada.", {exact:true}).waitFor();
  await choose("de");
  await page.getByText("Private pool", {exact:true}).waitFor();
  await page.goto("/sign-in");
  await page.locator('[name="email"]').fill(user.email);
  await choose("ja");
  assert.equal(await page.locator('[name="email"]').inputValue(), user.email);
  await page.evaluate(() => {
    Object.defineProperty(navigator, "languages", {value:["pl-PL"],configurable:true});
    window.dispatchEvent(new Event("languagechange"));
  });
  await waitForLanguage("ja");
  await selectLanguage("system");
  await waitForLanguage("en");
  await page.evaluate(() => {
    Object.defineProperty(navigator, "languages", {value:["pl","zh-CN"],configurable:true});
    window.dispatchEvent(new Event("languagechange"));
  });
  await waitForLanguage("zh-Hans");
  for (roles of [["manager"],["worker"],["owner"],["inspector"],["manager","worker","owner","inspector"]]) {
    await page.goto("/workspace/all");
    const links = page.locator(".directory a");
    await links.first().waitFor();
    const destinations = () => links.evaluateAll(nodes=>nodes.map(n=>n.getAttribute("href")));
    const before = await destinations();
    assert.equal(before.includes("/workspace/finance/Reconciliation"), roles.includes("manager"));
    await choose("es");
    await page.getByRole("heading", {name:require("../web/src/i18n/catalog/es.json").workspace["All sections"]}).waitFor();
    assert.deepEqual(await destinations(),before);
    assert.equal(await page.locator(".account span").innerText(),"Settings");
    await choose("ar");
    assert.deepEqual(await destinations(),before);
  }
  await page.goto("/workspace/finance/Reconciliation");
  await choose("es");
  const filters = page.locator(".review .actions button");
  await filters.first().waitFor();
  assert.deepEqual(await filters.allTextContents(), ["Por revisar", "Faltan justificantes", "Conciliadas", "Contabilizadas"]);
  await filters.nth(1).click();
  await choose("ar");
  assert.equal(await filters.nth(1).getAttribute("aria-pressed"), "true");
  roles = ["worker"];
  await page.goto("/workspace/jobs/visit");
  await choose("en");
  await page.getByRole("button", { name: "Request extra service" }).click();
  const draft = page.locator('#worker-claims textarea[name="note"]');
  await draft.fill("Record departure");
  for (const id of Object.keys(languages)) {
    await choose(id);
    const {workspace} = require(`../web/src/i18n/catalog/${id}.json`);
    for (const key of ["Record arrival", "Record departure", "Report a repair", "Request supplies", "Request extra service"]) {
      assert.equal(await page.getByRole("button", {name: workspace[key], exact: true}).count(), 1, id + " " + key);
    }
    assert.equal(await page.getByLabel(workspace["Service description"], {exact:true}).inputValue(), "Record departure");
    assert.equal(await page.locator("main h1").innerText(), "Arrival");
  }
  await choose("ar");
  await page.locator(".account > button.secondary").click();
  await page.waitForURL(url => ["/sign-in", "/properties"].includes(url.pathname));
  await page.reload();
  await waitForLanguage("ar");
  assert.deepEqual(errors,[]);
  await page.close();
}
(async () => {
  const browser = await chromium.launch({channel:"chrome"});
  try { await check(browser); console.log("Language selection, drafts, gallery, listings, roles and sign-out passed"); }
  finally { await browser.close(); }
})().catch(error => { console.error(error); process.exitCode=1; });
