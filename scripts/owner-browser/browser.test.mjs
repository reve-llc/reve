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
