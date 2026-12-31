// Run through TestStatementClients against a disposable local database.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { chromium } from "playwright-core";

const [, , base, casa, villa, item] = process.argv;
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/);
const password = readFileSync(0, "utf8");
const browser = await chromium.launch({channel: "chrome"});
const failures = [];
async function login(email, width, route) {
  const page = await browser.newPage({locale:"en-US",viewport:{width,height:850}});
  page.setDefaultTimeout(6500);
  page.on("pageerror", e => failures.push(e.message));
  await page.route("**/*", r => new URL(r.request().url()).origin === base ? r.continue() : r.abort());
  const url = base + "/workspace/" + route;
  await page.goto(url);
  await page.locator("input[name=email]").fill(email + "@example.test");
  await page.locator("input[name=password]").fill(password);
  await page.getByRole("button",{name:"Sign in",exact:true}).click();
  await page.waitForURL("**/workspace/**");
  await page.goto(url);
  return page;
}

function fits(page) {
  return page.evaluate(() => document.documentElement.scrollWidth <= innerWidth);
}

try {
  const p = await login("manager",1280,"booking-accounting");
  async function post(name) {
    const response = p.waitForResponse(r => r.url().endsWith("/api/v1/finance") && r.request().method() === "POST");
    const button = p.getByRole("button",{name,exact:true});
    await button.click();
    const r = await response;
    assert.equal(r.status(),200,await r.text());
    await button.waitFor({state:"hidden"});
    await p.getByText("Add a financial line",{exact:true}).waitFor();
  }
  async function form(summary, ref, amount) {
    const panel = p.locator("details").filter({has:p.getByText(summary,{exact:true})});
    await panel.locator("summary").click();
    await panel.getByLabel("Source reference").fill(ref);
    await panel.getByLabel("Business date").fill("2027-05-05");
    await panel.getByLabel("Signed amount in cents").fill(String(amount));
    return panel;
  }
  const entries = [[casa,"RENT-C","direct",97500],[casa,"COMMISSION-C","commission",-2500],
    [villa,"RENT-V","direct",97500],[villa,"REFUND-V","refund",-2500]];
  for (const [stay,ref,kind,amount] of entries) {
    await p.getByText("Add a financial line",{exact:true}).click();
    const panel = p.locator("details").filter({hasText:"Add a financial line"});
    await panel.getByLabel("Reservation").selectOption(stay);
    await panel.getByLabel(/^Stage/).selectOption("earned");
    await panel.getByLabel("Component").selectOption(kind);
    await panel.getByLabel("Source reference").fill(ref);
    await panel.getByLabel("Business date").fill("2027-05-05");
    await panel.getByLabel("Signed amount in cents").fill(String(amount));
    await panel.getByLabel("Statement evidence").fill("Private evidence " + ref);
    await post("Record line");
  }
  const group = await form("Propose a payout","GROUP",190000);
  await group.getByLabel("Financial account").fill("PILOT-79");
  for (const [,ref,,amount] of entries) await group.getByLabel(new RegExp(ref)).fill(String(amount));
  await post("Propose payout");
  await p.getByText(/GROUP .*Awaiting confirmation/).click();
  await post("Confirm simulated payout");
  await p.getByText(/GROUP .*1,900\.00 outstanding/).click();
  await p.getByLabel("Bank receipt").selectOption(item);
  await post("Match receipt");
  await p.getByText(/GROUP .* 0\.00 outstanding/).waitFor();
  assert(await fits(p));
  for (const [user,stay,net,other] of [["ines",casa,"852.50","Villa Jacaranda"],["elena",villa,"755.00","Casa Maré"]]) {
    const page = await login(user,390,"bookings/"+stay+"?statement");
    await page.getByText("After management fees",{exact:false}).getByText(net+" USD").waitFor();
    const body = await page.locator("body").innerText();
    for (const value of [other,"Private evidence","PILOT-79","GROUP","1900.00","1,900.00","Sample"]) assert(!body.includes(value),value);
    assert(await fits(page));
  }
  assert.deepEqual(failures,[]);
} finally {
  await browser.close();
}
