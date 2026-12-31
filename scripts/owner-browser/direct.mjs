// Called only by TestDirectNativeClients with an isolated local database.
import { chromium } from "playwright-core";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const [, , base, casa, villa] = process.argv;
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/);
const browser = await chromium.launch({ channel: "chrome" });
const failures = [];
const page = async width => {
  const p = await browser.newPage({ locale: "en-US", viewport: { width, height: 840 } });
  p.setDefaultTimeout(7000);
  p.on("dialog", d => d.accept());
  p.on("pageerror", error => failures.push(error.message));
  p.on("response", r => { if (r.status() >= 500) failures.push(r.status()); });
  await p.route("**/*", route => {
    if (new URL(route.request().url()).origin === base) return route.continue();
    failures.push(route.request().url());
    return route.abort();
  });
  return p;
};
const button = (p, name) => p.getByRole("button", {name, exact: true}).click();
const date = n => new Date(Date.now() + n * 86400000).toISOString().slice(0, 10);
const displayDate = n => new Date(date(n) + "T00:00:00Z").toLocaleDateString("en", {
  dateStyle: "medium", timeZone: "UTC",
});
const admin = await page(1280);
let guest = await page(390);
let other = await page(390);
const accounts = base + "/workspace/properties/booking-accounts";

async function sales(property, action) {
  await admin.goto(accounts);
  const form = admin.locator("#property-listings");
  await form.locator("summary").first().click();
  await form.getByLabel("Listing property").selectOption(property);
  await form.getByLabel("Publication channel").selectOption("native");
  await button(form, action);
  await form.getByLabel(/I checked the current listing/).check();
  const completed = admin.waitForResponse(r => r.url().includes("booking/listings?") && r.request().method() === "POST");
  await button(form, "Confirm " + action.toLowerCase());
  assert.equal((await completed).status(), 200);
}

async function decide(property) {
  await admin.goto(base + "/workspace/properties/" + property + "/reservations");
  await button(admin, "Confirm decision");
  await admin.getByText(/Past decisions/).waitFor();
  await button(guest, "Refresh");
}

try {
  await admin.goto(accounts);
  await admin.locator("input[name=email]").fill("manager@example.test");
  await admin.locator("input[name=password]").fill(readFileSync(0, "utf8"));
  await button(admin, "Sign in");
  await admin.waitForURL("**/workspace/**");
  for (const [property, slug] of [[casa, "live-mare"], [villa, "live-jacaranda"]]) {
    await sales(property, "Publish");
    await guest.goto(base + "/stays");
    const card = guest.locator('a[href*="' + slug + '"]');
    await card.waitFor();
    await guest.getByLabel("Check-in").fill(date(10));
    await guest.getByLabel("Check-out").fill(date(13));
    await guest.getByLabel("Guests").selectOption("2");
    await button(guest, "Find your stay");
    await card.getByText("541.50 USD total").waitFor();
    await card.click();
    await guest.getByLabel("Guest name").fill("Test stay");
    await guest.getByLabel("Question or note").fill("Is there a pool?");
    await button(guest, "Ask a question");
    await guest.getByText("Is there a pool?").waitFor();
    const trip = guest.url();
    const forbidden = other.waitForResponse(r => r.url() === base + "/api/v1/direct/trips/" + new URL(trip).pathname.split("/").at(-1));
    await other.goto(trip);
    assert.equal((await forbidden).status(),404);
    await other.getByText(/Trip unavailable/).waitFor();
    await other.goto(base + "/stays/property/" + slug + "?start=" + date(10) + "&end=" + date(13) + "&guests=2");
    await other.getByLabel("Guest name").fill("Second guest");
    await other.getByLabel("Question or note").fill("Is there a pool?");
    await button(other, "Ask a question");
    await other.getByText("Is there a pool?").waitFor();
    // Both browsers must still see an inquiry. Only one may reserve dates.
    const outcomes = await Promise.all([guest, other].map(async p => {
      const result = p.waitForResponse(r => r.url().includes("/direct/trips/") && r.request().method() === "POST");
      await button(p, "Request a 15-minute hold");
      return (await result).status();
    }));
    assert.deepEqual([...outcomes].sort(), [200, 409]);
    if (outcomes[0] === 409) [guest, other] = [other, guest];
    await guest.getByText(/Awaiting a decision/).waitFor();
    await decide(property);
    await guest.getByText("confirmed", { exact: true }).first().waitFor();
    assert.equal(await guest.getByText("Review your stay").count(),0);
    const first = guest.url();
    await guest.goto(base + "/stays/property/" + slug + "?start=" + date(25) + "&end=" + date(28) + "&guests=2");
    await guest.getByLabel("Guest name").fill("Review guest");
    await button(guest, "Request dates");
    await guest.getByText(/Awaiting a decision/).waitFor();
    await decide(property);
    await guest.getByText("confirmed", {exact:true}).first().waitFor();
    const completed = guest.url();
    for (const action of ["Check in", "Complete stay"]) {
      await admin.goto(base + "/workspace/properties/" + property + "/reservations");
      const stay = admin.locator("article").filter({hasText: date(25)}).filter({hasText:"Manage stay"});
      await stay.getByText("Manage stay", {exact:true}).click();
      await button(stay, action);
      await button(admin, "Confirm decision");
      await admin.getByRole("button",{name:"Confirm decision"}).waitFor({state:"hidden"});
    }
    await sales(property, "Unlist");
    await guest.goto(completed);
    await guest.getByText("Review your stay").click();
    await guest.getByLabel("Stay rating").selectOption("5");
    await guest.getByLabel("Your feedback").fill("Very helpful team.");
    await button(guest, "Submit review");
    await guest.getByText("Your review · 5/5").waitFor();
    await admin.goto(base + "/workspace/guest-reviews");
    await admin.getByRole("link").filter({hasText: "5/5 · Unanswered"}).click();
    await admin.getByText("Compose response").click();
    await button(admin, "Save draft");
    await button(admin, "Propose saved response");
    await button(admin, "Approve and publish");
    await admin.getByText(/Published by/).waitFor();
    await guest.reload();
    await guest.getByText("Property response").waitFor();
    assert.equal(await guest.getByText("Review your stay").count(),0);
    await guest.goto(first);
    await admin.goto(base + "/workspace/properties/" + property + "/reservations");
    await admin.locator("article").filter({hasText: "Reservation · Confirmed"}).getByRole("link", {name: "Open guest conversation"}).click();
    await admin.getByText("Is there a pool?").waitFor();
    await admin.locator("textarea[name=body]").fill("Yes, the pool is open.");
    await button(admin, "Propose reply");
    await button(admin, "Confirm reply");
    await admin.getByText(/scheduler checks queued|^Confirmed$/).first().waitFor();
    for (let n = 0; n < 12; n++) {
      await button(guest, "Refresh");
      if (await guest.getByText("Yes, the pool is open.").isVisible()) break;
      await guest.waitForTimeout(150);
    }
    await guest.getByText("Yes, the pool is open.").waitFor();
    await guest.getByText("Change dates", {exact:true}).click();
    await guest.getByLabel("New arrival").fill(date(15));
    await guest.getByLabel("New departure").fill(date(18));
    await button(guest, "Check new dates");
    await button(guest, "Request date change");
    await guest.getByText(/confirmed trip is unchanged/).waitFor();
    await decide(property);
    await guest.getByText(displayDate(15) + " to " + displayDate(18) + " · 2 guests").waitFor();
    await guest.getByText("Cancel stay", {exact:true}).click();
    await button(guest, "Request cancellation");
    await guest.getByText(/confirmed trip is unchanged/).waitFor();
    await decide(property);
    await guest.getByText("Cancelled", {exact:true}).first().waitFor();
    await guest.getByText("Save a recovery code", {exact:true}).click();
    await button(guest, "Create recovery code");
    const code = await guest.getByLabel("Single-use recovery code").inputValue();
    const original = guest.url();
    await other.goto(base + "/trips");
    await other.getByText("Recover a trip", {exact:true}).click();
    await other.locator("input[name=code]").fill(code);
    await button(other, "Move trip here");
    await other.waitForURL(original);
    await other.getByText("Cancelled", {exact:true}).first().waitFor();
    await guest.reload();
    await guest.getByText(/Trip unavailable/).waitFor();
    [guest, other] = [other, guest];
    for (const width of [1280, 390]) {
      await guest.setViewportSize({width, height:840});
      assert(await guest.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    }
  }
  assert.deepEqual(failures, []);
} catch (e) {
  console.error(failures,other.url(),(await other.locator("body").innerText()).slice(0,850),admin.url(), (await admin.locator("body").innerText()).slice(0, 2200),
    guest.url(), (await guest.locator("body").innerText()).slice(0, 1400));
  throw e;
} finally {
  await browser.close();
}
