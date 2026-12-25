// A synthetic provider for the pilot. Every navigation is intercepted
// before network access. Only the mock provider owns its sent messages.
export const origin = "https://booking.invalid";
function escaped(value) {
  return value.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll('"', "&quot;");
}

export function fixture(account) {
  const receipts = new Map();
  const site = {
    hideConfirmation: false, status: "expired", requests: 0, submissions: 0,
    events: [{
      position:1, revision:1, eventId:"browser-event-1", recordId:"browser-stay",
      reference:"browser-stay", listingId:"listing", externalUnitId:"room",
      arrival:"2027-05-03", departure:"2027-05-06", state:"confirmed",
    }],
    async route(route) {
      const request = route.request();
      const url = new URL(request.url());
      if (url.origin !== origin || request.resourceType() !== "document") return route.abort();
      site.requests++;
      const path = url.pathname;
      let body = "";
      const name = escaped(account.externalId);
      if (path === "/") {
        body = '<p>Simulation only. No credentials needed.</p><a href="/open">Open synthetic account</a>';
      } else if (path === "/open") {
        site.status = "ready";
        body = "Browser connected.";
      } else if (site.status !== "ready") {
        body = "Owner action required.";
      } else if (path === "/bookings") {
        body = '<h2>Reservations</h2>' + site.events.map(e =>
          '<p data-observation="' + escaped(JSON.stringify(e)) + '">' + escaped(e.arrival) + ' – ' + escaped(e.departure) + '</p>'
        ).join("") + '<form action="/reply" method="post"><input name="operation"><input name="reply"><button>Send reply</button></form>';
      } else if (path === "/reply" && request.method() === "POST") {
        const form = new URLSearchParams(request.postData());
        site.submissions++;
        const operation = form.get("operation");
        receipts.set(operation, { operation, account, text: form.get("reply"), thread: "pilot-thread" });
        body = "Submission received.";
      } else if (path === "/sent") {
        body = "<h2>Sent replies</h2>" + (site.hideConfirmation ? "" : Array.from(receipts.values(), r =>
          '<p data-receipt="' + escaped(JSON.stringify(r)) + '">' + escaped(r.text) + '</p>'
        ).join(""));
      } else return route.abort();
      return route.fulfill({ contentType:"text/html; charset=utf-8", body:
        '<!doctype html><title>Booking pilot</title><body data-status="' + site.status + '"><h1>Synthetic booking pilot · ' +
        name + '</h1><main data-screen="' + escaped(path.slice(1)) + '" data-channel="' + escaped(account.channel) +
        '" data-account="' + name + '">' + body + '</main></body>' });
    },
  };
  return site;
}
