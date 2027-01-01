// Measure the live WebGL viewer with the exact same projection at every revision.
import { chromium } from "playwright";
import { readFileSync, writeFileSync, mkdirSync, existsSync } from "node:fs";
import { join } from "node:path";
const [root, dir, variant = "lit", ...ids] = process.argv.slice(2);
const inspect = variant === "inspect" || variant === "assembly";
mkdirSync(dir, { recursive: true });
const plan = JSON.parse(readFileSync(join(root, "layout.json")));
const browser = await chromium.launch({
  executablePath: ["/usr/bin/google-chrome", "/usr/bin/chromium"].find(
    existsSync,
  ),
  args: [
    "--enable-unsafe-swiftshader",
    "--use-angle=swiftshader",
    "--disable-dev-shm-usage",
  ],
});
try {
  const page = await browser.newPage({ viewport: { width: 900, height: 720 } });
  const errors = [];
  page.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text());
  });
  page.on("pageerror", (e) => errors.push(e.message));
  await page.route("http://villa.localhost/**", (r) => {
    const path = join(root, new URL(r.request().url()).pathname);
    if (path.endsWith("/tour.js")) {
      const source = readFileSync(path, "utf8");
      const src = inspect
        ? source
            .replace("new ResizeObserver(resize).observe(canvas);", "")
            .replace(
              'document.body.dataset.ready = "true";',
              readFileSync("pipeline/inspection_capture.mjs", "utf8").replace(
                "export function",
                "function",
              ) +
                "\nwindow.measure=inspector(T, renderer, scene, mirrors, roof, site, canvas);",
            )
        : source.replace(
            'document.body.dataset.ready = "true";',
            `
    window.measure=([p,w,h,scale,photo])=>{
      mode="walk";
      const room=site.rooms.findIndex(r=>r[4].includes(photo));
      if(index!==room || el("walk").getAttribute("aria-pressed")!=="true")focus(room);
      renderer.setSize(Math.round(w*scale),Math.round(h*scale),false);
      eye.position.fromArray(p);
      eye.rotation.set(p[4],-p[3],p[6],"YXZ");
      eye.aspect=w/h;
      eye.fov=p[5]/deg;
      eye.setViewOffset(w,h,-(p[7]||0),-(p[8]||0),w,h);
      eye.updateProjectionMatrix();
      draw();
      return canvas.toDataURL("image/png").split(",")[1];
    };
    document.body.dataset.ready = "true";`,
          );
      return r.fulfill({ body: src, contentType: "application/javascript" });
    }
    return r.fulfill({ path });
  });
  await page.goto(
    "http://villa.localhost/tour.html?variant=" + (inspect ? "lit" : variant),
  );
  await page
    .waitForFunction(() => window.measure !== undefined, null, {
      timeout: 60000,
    })
    .catch((e) => {
      throw new Error(errors.join("\n") || e.message);
    });
  if (variant === "base" && existsSync(join(root, "upholstery.js"))) {
    const pattern = await page.evaluate(async () => {
      const { paisleyMap } = await import("./upholstery.js");
      return paisleyMap().image.toDataURL("image/png").split(",")[1];
    });
    writeFileSync(join(root, "paisley.png"), Buffer.from(pattern, "base64"));
  }
  if (inspect) {
    const audit = JSON.parse(readFileSync(join(root, "villa.json"))).audit;
    const objects = new Map(audit.map((r) => [r.name, r]));
    let done = 0;
    for (const item of audit) {
      if (ids.length && !ids.includes(item.name)) continue;
      if (variant === "assembly" && !plan.attachments[item.name]) continue;
      const members =
        variant === "assembly"
          ? plan.attachments[item.name]
              .map((name) => objects.get(name).spans)
              .flat()
          : [];
      const encoded = await page.evaluate((row) => window.measure(row), {
        ...item,
        members,
      });
      if (errors.length) throw Error(errors.join("\n"));
      writeFileSync(
        join(dir, item.name + ".png"),
        Buffer.from(encoded, "base64"),
      );
      if (++done % 50 === 0) console.log("Inspected", done);
    }
  } else
    for (const id of ids.length ? ids : Object.keys(plan.cameras)) {
      const file = "1018-" + id.padStart(2, "0") + ".webp";
      const [w, h] = await page.evaluate(async (file) => {
        const im = new Image();
        im.src = file;
        await im.decode();
        return [im.naturalWidth, im.naturalHeight];
      }, file);
      const encoded = await page.evaluate(
        (args) => window.measure(args),
        [
          plan.cameras[id].site,
          w,
          h,
          Number(process.env.HEIGHT || 420) / h,
          +id,
        ],
      );
      writeFileSync(join(dir, id + ".png"), Buffer.from(encoded, "base64"));
      if (errors.length) throw new Error(errors.join("\n"));
      console.log(variant, id);
    }
} finally {
  await browser.close();
}
