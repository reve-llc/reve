import { tr, labelFor, locale } from "./i18n";
import { useState, type FormEvent, type ReactNode } from "react";
import { Link } from "react-router-dom";
import { useApi, type ChecklistVersion, type Role } from "./api";
import { RecordView } from "./records";
import { bookingDate, localTime, scheduleDate, serviceName, useSave } from "./scheduling";

type Person = { id: string; name: string; role: Role };
type Rule = { workerId: string; templateId?: string; at: string; minutes: number };
type Rules = {
  mode: string; everyDays: number; inspector: string; standards: string; checkinMode: string;
  checkoutAccess: string; services: Record<string, Rule> | null;
};
type Decision = {
  event: string; unit: string; arrival: string; departure: string; kind: string;
  changes: string[]; exceptions: string[]; outcome: string;
};
type View = { revision: number; zone: string; rules: Rules; decisions: Decision[]; people: Person[] };
const times = { guest_checkin: "15:00", guest_checkout: "10:00", cleaning: "11:00", inspection: "13:00", housekeeping: "09:00" };

// server/reservation_jobs.go supplies these decisions as English sentences.
// Parse only its fixed service titles, never the title or instructions of a custom job.
function decisionText(message: string) {
  const match = /^(?:(Create|Move|Withdraw|Keep completed) )?(Guest check-in|Guest checkout|Turnover cleaning|Readiness inspection|Housekeeping visit (\d+))(?: · (\d{4}-\d\d-\d\d) (\d\d:\d\d))?(.*)$/.exec(message);
  if (!match) return labelFor(message);
  const [, action, title, visit, date, time, suffix] = match;
  let job = visit ? tr("Housekeeping visit {{number}}", { number: Number(visit).toLocaleString(locale()) }) : labelFor(title);
  if (date) job += " · " + bookingDate(date) + " " + localTime(time);
  switch ((action ?? "") + suffix) {
    case "Create": return tr("Create {{job}}", { job });
    case "Move": return tr("Move {{job}}", { job });
    case "Withdraw": return tr("Withdraw {{job}}", { job });
    case "Keep completed": return tr("Keep completed {{job}}", { job });
    case " needs a scheduled prerequisite.": return tr("{{job}} needs a scheduled prerequisite.", { job });
    case " is required by a manually scheduled job.": return tr("{{job}} is required by a manually scheduled job.", { job });
    case " has a manual override.": return tr("{{job}} has a manual override.", { job });
    case " may be in progress or awaiting offline sync.": return tr("{{job}} may be in progress or awaiting offline sync.", { job });
    case " has no matching local time on the scheduled date.": return tr("{{job}} has no matching local time on the scheduled date.", { job });
    case " has already started.": return tr("{{job}} has already started.", { job });
    case " has a conflicting or unavailable assignment.": return tr("{{job}} has a conflicting or unavailable assignment.", { job });
    default: return message;
  }
}

export function ReservationOperations({ connection, properties }: {
  connection: string; properties: { id: string; name: string }[];
}) {
  const [property, select] = useState(properties[0]?.id);
  const [refresh, reload] = useState(0);
  if (!properties.length) return null;
  const path = "/booking/accounts/" + connection + "/operations?propertyId=" + property;
  return <section>
    <h2>{tr("Reservation jobs")}</h2>
    <div className="task-form">
      <label>{tr("Scheduling property")}<select value={property} onChange={e => select(e.target.value)}>
        {properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
      </select></label>
      <button className="secondary" onClick={() => reload(n => n + 1)}>{tr("Refresh decisions")}</button>
    </div>
    <RecordView<View> path={path} key={path + refresh}>{initial =>
      <RecordView<ChecklistVersion[]> path="/checklist-templates">{templates =>
        <Controls initial={initial} path={path} property={property} templates={templates} />
      }</RecordView>
    }</RecordView>
  </section>;
}

function Controls({ initial, path, property, templates }: {
  initial: View; path: string; property: string; templates: ChecklistVersion[];
}) {
  const api = useApi();
  const [view, setView] = useState(initial);
  const [mode, select] = useState(view.rules.mode);
  const [days, interval] = useState(view.rules.everyDays);
  const [notice, setNotice] = useState("");
  const { saving, save, error } = useSave();
  const { rules, people } = view;
  const change = (body: object, message: string) => {
    setNotice("");
    void save(async () => {
      setView(await api<View>(path, { method: "POST", body: { ...body, revision: view.revision } }));
      setNotice(message);
    });
  };
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const get = (name: string) => String(data.get(name) ?? "").trim();
    const services = Object.fromEntries(Object.keys(times).map(service => [service, {
      at: get(service + "-at"), minutes: Number(get(service + "-minutes")), workerId: get(service + "-worker"),
      templateId: get(service + "-template"),
    }]));
    change({ action: "save", rules: { mode, services, everyDays: days, inspector: get("inspector"),
      standards: get("standards"), checkinMode: get("checkinMode"), checkoutAccess: get("checkoutAccess") } },
      "Reservation job rules saved.");
  };
  const options = (role: Role) => people.filter(p => p.role === role).map(p => <option key={p.id} value={p.id}>{p.name}</option>);
  return <>
    <details>
      <summary>{tr("Job rules ·")} {serviceName(rules.mode)} · {view.zone}</summary>
      <p>{tr("Use the")} <Link to={"/workspace/properties/" + property + "/schedule"}>{tr("property time zone")}</Link>{tr(". Create")}
        {" "}<Link to="/workspace/jobs/checklists">{tr("checklists")}</Link> {tr("and")} <Link to="/workspace/invitations">{tr("invite your team")}</Link> {tr("first.")}</p>
      <form className="task-form" onSubmit={submit}>
        <label>{tr("Job automation")}<select value={mode} onChange={e => select(e.target.value)}>
          <option value="manual">{tr("Manual · schedule jobs yourself")}</option>
          <option value="observation">{tr("Observation · record proposals only")}</option>
          <option value="assisted">{tr("Assisted · approve each stay")}</option>
          <option value="automatic">{tr("Automatic · apply eligible changes")}</option>
        </select></label>
        <p>{tr("Saving evaluates current stays. Existing jobs retain their team and checklist. Manual mode pauses future changes.")}</p>
        <div hidden={mode === "manual"}>
          <label>{tr("Housekeeping every how many days? Enter 0 to skip.")}
            <input type="number" min="0" max="365" required={mode !== "manual"} value={days} onChange={e => interval(Number(e.target.value))}/>
          </label>
        </div>
        {Object.entries(times).map(([key, time]) => {
          const rule = rules.services?.[key];
          const enabled = mode !== "manual" && (key !== "housekeeping" || days > 0);
          return <div key={key} hidden={!enabled}><fieldset>
            <legend>{serviceName(key)}</legend>
            <label>{tr("Start time (")}{view.zone})<input type="time" name={key + "-at"} required={enabled} defaultValue={rule?.at || time}/></label>
            <label>{tr("Access window in minutes")}<input type="number" name={key + "-minutes"} min="1" max="1440"
              required={enabled} defaultValue={rule?.minutes || (key === "cleaning" ? 120 : 60)}/></label>
            <label>{key === "inspection" ? tr("Worker for corrections") : tr("Worker")}<select name={key + "-worker"}
              defaultValue={rule?.workerId} required={enabled}>
              <option value="">{tr("Choose a Worker")}</option>{options("worker")}
            </select></label>
            {key === "inspection" ? <>
              <label>{tr("Inspector")}<select name="inspector" defaultValue={rules.inspector} required={enabled}>
                <option value="">{tr("Choose an Inspector")}</option>{options("inspector")}
              </select></label>
              <label>{tr("Standards")}<textarea name="standards" maxLength={4000} required={enabled} defaultValue={rules.standards}/></label>
            </> : <label>{tr("Checklist")}<select name={key + "-template"} required={enabled} defaultValue={rule?.templateId}>
              <option value="">{tr("Choose a checklist")}</option>
              {templates.filter(t => t.serviceType === key || (key === "housekeeping" && t.serviceType === "cleaning"))
                .map(t => <option key={t.templateId} value={t.templateId}>{t.title}</option>)}
            </select></label>}
            {key === "guest_checkin" && <label>{tr("Check-in mode")}<select name="checkinMode" defaultValue={rules.checkinMode}>
              <option value="staffed">{tr("Staffed")}</option><option value="self">{tr("Self check-in")}</option>
            </select></label>}
            {key === "guest_checkout" && <label>{tr("Key return")}<select name="checkoutAccess" defaultValue={rules.checkoutAccess}>
              <option value="concierge">{tr("Concierge")}</option><option value="lockbox">{tr("Lockbox")}</option>
            </select></label>}
          </fieldset></div>;
        })}
        <button disabled={saving}>{tr("Save job rules")}</button>
      </form>
    </details>
    {notice && <p role="status">{labelFor(notice)}</p>}
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
    {view.decisions.map(d => <details key={d.event} open={["exception", "proposed"].includes(d.outcome)}>
      <summary>{d.unit} · {bookingDate(d.arrival)} {tr("to")} {bookingDate(d.departure)} · {labelFor(d.kind)} · {labelFor(d.outcome)}</summary>
      <ul>{d.changes.map((message, i) => <li key={i}>{decisionText(message)}</li>)}</ul>
      {d.exceptions.map(message => <p className="error" key={message}>{decisionText(message)}</p>)}
      {["exception", "proposed"].includes(d.outcome) && <div className="page-actions">
        <button disabled={saving} onClick={() => change({ action: "apply", event: d.event }, "Schedule checked.")}>
          {d.outcome === "proposed" ? tr("Approve eligible changes") : tr("Retry after correction")}
        </button>
        <button className="secondary" disabled={saving} onClick={() => change({ action: "dismiss", event: d.event },
          "Remaining changes dismissed.")}>{tr("Dismiss remaining changes")}</button>
      </div>}
    </details>)}
  </>;
}

type ScheduleNotice = { kind:string; title:string; id: string; propertyName: string; createdAt: string };
export function ScheduleNotifications({ role, loading }: { role: Role; loading: ReactNode }) {
  const api = useApi();
  const [read, mark] = useState<string[]>([]);
  const { save, saving, error } = useSave();
  const destination = role === "manager" ? "properties/booking-accounts" : role === "inspector" ? "inspections" : "jobs";
  return <RecordView<ScheduleNotice[]> path="/schedule-notifications" loading={loading}>{items => <>
    {items.filter(n => !read.includes(n.id)).map(n => <div key={n.id} className="page-actions">
      <Link to={"/workspace/" + (n.kind.startsWith("stock_") ? "stock" : destination)}>{n.propertyName} · {n.kind.startsWith("stock_") ? labelFor(n.title) : role === "manager" ? tr("Review scheduling decisions") : tr("Check schedule changes")} · {scheduleDate(n.createdAt)}</Link>
      <button className="secondary" disabled={saving} onClick={() => void save(async () => {
        await api("/notifications/" + n.id + "/read", { method: "PUT" });
        mark(previous => [...previous, n.id]);
      })}>{tr("Mark read")}</button>
    </div>)}
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
  </>}</RecordView>;
}
