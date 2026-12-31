// Run from web with web/node_modules and scripts/owner-browser/node_modules on NODE_PATH.
const assert = require("node:assert/strict");
const { cpSync, mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } = require("node:fs");
const { tmpdir } = require("node:os");
const { join } = require("node:path");
const { chromium } = require("playwright-core");
const { build, preview } = require("vite");

// An asymmetric pyramid makes rotation changes visible. Keep it out of the public catalog.
function pyramid() {
  const a = [-2, 0, -1], b = [2, 0, -1], c = [0, 0, 1], top = [0, 2, 0];
  const bin = Buffer.from(new Float32Array([a, b, c, a, top, b, b, top, c, c, top, a].flat()).buffer);
  const json = JSON.stringify({
    asset: { version: "2.0" }, scene: 0, scenes: [{ nodes: [0] }], nodes: [{ mesh: 0 }],
    meshes: [{ primitives: [{ attributes: { POSITION: 0 } }] }],
    accessors: [{ bufferView: 0, componentType: 5126, count: 12, type: "VEC3",
      min: [-2, 0, -1], max: [2, 2, 1] }],
    bufferViews: [{ buffer: 0, byteLength: bin.length }], buffers: [{ byteLength: bin.length }],
  });
  const text = Buffer.from(json.padEnd(Math.ceil(json.length / 4) * 4));
  const header = Buffer.alloc(20);
  header.write("glTF");
  header.writeUInt32LE(2, 4);
  header.writeUInt32LE(28 + text.length + bin.length, 8);
  header.writeUInt32LE(text.length, 12);
  header.write("JSON", 16);
  const chunk = Buffer.alloc(8);
  chunk.writeUInt32LE(bin.length);
  chunk.write("BIN", 4);
  return Buffer.concat([header, text, chunk, bin]);
}

function fixture(web) {
  for (const file of ["index.html", "tsconfig.json", "package.json", "vite.config.js", "cards.js", "gallery.js", "preloads.js", "src"]) {
    cpSync(join(web, file), file, { recursive: true, filter: path => path !== join(web, "src/rentals/portfolio") });
  }
  symlinkSync(join(web, "node_modules"), "node_modules", "dir");
  const portfolio = "src/rentals/portfolio";
  mkdirSync(portfolio);
  const properties = [90001, 90002].map(code => {
    for (const n of ["01", "02"]) cpSync(join(web, portfolio, "1018-" + n + ".webp"), portfolio + "/" + code + "-" + n + ".webp");
    return { code, aliases: [code + 10], name: "Test house " + code, area: "Test", agent: "andrea",
      photoCount: 2, description: [], amenities: [] };
  });
  writeFileSync(portfolio + ".json", JSON.stringify(properties));
  writeFileSync(portfolio + "/90001.glb", pyramid());
}

async function check(browser, baseURL, mobile) {
  const page = await browser.newPage({ baseURL, isMobile: mobile, hasTouch: mobile,
    viewport: mobile ? { width: 320, height: 640 } : { width: 1280, height: 800 } });
  page.setDefaultTimeout(10000);
  const errors = [], requests = [];
  page.on("pageerror", error => errors.push(error.message));
  page.on("request", r => { if (/\.glb|property-model-/.test(r.url())) requests.push(r.url()); });
  const open = page.getByRole("button", { name: "3D view", exact: true });
  await page.goto("/properties/property/90002");
  await page.locator(".main-photo").waitFor();
  assert.equal(await open.count(), 0);
  await page.goto("/properties/property/" + (mobile ? 90011 : 90001) + "?beds=2");
  await page.getByRole("button", { name: "Next photo" }).click();
  assert.deepEqual(requests, []);
  const gallery = page.url();
  if (mobile) await open.tap();
  else await open.click();
  const dialog = page.getByRole("dialog", { name: "3D view of Test house 90001" });
  const reset = dialog.getByRole("button", { name: "Reset view" });
  await reset.waitFor();
  assert.equal(requests.filter(url => url.endsWith(".glb")).length, 1);
  assert.ok(await dialog.evaluate(d => d.scrollWidth <= d.clientWidth));
  const canvas = dialog.locator("canvas");
  // Compare the middle of the model, away from Chrome's transient tap highlight.
  const { x, y, width, height } = await canvas.boundingBox();
  const snapshot = () => page.screenshot({ clip: { x, y: y + height / 4, width, height: height / 2 } });
  const initial = await snapshot();
  await dialog.getByRole("button", { name: "Rotate right" }).click();
  assert.notDeepEqual(await snapshot(), initial);
  await reset.click();
  assert.deepEqual(await snapshot(), initial);
  await dialog.getByRole("button", { name: "Zoom in" }).click();
  assert.notDeepEqual(await snapshot(), initial);
  await reset.click();
  await page.keyboard.press("ArrowRight");
  assert.notDeepEqual(await snapshot(), initial);
  await page.keyboard.press("Escape");
  await dialog.waitFor({ state: "hidden" });
  assert.equal(page.url(), gallery);
  assert.equal(await page.locator(".strip [aria-pressed=true]").getAttribute("aria-label"), "Photo 2");
  await open.click();
  await reset.waitFor();
  await page.goBack();
  await dialog.waitFor({ state: "hidden" });
  assert.equal(page.url(), gallery);
  await page.route("**/*.glb", route => route.abort(), { times: 1 });
  await open.click();
  await dialog.getByRole("button", { name: "Try again" }).click();
  await reset.waitFor();
  await dialog.getByRole("button", { name: "Close 3D view" }).click();
  await dialog.waitFor({ state: "hidden" });
  // A model that is still downloading must not keep the photo gallery blocked.
  let release;
  const pending = new Promise(resolve => { release = resolve; });
  await page.route("**/*.glb", async route => { await pending; await route.abort(); }, { times: 1 });
  const request = page.waitForRequest("**/*.glb");
  await open.click();
  await request;
  await dialog.getByText("Loading 3D view…").waitFor();
  await page.goBack();
  release();
  await dialog.waitFor({ state: "hidden" });
  await page.locator(".main-photo").click();
  await page.getByRole("button", { name: "Close photo viewer" }).click();
  assert.deepEqual(errors, []);
  await page.close();
}

(async () => {
  const web = process.cwd();
  const dir = mkdtempSync(join(tmpdir(), "reve-model-"));
  let browser, server;
  try {
    process.chdir(dir);
    fixture(web);
    await build({ logLevel: "error" });
    server = await preview({ preview: { host: "127.0.0.1", port: 0, headers: {
      "Content-Security-Policy": "default-src 'self'; img-src 'self' blob:; media-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'",
    } } });
    browser = await chromium.launch({ channel: "chrome", args: ["--enable-unsafe-swiftshader", "--use-angle=swiftshader"] });
    for (const mobile of [false, true]) await check(browser, server.resolvedUrls.local[0], mobile);
    console.log("3D availability, aliases, controls, history and recovery passed");
  } finally {
    await browser?.close();
    await server?.close();
    process.chdir(web);
    rmSync(dir, { recursive: true, force: true });
  }
})();
