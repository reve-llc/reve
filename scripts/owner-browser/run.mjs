import { importListings } from "./listings.mjs";
import { run } from "./browser.mjs";
import { createInterface } from "node:readline/promises";

async function main() {
  const [server, connection, report] = process.argv.slice(2);
  const url = new URL(server);
  if (server !== url.origin || !/^[a-f0-9-]{36}$/.test(connection) ||
      !(url.protocol === "https:" || (url.protocol === "http:" && url.hostname === "127.0.0.1"))) {
    throw new Error("Invalid pairing destination");
  }
  if (!process.stdin.isTTY) throw new Error("Pair in an interactive terminal");
  console.log("Pair with your trusted Reve server at " + url.origin);
  process.stdout.write("Private pairing key (hidden): ");
  const prompt = createInterface({ input:process.stdin, terminal:true });
  const secret = await prompt.question("");
  prompt.close();
  console.log();
  const route = report ? "listing-export" : "browser";
  const call = async payload => {
    try {
      const response = await fetch(url.origin + "/api/v1/booking/" + route + "/" + connection, {
        method:"POST", redirect:"error", signal:AbortSignal.timeout(10000),
        headers: { "Content-Type":"application/json", Authorization:"Bearer " + secret },
        body:JSON.stringify(payload),
      });
      if (!response.ok) throw new Error();
      return await response.json();
    } catch {
      throw new Error("offline");
    }
  };
  if (report) {
    const { imported } = await importListings(call, report);
    console.log(imported + " new listing IDs awaiting Admin review. Refresh Booking accounts.");
  } else {
    await run(call);
  }
}
main().catch(() => {
  console.error("Browser stopped. Check the server address, pairing and browser status in Reve.");
  process.exitCode = 1;
});
