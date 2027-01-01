import assert from "node:assert/strict";
import { chromium } from "playwright";
import { existsSync, readFileSync } from "node:fs";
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
  for (const [width, height] of [
    [1440, 960],
    [390, 844],
  ]) {
    const page = await browser.newPage({
      viewport: { width, height },
      hasTouch: width === 390,
    });
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    page.on("console", (m) => {
      if (m.type() === "error") errors.push(m.text().slice(0, 100));
    });
    if (
      !process.env.SHELL_ONLY &&
      existsSync("dist/geometry-photo/comparison.json")
    ) {
      const study = JSON.parse(
        readFileSync("dist/geometry-photo/comparison.json", "utf8"),
      );
      await page.route("http://pair.localhost/**", (route) =>
        route.fulfill({
          path: "dist/geometry-photo" + new URL(route.request().url()).pathname,
        }),
      );
      assert.equal(Object.keys(study.rooms).length, 14);
      assert.deepEqual(Object.keys(study.joint.rooms), ["4", "8", "10"]);
      const layout = JSON.parse(
        readFileSync("dist/geometry-photo/layout.json", "utf8"),
      );
      const tour = JSON.parse(
        readFileSync("dist/geometry-photo/tour.json", "utf8"),
      );
      assert.equal(tour.plan, layout.revision);
      await page.goto("http://pair.localhost/plan.html?photo=4");
      await page.waitForSelector('body[data-ready="4"]');
      assert.equal(await page.locator("#photo option").count(), 14);
      assert.equal(
        await page.locator("#item option").count(),
        Object.keys(layout.footprints).length,
      );
      await page.check("#all");
      await page.check("#sizes");
      assert.equal(await page.locator(".pin").count(), 14);
      for (let i = 1; i <= 14; i++) {
        await page.selectOption("#photo", String(i));
        await page.locator("#image").evaluate((img) => img.decode());
        const key = await page.inputValue("#item");
        assert.equal(key, layout.reviews[i][0][0]);
        assert.equal(await page.locator(".chosen").count(), 1);
        assert.equal(
          await page.getAttribute("#outline", "points"),
          layout.outlines[key][i].join(" "),
        );
        assert.ok(
          await page.evaluate(() => document.body.scrollWidth <= innerWidth),
        );
      }
      const initialFrame = await page.getAttribute("#map", "viewBox");
      await page.click("#zoom");
      assert.notEqual(await page.getAttribute("#map", "viewBox"), initialFrame);
      await page.selectOption("#item", "bed2");
      assert.match(await page.innerText("#refs"), /Estimated/);
      await page.selectOption("#item", "dining.table");
      await page.locator("#refs button").first().click();
      assert.equal(await page.inputValue("#photo"), "4");
      await page.click("#tour");
      await page.waitForSelector('body[data-ready="true"]');
      assert.equal(await page.inputValue("#rooms"), "5");
      await page.click("#floorplan");
      await page.waitForSelector('body[data-ready="4"]');
      await page.goto("http://pair.localhost/tour.html");
      await page.waitForSelector('body[data-ready="true"]');
      const model = page.locator("canvas");
      const overview = await model.screenshot();
      await page.click("#plan");
      assert.notDeepEqual(await model.screenshot(), overview);
      await page.click("#roof");
      assert.equal(await page.getAttribute("#roof", "aria-pressed"), "true");
      assert.notDeepEqual(await model.screenshot(), overview);
      await page.click("#walk");
      await page.selectOption("#rooms", "6");
      const kitchen = await model.screenshot();
      assert.equal(await page.textContent("#estimate"), "Estimated layout");
      await model.press("w");
      assert.notDeepEqual(await model.screenshot(), kitchen);
      await page.getByRole("button", { name: "Step right" }).click();
      for (const [i, label] of [
        [10, "Bedroom 2"],
        [12, "Bedroom 3"],
        [15, "Barbecue"],
        [16, "Parking"],
      ]) {
        await page.selectOption("#rooms", String(i));
        assert.equal(
          await page.textContent("#estimate"),
          label + " · Estimate",
        );
        assert.match(await page.textContent("#description"), /Estimated space/);
        assert.equal(await page.locator("#photos a").count(), 0);
      }
      await page.click("#reset");
      await page.click("#labels");
      assert.ok(await page.isHidden("#pins"));
      await page.click("#labels");
      await page.locator("#pins button:visible").first().click();
      assert.notEqual(await page.inputValue("#rooms"), "0");
      const linked = new Set();
      const count = await page.locator("#rooms option").count();
      assert.equal(count, 17);
      for (let i = 1; i < count; i++) {
        await page.selectOption("#rooms", String(i));
        const photos = page.locator("#photos img");
        const sources = await photos.evaluateAll(async (imgs) =>
          Promise.all(
            imgs.map(async (img) => {
              await img.decode();
              return Number(
                new URL(img.parentElement.href).searchParams.get("photo"),
              );
            }),
          ),
        );
        if (i === 11) assert.deepEqual(sources, [11]);
        if (i === 13) assert.deepEqual(sources, [6, 14]);
        const selected = await page
          .locator("#rooms option:checked")
          .textContent();
        assert.equal(selected.includes("Estimate"), sources.length === 0);
        for (const id of sources) linked.add(id);
        assert.ok(
          await page.evaluate(() => document.body.scrollWidth <= innerWidth),
        );
      }
      assert.equal(linked.size, 14);
      await page.click("#next");
      assert.equal(await page.inputValue("#rooms"), "0");
      await page.click("#plus");
      assert.notDeepEqual(await model.screenshot(), overview);
      await page.click("#minus");
      await page.selectOption("#rooms", "8");
      await page.locator("#photos a").last().click();
      await page.waitForSelector('body[data-ready="13"]');
      await page.click("#tour");
      await page.waitForSelector('body[data-ready="true"]');
      assert.equal(await page.inputValue("#rooms"), "8");
      await page.goto("http://pair.localhost/index.html");
      await page.waitForSelector('body[data-ready="4"]');
      assert.equal(
        await page.locator("#cross tr").count(),
        study.agreement.filter((r) => r.disputed).length,
      );
      for (const variant of ["render", "joint", "assembled", "render"]) {
        const merged = variant === "assembled";
        await page.selectOption("#variant", variant);
        for (const id of [
          ...Object.keys(variant === "joint" ? study.joint.rooms : study.rooms),
          "4",
        ]) {
          await page.selectOption("#room", id);
          await page.waitForSelector('body[data-ready="' + id + '"]');
          const r = study.rooms[id];
          assert.equal(
            await page.isVisible("#localCheck"),
            !merged && id === "10",
          );
          assert.equal(
            await page.isVisible("#localFit"),
            !merged && r.fit.length > 0,
          );
          if (!merged && id === "10")
            assert.equal(
              await page.locator("#localLosses li").count(),
              r.geometryCheck.losses.length,
            );
          const joint = study.joint.rooms[id];
          const current = merged
            ? study.assembled[id]
            : variant === "joint"
              ? joint
              : r;
          assert.equal(
            await page.isDisabled('#variant option[value="joint"]'),
            !joint,
          );
          const image = variant + "-" + id + (merged ? ".webp" : ".png");
          if (joint)
            assert.equal(
              await page.locator("#losses li").count(),
              joint.losses.length,
            );
          assert.equal(await page.locator("#full").getAttribute("href"), image);
          assert.ok(
            (await page.locator("#metrics").innerText()).includes(
              current.trial.mae.toFixed(2),
            ),
          );
          assert.equal(await page.locator("#metrics article").count(), 3);
          assert.equal(
            await page.locator("#region option").count(),
            r.rows.filter((o) => o.box).length + 1,
          );
          assert.ok(await page.isHidden("#focus"));
          for (const mode of ["old", "photo", "new", "split"]) {
            await page.click("#" + mode);
            const previous =
              variant === "joint"
                ? "render-" + id + ".png"
                : "after-" + id + ".webp";
            assert.equal(
              await page.locator("#base").getAttribute("src"),
              mode === "old" ? previous : image,
            );
            assert.equal(await page.isVisible("#divider"), mode === "split");
            for (const image of ["#base", "#over"]) {
              assert.deepEqual(
                await page.locator(image).evaluate(async (img) => {
                  await img.decode();
                  return [img.naturalWidth, img.naturalHeight];
                }),
                [r.width, r.height],
              );
            }
          }
          await page.selectOption("#region", { index: 1 });
          assert.ok(await page.isVisible("#focus"));
          assert.ok(await page.isVisible("#detail"));
          const measured = current.rows.find((m) => m.interior);
          if (measured) {
            await page.selectOption("#region", String(measured.number));
            assert.ok(
              (await page.locator("#detail").innerText()).includes(
                measured.interior.after.contrast.toFixed(2),
              ),
            );
          }
          assert.ok(
            await page.evaluate(
              () => document.body.scrollWidth <= innerWidth + 1,
            ),
          );
        }
      }
      assert.deepEqual(errors, []);
    }
    if (process.env.PHOTO_ONLY) {
      assert.ok(await page.isVisible("#room"));
      await page.close();
      console.log("Checked photo study and tour", width, height);
      continue;
    }
    if (
      !process.env.SHELL_ONLY &&
      existsSync("dist/geometry-objects/study.json")
    ) {
      const study = JSON.parse(
        readFileSync("dist/geometry-objects/study.json", "utf8"),
      );
      await page.route("http://objects.localhost/**", (route) =>
        route.fulfill({
          path:
            "dist/geometry-objects" + new URL(route.request().url()).pathname,
        }),
      );
      await page.goto("http://objects.localhost/index.html");
      await page.waitForSelector('body[data-ready="9/entry.door"]');
      assert.equal(Object.keys(study.rooms).length, 14);
      for (const id of Object.keys(study.rooms)) {
        await page.selectOption("#room", id);
        await page.waitForSelector('body[data-ready^="' + id + '/"]');
        assert.equal(
          await page.locator("#piece option").count(),
          study.rows.filter((r) => r.view === id).length,
        );
        assert.ok(study.after[id] <= study.before[id]);
        assert.ok(
          await page.evaluate(
            () => document.documentElement.scrollWidth <= innerWidth,
          ),
        );
      }
      await page.selectOption("#room", "8");
      await page.selectOption("#piece", "dining.print2");
      await page.waitForSelector('body[data-ready="8/dining.print2"]');
      await page.click("#outline");
      await page.waitForSelector('body[data-ready="8/dining.print2"]');
      assert.equal(await page.getAttribute("#outline", "aria-pressed"), "true");
      await page.click("#whole");
      await page.waitForSelector('body[data-ready="8/dining.print2"]');
      assert.ok(
        await page
          .locator("canvas")
          .first()
          .evaluate((c) => c.width > 600),
      );
      await page.locator("canvas").last().click();
      await page.waitForSelector("dialog[open]");
      await page.click("#close");
      await page.selectOption("#filter", "held");
      await page.waitForSelector('#notes[data-status="held"]');
      await page.click("#next");
      assert.deepEqual(errors, []);
    }
    const stageAvailable = existsSync("dist/geometry-stages/shell/stages.json");
    if (process.env.SHELL_ONLY) assert.ok(stageAvailable);
    if (stageAvailable) {
      const stages = JSON.parse(
        readFileSync("dist/geometry-stages/shell/stages.json", "utf8"),
      );
      await page.route("http://stages.localhost/**", (route) =>
        route.fulfill({
          path:
            "dist/geometry-stages/shell" +
            new URL(route.request().url()).pathname,
        }),
      );
      await page.goto("http://stages.localhost/index.html");
      await page.waitForSelector("#agent");
      assert.match(await page.innerText("#phase"), /Structural shell/);
      assert.equal(await page.locator("#film button").count(), 14);
      const widths = await page
        .locator("#film button")
        .evaluateAll((buttons) => buttons.map((button) => button.clientWidth));
      assert.ok(Math.max(...widths) - Math.min(...widths) <= 1);
      for (let i = 1; i <= 14; i++) {
        await page
          .locator("#film button")
          .nth(i - 1)
          .click();
        await page.evaluate(() =>
          Promise.all([...document.images].map((img) => img.decode())),
        );
        assert.ok(
          await page.evaluate(
            () => document.documentElement.scrollWidth <= innerWidth,
          ),
        );
        assert.match(
          await page.innerText("#coverage"),
          /^0 uncovered shell pixels · 0 wall gaps · 0 disconnected pieces/,
        );
        const ends = stages[i].coverage?.rafterEnds;
        if (ends) {
          const summary = await page.innerText("#coverage");
          const checked = Object.keys(ends).length;
          assert.ok(summary.includes(`Both ends checked on ${checked} of `));
          const singles = Object.values(ends)
            .flatMap((pair) => Object.values(pair))
            .filter((end) => end.exposed === 1).length;
          if (singles > 1)
            assert.ok(summary.includes(`${singles} ends show one pixel each`));
          if (i === 8) assert.match(summary, /30 of 30 sloping timbers/);
        }
        const roofs = stages[i].survey?.roofComparisons ?? [];
        if (roofs.length) {
          await page.locator("#roofPanel summary").click();
          assert.equal(
            await page.locator("#roofPair option").count(),
            roofs.length,
          );
          for (const [index, row] of roofs.entries()) {
            await page.selectOption("#roofPair", String(index));
            const info = await page.innerText("#roofInfo");
            assert.ok(
              info.includes((100 * row.maximum.gap).toFixed(1) + " cm"),
            );
            const circles = page.locator("#roofCrops .projected");
            assert.equal(await circles.count(), row.sample ? 4 : 0);
            assert.equal(
              await page.locator("#roofChoice").isVisible(),
              Boolean(row.interior),
            );
            if (row.interior) {
              assert.ok(
                (await page.innerText("#roofSpot")).includes(
                  (100 * row.interior.gap).toFixed(1) + " cm",
                ),
              );
              await page.locator("#roofPeak").check();
            }
            if (row.sample) {
              assert.ok(
                (await page.innerText("#roofSpot")).includes(
                  (100 * row.sample.gap).toFixed(1) + " cm",
                ),
              );
              assert.ok(
                info.includes((100 * row.sample.gap).toFixed(1) + " cm"),
              );
              assert.ok(
                await circles.evaluateAll((nodes) =>
                  nodes.every((el) => {
                    const r = el.getBoundingClientRect(),
                      p = el.parentElement.getBoundingClientRect();
                    return (
                      r.x + r.width / 2 >= p.left &&
                      r.x + r.width / 2 < p.right &&
                      r.y + r.height / 2 >= p.top &&
                      r.y + r.height / 2 < p.bottom
                    );
                  }),
                ),
              );
            } else assert.match(info, /No common patch sampled/);
          }
          assert.ok(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          );
          await page.locator("#roofPanel summary").click();
        } else assert.ok(await page.locator("#roofPanel").isHidden());
        const calibration = stages[i].survey?.calibration;
        if (calibration?.checks.length) {
          assert.equal(
            await page.locator("#landmark option").count(),
            calibration.checks.length,
          );
          await page.locator("#calibration summary").click();
          const mark =
            calibration.checks.find((c) => c.checkOnly) ??
            calibration.checks[0];
          await page.selectOption("#landmark", mark.label);
          assert.equal(
            await page.locator("#matches .detail").count(),
            1 + mark.peers.length,
          );
          if (mark.checkOnly)
            assert.match(await page.innerText("#cameraNote"), /Held out/);
          if (i === 4) {
            await page.selectOption(
              "#landmark",
              "Office corner above shelving",
            );
            assert.match(
              await page.innerText("#cameraNote"),
              /Survey plane X = 10.435 m/,
            );
            await page.selectOption(
              "#landmark",
              "Appliance wall at return · row 415",
            );
            assert.match(
              await page.innerText("#cameraNote"),
              /Shared corner estimate/,
            );
            assert.equal(await page.locator("#matches .detail").count(), 1);
            const dots = page.locator("#matches .detail i");
            assert.equal(
              await dots.count(),
              calibration.accepted === false && calibration.candidate.length
                ? 3
                : 2,
            );
            assert.ok(
              await dots.evaluateAll((nodes) =>
                nodes.every((n) => {
                  const parent = n.parentElement.getBoundingClientRect();
                  const dot = n.getBoundingClientRect();
                  return (
                    dot.left >= parent.left &&
                    dot.right <= parent.right &&
                    dot.top >= parent.top &&
                    dot.bottom <= parent.bottom
                  );
                }),
              ),
            );
          }
          if (calibration.accepted === false)
            assert.match(await page.innerText("#returnReason"), /retained/);
          assert.ok(
            await page.evaluate(
              () => document.documentElement.scrollWidth <= innerWidth,
            ),
          );
          await page.locator("#calibration summary").click();
        }
        if (calibration?.localOnly) {
          assert.ok(calibration.hold && !calibration.accepted);
          assert.match(
            await page.innerText("#counts"),
            /pieces reviewed locally.*Scene on hold/,
          );
          assert.match(
            await page.innerText("#history"),
            /Independent photo review/,
          );
          assert.equal(stages[i].scene, undefined);
        } else if (
          calibration?.hold ||
          (await page.innerText("#coverage")).includes("Camera survey required")
        ) {
          assert.match(await page.innerText("#history"), /before fitting/);
          assert.match(await page.innerText("#counts"), /pieces on hold/);
          if (
            i === 8 &&
            stages[i].coverage.cameraErrors?.["Rear passage facing the kitchen"]
          ) {
            await page.selectOption("#trace", {
              label: "! Rear passage facing the kitchen",
            });
            assert.match(
              await page.innerText("#traceNote"),
              /incompatible verticals/,
            );
          }
        } else {
          assert.match(await page.innerText("#history"), /Round 1.*Round 2/);
        }
        if (i === 1) {
          for (const [label, count] of [
            ["Fascia below shingles", 35],
            ["Fascia above soffit", 22],
          ]) {
            await page.selectOption("#trace", { label });
            assert.equal(await page.innerText("#agent"), "photo-01/pool.eave");
            assert.ok(
              (await page.innerText("#traceNote")).includes(
                count + " of " + count + " points matched",
              ),
            );
            assert.equal(await page.locator("svg line").count(), count * 2);
          }
          await page.selectOption("#trace", {
            label: "Fascia below shingles · x430–580",
          });
          assert.match(await page.innerText("#traceNote"), /359 → 357/);
          assert.equal(await page.locator("svg line").count(), 14);
          await page.selectOption("#trace", {
            label: "Upper edge · Garden wall behind pool",
          });
          assert.equal(await page.innerText("#agent"), "photo-01/yard.wall");
          assert.match(
            await page.innerText("#traceNote"),
            /7 matched samples.*1 px/,
          );
          await page.selectOption("#trace", { label: "Terrace at facade" });
          assert.equal(await page.innerText("#agent"), "photo-01/main.floor");
          assert.match(
            await page.innerText("#traceNote"),
            /7 of 7 visible pairs.*top 1 px.*foot 2 px/,
          );
          await page.selectOption("#trace", {
            label: "Upper edge · Far roof rake",
          });
          assert.match(
            await page.innerText("#traceNote"),
            /7 matched samples.*3 px/,
          );
          assert.equal(await page.innerText("#agent"), "photo-01/pool.farRake");
          assert.match(
            await page.innerText("#connection"),
            /Trimmed underside seated on .*Bedroom roof.*Main roof/,
          );
          assert.doesNotMatch(
            await page.innerText("#coverage"),
            /0 of 1 sloping/,
          );
          await page.selectOption("#trace", "");
        }
        if (i === 12 || i === 13) {
          assert.match(
            await page.innerText("#coverage"),
            /14 of 14 sloping timbers/,
          );
          await page.selectOption("#piece", "photo-" + i + "/bedroom.rafter3");
          assert.match(
            await page.innerText("#connection"),
            /High end seated.*Low end seated.*step at miter in model 0 mm/,
          );
          await page.uncheck("#highlight");
          await page.selectOption("#trace", {
            label: "Measured edge · West hip rear",
          });
          assert.equal(
            await page.innerText("#agent"),
            "photo-" + i + "/bedroom.westHipRear",
          );
          assert.match(
            await page.innerText("#traceNote"),
            i === 12
              ? /Within tolerance.*22 matched samples.*vertical difference 3 px.*±5 px/
              : /Within tolerance.*15 matched samples.*horizontal difference 4 px.*±4 px/,
          );
          const ticks = await page
            .locator("svg line")
            .evaluateAll((lines) =>
              lines.map(
                (line) => line.getAttribute("x1") === line.getAttribute("x2"),
              ),
            );
          assert.equal(ticks.length, i === 12 ? 44 : 30);
          assert.ok(ticks.every((vertical) => vertical === (i === 13)));
          assert.equal(calibration.hold, false);
          await page.selectOption("#trace", {
            label: i === 12 ? "Left return at floor" : "Window wall at floor",
          });
          assert.match(
            await page.innerText("#traceNote"),
            i === 12
              ? /Photo → render y .*820 → 820.*785 → 789/
              : /Photo → render y .*561 → 560.*539 → 539/,
          );
          const horizontal = page.locator("svg line");
          assert.equal(await horizontal.count(), i === 12 ? 20 : 18);
          assert.ok(
            await horizontal.evaluateAll((lines) =>
              lines.every(
                (line) => line.getAttribute("y1") === line.getAttribute("y2"),
              ),
            ),
          );
          for (const [label, number] of [
            ["First rafter below hip", 1],
            [
              i === 12
                ? "Measured edge · Right rafter"
                : "Fourth rafter above bath",
              4,
            ],
          ]) {
            await page.selectOption("#trace", { label });
            assert.equal(
              await page.innerText("#agent"),
              `photo-${i}/bedroom.rafter${number}`,
            );
            assert.equal(await page.locator("svg line").count(), 22);
          }
          if (i === 12) {
            await page.selectOption("#trace", {
              label: "Sampled columns · West hip rear",
            });
            assert.match(
              await page.innerText("#traceNote"),
              /8 matched samples.*vertical difference 1 px/,
            );
            await page.selectOption("#trace", { label: "Rafters at x = 400" });
            assert.match(
              await page.innerText("#traceNote"),
              /Within tolerance.*±4 px.*245 → 243 \(-2 px\)/,
            );
            assert.equal(
              await page.innerText("#agent"),
              "photo-12/bedroom.rafter4",
            );
            await page.selectOption("#trace", {
              label: "Headwall beside the bath",
            });
            assert.match(
              await page.innerText("#traceNote"),
              /430 → 431.*423 → 424/,
            );
          }
        }
        const [crossing] = Object.keys(stages[i].survey.roofCrossings);
        if (crossing) {
          assert.match(await page.innerText("#coverage"), /roof crossing/);
          const [agent] = Object.entries(stages[i].jobs).find(
            ([, j]) => j.owner === crossing,
          );
          await page.selectOption("#piece", agent);
          assert.match(
            await page.innerText("#evidence"),
            /Roof passes through/,
          );
          await page.uncheck("#highlight");
        }
        if (i === 8) {
          for (const [label, x] of [
            ["Pier above oven", 76],
            ["Crossbeam to angled tie", 337],
            ["Tie behind dining hip", 451],
          ]) {
            await page.selectOption("#trace", { label });
            assert.ok(
              (await page.innerText("#traceNote")).includes("Render x = " + x),
            );
            await page.check("#zoom");
            assert.equal(await page.locator("svg line").count(), 2);
            await page.uncheck("#zoom");
          }
        }
        if (i === 8) {
          await page.selectOption("#trace", {
            label: "Measured edge · Rear hip rafter 1",
          });
          assert.equal(
            await page.innerText("#agent"),
            "photo-08/p08.hipRafter1",
          );
          assert.match(
            await page.innerText("#traceNote"),
            /6 matched samples.*1 px/,
          );
          assert.match(
            await page.innerText("#shape"),
            /Before trimming.*2 cuts/,
          );
          assert.equal(await page.locator("svg line").count(), 12);
          await page.selectOption("#trace", { label: "Rafters at x = 247" });
          const rows = await page
            .locator("svg line")
            .evaluateAll(
              (lines, h) =>
                lines.map((l) => Math.round((l.getAttribute("y1") * h) / 300)),
              stages[i].survey.size[1],
            );
          assert.deepEqual(rows, [200, 199]);
          await page.selectOption("#trace", {
            label: "Short east rafter above header",
          });
          assert.match(
            await page.innerText("#traceNote"),
            /Inferred 3D contact.*Render x = 335/,
          );
          await page.selectOption("#trace", {
            label: "Crossbeam below short rafter",
          });
          assert.match(
            await page.innerText("#traceNote"),
            /Inferred 3D seat.*Render y = 177/,
          );
          const seatLines = await page
            .locator("svg line")
            .evaluateAll((lines) =>
              lines.map((line) =>
                ["x", "y"].map(
                  (axis) =>
                    line.getAttribute(axis + "1") ===
                    line.getAttribute(axis + "2"),
                ),
              ),
            );
          assert.deepEqual(seatLines, [
            [true, false],
            [false, true],
          ]);
          await page.selectOption("#trace", { label: "Header above the oven" });
          assert.match(
            await page.innerText("#traceNote"),
            /9887 of 9887 pixels/,
          );
          assert.equal(
            await page.innerText("#agent"),
            "photo-08/kitchen.crossbeam",
          );
          assert.equal(await page.locator("svg line").count(), 28);
          await page.selectOption("#trace", { label: "All beam joins" });
          assert.equal(await page.locator("svg line").count(), 14);
          await page.uncheck("#zoom");
        }
        if (i === 14) {
          await page.selectOption("#trace", {
            label: "WC partition beside floor",
          });
          assert.match(await page.innerText("#traceNote"), /604 → 603/);
          assert.equal(
            await page.innerText("#agent"),
            "photo-14/bathC.cistern",
          );
          assert.equal(await page.locator("svg line").count(), 12);
          await page.selectOption("#trace", { label: "WC base beside floor" });
          assert.equal(await page.innerText("#agent"), "photo-14/bathC.plinth");
          assert.equal(await page.locator("svg line").count(), 6);
          await page.uncheck("#zoom");
        }
        if (i === 11 || i === 4) {
          await page.selectOption(
            "#piece",
            i === 11 ? "photo-11/p11.marblewall" : "photo-04/kitchen.east",
          );
          assert.match(await page.innerText("#connection"), /100% of base/);
          await page.uncheck("#highlight");
        }
        if (i === 7 || i === 10) {
          await page.selectOption("#trace", { label: "Entrance landing" });
          assert.match(await page.innerText("#agent"), /entry\.landing/);
          assert.match(
            await page.innerText("#traceNote"),
            /Within tolerance.*top 1 px.*Depth disputed/,
          );
          assert.equal(
            await page.locator("svg line").count(),
            i === 7 ? 40 : 20,
          );
          await page.selectOption("#trace", {
            label: "! Entrance landing front",
          });
          assert.match(
            await page.innerText("#traceNote"),
            /Photo 07 .*Photo 10 .*Camera ranges miss/,
          );
          assert.equal(await page.locator("svg line").count(), 2);
          await page.selectOption("#trace", "");
        }
        if (i === 7) {
          await page.selectOption("#piece", "photo-07/main.roof1");
          assert.match(
            await page.innerText("#evidence"),
            /hidden in the render.*Group coverage/,
          );
          assert.equal(
            await page.locator('svg polygon[fill="#dd640f"]').count(),
            0,
          );
          assert.match(
            await page.innerText("#shape"),
            /Before trimming.*2 cuts/,
          );
          await page.uncheck("#highlight");
          await page.selectOption("#trace", {
            label: "Measured edge · Exposed hip rafter 5",
          });
          assert.match(
            await page.innerText("#traceNote"),
            /8 matched samples.*horizontal difference 1 px/,
          );
          assert.equal(await page.locator("svg line").count(), 16);
          for (const [x, expected] of [
            [4, "81 → 82"],
            [240, "7 → 6"],
          ]) {
            await page.selectOption("#trace", { label: "Rafters at x = " + x });
            assert.ok((await page.innerText("#traceNote")).includes(expected));
          }
        }
        if (i === 9) {
          await page.selectOption("#piece", "photo-09/porch.oppositeEave");
          const path = page.locator("#connection button");
          assert.equal(await path.count(), 2);
          assert.equal(
            await path.first().getAttribute("title"),
            "photo-09/porch.oppositePier",
          );
          await path.first().click();
          assert.equal(
            await page.innerText("#agent"),
            "photo-09/porch.oppositePier",
          );
          await path.first().click();
          assert.equal(await page.innerText("#connection"), "Ground slab");
          await page.uncheck("#highlight");
        }
        if (calibration?.compromise) {
          await page.check("#sharedDepth");
          const img = page.locator('img[alt="Stage render"]');
          await img.evaluate((el) => el.decode());
          assert.equal(
            await img.getAttribute("src"),
            "compromise-" + i + ".webp",
          );
          assert.match(
            await page.innerText("#depthNote"),
            /81\.9 cm deep.*07 · 13 px.*10 · 13 px/,
          );
          assert.ok(await page.locator("#stats").isHidden());
          await page.uncheck("#sharedDepth");
          assert.equal(
            await img.getAttribute("src"),
            "independent-" + i + ".webp",
          );
          assert.ok(await page.locator("#stats").isVisible());
          await page.selectOption("#trace", "");
        }
        if (i === 4) {
          await page.selectOption("#trace", {
            label: "! Office hip beam · end at Z -4.09 m · photo 07",
          });
          assert.match(
            await page.innerText("#traceNote"),
            /32.4 px apart in this view.*835.4 mm apart in 3D/,
          );
          await page.selectOption("#trace", {
            label: "Bench shoulder above office",
          });
          assert.equal(
            await page.innerText("#agent"),
            "photo-04/p04.benchShoulder",
          );
          assert.match(
            await page.innerText("#traceNote"),
            /641 → 640.*663 → 663/,
          );
          assert.equal(await page.locator("svg line").count(), 18);
          await page.selectOption("#trace", "");
        }
        if (i === 4 || i === 7) {
          const name = i === 4 ? "Entrance lintel beam" : "Entry crossbeam";
          const peer = i === 4 ? "07" : "04";
          await page.selectOption("#trace", {
            label: `! ${name} · end at Z ${i === 4 ? "0.37" : "0.36"} m · photo ${peer}`,
          });
          assert.match(
            await page.innerText("#traceNote"),
            /Projected underside midpoint.*224.1 mm apart/,
          );
          assert.equal(await page.locator("svg line").count(), 4);
          assert.equal(
            await page.locator("svg line[stroke-dasharray]").count(),
            2,
          );
          await page.selectOption("#trace", {
            label: (i === 4 ? "Measured edge" : "Upper edge") + " · " + name,
          });
          assert.match(
            await page.innerText("#traceNote"),
            /Within tolerance.*matched samples.*difference 2 px/,
          );
          assert.equal(
            await page.locator("svg line").count(),
            i === 4 ? 28 : 24,
          );
          if (i === 4) {
            for (const [part, count] of [
              ["bench", 12],
              ["return", 10],
            ]) {
              await page.selectOption("#trace", {
                label: "Entrance tail beside " + part,
              });
              assert.match(
                await page.innerText("#traceNote"),
                /Side to underside/,
              );
              assert.equal(await page.locator("svg line").count(), 2 * count);
            }
          } else {
            for (const where of ["left", "middle", "right"]) {
              await page.selectOption("#trace", {
                label: "Entrance beam below " + where + " rafter",
              });
              assert.match(
                await page.innerText("#traceNote"),
                /Within tolerance.*Inferred 3D seat.*Render y/,
              );
            }
          }
          await page.selectOption("#trace", "");
        }
        if (i === 4 || i === 7 || i === 8) {
          const title =
            i !== 8
              ? "Bench wall turn above the entrance"
              : "Floor behind the passage";
          const option = page
            .locator("#trace option")
            .filter({ hasText: title });
          await page.selectOption("#trace", {
            label: await option.innerText(),
          });
          assert.match(
            await page.innerText("#traceNote"),
            i !== 8 ? /Photo 04 .*Photo 07/ : /Photo 08 .*Photo 10/,
          );
          assert.match(await page.innerText("#traceNote"), /Projected end/);
          if (i === 4) {
            assert.match(
              await page.innerText("#traceNote"),
              /This photo needs review.*27\.7 cm.*Shared position unresolved/,
            );
            assert.match(
              await page.innerText("#traceNote"),
              /miss by 18\.7 cm/,
            );
            assert.match(
              await page.innerText("#traceNote"),
              /14\.5 px outside the photo band/,
            );
          } else if (i === 7) {
            assert.match(
              await page.innerText("#traceNote"),
              /This photo passes .*within 1 px.*0\.68 px.*Shared position unresolved/,
            );
          }
          assert.match(
            await page.innerText("#agent"),
            i !== 8 ? /entry.benchwall/ : /kitchen.passage.floor/,
          );
          assert.equal(await page.locator("svg line").count(), 2);
          await page.selectOption("#trace", "");
        }
        if (i === 8 || i === 10) {
          await page.selectOption("#trace", {
            label: "Passage floor at row " + (i === 8 ? "594" : "550"),
          });
          assert.match(
            await page.innerText("#traceNote"),
            /Within tolerance.*behind shell.passage/,
          );
          assert.match(await page.innerText("#agent"), /kitchen.passage.floor/);
          await page.selectOption("#trace", {
            label:
              "Measured edge · " +
              (i === 8
                ? "Diagonal from transverse beam to rear wall"
                : "Rear kitchen brace"),
          });
          assert.match(await page.innerText("#agent"), /hipBrace/);
          assert.equal(
            await page.locator("svg line").count(),
            i === 8 ? 16 : 14,
          );
          const rafter = page
            .locator("#trace option")
            .filter({ hasText: "Rear rafter 6 at kitchen wall" });
          await page.selectOption("#trace", {
            label: await rafter.innerText(),
          });
          assert.match(await page.innerText("#traceNote"), /Projected end/);
          assert.match(
            await page.innerText("#agent"),
            i === 8 ? /p08\.hipRafter6/ : /p10\.hipRafter1/,
          );
          assert.equal(await page.locator("svg line").count(), 2);
          await page.selectOption("#trace", "");
          // Verify the actual WebGL capture, independently of projected SVG
          // guides. Each photo uses its own camera offset.
          const edges = await page
            .locator("figure img:first-child")
            .evaluateAll(
              (images, [x, y]) =>
                images.map((image) => {
                  const canvas = document.createElement("canvas");
                  canvas.width = 25;
                  canvas.height = 11;
                  const ctx = canvas.getContext("2d");
                  ctx.drawImage(image, x - 12, y - 5, 25, 11, 0, 0, 25, 11);
                  const pixels = ctx.getImageData(0, 0, 25, 11).data;
                  let peak = 0,
                    edge = null;
                  for (let u = 1; u < 24; u++) {
                    let gradient = 0;
                    for (let v = 0; v < 11; v++) {
                      const index = 4 * (v * 25 + u) + 2;
                      gradient += pixels[index + 4] - pixels[index - 4];
                    }
                    if (Math.abs(gradient) > peak) {
                      peak = Math.abs(gradient);
                      edge = x + u - 12;
                    }
                  }
                  return edge;
                }),
              i === 8 ? [230, 305] : [531, 345],
            );
          assert.equal(edges.length, 2);
          assert.ok(
            edges.every(Number.isInteger) && Math.abs(edges[0] - edges[1]) <= 3,
            `Photo ${i} wall edge moved from ${edges[0]} to ${edges[1]}`,
          );
        }
        if (i === 8 || i === 10) {
          await page.selectOption("#trace", {
            label: "Crossbeam to angled tie",
          });
          assert.match(
            await page.innerText("#traceNote"),
            /Estimated joint at XYZ .*Maximum underside step in model 1\.31 mm/,
          );
          const bend = stages[i].survey.edgeComparisons.find((c) => c.joint);
          if (bend) {
            const job = Object.values(stages[i].jobs).find(
              (j) => j.owner === bend.key,
            );
            await page.selectOption("#trace", {
              label:
                "! " +
                job.name +
                " · photo " +
                String(bend.photo).padStart(2, "0"),
            });
            assert.match(
              await page.innerText("#traceNote"),
              /Header bend.*mm apart in 3D/,
            );
            assert.equal(
              await page.locator("svg line[stroke-dasharray]").count(),
              2,
            );
          }
        }
        if (i === 10) {
          await page.selectOption("#trace", { label: "Header above the oven" });
          assert.match(
            await page.innerText("#traceNote"),
            /2517 of 2517 pixels/,
          );
          assert.equal(
            await page.innerText("#agent"),
            "photo-10/kitchen.crossbeam",
          );
          await page.selectOption("#trace", {
            label: "Hall tie at visible rafter 6",
          });
          assert.equal(
            await page.innerText("#agent"),
            "photo-10/p10.consoleRafter",
          );
          assert.match(
            await page.innerText("#connection"),
            /High end seated in .*Low end seated in .*No end faces visible/,
          );
          await page.locator("#connection button").first().click();
          assert.equal(await page.innerText("#agent"), "photo-10/p10.hallTie");
          await page.uncheck("#highlight");
          await page.selectOption("#trace", {
            label: "Rear passage facing the kitchen",
          });
          assert.match(await page.innerText("#traceNote"), /Shared with 08/);
          assert.equal(await page.locator("svg line").count(), 16);
        }
        if (i === 2 || i === 4) {
          // The low WC wall stands out against the parallel wall behind it.
          // The filled office window in Dining stays flush with the wall.
          const contrast = await page
            .locator('img[alt="Stage render"]')
            .evaluate(
              (img, rect) => {
                const canvas = document.createElement("canvas");
                const [, , w, h] = rect;
                canvas.width = w;
                canvas.height = h;
                const ctx = canvas.getContext("2d");
                ctx.drawImage(img, ...rect, 0, 0, w, h);
                const red = ctx
                  .getImageData(0, 0, w, h)
                  .data.filter((_, j) => j % 4 === 0);
                return Math.max(...red) - Math.min(...red);
              },
              i === 2 ? [60, 298, 90, 14] : [270, 402, 80, 96],
            );
          assert.ok(i === 2 ? contrast > 18 : contrast < 12);
        }
      }
      await page.locator('#film button[value="3"]').click();
      await page.selectOption("#trace", { label: "En suite floor strip" });
      assert.match(await page.innerText("#traceNote"), /Shared with 02/);
      assert.equal(await page.locator("svg line").count(), 18);
      const ticks = await page
        .locator("svg")
        .evaluateAll((svgs) =>
          svgs.map((svg) =>
            [...svg.querySelectorAll("line")].map((line) =>
              line.getAttribute("x1"),
            ),
          ),
        );
      assert.notDeepEqual(ticks[0], ticks[1]);
      await page.locator('#film button[value="4"]').click();
      const conflict = page
        .locator("#trace option")
        .filter({ hasText: "! Kitchen return wall · photo 07" });
      if (await conflict.count()) {
        await page.selectOption("#trace", {
          label: await conflict.innerText(),
        });
        assert.match(
          await page.innerText("#traceNote"),
          /px apart at mid-height/,
        );
        assert.equal(
          await page.locator("svg line[stroke-dasharray]").count(),
          2,
        );
      }
      await page.selectOption("#trace", { label: "Office partition rake" });
      await page.check("#zoom");
      assert.equal(await page.locator("svg line").count(), 2);
      assert.match(await page.innerText("#traceNote"), /Estimated elevation/);
      await page.fill("#blend", "45");
      assert.equal(
        await page.locator("#overlay").evaluate((img) => img.style.opacity),
        "0.45",
      );
      await page.fill("#blend", "0");
      await page.selectOption("#trace", "");
      await page.check("#walls");
      for (const svg of await page.locator("svg").all()) {
        assert.ok((await svg.locator("polygon").count()) > 0);
      }
      await page.uncheck("#walls");
      await page.selectOption("#piece", "photo-04/main.floor");
      assert.ok((await page.locator("svg polygon").count()) >= 2);
      if (await page.isEnabled("#next")) await page.click("#next");
      if (process.env.PREVIEW)
        await page.screenshot({
          path: "/tmp/stage-" + width + ".png",
          fullPage: true,
        });
      assert.deepEqual(errors, []);
      if (existsSync("dist/geometry-stages/layers.json")) {
        const layers = JSON.parse(
          readFileSync("dist/geometry-stages/layers.json", "utf8"),
        );
        await page.route("http://layers.localhost/**", (route) =>
          route.fulfill({
            path:
              "dist/geometry-stages" + new URL(route.request().url()).pathname,
          }),
        );
        await page.goto("http://layers.localhost/index.html?layer=shell");
        const frame = page.frameLocator("iframe");
        await frame.locator('#film button[value="7"]').click();
        for (const phase of Object.keys(layers)) {
          const tab = page.locator('#layers button[value="' + phase + '"]');
          await tab.click();
          await page.waitForFunction((name) => {
            const doc = document.querySelector("iframe").contentDocument;
            return (
              doc?.URL.includes("/" + name + "/") &&
              doc.querySelector("#heading")?.textContent.startsWith("07 /")
            );
          }, phase);
          const manifest = JSON.parse(
            readFileSync(
              "dist/geometry-stages/" + phase + "/stages.json",
              "utf8",
            ),
          );
          for (const [number, view] of Object.entries(manifest)) {
            await frame.locator('#film button[value="' + number + '"]').click();
            assert.equal(
              await frame.locator("#piece option").count(),
              Object.keys(view.jobs).length,
            );
            const panel = frame.locator("#issues");
            assert.equal(await panel.isVisible(), Boolean(view.deferred));
            if (view.deferred) {
              await panel.evaluate((el) => (el.open = true));
              assert.equal(
                await panel.locator("article").count(),
                Object.keys(view.deferred).length,
              );
              if (view.deferred[phase] && view.cycles?.length) {
                const log = panel.locator("article details");
                await log.locator("summary").click();
                assert.equal(
                  await log.locator("p").count(),
                  view.cycles.reduce((sum, c) => sum + 1 + c.repairs.length, 0),
                );
                await log.locator("summary").click();
              }
              const deferred = view.deferred[phase]?.pieces[0];
              if (deferred) {
                await panel.locator("button").first().click();
                assert.equal(
                  await frame.locator("#piece").inputValue(),
                  deferred.agent,
                );
              }
              await panel.evaluate((el) => (el.open = false));
            }
            assert.ok(
              await frame
                .locator("body")
                .evaluate((el) => el.scrollWidth <= el.clientWidth + 1),
            );
          }
          await frame.locator('#film button[value="7"]').click();
        }
        assert.deepEqual(errors, []);
      }
      if (
        process.env.SHELL_ONLY ||
        !existsSync(
          process.env.DRAFT
            ? "dist/geometry-draft/comparison.json"
            : "dist/geometry-first/comparison.json",
        )
      ) {
        await page.close();
        console.log("Checked stage preview", width, height);
        continue;
      }
    }
    const comparison = process.env.DRAFT ? "geometry-draft" : "geometry-first";
    await page.route("http://localhost/**", (route) =>
      route.fulfill({
        path: "dist/" + comparison + new URL(route.request().url()).pathname,
      }),
    );
    await page.goto("http://localhost/index.html");
    await page.waitForSelector("#content");
    if (process.env.PREVIEW)
      await page.screenshot({ path: "/tmp/villa-" + width + ".png" });
    assert.match(await page.locator("#heading").innerText(), /Dining/);
    assert.equal(await page.inputValue("#stages select:last-child"), "final");
    assert.match(await page.innerText("#status"), /Review blocked|Verified/);
    if (await page.isEnabled("#next")) {
      await page.click("#next");
      assert.ok(await page.isChecked("#marks"));
      assert.match(
        await page.locator("#objects option:checked").innerText(),
        /^!/,
      );
    }
    await page.selectOption("#objects", "8");
    await page.check("#marks");
    assert.ok(
      (await page.locator("figure:last-child svg polygon").count()) >= 2,
    );
    await page.uncheck("#marks");
    if (
      await page
        .locator("#stages select:first-child option[value=previous]")
        .count()
    ) {
      await page.selectOption("#stages select:first-child", "previous");
      await page
        .locator("figure:first-child img")
        .evaluate((image) => image.decode());
      await page.selectOption("#stages select:first-child", "photo");
    }
    for (let i = 1; i <= 14; i++) {
      await page
        .locator("#film button")
        .nth(i - 1)
        .click();
      assert.equal(await page.locator("figure").count(), 2);
      assert.ok((await page.locator("#objects option").count()) >= 22);
      await page.evaluate(async () =>
        Promise.all([...document.images].map((img) => img.decode())),
      );
      assert.ok(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
    }
    for (const mode of ["Split", "Overlay", "Difference", "Side by side"]) {
      await page.selectOption("#mode", mode);
      assert.equal(
        await page.locator("figure").count(),
        mode === "Side by side" ? 2 : 1,
      );
    }
    for (const key of ["existing", "independent", "reconciled", "final"]) {
      await page.selectOption("#stages select:last-child", key);
      await page.evaluate(() => document.images[1].decode());
    }
    await page.selectOption("#objects", "4");
    await page.selectOption("#measure", "1");
    await page.click("#results");
    assert.equal(
      await page
        .locator("dialog table:last-of-type")
        .last()
        .locator("tr")
        .count(),
      15,
    );
    await page.click("#close");
    await page.click("#walk");
    await page.waitForSelector("#tour canvas", { timeout: 60000 });
    const before = await page.locator("canvas").evaluate((c) => c.toDataURL());
    assert.ok(before.length > 30000);
    await page.keyboard.press("w");
    assert.notEqual(
      await page.locator("canvas").evaluate((c) => c.toDataURL()),
      before,
    );
    await page.click("#walk");
    assert.ok(await page.isVisible("#panes"));
    if (width === 1440) {
      // Verify every walkthrough entry reproduces the final capture, including the movable leaf.
      const differences = await page.evaluate(async () => {
        const { Viewer } = await import("./renderer.js");
        const data = await (await fetch("comparison.json")).json();
        const canvas = document.createElement("canvas"),
          viewer = new Viewer(canvas);
        const grid = document.createElement("canvas");
        grid.width = 80;
        grid.height = 60;
        const ctx = grid.getContext("2d", { willReadFrequently: true });
        const sample = (image) => {
          ctx.drawImage(image, 0, 0, 80, 60);
          return ctx.getImageData(0, 0, 80, 60).data;
        };
        const errors = [];
        for (const v of Object.values(data.views)) {
          const image = new Image();
          image.src = "final-" + v.photo + ".webp";
          await image.decode();
          await viewer.load(data, v, "final");
          const a = sample(image),
            b = sample(canvas);
          errors.push(
            a.reduce((sum, n, j) => sum + Math.abs(n - b[j]), 0) / a.length,
          );
        }
        viewer.renderer.dispose();
        return errors;
      });
      assert.ok(
        differences.every((d) => d < 5),
        JSON.stringify(differences),
      );
    }
    assert.deepEqual(errors, []);
    await page.close();
    console.log("Checked", width, height);
  }
} finally {
  await browser.close();
}
