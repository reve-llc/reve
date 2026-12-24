"use strict";

const icons = {
  down: '<path d="m6 9 6 6 6-6"/>',
  next: '<path d="m9 6 6 6-6 6"/>',
  back: '<path d="M19 12H5m7-7-7 7 7 7"/>',
  arrow: '<path d="M5 12h14m-7-7 7 7-7 7"/>',
  jobs: '<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M16 3v4M8 3v4M3 10h18m-13 5h2m4 0h2"/>',
  properties: '<path d="m3 10 9-7 9 7v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1Zm6 11v-6h6v6"/>',
  chat: '<path d="M21 11.5a8.4 8.4 0 0 1-.9 3.8 8.5 8.5 0 0 1-7.6 4.7 8.4 8.4 0 0 1-3.8-.9L3 21l1.9-5.7a8.4 8.4 0 0 1-.9-3.8 8.5 8.5 0 0 1 4.7-7.6 8.4 8.4 0 0 1 3.8-.9h.5a8.5 8.5 0 0 1 8 8zM8 11h8"/>',
  more: '<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>',
  bell: '<path d="M18 8a6 6 0 0 0-12 0c0 7-3 7-3 9h18c0-2-3-2-3-9m-8 12a2 2 0 0 0 4 0"/>',
  check: '<path d="m5 12 5 5L20 7"/>',
  active: '<circle cx="12" cy="12" r="8"/><path d="M12 8v4l3 2"/>',
  scheduled: '<circle cx="12" cy="12" r="7"/>',
  blocked: '<rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 1 1 8 0v3m-4 4v3"/>',
  spending: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M3 10h18m-13 5h3"/>',
  invitation: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m3 7 9 6 9-6"/>',
  checklist: '<path d="M8 4H5v17h14V4h-3m-8 0V2h8v4H8zm1 10 2 2 4-4"/>',
};
const icon = (name, size = 21) => `<svg aria-hidden="true" width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">${icons[name]}</svg>`;

const properties = {
  mare: { name: "Casa Maré", image: "assets/listing-mare-720.avif", access: "Sign in with the concierge. Collect and return the unit key at the desk." },
  villa: { name: "Villa Jacaranda", image: "assets/listing-jacaranda-720.avif", access: "Use the front gate and the lockbox. Confirm the lockbox is closed before leaving." },
};
const jobs = [
  { id: "checkout", property: "mare", title: "Guest checkout", time: "10:00", status: "done", assignee: "Lucía Vega" },
  { id: "clean", property: "mare", title: "Turnover cleaning", time: "11:30", status: "active", assignee: "Alex Rivera" },
  { id: "lockbox", kind:"Task", instructions:"Check that the spare key is inside and the lockbox closes securely.", property: "villa", title: "Lockbox check", time: "14:30", status: "scheduled", assignee: "Alex Rivera" },
  { id: "checkin", property: "mare", title: "Staffed check-in", time: "15:00", status: "blocked", assignee: "Alex Rivera" },
];
const labels = { done: "Complete", active: "In progress", scheduled: "Scheduled", blocked: "Blocked", ready: "Ready" };
const checklist = ["Terrace seating", "Terrace view"];
const walk = { step: 0, phase: "guide" };
const requests = [
  { id: "lock", property: "villa", title: "Replace lockbox latch", amount: "RD$2,400", status: "Pending", note: "The latch sticks when the cover closes. Replace it before the next arrival." },
];
const threads = [
  { id:"inspection", title:"Casa Maré · Turnover", category:"Inspection", messages:[{from:"Admin",text:"Please check the terrace latch."}] },
  { id: "job-clean", job: "clean", title: "Casa Maré turnover", category: "Job chat", messages: [{ from: "Lucía Vega", text: "Checkout is complete. The concierge has the key." }] },
  { id: "property-villa", title: "Villa Jacaranda", category: "Property chat", messages: [{ from: "Lucía Vega", text: "The replacement latch is available this afternoon." }] },
];

function openThread(id) {
  const existing = threads.find(thread => thread.id === id);
  if (existing) return existing;
  const isJob = id.startsWith("job-");
  const job = isJob ? jobs.find(item => item.id === id.slice(4)) : null;
  const property = properties[job ? job.property : id.slice("property-".length)];
  const thread = { id, job: job?.id, title: job ? `${job.title} · ${property.name}` : property.name,
    category: isJob ? "Job chat" : "Property chat", messages: [] };
  threads.push(thread);
  return thread;
}
const sections = {
  Admin: [["jobs", "Jobs", "jobs"], ["properties", "Properties", "properties"], ["finance","Finance","spending"], ["chat", "Chat", "chat"], ["more", "More", "more"]],
  Owner: [["properties", "Properties", "properties"], ["finance","Finance","spending"], ["spending", "Approvals", "check"], ["chat", "Chat", "chat"], ["more", "More", "more"]],
  Inspector: [["inspections","Inspections","check"],["findings","Findings","checklist"],["chat","Chat","chat"],["more","More","more"]],
  Worker: [["jobs", "My jobs", "jobs"], ["claims","Claims","spending"], ["chat", "Chat", "chat"], ["more", "More", "more"]],
};
const roleDescriptions = { Inspector: "Verify assigned work", Admin: "Coordinate jobs and properties", Owner: "Review activity and spending", Worker: "Complete assigned work" };
const screen = document.querySelector("#screen");
const walkActions = document.querySelector(".walk-actions");
const pageTitle = document.querySelector("#page-title");
const navigation = document.querySelector("#navigation");
const notice = document.querySelector("#notice");

const state = { role: "Admin", page: "jobs", detail: "", property: "all", attention: false, trail: [] };
let noticeTimer;

function escapeHTML(value) {
  return String(value).replace(/[&<>"']/g, (character) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[character]);
}

function statusIcon(state) {
  return state === "done" || state === "ready" ? "check" : state;
}

function status(job, flagged = false) {
  const symbol = statusIcon(job.status);
  return `<span class="status status--${job.status} ${flagged ? "status-label" : ""}">${icon(symbol, 15)}${labels[job.status]}</span>`;
}

function heading(title, supporting = "", action = "") {
  pageTitle.textContent = title;
  if (!supporting && !action) return "";
  return `<div class="screen-header">${supporting ? `<p>${escapeHTML(supporting)}</p>` : ""}${action}</div>`;
}

function link(label, page, detail = "", className = "detail-link", symbol = "arrow") {
  return `<button type="button" class="${className}" data-page="${page}" data-detail="${detail}">${escapeHTML(label)}${symbol ? icon(symbol, 18) : ""}</button>`;
}

function backButton() {
  return `<button class="detail-link back" data-action="back">${icon("back", 18)}Back</button>`;
}

function row({ title, meta = "", figure, symbol, page, detail, time }) {
  return `<li class="entry">
    <button class="entry-button" data-page="${page}" data-detail="${detail}">
      ${time ? `<span class="entry-time">${escapeHTML(time)}</span>` : `<span class="entry-icon">${icon(symbol, 18)}</span>`}
      <span class="entry-info"><strong>${escapeHTML(title)}</strong><span class="entry-meta">${escapeHTML(meta)}${figure ?? ""}</span></span>
      ${icon("next", 16)}
    </button>
  </li>`;
}

function jobRow(job) {
  return row({ title: job.title, meta: properties[job.property].name,
    figure: status(job), page: "job", detail: job.id, time: job.time });
}

function openJobs() {
  return jobs.filter(job => state.role !== "Worker" || job.assignee === "Alex Rivera")
    .sort((a, b) => a.time.localeCompare(b.time));
}

function handoverPage() {
  const ordered = ["checkout", "clean", "checkin"].map(id => jobs.find(job => job.id === id));
  const arrival = ordered.at(-1);
  const blocked = arrival.status === "blocked";
  const canOpen = job => job.id !== "checkin" && (state.role !== "Worker" || job.assignee === "Alex Rivera");
  const steps = ordered.map(job => {
    const step = `<span class="step-mark status--${job.status}">${icon(statusIcon(job.status), 18)}</span>
      <span class="step-label">${job.title}<small class="status status--${job.status}">${labels[job.status]}</small></span>
      <span class="step-time">${job.time}</span>`;
    return `<li>${canOpen(job)
      ? `<button type="button" class="step" data-page="job" data-detail="${job.id}">${step}${icon("next", 16)}</button>`
      : `<div class="step">${step}</div>`}</li>`;
  }).join("");
  return `${backButton()}${heading("Guest handover", `Casa Maré · Arrival at ${arrival.time}`)}
    <p class="handover-note ${blocked ? "blocked" : "ready"}">
      ${icon(blocked ? "blocked" : "check", 20)}
      ${blocked ? (check.enabled && check.result !== "Passed" ? "Check-in needs cleaning and a passed inspection." : "Check-in is blocked until cleaning is complete.") : "Cleaning is complete. Check-in can proceed."}
    </p>
    <ol class="steps entries" aria-label="Linked jobs">${steps}</ol>`;
}

function filters() {
  return `<div class="filters">
    <div class="select-wrap"><select aria-label="Filter jobs by property" id="property-filter">
      <option value="all">All properties</option>
      ${Object.entries(properties).map(([id, item]) => `<option value="${id}" ${state.property === id ? "selected" : ""}>${item.name}</option>`).join("")}
    </select>${icon("down", 16)}</div>
    <button class="filter" type="button" data-action="filter" aria-pressed="${state.attention}">Needs attention</button>
  </div>`;
}

function jobsPage() {
  const list = openJobs().filter(job => !state.attention || job.status === "blocked")
    .filter(job => state.property === "all" || job.property === state.property);
  const schedule = state.role === "Admin" ? link("Schedule job", "schedule", "", "button", "") : "";
  return `${heading(state.role === "Worker" ? "My jobs" : "Jobs", "Monday, 21 December", schedule)}
    ${filters()}
    ${list.length ? `<ul class="entries" aria-label="Today’s jobs">${list.map(jobRow).join("")}</ul>` :
      '<div class="empty"><strong>No jobs match these filters.</strong><p>Choose all properties or turn off Needs attention.</p><button class="detail-link" data-action="clear">Clear filters</button></div>'}`;
}

function propertiesPage() {
  return `${heading("Properties")}<ul class="entries" aria-label="Your properties">
    ${Object.entries(properties).map(([id, property]) => `<li class="entry">
      <button type="button" class="entry-button property-row" data-page="property" data-detail="${id}">
        <img src="${property.image}" alt="" width="76" height="56">
        <strong>${property.name}</strong>${icon("next", 16)}
      </button>
    </li>`).join("")}</ul>`;
}

function cleaningPage(job) {
  const photo = walk.step === 0;
  const kind = photo ? "photo" : "video";
  const position = photo
    ? "Stand in the terrace doorway. Keep the sofa on the left and the railing on the right."
    : "Stand at the same doorway. Start on the sofa and pan slowly right to the sea.";
  const { phase } = walk;
  const camera = ["camera", "recording", "review"].includes(phase);
  const media = (label, playing = false) => photo
    ? `<img src="${properties.mare.image}" alt="${label} · Terrace seating and sea">`
    : `<video playsinline muted ${playing ? "autoplay loop" : "controls"} aria-label="${label}" src="assets/terrace-demo.mp4"></video>`;
  const next = {
    guide: photo ? "Take photo" : "Record video",
    camera: photo ? "Take photo" : "Start recording",
    recording: "Stop recording",
    review: "Use " + kind,
  };
  const header = heading(job.title, properties[job.property].name + " · " + job.time);
  const options = `<details class="job-menu">
    <summary aria-label="Job options" title="Job options">${icon("more", 24)}</summary>
    <div class="detail-links">
      ${link("Job details", "job-info", job.id)}
      ${link("Open job chat", "thread", "job-" + job.id)}
    </div>
  </details>`;
  walkActions.hidden = false;
  if (job.status === "done") {
    walkActions.innerHTML = backButton() + options;
    return header + (check.enabled && check.result !== "Passed" ? '<p role="status">Cleaning complete. Waiting for inspection.</p>' : '<p role="status">Cleaning complete. Check-in can proceed.</p>');
  }
  walkActions.innerHTML = `
    ${camera ? `<button class="detail-link" data-action="walk-back">${phase === "review" ? "Retake" : "Cancel"}</button>` : backButton()}
    <button class="button" data-action="walk-next">${next[phase]}</button>${camera ? "" : options}`;
  return `${camera ? "" : header}
    <section class="walkthrough ${camera ? "camera" : ""}">
      <p class="walk-progress">Step ${walk.step + 1} of 2 · Camera simulation</p>
      ${camera ? "" : `<h2>${checklist[walk.step]}</h2>`}
      <p><strong>Where to stand</strong><br>${position}</p>
      <div><strong>Match this ${kind}</strong>${media("Reference " + kind)}</div>
      ${camera ? `<div><strong>${phase === "review" ? "Your " + kind : phase === "recording" ? "Recording" : "Live camera"}</strong>
        ${media("Simulated " + kind, phase === "recording")}</div>` : ""}
    </section>`;
}

function jobDetail(job) {
  const property = properties[job.property];
  return `${backButton()}${heading(job.title, `${property.name} · ${job.time}`)}
    <div class="bar">${status(job, true)}
      ${job.status === "blocked" ? '<p>Waiting for turnover cleaning</p>' : ""}
    </div>
    ${job.id === "checkin" ? `<div class="action-row">${link("View guest handover", "handover", "", "button", "")}</div>` : ""}
    <dl class="dl job-info">
      <div><dt>Assigned worker</dt><dd>${escapeHTML(job.assignee)}</dd></div>
      <div><dt>Access instructions</dt><dd>${property.access}</dd></div>
    </dl>
    ${state.role !== "Owner" ? link("Open job chat", "thread", `job-${job.id}`) : ""}`;
}

function propertyDetail(id, property) {
  return `${backButton()}${heading(property.name)}
    <dl class="dl"><div><dt>Access instructions</dt><dd>${property.access}</dd></div></dl>
    <div class="detail-links">
      ${link("View property jobs", "property-jobs", id)}
      ${link("Property chat", "thread", `property-${id}`)}
      ${state.role === "Admin" ? link("Schedule job", "schedule", id) + link("Automatic jobs and stays", "stays", id) : ""}
    </div>`;
}

function propertyJobsPage(id) {
  const list = openJobs().filter(job => job.property === id);
  return `${backButton()}${heading("Property jobs", properties[id].name)}
    <ul class="entries" aria-label="Property jobs">${list.map(jobRow).join("")}</ul>`;
}

function spendingPage() {
  return `${state.role === "Admin" ? backButton() : ""}${heading(state.role === "Owner" ? "Approvals" : "Spending", "Requests for your properties")}<ul class="entries">
    ${requests.map(request => row({ title: request.title, meta: `${properties[request.property].name} · ${request.amount} · ${request.status}`, symbol: "spending", page: "request", detail: request.id })).join("")}</ul>`;
}

function requestDetail(request) {
  return `${backButton()}${heading("Spending request", properties[request.property].name)}
    <section class="action-panel"><h2>${request.amount}</h2><p class="subtle">${request.status}</p><p><strong>${request.title}</strong></p><p>${request.note}</p>
      ${state.role === "Owner" && request.status === "Pending" ? `<div class="action-row">
      <button class="button" data-action="approve">Approve request</button>
      <button class="button secondary" data-action="decline">Decline request</button>
      </div>` : ""}</section>`;
}

function chatPage() {
  if (state.role === "Inspector") return heading("Chat","Assigned inspection") + link("Casa Maré · Turnover", "thread", "inspection");
  const visibleJobs = new Set(openJobs().map(job => job.id));
  const visibleThreads = threads.filter(thread => thread.job
    ? state.role !== "Owner" && visibleJobs.has(thread.job)
    : state.role !== "Worker");
  return `${heading("Chat", "Conversations linked to your work")}<ul class="entries">
    ${visibleThreads.map(thread => row({ title: thread.title, meta: thread.messages.at(-1)?.text || "No messages yet",
      symbol: "chat", page: "thread", detail: thread.id })).join("")}</ul>`;
}

function threadPage(thread) {
  return `${backButton()}${heading(thread.title, thread.category)}
    <div class="messages" aria-label="Messages">${thread.messages.map(message => `<div class="message ${message.from === "You" ? "message-own" : ""}">
      <p>${escapeHTML(message.text)}</p><small>${message.from}</small></div>`).join("")}</div>
    <form class="form" data-form="message">
      <label>Message<input name="message" required maxlength="250" autocomplete="off"></label>
      <button class="button" type="submit">Send</button>
    </form>`;
}

function alertsPage() {
  return `${backButton()}${heading("Notifications", "Recent activity for your properties")}<ul class="entries">
    ${row({ title: "Checkout complete", meta: "Casa Maré · Today, 10:20", symbol: "check", page: "job", detail: "checkout" })}
    ${row({ title: "Spending request received", meta: "Villa Jacaranda · Lockbox latch", symbol: "spending", page: "request", detail: "lock" })}
  </ul>`;
}

function rolePicker() {
  if (preview.get("roles") === "single") return "";
  return `<details class="role-picker">
    <summary class="entry-button">
      <span class="entry-info"><strong>Role</strong><span class="entry-meta">${state.role}</span></span>
      ${icon("next", 16)}
    </summary>
    <div class="role-options">${Object.keys(sections).map(role => `<button class="role-option" type="button" data-role="${role}" aria-pressed="${state.role === role}">
      <span>${role}</span><small>${roleDescriptions[role]}</small>${state.role === role ? icon("check", 17) : ""}</button>`).join("")}</div>
  </details>`;
}

function morePage() {
  const destinations = state.role === "Admin" ? [
    ["Spending", "Track requests for your properties", "spending", "spending"],
    ["Invitations", "Invite an owner or worker to a property", "invitation", "invitations"],
    ["Job profiles", "Set automatic jobs, timing and assignments", "jobs", "profiles"],
    ["Checklist templates", "Review the steps assigned to a job", "checklist", "templates"],
  ] : state.role === "Owner" ? [["Notifications", "Review recent property activity", "bell", "updates"]] : [];
  if (state.role !== "Inspector") destinations.push(["Inspections","Review checks and corrections","check","inspections"]);
  return `${heading("More")}${rolePicker()}
    ${destinations.length ? `<ul class="entries">${destinations.map(([title, meta, symbol, page]) => row({ title, meta, symbol, page, detail: "" })).join("")}</ul>` : ""}
    <div class="action-row"><button class="button secondary" data-action="theme" aria-pressed="${document.documentElement.dataset.theme === "dark"}">Dark appearance</button></div>
    `;
}

function schedulePage() {
  return `${backButton()}${heading("Schedule job")}
    <section class="action-panel"><form class="form" data-form="schedule">
      <label>Property<select name="property">${Object.entries(properties).map(([id, property]) => `<option value="${id}" ${id === state.detail ? "selected" : ""}>${property.name}</option>`).join("")}</select></label>
      <label>Job title<input name="title" required maxlength="75"></label>
      <label>Job type<select name="kind"><option>Workflow</option><option>Task</option></select></label>
      <label>Instructions<input name="instructions"></label>
      <label>Worker<select name="assignee"><option>Alex Rivera</option><option>Lucía Vega</option></select></label>
      <label>Start time<input name="time" type="time" required></label>
      <button class="button" type="submit">Add to today’s queue</button>
    </form></section>`;
}

function invitationsPage() {
  return `${backButton()}${heading("Invitations")}
    <section class="action-panel"><form class="form" data-form="invite">
      <label>Invite by<select name="method"><option>QR code or link</option><option>Email</option></select></label>
      <label><span id="recipient-label">Name</span><input name="recipient" required maxlength="150"></label>
      <label>Role<select name="role"><option>Worker</option><option>Owner</option><option>Inspector</option></select></label>
      <label>Property<select name="property">${Object.entries(properties).map(([id, property]) => `<option value="${id}">${property.name}</option>`).join("")}</select></label>
      <button class="button" type="submit">Preview invitation</button>
      <p id="invitation-result" class="subtle" role="status" hidden></p>
    </form></section>`;
}

function templatesPage() {
  return `${backButton()}${heading("Checklist templates")}
    <section class="action-panel"><h2>Turnover cleaning</h2>
      <ol class="dl">${checklist.map((item, index) => `<li>${index + 1}. ${item}</li>`).join("")}</ol>
    </section>`;
}

const profiles = [
  {name: "Default", rules: [
    {title: "Welcome basket", kind: "Task", trigger: "Guest check-in", timing: "Before", minutes: "60", who: "Alex Rivera"},
    {title: "Turnover cleaning", kind: "Cleaning workflow", trigger: "Guest checkout", timing: "After", minutes: "30", who: "Property worker"},
    {title: "Check pool level", kind: "Task", trigger: "Weekly", weekday: "Monday", time: "08:00", who: "Unassigned"},
    {title: "Terrace inspection", kind: "Inspection workflow", trigger: "Monthly", day: "1", time: "10:00", who: "Property worker"},
  ]},
  {name: "Villa service", rules: [
    {title: "Garden inspection", kind: "Inspection workflow", trigger: "Weekly", weekday: "Friday", time: "08:30", who: "Lucía Vega"},
  ]},
];
let profileIndex = 0;
const profileOptions = current => profiles.map((profile, index) =>
  `<option value="${index}" ${index === current ? "selected" : ""}>${escapeHTML(profile.name)}</option>`).join("");

function timing(rule) {
  if (rule.trigger === "Weekly") return `Every ${rule.weekday} at ${rule.time}`;
  if (rule.trigger === "Monthly") return `Day ${rule.day} of each month at ${rule.time}`;
  if (rule.trigger === "Daily") return `Every day at ${rule.time}`;
  return (rule.timing === "At" ? "At" : `${rule.minutes} min ${rule.timing.toLowerCase()}`) + " " + rule.trigger.toLowerCase();
}

function profilesPage() {
  const profile = profiles[profileIndex];
  return `${backButton()}${heading("Job profiles")}
    <div class="form"><label>Profile<select id="profile">${profileOptions(profileIndex)}</select></label>
      <p>${profileIndex ? "Applies only to properties using this profile." : "Applies to every property without its own profile."}</p>
      <h2>Automatic jobs</h2></div>
    <ul class="entries">${profile.rules.map((rule, i) => row({title:rule.title, symbol:"jobs", page:"rule", detail:i,
      meta:`${timing(rule)} · ${rule.kind} · ${rule.who}`})).join("")}</ul>
    <div class="action-row">${link("Add rule","rule","","button","")}</div>
    <form class="form" data-form="profile"><label>New profile name<input name="name" required maxlength="60"></label>
    <button class="button secondary">Create profile</button></form>`;
}

function rulePage() {
  const rule = profiles[profileIndex].rules[state.detail] ?? {};
  const select = (key, label, options) => `<label>${label}<select name="${key}">${options.map(option =>
    `<option ${rule[key] === option ? "selected" : ""}>${option}</option>`).join("")}</select></label>`;
  return `${backButton()}${heading(rule.title ? "Edit rule" : "New rule", profiles[profileIndex].name)}
    <form class="form" data-form="rule">
    <label>Job title<input name="title" required maxlength="75" value="${escapeHTML(rule.title ?? "")}"></label>
    ${select("kind","Job type",["Cleaning workflow","Inspection workflow","Task"])}
    ${select("trigger","Trigger",["Guest check-in","Guest checkout","Daily","Weekly","Monthly"])}
    ${select("timing","Timing",["At","Before","After"])}
    <label>Minutes<input name="minutes" type="number" required min="1" value="${rule.minutes || 30}"></label>
    ${select("weekday","Weekday",["Monday","Tuesday","Wednesday","Thursday","Friday","Saturday","Sunday"])}
    <label>Day of month<input name="day" type="number" required min="1" max="31" value="${rule.day || 1}"></label>
    <label>Local time<input name="time" type="time" required value="${rule.time || "09:00"}"></label>
    ${select("who","Assign to",["Property worker","Unassigned","Alex Rivera","Lucía Vega"])}
    <button class="button">Save rule</button></form>`;
}

function ruleFields(form) {
  const trigger = form.elements.trigger.value;
  const guest = trigger.startsWith("Guest");
  for (const [key, show] of Object.entries({timing:guest, minutes:guest && form.elements.timing.value !== "At",
      weekday:trigger === "Weekly", day:trigger === "Monthly", time:!guest})) {
    form.elements[key].disabled = !show;
    form.elements[key].parentElement.hidden = !show;
  }
}

function staysPage() {
  const property = properties[state.detail];
  const config = property.schedule || {};
  return `${backButton()}${heading("Automatic jobs", property.name)}
    <form class="form" data-form="stays">
      <label>Profile<select name="profile">${profileOptions(Number(config.profile || 0))}</select></label>
      <label>Property worker<select name="worker">${["Alex Rivera","Lucía Vega","Unassigned"].map(name =>
        `<option ${config.worker === name ? "selected" : ""}>${name}</option>`).join("")}</select></label>
      <label>Cleaning workflow<select name="workflow"><option>Use profile workflow</option>
        <option ${config.workflow === "Terrace cleaning" ? "selected" : ""}>Terrace cleaning</option></select></label>
      <h2>Guest stay</h2>
      <label>Check-in<input type="datetime-local" required name="checkin" value="${config.checkin || "2026-12-21T15:00"}"></label>
      <label>Checkout<input type="datetime-local" required name="checkout" value="${config.checkout || "2026-12-24T11:00"}"></label>
      <button class="button">Save property schedule</button>
    </form>
    <p class="muted">Preview only. Scheduled jobs run on the server in the app.</p>`;
}

function taskPage(job) {
  walkActions.hidden = false;
  walkActions.innerHTML = backButton() + (job.status === "done" ? "" : '<button class="button" data-action="done">Done</button>');
  return `${heading(job.title, properties[job.property].name + " · " + job.time)}
    <section class="walkthrough"><p>${escapeHTML(job.instructions || "")}</p>
    ${job.status === "done" ? "<strong>Task complete</strong>" : `<p>Photo or video evidence is optional.</p>
    <p class="muted">Camera simulation</p>
    ${["photo","video"].map(kind => job[kind] ? `<p>Captured · ${kind}</p>` :
      `<button class="button secondary" data-action="sample-${kind}">Add ${kind}</button>`).join("")}`}</section>`;
}

const check = { result: "Assigned", notes: [], photo: false, enabled: false };

function financePage() {
  return heading("Finance", "Casa Maré · December 2026") + `
    <section class="action-panel">
      <p class="subtle">Available balance</p><h2>5,900.00 DOP</h2>
      <div class="ledger-line"><span>Owner contribution</span><strong>12,500.00 DOP</strong></div>
      <div class="ledger-line"><span>Supplies</span><strong>−6,000.00 DOP</strong></div>
      <div class="ledger-line"><span>Markup · 10%</span><strong>−600.00 DOP</strong></div>
      <div class="ledger-line"><span>Outstanding</span><strong>0.00 DOP</strong></div>
    </section>
    <ul class="entries">${row({title:"Ferretería Central",meta:"22 Dec · 6,600.00 DOP",symbol:"spending",page:"charge"})}</ul>`;
}

function inspectionPage() {
  const inspector = state.role === "Inspector";
  const header = inspector ? "" : backButton();
  const canDecide = inspector && ["Assigned","Corrected"].includes(check.result);
  return header + heading(state.page === "findings" ? "Findings" : "Inspections", "Casa Maré · Turnover cleaning") + `
    <p class="handover-note ${check.result === "Passed" ? "ready" : "blocked"}">
      ${icon(check.result === "Passed" ? "check" : "blocked",20)}
      ${check.result} · ${check.result === "Passed" ? "Inspection complete" : "Required before check-in"}
    </p>
    <section class="action-panel"><h2>Terrace and kitchen</h2>
      <p>Check the terrace latch. Run the kitchen tap and check the drain for leaks.</p>
      <p class="subtle">Last visit · Loose latch at the terrace door</p>
      ${check.photo ? '<img class="finding-photo" alt="Simulated inspection evidence" src="assets/listing-mare-720.avif">' : ""}
      ${check.notes.map(n=>`<p>${escapeHTML(n)}</p>`).join("")}
      ${canDecide ? `<form class="form" data-form="inspection">
        <label>Severity<select name="severity"><option>Minor</option><option>Major</option><option>Critical</option></select></label>
        <label>Findings<input name="note" required placeholder="Describe the check"></label>
        <button type="button" class="button secondary" data-action="photo">Simulate photo</button>
        <button type="submit" class="button" value="Passed">Pass inspection</button>
        <button type="submit" class="button secondary" value="Returned">Request correction</button></form>` : ""}
      ${state.role === "Worker" && check.result === "Returned" ? '<button class="button" data-action="correct">Confirm correction</button>' : ""}
    </section>`;
}

const renderers = {
  finance: financePage, inspections: inspectionPage, findings: inspectionPage,
  claims: () => heading("Claims", "Casa Maré · Turnover cleaning") +
    '<section class="action-panel"><h2>Terrace latch</h2><p>Receipt submitted · 850.00 DOP</p>' +
    link("Review inspection", "inspections") + '</section>',
  charge: () => backButton() + heading("Owner charge","Casa Maré · 22 December") +
    '<section class="action-panel"><h2>6,600.00 DOP</h2><p>Ferretería Central · HC-0180</p><p>Supplies 6,000.00 DOP plus 10% markup under the agreement effective 1 January 2026.</p>' +
    link("Discuss charge", "thread", "property-mare") + '</section>',
  profiles: profilesPage, rule: rulePage, stays: staysPage,
  jobs: jobsPage, properties: propertiesPage, chat: chatPage, updates: alertsPage, more: morePage,
  spending: spendingPage, schedule: schedulePage, invitations: invitationsPage, templates: templatesPage,
  job: () => {
    const job = jobs.find(item => item.id === state.detail);
    if (state.role === "Worker" && job.kind === "Task") return taskPage(job);
    return state.role === "Worker" && job.id === "clean" ? cleaningPage(job) : jobDetail(job);
  },
  "job-info": () => jobDetail(jobs.find(job => job.id === state.detail)),
  handover: handoverPage,
  "property-jobs": () => propertyJobsPage(state.detail),
  property: () => propertyDetail(state.detail, properties[state.detail]),
  request: () => requestDetail(requests.find(request => request.id === state.detail)),
  thread: () => threadPage(openThread(state.detail)),
};

function render() {
  const destinations = sections[state.role];
  navigation.hidden = !destinations.some(([id]) => id === state.page);
  navigation.innerHTML = destinations.map(([id, title, symbol]) => `<button class="nav-item" data-nav="${id}" ${state.page === id ? 'aria-current="page"' : ""}>
    <span class="nav-icon">${icon(symbol)}</span><span>${title}</span></button>`).join("");
  walkActions.hidden = true;
  walkActions.replaceChildren();
  screen.innerHTML = renderers[state.page]();
  if (state.page === "rule") ruleFields(screen.querySelector("form"));
}

function positionScreen(scrollTop = 0) {
  screen.scrollTop = scrollTop;
  if (!initializing) screen.focus({ preventScroll: true });
}

function openPage(page, detail = "", top = false) {
  notice.textContent = "";
  if (top) state.trail = [];
  else state.trail.push([state.page, state.detail, screen.scrollTop]);
  state.page = page;
  state.detail = detail;
  render();
  positionScreen();
}

function goBack() {
  const [page, detail, scrollTop] = state.trail.pop() ?? [sections[state.role][0][0], "", 0];
  Object.assign(state, { page, detail });
  render();
  positionScreen(scrollTop);
}

function message(text) {
  clearTimeout(noticeTimer);
  notice.textContent = text;
  noticeTimer = setTimeout(() => { notice.textContent = ""; }, 3500);
}

function closePicker() {
  const picker = document.querySelector(".role-picker[open], .job-menu[open]");
  if (!picker) return false;
  picker.open = false;
  picker.querySelector("summary").focus();
  return true;
}

document.addEventListener("click", (event) => {
  if (!event.target.closest(".job-menu") && walkActions.querySelector(".job-menu[open]")) {
    walkActions.querySelector(".job-menu").open = false;
  }
  const button = event.target.closest("button");
  if (!button) return;
  const { role, nav, page, detail, action } = button.dataset;
  if (action === "photo") {
    check.photo = true;
    button.textContent = "Simulated photo attached";
    return;
  }
  if (action === "correct") {
    check.result = "Corrected";
    check.notes.push("Worker · Corrected and ready for verification");
    return render();
  }
  if (role) {
    if (role === state.role) return closePicker();
    Object.assign(state, { role, page: sections[role][0][0], detail: "", property: "all", attention: false, trail: [] });
    render();
    positionScreen();
  } else if (nav) openPage(nav, "", true);
  else if (page) openPage(page, detail);
  else if (action === "back") goBack();
  else if (action === "done" || action?.startsWith("sample-")) {
    const job = jobs.find(item => item.id === state.detail);
    if (action === "done") job.status = "done";
    else job[action.slice(7)] = true;
    render();
  } else if (action === "clear") {
    state.property = "all";
    state.attention = false;
    render();
    positionScreen();
  } else if (action === "filter") {
    state.attention = !state.attention;
    render();
    screen.querySelector('[data-action="filter"]').focus({ preventScroll: true });
  } else if (action === "walk-next" || action === "walk-back") {
    if (action === "walk-back") {
      walk.phase = walk.phase === "review" ? "camera" : "guide";
    } else if (walk.phase === "review") {
      if (walk.step === 0) Object.assign(walk, { step: 1, phase: "guide" });
      else {
        jobs.find(job => job.id === "clean").status = "done";
        jobs.find(job => job.id === "checkin").status = check.enabled && check.result !== "Passed" ? "blocked" : "ready";
      }
    } else {
      walk.phase = { guide: "camera", camera: walk.step === 0 ? "review" : "recording", recording: "review" }[walk.phase];
    }
    render();
    positionScreen();
  } else if (action === "approve" || action === "decline") {
    requests.find(request => request.id === state.detail).status = action === "approve" ? "Approved" : "Declined";
    render();
    screen.focus({ preventScroll: true });
    message(action === "approve" ? "Request approved" : "Request declined");
  } else if (action === "theme") {
    const isDark = document.documentElement.dataset.theme === "dark";
    document.documentElement.dataset.theme = isDark ? "light" : "dark";
    button.setAttribute("aria-pressed", String(!isDark));
  }
});

document.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && !closePicker() && state.trail.length) goBack();
});
screen.addEventListener("change", ({ target }) => {
  if (target.form?.dataset.form === "invite" && target.name === "method") {
    const email = target.value === "Email";
    screen.querySelector("#recipient-label").textContent = email ? "Email address" : "Name";
    target.form.elements.recipient.type = email ? "email" : "text";
    target.form.elements.recipient.value = "";
    screen.querySelector("#invitation-result").hidden = true;
  } else if (target.id === "profile") {
    profileIndex = Number(target.value);
    render();
  } else if (target.form?.dataset.form === "rule") ruleFields(target.form);
  else if (target.id === "property-filter") {
    state.property = target.value;
    render();
    screen.querySelector("#property-filter").focus({ preventScroll: true });
  }
});
screen.addEventListener("submit", (event) => {
  event.preventDefault();
  const form = new FormData(event.target);
  const values = Object.fromEntries(form.entries());
  const mode = event.target.dataset.form;
  if (mode === "inspection") {
    check.result = event.submitter.value;
    check.enabled = true;
    check.notes.push(values.severity + " · " + values.note + " · " + check.result);
    jobs.find(j => j.id === "checkin").status = check.result === "Passed" && jobs.find(j => j.id === "clean").status === "done" ? "ready" : "blocked";
    render();
    return;
  }
  if (mode === "profile" && values.name.trim()) {
    if (profiles.some(item => item.name === values.name.trim())) return message("Choose another name.");
    profileIndex = profiles.push({name:values.name.trim(), rules:[]}) - 1;
    render();
  } else if (mode === "rule" && values.title.trim()) {
    const rules = profiles[profileIndex].rules;
    rules[state.detail === "" ? rules.length : Number(state.detail)] = values;
    goBack();
    message("Rule saved in this preview");
  } else if (mode === "stays") {
    if (values.checkout <= values.checkin) return message("Choose a later checkout.");
    properties[state.detail].schedule = values;
    message("Schedule saved in this preview");
  } else if (event.target.dataset.form === "message" && values.message.trim()) {
    openThread(state.detail).messages.push({ from: "You", text: values.message.trim() });
    render();
    screen.querySelector('input[name="message"]').focus();
    message("Added to this preview");
  } else if (event.target.dataset.form === "schedule" && values.title.trim()) {
    jobs.push({ ...values, title: values.title.trim(), id: `demo-${jobs.length}`, status: "scheduled" });
    state.property = "all";
    state.attention = false;
    openPage("jobs", "", true);
    message("Job added to today’s queue");
  } else if (event.target.dataset.form === "invite") {
    const result = screen.querySelector("#invitation-result");
    result.textContent = `${values.method} preview for ${values.recipient} as ${values.role} at ${properties[values.property].name}. No account or sign-in code was created.`;
    result.hidden = false;
  }
});

// Named starting points let the comparison open both designs at the same task.
let initializing = true;
const preview = new URLSearchParams(location.search);
const root = document.documentElement;
root.dataset.design = preview.get("design") === "orchard" ? "orchard" : "handover";
root.dataset.theme = preview.get("theme") === "dark" ? "dark" : "light";
render();
switch (preview.get("scene")) {
  case "inspector":
    state.role = "Inspector";
    check.enabled = true;
    openPage("inspections", "", true);
    break;
  case "finance":
    state.role = "Owner";
    openPage("finance", "", true);
    break;
  case "claims":
    state.role = "Worker";
    openPage("claims", "", true);
    break;
  case "invitations":
    openPage("invitations");
    break;
  case "profiles":
    openPage("profiles");
    break;
  case "task":
    state.role = "Worker";
    openPage("job","lockbox");
    break;
  case "handover":
    openPage("job", "checkin");
    openPage("handover");
    break;
  case "worker":
    state.role = "Worker";
    openPage("job", "clean");
    break;
  case "owner":
    state.role = "Owner";
    openPage("spending", "", true);
    openPage("request", "lock");
    break;
  case "properties":
    state.role = "Owner";
    openPage("properties", "", true);
    break;
}
initializing = false;
