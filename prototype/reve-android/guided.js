"use strict";

// Simulation state is isolated by sample account and comparison pane.
function guidedLibrary(scene) {
  const examples = {
    receipt: ["Worker", "receipt"],
    stock: ["Worker", "stock"],
    store: ["Admin", "store"],
    compare: ["Inspector", "compare"],
    decision: ["Owner", "decision"],
    configure: ["Admin", "configure"],
    audit: ["Accountant", "audit"],
    stay: ["Guest", "stay"],
    combined: ["Worker + Inspector", "all"],
    oversight: ["Owner + Admin", "all"],
    everyone: ["All workspace roles", "all"],
  };
  const [name, start] = examples[scene] || [state.role, state.page];
  const catalogs = {
    Worker: ["jobs", "claims", "chat", "receipt", "inspections", "stock"],
    Inspector: ["inspections", "findings", "chat", "compare"],
    Admin: [
      "jobs",
      "properties",
      "finance",
      "spending",
      "chat",
      "inspections",
      "profiles",
      "invitations",
      "templates",
      "store",
      "configure",
      "audit",
    ],
    Owner: [
      "properties",
      "finance",
      "spending",
      "decision",
      "chat",
      "updates",
      "inspections",
    ],
    Guest: ["stay", "trips", "ask"],
  };
  catalogs.Accountant = ["audit", ...catalogs.Admin];
  const roles =
    name === "All workspace roles"
      ? ["Worker", "Inspector", "Owner", "Admin"]
      : name.split(" + ");
  const available = [...new Set(roles.flatMap((role) => catalogs[role]))];
  const titles = {
    jobs: "Jobs",
    properties: "Homes",
    finance: "Finance",
    chat: "Chat",
    inspections: "Checks",
    findings: "Findings",
    claims: "Claims",
    spending: "Spending",
    updates: "Alerts",
    profiles: "Job profiles",
    templates: "Checklists",
    invitations: "Invite",
    receipt: "Submit receipt",
    stock: "Supplies",
    store: "Storage",
    compare: "Check terrace",
    decision: "Decide repair",
    configure: "Configure",
    audit: "Reconcile",
    stay: "Stays",
    trips: "My trips",
    ask: "Messages",
    all: "All",
    settings: "Settings",
  };
  const symbols = {
    receipt: "spending",
    stock: "checklist",
    store: "properties",
    audit: "spending",
    finance: "spending",
    claims: "spending",
    stay: "properties",
    trips: "jobs",
    ask: "chat",
    inspections: "check",
    findings: "checklist",
    all: "more",
    settings: "settings",
    decision: "check",
    compare: "checklist",
    configure: "chat",
  };
  Object.assign(icons, {
    settings:
      '<circle cx="12" cy="12" r="3"/><path d="M10 2h4l1 3 3-1 2 3-2 3 4 1v3l-4 1 2 3-2 2-3-1-1 3h-4l-1-3-3 1-2-2 2-3-4-1v-3l4-1-2-3 2-3 3 1z"/>',
    sound: '<path d="M3 9h4l5-5v16l-5-5H3zM16 8q4 4 0 8m3-11q7 7 0 14"/>',
    mic: '<rect x="9" y="2" width="6" height="13" rx="3"/><path d="M5 11a7 7 0 0 0 14 0m-7 7v4"/>',
    camera:
      '<path d="M2 7h5l2-3h6l2 3h5v13H2z"/><circle cx="12" cy="13" r="4"/>',
  });
  const key = `reve-demo-2/${name}/${root.dataset.design}/${scene}`;
  const languageKey = "reve-demo-language/" + root.dataset.design;
  let preference = localStorage.getItem(languageKey) || "system";
  const detect = () => {
    for (const tag of navigator.languages) {
      const locale = new Intl.Locale(tag);
      if (locale.language === "zh") return locale.maximize().script === "Hant" ? "zh-Hant" : "zh-Hans";
      if (previewLanguages[locale.language]) return locale.language;
    }
    return "en";
  };
  const translate = text => previewLanguages[root.lang]?.[text] ?? text;
  function languagePicker() {
    const options = { system: { name: translate("Follow system language") }, ...previewLanguages };
    return `<label><span>${translate("Language")} · <bdi>${previewLanguages[root.lang].name}</bdi></span>
      <select data-language>${Object.entries(options).map(([tag, item]) =>
        `<option value="${tag}" dir="auto" ${tag === preference ? "selected" : ""}>${item.name}</option>`).join("")}</select></label>`;
  }
  screen.addEventListener("change", event => {
    if (!event.target.matches("[data-language]")) return;
    preference = event.target.value;
    localStorage.setItem(languageKey, preference);
    render();
    screen.querySelector("[data-language]").focus();
  });
  window.addEventListener("languagechange", () => {
    if (preference === "system" && state.page === "settings") render();
  });
  const data = JSON.parse(localStorage.getItem(key) || "{}");
  data.pins ??= available.slice(0, 3);
  data.policy ??= {};
  data.saved ??= {};
  const save = () => localStorage.setItem(key, JSON.stringify(data));
  window.addEventListener("message", (event) => {
    if (event.source === parent && event.data === "reset-example") {
      localStorage.removeItem(key);
      location.reload();
    }
  });
  const action = (id, text, primary = false) =>
    `<button class="button ${primary ? "" : "secondary"}" data-demo="${id}">${text}</button>`;
  const field = (id, label, values, current) =>
    `<label>${label}<select data-field="${id}">${values.map((v) => `<option ${v === current ? "selected" : ""}>${v}</option>`).join("")}</select></label>`;
  const instruction = (text) =>
    `<h2>${text}</h2>${action("listen", icon("sound") + "Listen")}`;
  const photo = `<img class="example" src="${properties.mare.image}" alt="Casa Maré terrace overlooking the sea">`;
  const receipt = `<div class="paper"><strong>Ferretería Central</strong><p>Receipt 0180 · 21 Dec</p><hr>Latch × 1<hr><strong>Total &nbsp; 850.00 DOP</strong></div>`;
  const flows = {
    receipt: [
      "Photograph the receipt",
      "Check the amount",
      "Confirm purchase",
      "Sent for review",
    ],
    compare: [
      "Compare the terrace",
      "Record your finding",
      "Check the decision",
      "Inspection recorded",
    ],
    decision: [
      "Review the repair",
      "Confirm your decision",
      "Decision recorded",
    ],
    audit: [
      "Verify the document",
      "Match the payment",
      "Check the allocation",
      "Reconciled",
    ],
    stay: [
      "Choose a home",
      "Choose your dates",
      "Check your request",
      "Request received",
    ],
  };
  const bar = document.querySelector(".app-bar");
  const ai = configurationDemo(data, save, action, field);
  let flow, step, policy, locked;
  const defaults = {
    cancel: "Step",
    back: "Previous",
    resume: "Last saved",
    retain: "Keep",
    exit: "Locked",
    pause: "Off",
    end: "Off",
    reason: "Optional",
    approval: "None",
  };
  function settings() {
    const target = data.target ?? available.find((k) => flows[k]);
    const p = { ...defaults, ...data.policy[target] };
    return (
      heading(translate("Settings")) +
      `<div class="form">
      ${languagePicker()}
      <button class="button secondary" data-action="theme">${translate(root.dataset.theme === "dark" ? "Use light appearance" : "Use dark appearance")}</button>
      ${available.includes("configure") ? action("go:configure", translate("Configure with assistant")) : ""}
      <h2>${translate("Favorites")} · ${data.pins.length}/3</h2>
      ${[...data.pins, ...available.filter((k) => !data.pins.includes(k))]
        .map(
          (k) => `<div class="pair"><strong>${translate(titles[k])}</strong>
        ${data.pins.includes(k) ? (data.pins.indexOf(k) ? action("up:" + k, translate("Move up")) : "") + action("pin:" + k, translate("Remove")) : data.pins.length < 3 ? action("pin:" + k, translate("Add")) : ""}</div>`,
        )
        .join("")}
      ${
        target && name !== "Guest"
          ? `<h2>Workflow simulator</h2>
        ${field(
          "target",
          "Example",
          available.filter((k) => flows[k]),
          target,
        )}
        ${field("cancel", "Cancel", ["Step", "Workflow", "Disabled"], p.cancel)}
        ${field("back", "Back", ["Previous", "Disabled"], p.back)}
        ${field("exit", "Other sections", ["Locked", "Allowed"], p.exit)}
        ${field("pause", "Pause", ["Off", "Allowed"], p.pause)}
        ${field("end", "End incomplete", ["Off", "Allowed"], p.end)}
        ${field("resume", "Resume", ["Last saved", "Start over"], p.resume)}
        ${field("retain", "Progress on exit", ["Keep", "Discard"], p.retain)}
        ${field("reason", "Exit reason", ["Optional", "Required"], p.reason)}
        ${field("approval", "Exit approval", ["None", "Supervisor"], p.approval)}
        ${action("go:" + target, "Try workflow", true)}`
          : ""
      }
        ${action("reset", "Reset this example")}</div>`
    );
  }
  function content(id, s) {
    const speak = action("speak", icon("mic") + "Speak");
    const capture = action("capture", icon("camera") + "Take photo", true);
    switch (id) {
      case "receipt":
        if (step === 0)
          return (
            receipt + `<p>Fit all four corners in the frame.</p>` + capture
          );
        if (step === 1)
          return (
            receipt +
            `<p class="warning">The last digit is unclear. Check the total before continuing.</p>
          <label>Amount<input data-field="amount" inputmode="decimal" type="number" step=".01" min=".01" value="${escapeHTML(s.amount ?? "")}"></label>
          ${field("currency", "Currency", ["DOP", "USD"], s.currency)}${speak}${action("fail", "Simulate failed recognition")}`
          );
        if (step === 2)
          return `<p>Terrace latch · 1 item</p><h2>${Number(s.amount).toFixed(2)} ${s.currency || "DOP"}</h2><p>Send to Admin for review?</p>`;
        return "<p>Reimbursement is pending. Keep the original receipt.</p>";
      case "compare":
        if (!step)
          return `<strong>Reference · Terrace seating</strong>${photo}<p>Stand in the doorway. Include the sofa and railing.</p>${capture}`;
        if (step === 1)
          return (
            photo +
            field(
              "choice",
              "Condition",
              ["Ready", "Loose latch", "Missing cushion"],
              s.choice,
            ) +
            field(
              "severity",
              "Severity if returned",
              ["Minor", "Major", "Critical"],
              s.severity,
            ) +
            speak
          );
        if (step === 2)
          return `<p>${s.choice && s.choice !== "Ready" ? `Request correction · ${s.choice} · ${s.severity || "Minor"}` : "Pass inspection · Ready"}</p>`;
        return `<p>${s.choice && s.choice !== "Ready" ? "Returned to Worker. Check-in remains blocked." : "Passed. Cleaning still needs confirmation."}</p>`;
      case "decision":
        if (!step)
          return (
            photo +
            `<p>The terrace latch sticks. Replace it before the next stay.</p><h2>2,400.00 DOP</h2>${field("choice", "Your decision", ["Choose", "Approve", "Decline"], s.choice)}`
          );
        return `<p>${s.choice} · 2,400.00 DOP · Repair quote</p><p>${step === 1 ? "Tell the Admin?" : "Admin notified. No payment made."}</p>`;
      case "audit":
        if (!step)
          return (
            receipt +
            `<p>Check vendor, date and currency against bill 0180.</p>`
          );
        if (step === 1)
          return (
            receipt +
            field(
              "choice",
              "Bank debit",
              ["Choose", "TX-12 · 805.00 DOP", "TX-13 · 850.00 DOP"],
              s.choice,
            ) +
            speak
          );
        return `<p>TX-13 · 850.00 DOP</p><p>Bill 0180 · Casa Maré · 850.00 DOP</p><strong>Difference 0.00 DOP</strong>`;
      case "stay":
        if (!step)
          return (
            photo +
            "<h2>Casa Maré</h2><p>Terrace by the sea · Up to four guests · 120 USD per night</p>"
          );
        if (step === 1)
          return (
            field(
              "dates",
              "Stay",
              ["4–6 Jan · 2 nights", "8–11 Jan · 3 nights"],
              s.dates,
            ) +
            field("party", "Guests", ["1", "2", "3", "4"], s.party) +
            speak
          );
        return `${photo}<p>${s.dates || "4–6 Jan · 2 nights"} · Guests ${s.party || 1}</p><h2>${s.dates?.startsWith("8") ? 360 : 240}.00 USD</h2><p>${step === 2 ? "Request a 15-minute hold?" : "Waiting for the host. Check My trips in this browser."} No payment taken.</p>`;
    }
  }
  function guided(id) {
    const s = (data.saved[id] ??= { step: 0 });
    policy = { ...defaults, ...data.policy[id] };
    flow = flows[id];
    step = s.step;
    const last = step === flow.length - 1;
    locked = !last && (policy.exit === "Locked" || !!s.block);
    data.current = last ? null : id;
    save();
    walkActions.hidden = false;
    walkActions.innerHTML = `${!last && !s.block && step && policy.back === "Previous" ? action("back", id === "receipt" && step === 1 ? "Retake" : "Back") : ""}
      <strong>${step + 1} of ${flow.length}</strong>
      ${last ? action("done", "Done", true) : s.block ? "" : !step && ["receipt", "compare"].includes(id) ? "" : action("next", step === flow.length - 2 ? "Confirm" : "Next", true)}
      ${!last && !s.block && policy.cancel !== "Disabled" ? action("cancel", "Cancel") : ""}`;
    let body = content(id, s);
    if (s.block)
      body = `<p class="warning">${escapeHTML(s.block)}</p>${action("release", "Simulate supervisor release")}`;
    else if (s.failure)
      body = `<p role="alert" class="warning">${s.failure}</p>${action("retry", "Try again")}`;
    else if (!last)
      body += `<details><summary>Help and interruptions</summary><div class="form">
       ${action("block", "Report a blocker")}${action("interrupt", "Interrupt and reopen")}
       ${action("offline", "Lose connection")}${step === 0 ? action("deny", "Deny permission") : ""}
       ${field("why", "Reason", ["Choose", "No access", "Need assistance"], s.why)}
       ${policy.pause === "Allowed" ? action("pause", "Pause") : ""}${policy.end === "Allowed" ? action("end", "End incomplete") : ""}</div></details>`;
    return `<div class="guided form"><p class="subtle">Casa Maré · ${name === "Guest" ? "Demo stay" : titles[id]}</p>
      ${instruction(flow[step])}${body}<p role="status" id="feedback"></p></div>`;
  }
  function go(id) {
    if (
      data.current &&
      data.current !== id &&
      data.saved[data.current] &&
      !data.saved[data.current].block
    ) {
      if (data.policy[data.current]?.retain === "Discard")
        delete data.saved[data.current];
      data.current = null;
      save();
    }
    state.role = roles.find((r) => catalogs[r].includes(id)) || roles[0];
    if (state.role === "Accountant") state.role = "Admin";
    if (id === "inspections" && roles.includes("Inspector"))
      state.role = "Inspector";
    if (
      id === "inspections" &&
      roles.includes("Worker") &&
      check.result === "Returned"
    )
      state.role = "Worker";
    openPage(id, "", true);
  }
  function feedback(text) {
    document.querySelector("#feedback").textContent = text;
  }
  function change(event) {
    const k = event.target.dataset.field,
      v = event.target.value;
    if (!k) return;
    if (state.page === "settings") {
      if (k === "target") data.target = v;
      else
        (data.policy[data.target ?? available.find((k) => flows[k])] ??= {})[
          k
        ] = v;
      save();
      render();
    } else if (state.page === "configure") ai.change(k, v);
    else if (data.saved[state.page]) {
      data.saved[state.page][k] = v;
      save();
    }
  }
  document.addEventListener("input", change);
  document.addEventListener("click", (e) => {
    const button = e.target.closest("[data-demo]");
    if (!button) return;
    const [cmd, k] = button.dataset.demo.split(":");
    const id = state.page,
      s = data.saved[id];
    if (cmd === "stock") {
      if (k === "except") supplies.reason = screen.querySelector("input").value.trim();
      if (k === "except" && !supplies.reason) return message("Enter a reason.");
      if (k === "open" && supplies.change && (!supplies.reported || +supplies.reported < 0 || !supplies.reason)) return message("Enter the balance and explanation.");
      if (k === "counted" && [supplies.paper,supplies.spoons].some(v => v === "" || !Number.isInteger(+v) || +v < 0)) return message("Check both quantities.");
      if (["step","buy"].includes(k)) supplies[k]++;
      else supplies[k] = true;
      save();
      render();
      return;
    }
    if (cmd === "reset") {
      localStorage.removeItem(key);
      return location.reload();
    }
    if (cmd === "walk-block") {
      screen.innerHTML =
        '<div class="form"><h2>Supervisor notified</h2><p>Access blocked. This visit stays incomplete.</p>' +
        action("walk-release", "Simulate supervisor release") +
        "</div>";
      walkActions.innerHTML = "<strong>Blocked</strong>";
      return;
    }
    if (cmd === "walk-release") return go("all");
    if (cmd === "go")
      return locked ? message("Finish this step or report a blocker.") : go(k);
    if (cmd === "listen")
      return feedback(
        "Playing example · " +
          document
            .querySelector("#screen")
            .innerText.split("Listen")
            .join(" ")
            .slice(0, 245),
      );
    if (cmd === "pin")
      data.pins = data.pins.includes(k)
        ? data.pins.filter((p) => p !== k)
        : [...data.pins, k];
    else if (cmd === "up") {
      const i = data.pins.indexOf(k);
      data.pins.splice(i, 1);
      data.pins.splice(i - 1, 0, k);
    } else if (id === "configure") return ai.run(cmd, k);
    else if (cmd === "send" || cmd === "dictate") {
      const input = screen.querySelector("input");
      if (cmd === "dictate") {
        input.value = "Can we arrive at noon?";
        return;
      }
      if (input.value.trim()) data.question = input.value.trim();
    } else if (cmd === "interrupt") return location.reload();
    else if (cmd === "fail")
      return feedback(
        "Couldn’t hear the total. Say it again or enter the amount.",
      );
    else if (cmd === "speak") {
      Object.assign(
        s,
        {
          receipt: { amount: "850", currency: "DOP" },
          compare: { choice: "Loose latch" },
          audit: { choice: "TX-13 · 850.00 DOP" },
          stay: { party: "2" },
        }[id],
      );
    } else if (cmd === "offline")
      s.failure = "Offline. This step is saved. Reconnect to continue.";
    else if (cmd === "deny")
      s.failure =
        "Camera permission denied. Allow access in device settings and retry.";
    else if (cmd === "retry") delete s.failure;
    else if (cmd === "block") {
      s.block = "Access blocked. Supervisor notified.";
      s.exit = "release";
    } else if (cmd === "release") {
      delete s.block;
      if (s.exit) {
        const exit = s.exit;
        delete s.exit;
        return leave(id, exit);
      }
    } else if (cmd === "back") s.step--;
    else if (cmd === "cancel" && policy.cancel === "Step") {
      // Cancel only the unconfirmed input. A prior accepted amount or
      // decision must survive cancellation of the confirmation screen.
      if (step === flow.length - 2) s.step--;
      else if (step > 0 || id === "decision") data.saved[id] = { step };
      else delete s.failure;
    } else if (["cancel", "pause", "end", "done"].includes(cmd)) {
      if (
        cmd !== "done" &&
        policy.reason === "Required" &&
        (!s.why || s.why === "Choose")
      )
        return feedback("Select a reason under Help and interruptions.");
      if (cmd !== "done" && policy.approval === "Supervisor") {
        s.exit = cmd;
        s.block = "Waiting for your supervisor to approve this exit.";
      } else return leave(id, cmd);
    } else if (cmd === "next" || cmd === "capture") {
      if (s.failure) return feedback("Retry this step first.");
      if (
        id === "receipt" &&
        step === 1 &&
        (!Number.isFinite(Number(s.amount)) ||
          Number(s.amount) <= 0 ||
          !/^\d+(\.\d{1,2})?$/.test(s.amount))
      )
        return feedback(
          "Enter a positive amount with up to two decimal places.",
        );
      if (id === "decision" && !step && (!s.choice || s.choice === "Choose"))
        return feedback("Choose Approve or Decline.");
      if (id === "audit" && step === 1 && !s.choice?.includes("TX-13"))
        return feedback("Unmatched debit. Check the amount before posting.");
      s.step++;
      if (id === "stay" && s.step === 3)
        data.trip = s.dates || "4–6 Jan · 2 nights";
    } else return;
    save();
    render();
    positionScreen();
  });
  function leave(id, cmd) {
    data.current = null;
    if (cmd === "done" || cmd === "end" || policy.retain === "Discard")
      delete data.saved[id];
    save();
    go("all");
    if (cmd === "end") message("Ended incomplete.");
  }
  const supplies = data.saved.stock ??= { paper: 2, spoons: 7, step: 0, buy: 0 };
  function stockPage(admin) {
    const s = supplies;
    const meta = heading(admin ? "Storage" : "Supplies", "Casa Maré · Simulated visit");
    const form = html => meta + '<div class="form">' + html + '</div>';
    if (admin) return form(
      '<h2>Bathroom · Toilet paper</h2><p>Expected 6 · Found 2 · Central storage has 4 rolls</p>' +
      '<p>Strict deadline · 15:00</p>' +
      (s.assigned ? '<p>Assigned to Alex Rivera · Awaiting start</p>' : action("stock:assigned", "Assign 4 rolls to Alex", true)) +
      '<h2>Kitchen · Spoons</h2><p>Expected 8 · Found 7 · Buy 1</p>' +
      (s.except ? '<p>Admin exception recorded · Still missing 1 spoon</p>' :
        '<p class="warning">Guest readiness on hold</p><label>Reason<input data-field="reason"></label>' + action("stock:except", "Allow readiness")));
    if (!s.open) return form('<h2>Start your working day</h2><p>Expected pocket money</p><h2>3,500.00 DOP</h2>' +
      (s.change ? '<label>Reported DOP<input data-field="reported" type="number" min="0" step=".01"></label><label>Explanation<input data-field="reason"></label>' + action("stock:open","Report balance",true) :
        action("stock:open","Confirm amount",true) + action("stock:change","Enter different amount")));
    if (!s.counted) return form('<h2>Count supplies</h2>' +
      '<label>Toilet paper · Expected 6<input type="number" min="0" data-field="paper" value="'+escapeHTML(s.paper)+'"></label>' +
      '<label>Spoons · Expected 8<input type="number" min="0" data-field="spoons" value="'+escapeHTML(s.spoons)+'"></label>' + action("stock:counted","Confirm count",true));
    const steps = ["Claim", "Start work", "Collect", "In transit", "Confirm delivery", "Confirm placement"];
    const purchase = ["Claim", "Start work", "Simulate card purchase · 22.00 DOP", "Simulate Owner approval", "Collect", "In transit", "Deliver and place"];
    function line(key, title, count, actions) {
      if (count <= 0) return "";
      const index = s[key];
      return '<h2>'+title+' × '+count+'</h2>' + (index === actions.length ? '<p>Placed</p>' :
        '<p>'+(index ? 'My work' : 'Available work')+'</p>' + action("stock:"+key, actions[index],true));
    }
    return form(line("step","Toilet paper · Central storage",6-s.paper,steps) +
      line("buy","Spoons · Kitchen",8-s.spoons,purchase) || "<p>Nothing missing.</p>");
  }
  Object.assign(renderers, {
    stock: () => stockPage(false),
    store: () => stockPage(true),
    all: () =>
      heading(translate("All"), name) +
      `<div class="form">${available.map((k) => action("go:" + k, `${icon(symbols[k] || k)}${translate(titles[k])}${data.saved[k] ? " · Resume" : ""}`)).join("")}</div>`,
    settings,
    configure: ai.view,
    trips: () =>
      heading("My trips") +
      `<p>${data.trip ? "Casa Maré · " + data.trip + " · Pending" : "No stays requested."}</p>`,
    ask: () =>
      heading("Messages") +
      `<div class="form"><strong>Casa Maré · Host</strong><p>${escapeHTML(data.question || "Ask about your stay.")}</p><label>Message<input></label>${action("dictate", "Speak")}${action("send", "Send", true)}</div>`,
  });
  for (const id in flows) renderers[id] = () => guided(id);
  function before() {
    root.lang = previewLanguages[preference] ? preference : detect();
    root.dir = root.lang === "ar" ? "rtl" : "ltr";
    locked = false;
  }
  function after() {
    bar.hidden = !walkActions.hidden;
    navigation.hidden = false;
    navigation.innerHTML = [...data.pins, "all", "settings"]
      .map(
        (k) =>
          `<button class="nav-item" data-demo="go:${k}" ${locked ? "disabled" : ""} ${state.page === k ? 'aria-current="page"' : ""}><span class="nav-icon">${icon(symbols[k] || k)}</span>${translate(titles[k])}</button>`,
      )
      .join("");
    if (
      state.page === "job" &&
      state.detail === "clean" &&
      state.role === "Worker"
    ) {
      const complete = jobs.find((j) => j.id === "clean").status === "done";
      data.walk = complete
        ? null
        : {
            ...walk,
            phase: walk.phase === "recording" ? "camera" : walk.phase,
          };
      save();
      if (!complete) {
        navigation
          .querySelectorAll("button")
          .forEach((b) => (b.disabled = true));
        walkActions.querySelector('[data-action="back"]')?.remove();
        screen.insertAdjacentHTML(
          "beforeend",
          action("walk-block", "Report a blocker"),
        );
      }
    }
    if (state.page === "profiles")
      screen.insertAdjacentHTML(
        "afterbegin",
        action("go:configure", "Configure schedule"),
      );
  }
  function init() {
    if (
      data.current &&
      data.policy[data.current]?.resume === "Start over" &&
      !data.saved[data.current]?.block
    )
      data.saved[data.current] = { step: 0 };
    if (data.walk && scene === "worker") Object.assign(walk, data.walk);
    if (data.current || examples[scene]) go(data.current || start);
    else render();
  }
  return { before, after, init };
}
