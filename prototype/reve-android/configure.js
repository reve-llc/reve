"use strict";
function configurationDemo(data, save, action, field) {
  const original = "Schedule cleaning two hours after checkout.";
  const now = "Start cleaning immediately after checkout.";
  const history = (data.history ??= [
    {
      request: original,
      summary: "Cleaning · +2 hours",
      scope: "System",
      author: "Lucía",
      date: "2026-12-21",
      status: "Active",
      decision: "Approved by Lucía",
      offset: 120,
    },
  ]);
  const scopes = [
    "System",
    "Profile · Coastal",
    "Property · Casa Maré",
    "Workflow · Turnover",
    "Role · Worker",
    "Personal",
  ];
  const e = escapeHTML;
  let draft,
    previous,
    mode,
    detail,
    search = "",
    approvals = [];
  function change(key, value) {
    if (key === "search") {
      search = value;
      screen
        .querySelectorAll("[data-record]")
        .forEach(
          (node) =>
            (node.hidden = !node.textContent
              .toLowerCase()
              .includes(value.toLowerCase())),
        );
    } else {
      data[key] = value;
      save();
    }
  }
  function view() {
    let body = "";
    if (detail !== undefined) {
      const item = history[detail];
      body = `<h2>Request #${detail + 1} · ${item.status}</h2><p>${e(item.request)}</p>
        <p>${e(item.summary)} · ${e(item.scope)}</p><p>${item.author} · ${item.date} · ${item.offset} min</p>
        <p>${e(item.decision)}</p>${item.source != null ? action("record:" + item.source, "Restored from #" + (item.source + 1)) : ""}${item.parent != null ? action("record:" + item.parent, "Earlier request #" + (item.parent + 1)) : ""}
        ${history.map((h, i) => (h.parent === detail ? action("record:" + i, "Later request #" + (i + 1)) : "")).join("")}
        ${!draft && ["Outdated", "Superseded"].includes(item.status) ? action("restore:" + detail, "Restore this version") : ""}${action("close", "Back to conversation")}`;
    } else if (draft) {
      const old = history[previous];
      body = `${old ? `<section class="warning"><strong>You previously asked</strong><p>${e(old.request)}</p>${action("record:" + previous, "Open original #" + (previous + 1))}</section>` : ""}
        <strong>You are now asking</strong><p>${e(draft.request)}</p>
        <p>${e(draft.summary)} · ${e(draft.scope)}</p>`;
      if (mode === "conflict")
        body +=
          action("keep", "Keep previous") +
          action("replace", "Replace") +
          (old.scope === scopes[2]
            ? ""
            : action("exception", "Make a Casa Maré exception"));
      else if (mode === "restore")
        body +=
          action("once", "Apply once") +
          action("permanent", "Restore permanently");
      else {
        const required = reviewers();
        const next = required.find((p) => !approvals.includes(p));
        body +=
          `<p>${mode === "once" ? "Only the next checkout changes." : mode === "exception" ? "Other homes keep their schedule." : "Future checkouts will use this schedule."}</p>` +
          (next
            ? action("approve", "Simulate approval · " + next)
            : action("apply", "Confirm " + mode, true));
      }
      body += action("modify", "Modify request") + action("discard", "Cancel");
    } else {
      body = `<h2>When should cleaning start?</h2>
      <p>Turnover · Casa Maré</p>
      <p>Current schedule · ${e(history.findLast((h) => h.status === "Active" && h.scope === scopes[2])?.summary ?? history.findLast((h) => h.status === "Active" && h.scope === "System")?.summary ?? "No instruction")}</p>${field("scope", "Change for", scopes, data.scope)}
      ${field("rule", "Conflict approval", ["Person editing", "Original author", "Designated approver", "Supervisor", "Joint"], data.rule)}
      <label>Message<input id="prompt" placeholder="Start immediately after checkout"></label>
      <div class="pair">${action("voice", icon("mic") + "Speak")}${action("send", "Send", true)}</div>
      ${action("example", "Start immediately")}${action("sunday", "Two hours later except Sundays")}
      <h2>Instructions</h2><label>Search history<input data-field="search" type="search"></label>
      ${history
        .map(
          (h, i) =>
            `<div data-record><strong>${h.status} · ${e(h.scope)}</strong><p>${e(h.request)}</p>${action("record:" + i, `Request #${i + 1} · ${h.author}`)}</div>`,
        )
        .reverse()
        .join("")}`;
    }
    return (
      heading("Configure", "Simulated assistant · Admin") +
      `<div class="form guided">${body}${action("listen", icon("sound") + "Listen")}<p role="status" id="feedback"></p></div>`
    );
  }
  function reviewers() {
    if (previous == null) return [];
    return (
      {
        "Original author": [history[previous].author],
        Joint: [history[previous].author, "Supervisor"],
        Supervisor: ["Supervisor"],
        "Designated approver": ["Marta"],
      }[data.rule] || []
    );
  }
  function run(cmd, k) {
    let edit = "",
      notice = "";
    const input = screen.querySelector("#prompt");
    if (cmd === "voice") {
      input.value = now;
      return;
    }
    if (cmd === "record") detail = Number(k);
    if (cmd === "close") detail = undefined;
    if (["send", "example", "sunday", "restore"].includes(cmd)) {
      const request =
        cmd === "example"
          ? now
          : cmd === "sunday"
            ? "Always schedule cleaning two hours after checkout, except on Sundays."
            : input?.value.trim() || "";
      if (/restore|revert|undo/i.test(request)) {
        k = history.findLastIndex(
          (h) =>
            ["Outdated", "Superseded"].includes(h.status) &&
            h.scope === (data.scope || "System"),
        );
        if (k < 0) return message("No earlier schedule for this scope.");
        cmd = "restore";
      }
      detail = undefined;
      const offset = /immediate|right away/i.test(request)
        ? 0
        : /two hours|2 hours/i.test(request)
          ? 120
          : null;
      if (cmd !== "restore" && offset === null)
        return message(
          "For this demo choose immediately or two hours after checkout.",
        );
      const scope =
        cmd === "restore" ? history[k].scope : data.scope || "System";
      draft =
        cmd === "restore"
          ? {
              ...history[k],
              request: `Restore #${Number(k) + 1} · ${history[k].request}`,
              source: Number(k),
            }
          : {
              scope,
              request,
              offset,
              summary: `Cleaning · ${offset ? "+2 hours" : "at checkout"}${/sunday/i.test(request) ? " · skip Sundays" : ""}`,
            };
      previous = history.findLastIndex(
        (h) => h.status === "Active" && h.scope === scope,
      );
      if (previous < 0)
        previous = history.findLastIndex(
          (h) => h.status === "Active" && h.scope === "System",
        );
      if (previous < 0) previous = undefined;
      mode =
        cmd === "restore"
          ? "restore"
          : previous != null && history[previous].summary !== draft.summary
            ? "conflict"
            : "save";
      approvals = [];
    }
    if (cmd === "modify") edit = draft.request;
    if (["modify", "discard", "keep"].includes(cmd)) {
      if (cmd === "keep") {
        history.push({
          ...draft,
          author: "Alex",
          date: new Date().toISOString().slice(0, 10),
          parent: previous,
          status: "Kept previous",
          decision:
            "Alex kept request #" + (previous + 1) + ". No change applied.",
        });
        save();
      }
      draft = null;
    }
    if (["replace", "exception", "once", "permanent"].includes(cmd)) {
      mode = cmd;
      if (mode === "exception") {
        draft.scope = scopes[2];
        const existing = history.findLastIndex(
          (h) => h.scope === draft.scope && h.status === "Active",
        );
        if (existing >= 0 && existing !== previous) {
          previous = existing;
          mode = "conflict";
        }
      }
    }
    if (cmd === "approve")
      approvals.push(reviewers().find((p) => !approvals.includes(p)));
    if (cmd === "apply") {
      if (mode !== "once") {
        history.forEach((h, i) => {
          if (h.status === "Active" && h.scope === draft.scope) {
            h.status = mode === "replace" ? "Outdated" : "Superseded";
            history.forEach((child) => {
              if (child.parent === i && child.exception)
                child.status = "Outdated";
            });
          }
        });
      }
      history.push({
        ...draft,
        parent: previous,
        exception: mode === "exception",
        author: "Alex",
        date: new Date().toISOString().slice(0, 10),
        status: mode === "once" ? "Applied once" : "Active",
        decision: `${mode} · Approved by ${["Alex", ...approvals].join(", ")}`,
      });
      draft = null;
      save();
      notice = "Schedule recorded in history.";
    }
    render();
    positionScreen();
    if (edit) screen.querySelector("#prompt").value = edit;
    if (notice) message(notice);
  }
  return { view, run, change };
}
