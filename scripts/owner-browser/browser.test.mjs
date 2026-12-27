import { test } from "node:test";
import assert from "node:assert/strict";
import { cycle, start } from "./browser.mjs";
import { origin } from "./fixture.mjs";

test("an unpermitted channel stops before browser launch", async () => {
  await assert.rejects(start(async () => ({action:"denied"})), /No permission/);
});

test("Chrome imports once and checks a lost reply without resending", async t => {
  let checkpoint = 0, claims = 0, verified = 0, paused;
  const account = {channel:"vrbo",externalId:"Casa Maré"};
  const call = async input => {
    switch (input.action) {
      case "poll": return {account, action:"read",checkpoint};
      case "read":
        assert.equal(input.events.length, checkpoint ? 0 : 1);
        checkpoint = 1;
        return;
      case "claim": return {account, action:claims++ ? "verify" : "send", operation:"reply-1",text:"Hola, Casa Maré!"};
      case "verify":
        assert.deepEqual(input.receipt,{account,operation:"reply-1",text:"Hola, Casa Maré!",thread:"pilot-thread"});
        verified++;
        return;
      case "pause": paused=input.reason; return;
      default: assert.fail(input.action);
    }
  };
  const s = await start(call, {headless:true});
  t.after(() => s.browser.close());
  await s.page.getByRole("link").click();
  await s.page.waitForURL(origin + "/open");
  s.site.hideConfirmation=true;
  assert.equal(await cycle(s),true);
  assert.equal(verified,0);
  s.site.hideConfirmation=false;
  assert.equal(await cycle(s),true);
  assert.equal(verified,1);
  assert.equal(s.site.submissions,1);
  const requests=s.site.requests;
  await assert.rejects(cycle({...s,call:async()=>{throw new Error("offline");}}),/offline/);
  assert.equal(s.site.requests,requests);
  for (const reason of ["challenge","expired","changed"]) {
    s.site.status=reason;
    assert.equal(await cycle(s),false);
    assert.equal(paused,reason);
  }
});

test("approved offline automation returns only listing and unit IDs", async t => {
  const { importListings } = await import("./listings.mjs");
  const { mkdtemp, writeFile, rm } = await import("node:fs/promises");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const dir = await mkdtemp(join(tmpdir(),"reve-export-"));
  t.after(() => rm(dir, {recursive:true}));
  const file = join(dir,"report.html");
  const account = {channel:"vrbo", externalId:"Casa"};
  let propertyId = "villa";
  let submitted = 0;
  const call = async body => {
    if (body.action === "begin") return {account, propertyId};
    assert.deepEqual(body,{action:"import",account,propertyId,rows:[{listingId:"L",externalUnitId:"U"}]});
    submitted++;
  };
  await assert.rejects(importListings(async () => {throw new Error("Permission withdrawn")},file), /Permission withdrawn/);
  await writeFile(file,'<main data-property="casa" data-account="Casa" data-channel="vrbo"><p data-listing="L" data-unit="U">Ignored</p></main>');
  await assert.rejects(importListings(call,file), /assignment/);
  assert.equal(submitted,0);
  propertyId = "casa";
  await importListings(call,file);
  assert.equal(submitted,1);
});
