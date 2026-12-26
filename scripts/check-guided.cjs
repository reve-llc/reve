const { chromium } = require("playwright-core"),
  assert = require("node:assert/strict");
(async () => {
  const b = await chromium.launch({ channel: "chrome", headless: true });
  for (const design of ["handover", "orchard"]) {
    const p = await b.newPage({ viewport: { width: 320, height: 710 } });
    p.setDefaultTimeout(2500);
    p.on("pageerror", (e) => {
      throw e;
    });
    const goto = async (scene) => {
      await p.goto(
        "http://127.0.0.1:8000/reve-android/?scene=" +
          scene +
          "&design=" +
          design,
      );
      await p.evaluate(
        () => (document.documentElement.style.fontSize = "130%"),
      );
    };
    const click = async (cmd) =>
      p
        .locator('[data-demo="' + cmd + '"]')
        .first()
        .click();
    const select = async (k, v) =>
      p.locator('[data-field="' + k + '"]').selectOption(v);
    const check = async (text) =>
      assert.ok((await p.locator("#screen").innerText()).includes(text), text);
    const help = () => p.locator("#screen summary").first().click();
    await goto("stock");
    await check("3,500.00 DOP");
    await click("stock:open");
    await check("Expected 6");
    await click("stock:counted");
    await check("Available work");
    await click("stock:step");
    await check("Start work");
    for (let i = 0; i < 5; i++) await click("stock:step");
    for (let i = 0; i < 7; i++) await click("stock:buy");
    assert.equal(await p.getByText("Placed", {exact: true}).count(), 2);
    await goto("store");
    await click("stock:assigned");
    await check("Awaiting start");
    await p.locator('[data-field="reason"]').fill("Spare at reception");
    await click("stock:except");
    await check("Still missing 1 spoon");
    await goto("combined");
    await click("go:receipt");
    assert.ok(await p.locator('[data-demo="go:all"]').isDisabled());
    await click("capture");
    await click("next");
    await check("positive amount");
    await click("speak");
    await click("next");
    await click("cancel");
    await click("next");
    await check("850.00 DOP");
    await help();
    await click("offline");
    await click("retry");
    await check("850.00 DOP");
    await help();
    await click("block");
    await p.reload();
    await check("Supervisor notified");
    await click("release");
    await check("Resume");
    await click("go:settings");
    await select("pause", "Allowed");
    await select("end", "Allowed");
    await select("approval", "Supervisor");
    await select("reason", "Required");
    await click("go:receipt");
    await help();
    await click("pause");
    await check("Select a reason");
    await select("why", "No access");
    await click("pause");
    await check("Waiting for your supervisor");
    await click("release");
    await check("Resume");
    await click("go:receipt");
    await check("850.00 DOP");
    await help();
    await click("end");
    await click("release");
    await click("go:receipt");
    await check("Photograph the receipt");
    await goto("configure");
    await select("rule", "Joint");
    await click("example");
    await check("You previously asked");
    await click("replace");
    await click("approve");
    await click("approve");
    await click("apply");
    await p.reload();
    await check("Outdated");
    await click("record:0");
    await click("restore:0");
    await click("once");
    await click("approve");
    await click("approve");
    await click("apply");
    await check("Applied once");
    await check("Current schedule · Cleaning · at checkout");
    await goto("worker");
    for (let i = 0; i < 3; i++)
      await p.locator('[data-action="walk-next"]').click();
    await check("Terrace view");
    await p.reload();
    await check("Terrace view");
    for (let i = 0; i < 4; i++)
      await p.locator('[data-action="walk-next"]').click();
    await check("Cleaning complete");
    await goto("audit");
    await click("next");
    await select("choice", "TX-12 · 805.00 DOP");
    await click("next");
    await check("Unmatched");
    await click("speak");
    await click("next");
    await check("Difference 0.00");
    await click("next");
    await goto("stay");
    await click("next");
    await click("speak");
    await click("next");
    await click("next");
    await click("done");
    await click("go:trips");
    await check("Pending");
    await goto("compare");
    await click("capture");
    await click("speak");
    await click("next");
    await click("next");
    await check("Returned to Worker");
    await goto("decision");
    await select("choice", "Approve");
    await click("next");
    await click("next");
    await check("Admin notified");
    console.log("passed", design);
    await p.close();
  }
  await b.close();
})().catch((e) => {
  console.error(e);
  process.exit(1);
});
