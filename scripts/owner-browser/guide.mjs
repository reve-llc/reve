// Started by TestHostGuideClients. All data comes from the disposable Go server.
import { chromium } from "playwright-core";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const [, , base, claims] = process.argv;
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/);
const agoda = claims === "https://ycs.agoda.com/";
const expedia = claims === "https://www.expediapartnercentral.com/";
const vrbo = claims.startsWith("https://help.vrbo.com/");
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
    await accounts.selectOption({ label });
    await page.getByText("2096-05-01 to 2096-05-05", { exact: false }).first().waitFor();
    const who = label.includes("Test Casa") ? "Test Casa" : "Test Villa";
    const task = page.getByLabel("Host task");
    const guide = page.locator("section").filter({ has: task }).last();
    await task.waitFor();
    assert.equal(await task.locator("option").count(), 37);
    if (claims === "https://admin.booking.com/") {
      await task.selectOption("2");
      await guide.getByText("Accommodation listing · Room room").waitFor();
      await task.selectOption("23");
      await guide.getByText(/Pre-booking replies are held/).waitFor();
      await task.selectOption("19");
      await guide.getByText(/B.XML has no acknowledgment/).waitFor();
    }
    if (agoda) {
      await task.selectOption("2");
      await guide.getByText("Agoda property listing · Room room").waitFor();
      await guide.getByText("Rate plans · standard · USD").waitFor();
      await guide.getByText("Booking retrieval · Email").waitFor();
      await guide.getByText("Room calendar · Connected").waitFor();
      await task.selectOption("13");
      await guide.getByLabel("First night to compare").fill("2096-05-01");
      await guide.getByRole("button", { name: "Compare 14 nights" }).click();
      await guide.getByText(/2096-05-01 · 0 of 1 available · 1 booked/).waitFor();
    }
    if (expedia) {
      await task.selectOption("2");
      await guide.getByText("Expedia property listing · Allocation room").waitFor();
      await guide.getByText("Room type · suite").waitFor();
      await task.selectOption("13");
      await guide.getByLabel("First night to compare").fill("2096-05-01");
      await guide.getByRole("button", { name: "Compare 14 nights" }).click();
      await guide.getByText(/2096-05-01 · 0 of 1 available · 1 booked/).waitFor();
      await task.selectOption("15");
      await guide.getByText(/standard · occupancy · single · USD/).first().waitFor();
      assert.equal(await guide.getByRole("button", { name: "Send rate update via API" }).count(), 0);
    }
    if (vrbo) {
      await task.selectOption("2");
      await guide.getByText("Vrbo listing listing · Rental unit room").waitFor();
      await guide.getByText(/Rental owner verified/).waitFor();
      await task.selectOption("18");
      await guide.getByLabel("Proposed decision").selectOption("create");
      await guide.getByLabel("Creation reference").waitFor();
      assert.equal(await guide.locator('[name="requestChecked"]').count(), 0);
      await guide.getByLabel("Proposed decision").selectOption("decline");
      assert(await guide.locator('[name="requestChecked"]').evaluate(el => el.required));
      await task.selectOption("23");
      await guide.getByText(/Neither an inquiry nor a pre-approval/).waitFor();
    }
    await task.selectOption("24");
    await guide.locator("summary").filter({ hasText: "test-thread" }).click();
    if (agoda) await guide.getByText("Writable conversation · Files eligible").waitFor();
    await guide.getByText("Is " + who + " available?").waitFor();
    if (vrbo) await guide.getByText("Pre-approved without a hold.").waitFor();
    await guide.getByText("Thank you " + who + "!").waitFor();
    assert(!(await guide.innerText()).includes(who === "Test Casa" ? "Test Villa" : "Test Casa"));
    if (claims.startsWith("https://www.airbnb.com/")) {
      const conversation = await guide.getByRole("link", { name: "Open conversation in Guest inbox" }).getAttribute("href");
      await checkGuestInbox(page, base + conversation, who);
    }
    await checkTasks(guide, task);
    await checkService(page, guide, task, who);
    if (claims.startsWith("https://www.airbnb.com/")) {
      const url = await guide.getByRole("link", { name:"Property calendar and closures" }).getAttribute("href");
      await checkNight(page, base + url + "&night=2096-05-06", who);
    }
    await page.getByText(/Test received ·/).waitFor();
    const setup = page.locator("section").filter({ has: page.getByRole("heading", { name: /^Set up / }) }).last();
    await setup.getByText(/First valid calendar/).waitFor();
    assert.doesNotMatch(await setup.innerText(), /No import yet|No reservation yet/);
    assert(await page.getByRole("button", { name: "Add API", exact: true }).isDisabled());
    await page.getByRole("button", { name: "Replay held evidence" }).click();
    await page.getByText(/Checked held evidence/).waitFor();
    await page.getByText(/Reservation · Linked/).first().waitFor();
    assert.equal(await page.getByRole("button", { name: "Replay held evidence" }).count(), 0);
    await page.getByText("Reassign unit", { exact: true }).click();
    await page.getByLabel(/^Reve unit/).selectOption("new");
    await page.getByLabel("New unit name").fill("Preview only");
    await page.getByRole("button", { name: "Preview reassignment" }).click();
    await page.getByRole("button", { name: "Confirm reassignment" }).waitFor();
    await page.getByText("2096-07-01 to 2096-07-05", { exact: true }).first().waitFor();
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 840 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    }
  }
  if (claims.startsWith("https://www.airbnb.com/")) await checkListings(page, base);
  assert.deepEqual(failures, []);
} finally {
  await browser.close();
}

async function checkTasks(guide, task) {
  const sample = {
    before: "Current", after: "Revised", amount: "12.34", minimum: "3", quantity: "0", occupancy: "standard", ratePlan: "R1",
    arrival: "2096-05-02", departure: "2096-05-04", deadline: "2099-05-20T12:45",
  };
  const save = guide.getByRole("button", { name: "Save preparation" });
  let forms = 0;
  for (let number = 1; number <= 37; number++) {
    await task.selectOption(String(number));
    const permissions = guide.locator("details").filter({ hasText: "Permissions for this listing" }).first();
    assert(await permissions.locator("p").count() > 1, "Missing permissions for task " + number);
    if (!(await save.count())) continue;
    forms++;
    const form = guide.locator("form").filter({ hasText: "Save preparation" });
    for (const field of await form.locator("input:not([readonly]),textarea,select").all()) {
      const name = await field.getAttribute("name");
      if (expedia && number === 17 && !name) await field.selectOption({ label:"standard · occupancy · single · DOP" });
      else if (vrbo && number === 32 && name === "reference") await field.selectOption("PAST");
      else if (await field.evaluate(el => el.tagName === "SELECT")) await field.selectOption({ index: 1 });
      else if (await field.getAttribute("type") === "checkbox") await field.check();
      else await field.fill(sample[name] || "Sample " + name);
    }
    await save.click();
    await guide.getByText(/Saved locally/).waitFor();
    if (expedia && number === 17) await guide.getByText("Currency · DOP", { exact:true }).waitFor();
    if (number === 18) {
      await guide.getByLabel("Current channel total").fill("12.34");
      await guide.getByLabel("Currency").last().selectOption("USD");
      await guide.getByRole("button", { name: "Start manual check" }).click();
      await guide.getByText(/overlap occupied or disputed nights/).waitFor();
    }
    await guide.getByRole("button", { name: "Discard", exact: true }).click();
    await guide.getByText("Preparation discarded.").waitFor();
  }
  assert.equal(forms, 17);
}

async function checkService(page, guide, task, who) {
  const service = await page.context().newPage();
  service.setDefaultTimeout(8000);
  const button = name => service.getByRole("button", {name, exact:true}).click();
  const fill = (name, text) => service.locator('[name="' + name + '"]').fill(text);
  const open = async (number, name) => {
    await task.selectOption(number);
    const path = await guide.getByRole("link", {name, exact:true}).getAttribute("href");
    await service.goto(base + path);
    const unit = service.locator("select[name=unit] option");
    await unit.first().waitFor({state:"attached"});
    assert.equal(await unit.count(), 1);
    assert((await unit.innerText()).includes(who));
  };
  const receipt = async (id, name) => {
    await fill("externalId", id);
    await fill("listing", "wrong");
    await fill("room", "room");
    await fill("receipt", id + "-receipt");
    await button(name);
    await service.getByText(/Compare the original listing/).waitFor();
    await fill("listing", "listing");
    await button(name);
    await service.getByText(new RegExp(id + "-receipt")).first().waitFor();
  };
  try {
    await open("29", "Guest reviews");
    await fill("external", "review-shared");
    await fill("reviewedAt", "2026-05-05T12:30");
    await fill("rating", "4");
    await fill("body", "Stay feedback for " + who);
    await fill("until", "2099-06-30T12:30");
    await button("Import review");
    await service.getByText("Compose response").click();
    await button("Save draft");
    await button("Propose saved response");
    await receipt("review-shared", "Record verified response");
    await service.reload();
    await service.getByText(/Published by/).waitFor();
    assert.equal(await service.getByText("Compose response").count(), 0);

    await open("31", "Guest cases");
    await fill("externalId", "complaint-shared");
    await fill("deadline", "2099-06-30T12:30");
    await fill("summary", "Missed a towel at " + who);
    await button("Save local case");
    await service.getByLabel("Next step").selectOption("respond");
    await fill("note", "Replaced the towel.");
    await button("Prepare manual action");
    await receipt("complaint-shared", "Record channel receipt");
    await service.reload();
    await service.getByText("Receipt · complaint-shared-receipt").waitFor();
    assert(!(await service.locator("body").innerText()).includes(who === "Test Casa" ? "Test Villa" : "Test Casa"));
  } catch (error) {
    console.error(await service.locator("body").innerText());
    throw error;
  } finally {
    await service.close();
  }
}

async function checkListings(page, base) {
  const editor = page.locator("#property-listings");
  await editor.getByText("Property listings", {exact:true}).click();
  const button = name => editor.getByRole("button",{name, exact:true});
  const channel = editor.getByLabel("Publication channel");
  for (const [index, name] of ["Casa Maré", "Villa Jacaranda"].entries()) {
    await editor.getByLabel("Listing property").selectOption({ label:name });
    await channel.selectOption("shared");
    await editor.getByText("Preview property details").click();
    await button("Fill empty fields").click();
    const title = name+" · Test retreat";
    await editor.getByLabel("Public title", { exact: true }).fill(title);
    await button("Save draft").click();
    await editor.getByText("Draft saved.").waitFor();
    for (const id of ["direct",await channel.locator("option").filter({hasText:index?"Test Villa":"Test Casa"}).first().getAttribute("value")]) {
      await channel.selectOption(id);
      await editor.getByText("Preview shared draft").click();
      await button("Fill empty fields").click();
      assert.equal(await editor.getByLabel("Public title", { exact: true }).inputValue(), title);
      await button("Save draft").click();
      await editor.getByText("Draft saved.").waitFor();
      await button("Publish").click();
      await editor.getByRole("checkbox").check();
      if (id==="direct") {
        await button("Confirm publish").click();
        await editor.getByText("Verified · published").waitFor();
        const guest=await page.context().newPage();
        await guest.goto(base+"/stays");
        await guest.getByRole("link",{name:"View "+title}).click();
        await guest.getByText("Demo stay only. No payment is taken.").waitFor();
        await guest.close();
      } else {
        await button("Start manual action").click();
        await editor.getByText("Verified · unknown").waitFor();
        await editor.getByLabel("Lookup result").waitFor();
        await button("Refresh listing").click();
        await editor.getByText("Latest status loaded.").waitFor();
        await editor.getByText(/awaiting readback/).waitFor();
      }
      for (const width of [1280,390]) {
        await page.setViewportSize({ width, height: 840 });
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      }
    }
  }
}

async function checkNight(parent, url, who) {
  const page = await parent.context().newPage();
  page.setDefaultTimeout(8000);
  await page.goto(url);
  const button = name => page.getByRole("button", { name, exact:true });
  await page.getByRole("heading", {name:/Reservation calendar/}).waitFor();
  await button("Add maintenance").click();
  await button("Add temporary hold").click();
  await button("End maintenance").click();
  await page.getByText(/Unavailable · 0 reservations · 1 blocks/).waitFor();
  await button("End temporary hold").click();
  await page.getByText("Plan standard · USD").waitFor();
  await page.getByText("Nightly rate · Review").click();
  await page.getByLabel("Proposed nightly rate").fill("178.25");
  await button("Start manual change").click();
  await page.getByText(/Check the original operation/).waitFor();
  await page.reload();
  await page.getByLabel("Observed nightly rate").fill("178.25");
  await page.getByLabel("Confirm listing ID").fill("listing");
  await page.getByLabel("Confirm room or allocation ID").fill("room");
  await page.getByLabel("Provider reference").fill("test-rate-" + who);
  await button("Record readback").click();
  await page.getByText("Nightly rate · USD 178.25").waitFor();
  await page.getByText(/Manage reservations ·/).click();
  await page.getByLabel("Host task").selectOption("18");
  await page.getByLabel("Provider request ID").fill("request-" + who);
  await page.getByLabel("First night").fill("2096-05-07");
  await page.getByLabel("Departure (excluded)").fill("2096-05-08");
  await page.getByLabel("Deadline (your local time)").fill("2096-05-06T13:00");
  await page.getByLabel("Proposed decision").selectOption("accept");
  await page.getByLabel("Amount", {exact:true}).fill("199.50");
  await page.locator("select[name=currency]").selectOption("USD");
  await button("Save preparation").click();
  await page.getByLabel("Current channel total").fill("199.50");
  await page.locator("select[name=currency]").last().selectOption("USD");
  await button("Start manual check").click();
  await page.getByText(/Awaiting a status check/).waitFor();
  await page.getByLabel("Confirm channel listing ID").fill("listing");
  await page.getByLabel("Receipt or checked status reference").fill("test-release-" + who);
  await page.getByLabel("Observed result").selectOption("unchanged");
  await button("Record status").click();
  await page.getByText(/Status recorded/).waitFor();
  for (const width of [1280,390]) {
    await page.setViewportSize({ width, height:840 });
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  }
  await page.close();
}

async function checkGuestInbox(parent, url, who) {
  const page = await parent.context().newPage();
  page.setDefaultTimeout(8000);
  await page.goto(url);
  const button = name => page.getByRole("button", { name, exact:true });
  await page.getByText("Is " + who + " available?").waitFor();
  await page.getByText("Thank you " + who + "!").waitFor();
  assert(!(await page.locator("body").innerText()).includes(who === "Test Casa" ? "Test Villa" : "Test Casa"));
  assert.equal(await button("Check channel for messages").count(), 0);
  await button("Mark 2 read").click();
  await button("Mark 2 read").waitFor({state:"detached"});
  await page.getByLabel("Message", { exact:true }).fill("Welcome to " + who);
  await button("Save draft").click();
  await button("Start manual check").click();
  await page.getByLabel("Confirm conversation ID").waitFor();
  await page.reload();
  await page.getByLabel("Confirm listing ID").fill("listing");
  await page.getByLabel("Confirm room or allocation ID").fill("room");
  await page.getByLabel("Confirm conversation ID").fill("test-thread");
  await page.getByLabel("Provider receipt or status reference").fill("manual-message-" + who);
  await page.getByLabel("Observed delivery").selectOption("verified");
  await button("Record delivery").click();
  await page.getByText("Verified manual-message-" + who).waitFor();
  for (const width of [1280,390]) {
    await page.setViewportSize({width, height:840});
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
  }
  await page.getByRole("link", {name:"Guest inbox",exact:true}).last().click();
  await page.getByLabel("Search guests, properties or messages").fill(who + " available");
  await button("Search and refresh").click();
  await page.getByRole("link", {name:/Production · test-thread/}).waitFor();
  await page.close();
}
