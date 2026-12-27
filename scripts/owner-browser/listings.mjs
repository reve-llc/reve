import { chromium } from "playwright-core";
import { readFile, stat } from "node:fs/promises";

// Parse a single Owner-selected report inside an inert template. No portal,
// cookies or DOM from a signed-in browser participate in this read.
export async function importListings(call, file) {
  const { account, propertyId } = await call({ action: "begin" });
  const report = await stat(file);
  if (!report.isFile() || report.size > 1048576) throw new Error("Check the export file");
  const html = await readFile(file, "utf8");
  const browser = await chromium.launch({executablePath: process.env.CHROME_PATH || "/usr/bin/google-chrome"});
  try {
    const page = await browser.newPage({offline: true, acceptDownloads: false, serviceWorkers: "block"});
    const rows = await page.evaluate(({html, account, propertyId}) => {
      const template = document.createElement("template");
      template.innerHTML = html;
      const reports = template.content.querySelectorAll("main");
      const scope = reports[0]?.dataset;
      if (reports.length !== 1 || scope.channel !== account.channel ||
          scope.account !== account.externalId || scope.property !== propertyId) return [];
      return Array.from(reports[0].querySelectorAll("[data-listing]"), ({dataset}) => ({
        listingId: dataset.listing, externalUnitId: dataset.unit
      }));
    }, {html, account, propertyId});
    if (!rows.length || rows.length > 100 || rows.some(row => !row.externalUnitId || !row.listingId)) {
      throw new Error("Check the report format and assignment");
    }
    return await call({ action: "import", account, propertyId, rows });
  } finally {
    await browser.close();
  }
}
