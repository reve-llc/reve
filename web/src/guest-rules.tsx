import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { useApi } from "./api";
import { RecordView } from "./records";
import { serviceName, useSave } from "./scheduling";

type Settings = {
  approved: boolean; mode: string; template: string; variables: string[]; at: string; days: number; minutes: number;
};
type Rule = { workflow: string; version: number; settings: Settings };
type Schedule = {
  id: string; workflow: string; version: number; thread: string; unit: string; admin: string;
  due: string; deadline: string; outcome: string; reason: string; escalated: string | null;
};
type View = { native?: boolean; zone: string; mode: string; rules: Rule[]; schedules: Schedule[] };

export function GuestRules({ connection, properties }: {
  connection: string; properties: { id: string; name: string }[];
}) {
  const [property, select] = useState(properties[0]?.id);
  if (!properties.length) return null;
  const path = "/booking/accounts/" + connection + "/guest-rules?propertyId=" + property;
  return <section>
    <h2>Guest communication</h2>
    <label>Messaging property<select value={property} onChange={e => select(e.target.value)}>
      {properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
    </select></label>
    <RecordView<View> key={path} path={path}>{initial => <Rules initial={initial} path={path} />}</RecordView>
  </section>;
}

function Rules({ initial, path }: { initial: View; path: string }) {
  const api = useApi();
  const [view, setView] = useState(initial);
  const [workflow, select] = useState("inquiry");
  const [notice, setNotice] = useState("");
  const { save, saving, error } = useSave();
  const rule = view.rules.find(r => r.workflow === workflow);
  const version = rule?.version ?? 0;
  const settings = rule?.settings;
  const timed = workflow !== "inquiry" && workflow !== "confirmation";
  const date = (iso: string) => new Date(iso).toLocaleString(undefined, {
    timeZone: view.zone, dateStyle: "medium", timeStyle: "short",
  });
  const change = (message: string, body?: object) => {
    setNotice("");
    void save(async () => {
      setView(await api<View>(path, body ? { method: "POST", body } : {}));
      setNotice(message);
    });
  };
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data = new FormData(e.currentTarget, (e.nativeEvent as SubmitEvent).submitter);
    const approved = data.get("choice") === "approve";
    const settings = {
      approved, mode: data.get("mode"), template: data.get("template"), at: data.get("at") ?? "",
      days: Number(data.get("days")), minutes: Number(data.get("minutes")),
    };
    change(approved ? "Template approved. Check the schedule below." : "Saved as a draft. This trigger is paused.",
      { action: "save", rule: { workflow, version, settings } });
  }
  const active = view.schedules.filter(row => !["observed", "cancelled", "replaced", "declined", "dismissed", "confirmed"].includes(row.outcome));
  function row(item: Schedule) {
    return <article key={item.id}>
      <strong>{serviceName(item.workflow)} v{item.version} · {item.unit} · {serviceName(item.outcome)}</strong>
      <p>{item.admin} · Scheduled {date(item.due)} · Respond by {date(item.deadline)}</p>
      {item.escalated && <p>Escalated to {item.admin} on {date(item.escalated)}</p>}
      {item.reason && <p>{item.reason}</p>}
      <div className="work-actions">
        <Link to={"/workspace/guest-inbox/" + item.thread}>Review in guest inbox</Link>
        {item.outcome === "blocked" && <button className="secondary" disabled={saving}
          onClick={() => change("Dismissed without a reply.", { action: "dismiss", id: item.id })}>Dismiss without sending</button>}
      </div>
    </article>;
  }
  return <>
    <p>Property time · {view.zone}. Current message.send mode · {serviceName(view.mode)}.</p>
    <details>
      <summary>Templates and triggers · {view.rules.filter(r => r.settings.approved).length} approved</summary>
      <label>Trigger<select disabled={saving} value={workflow} onChange={e => { select(e.target.value); setNotice(""); }}>
        {["inquiry", "confirmation", "arrival", "departure", "follow_up"].map(trigger =>
          <option value={trigger} key={trigger}>{serviceName(trigger)}</option>)}
      </select></label>
      <form className="task-form" key={workflow + version} onSubmit={submit}>
        {settings && <p>Version {version} · {settings.approved ? "Approved" : "Paused draft"}
          {settings.variables.length > 0 && " · Variables " + settings.variables.join(", ")}</p>}
        <label>Reply mode<select name="mode" defaultValue={settings?.mode ?? "manual"}>
          <option value="manual">Manual · wait for staff</option>
          <option value="observation">Observation · preview only</option>
          <option value="assisted">Assisted · approve each reply</option>
          <option value="automatic">Automatic · send within limits</option>
        </select></label>
        <p>Use Routing and costs to authorize message.send. Automatic replies also require message.automate on the same method.</p>
        {timed ? <>
          <label>Days relative to {workflow === "arrival" ? "arrival" : "departure"}
            <input type="number" name="days" min={workflow === "follow_up" ? 0 : -30} max={30} required defaultValue={settings?.days ?? 0}/>
          </label>
          <label>Local time in {view.zone}<input name="at" type="time" required defaultValue={settings?.at ?? "09:00"}/></label>
          {workflow === "follow_up" && <p>Follow-up requires a completed stay.</p>}
        </> : <p>The response clock starts at the original event time.</p>}
        <label>Response window in minutes<input name="minutes" type="number" min="1" max="10080" defaultValue={settings?.minutes ?? 60} required/></label>
        <p>An earlier provider deadline takes precedence.</p>
        <label>Message template<textarea name="template" rows={4} maxLength={4000} defaultValue={settings?.template} required/></label>
        <p>{view.native ? "Use {{guest}}, {{property}}, {{arrival}} or {{departure}}. Private unit and reference fields stop delivery." : "Use {{guest}}, {{property}}, {{unit}}, {{reference}}, {{arrival}} or {{departure}}. Missing values stop delivery."}</p>
        <p>Approval applies to current eligible conversations and new events. Saving a draft pauses this trigger. {view.native ? "Confirmed replies reach the guest in My trips." : "Replies stay in the simulator."}</p>
        <div className="work-actions">
          <button name="choice" value="draft" disabled={saving} className="secondary">Save draft and pause</button>
          <button name="choice" value="approve" disabled={saving}>Approve version {version + 1}</button>
        </div>
      </form>
    </details>
    {error && <p role="alert" className="error">{error}</p>}
    {notice && <p role="status">{notice}</p>}
    <button className="secondary" disabled={saving} onClick={() => change("Schedule refreshed.")}>Refresh reply schedule</button>
    {active.length ? active.map(row) : <p>No replies need attention.</p>}
    {view.schedules.length > active.length && <details>
      <summary>Past decisions ({view.schedules.length - active.length})</summary>
      {view.schedules.filter(item => !active.includes(item)).map(row)}
    </details>}
  </>;
}
