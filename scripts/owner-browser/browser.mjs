import { chromium } from "playwright-core";
import { setTimeout as delay } from "node:timers/promises";
import { fixture, origin } from "./fixture.mjs";

function sameAccount(a, b) {
  return a.channel === b.channel && a.externalId === b.externalId;
}

// Launch only after Reve grants the first read. The synthetic fixture runs
// entirely inside this isolated context. No URL is accepted from the API.
export async function start(call, options = {}) {
  const first = await call({ action: "poll" });
  if (first.action !== "read") throw new Error("No permission to read reservations");
  const browser = await chromium.launch({
    executablePath: process.env.CHROME_PATH || "/usr/bin/google-chrome",
    headless: options.headless === true,
  });
  try {
    const context = await browser.newContext({ serviceWorkers: "block", acceptDownloads: false });
    const site = fixture(first.account);
    await context.route("**/*", site.route);
    const page = await context.newPage();
    page.setDefaultTimeout(4000);
    await page.goto(origin + "/");
    return { browser, page, site, account: first.account, call };
  } catch {
    await browser.close();
    throw new Error("Unable to start the isolated browser");
  }
}

async function checkPage(page, account, screen) {
  const status = await page.locator("body").getAttribute("data-status");
  if (status === "challenge" || status === "expired") throw new Error(status);
  const panel = page.locator("main");
  if (status !== "ready" || await panel.count() !== 1 ||
      await panel.getAttribute("data-screen") !== screen ||
      await panel.getAttribute("data-channel") !== account.channel ||
      await panel.getAttribute("data-account") !== account.externalId) {
    throw new Error("changed");
  }
}

// Read only known fields. The provider page never sees the pairing key.
// Every cycle asks Reve first, so a revoked or restricted account stops
// before the next provider request.
export async function cycle({ call, account, page }) {
  const poll = await call({ action: "poll" });
  if (poll.action !== "read" || !sameAccount(account, poll.account)) return false;
  try {
    await page.goto(origin + "/bookings");
    await checkPage(page, account, "bookings");
    const events = await page.locator("[data-observation]").evaluateAll((rows, cursor) =>
      rows.map(row => JSON.parse(row.dataset.observation)).filter(event => event.position > cursor).slice(0, 50),
    poll.checkpoint);
    await call({ action: "read", events });
    const job = await call({ action: "claim" });
    if (job.action === "idle") return true;
    if (!sameAccount(job.account, account) || !["send", "verify"].includes(job.action)) return false;
    if (job.action === "send") {
      await checkPage(page, account, "bookings");
      await page.locator('input[name="operation"]').fill(job.operation);
      await page.locator('input[name="reply"]').fill(job.text);
      await Promise.all([page.waitForURL(origin + "/reply"), page.getByRole("button", {name:"Send reply"}).click()]);
      await checkPage(page, account, "reply");
    }
    // A click or submission response cannot prove delivery. Reopen the sent
    // thread independently. Missing receipts leave the original ID uncertain.
    await page.goto(origin + "/sent");
    await checkPage(page, account, "sent");
    const receipts = await page.locator("[data-receipt]").evaluateAll(rows =>
      rows.map(row => JSON.parse(row.dataset.receipt)));
    const matches = receipts.filter(r => r.operation === job.operation && r.text === job.text &&
      r.thread === "pilot-thread" && sameAccount(r.account, account));
    if (matches.length === 1) await call({ action: "verify", receipt: matches[0] });
    return true;
  } catch (error) {
    if (error.message === "offline") throw error;
    const reason = ["challenge", "expired"].includes(error.message) ? error.message : "changed";
    await call({action: "pause", reason});
    return false;
  }
}

export async function run(call) {
  const session = await start(call);
  try {
    // Owner gesture only. Never read a password or automate a sign-in.
    await session.page.waitForURL(origin + "/open", {timeout: 120000});
    while (await cycle(session)) await delay(15000);
  } finally {
    await session.browser.close();
  }
}
