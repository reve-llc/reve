import { tr, labelFor, locale } from "./i18n";
import { useEffect } from "react";
import { Link } from "react-router-dom";
import { bookingDate, serviceName } from "./scheduling";

type Alert = {
  id: string; reason: string; channel: string; local: boolean; arrival: string; departure: string;
  acknowledged: string | null; verified: string | null; causes: string[]; opened: string; generation: number;
};
type Unit = {
  id: string; propertyId: string; name: string; property: string; approval: boolean;
  alerts: Alert[]; recovered: string | null;
  channels: { channel: string; mapping: string; closure: string; receipt: string;
    checked: string | null; valid: string | null; next: string | null }[];
};
export type Recovery = {
  units: Unit[];
  history: { actor: string; at: string; action: string; before: string; after: string; unit: string; receipt: string }[];
};

const channels: Record<string, string> = {
  "booking.com": "Booking.com", airbnb: "Airbnb", vrbo: "Vrbo", expedia: "Expedia", agoda: "Agoda", direct: "Direct Reve",
};
const closures: Record<string, string> = {
  source: "Occupied on this listing", none: "No stay to close", verified: "Closure verified", local: "Uses local inventory", unsupported: "Confirm closure manually",
  failed: "Write failed", pending: "Closure unconfirmed", unmapped: "Check mapping",
};
const actions: Record<string, [string, string]> = {
  calendar: ["Calendar needs review", "Check the latest feed and verify the records with the channel."],
  write: ["Inventory write failed", "Check the original receipt, then retry the affected night."],
  receipt: ["Receipt unconfirmed", "Check the original operation before retrying."],
  closure: ["Closure unconfirmed", "Close each night directly on the channel and record the confirmation."],
  mapping: ["Mapping changed", "Confirm the listing and unit, then replay the waiting records."],
  comparison: ["Source differences", "Compare the findings below and import corrections."],
  stream: ["Source interrupted", "Check permissions and recover the missing changes."],
  unprocessed: ["Changes waiting", "Check the mapping and replay the source."],
  overlap: ["Overlapping stays", "Check both stays before correcting dates."],
  dispute: ["Disputed dates", "Verify the dates with each source and import corrections."],
};
const when = (value: string | null) => value ? new Date(value).toLocaleString(locale()) : tr("Never");
type Props = { data: Recovery; calendar: boolean; saving: boolean; send: (body: object) => void };

export function BookingRecovery({ data, calendar, saving, send }: Props) {
  useEffect(() => {
    if (location.hash.startsWith("#unit-")) document.getElementById(location.hash.slice(1))?.scrollIntoView();
  }, []);
  return <div className="sync-recovery">
    {!data.units.length && <p>{tr("No mapped units to monitor.")}</p>}
    {data.units.map(u => <article key={u.id} id={"unit-" + u.id}>
      <h3>{u.property} · {u.name}</h3>
      {u.approval ? <p role="alert" className="error"><strong>{tr("Admin approval required")}</strong> {tr("for new bookings. Keep disputed nights closed until all accounts reconcile.")}</p> :
        <p role="status"><strong>{u.recovered ? tr("Recovered ·") + " " + when(u.recovered) : tr("No active alerts")}</strong> {tr("· Configured booking policy applies.")}</p>}
      {u.channels.map(c => <div key={c.mapping}>
        <strong>{channels[c.channel]}</strong> · {labelFor(closures[c.closure])}
        {["pending", "unsupported", "failed", "unmapped"].includes(c.closure) &&
          <p className="error">{tr("External instant bookings are still possible.")}</p>}
        {c.receipt && <p className="muted">{tr("Last closure receipt ·")} {c.receipt}</p>}
        {(c.checked || c.next) && <p className="muted">{tr("Calendar check ·")} {when(c.checked)}<br/>
          {tr("Last valid import ·")} {when(c.valid)}<br/>{tr("Next check ·")} {c.next ? when(c.next) : tr("Paused")}</p>}
      </div>)}
      {u.alerts.map(a => {
        const [label, help] = actions[a.reason] ?? ["Review required", "Check the source and reconcile the account."];
        const target = { propertyId: u.propertyId, unitId: u.id, alertId: a.id };
        const feed = a.reason === "calendar" && a.local && calendar && !a.verified;
        return <div key={a.id} className="sync-alert">
          <strong>{a.verified && a.reason !== "comparison" ? tr("Awaiting reconciliation") : a.arrival ? tr("Urgent") : tr("Needs attention")} · {labelFor(label)}</strong>
          {a.channel && <> · {channels[a.channel]}</>}
          {a.causes.map(c => <p key={c}>{c === "empty" || c === "missing" ? tr("Missing calendar booking") :
            c.split(" · ").map(v => channels[v] ?? serviceName(v)).join(" · ")}</p>)}
          {a.arrival && <p>{bookingDate(a.arrival)} {tr("to")} {bookingDate(a.departure)} {tr("(checkout) ·")} <Link to={"/workspace/properties/" + u.propertyId +
            "/reservations?unit=" + u.id + "&night=" + a.arrival}>{tr("Review nights and closures")}</Link></p>}
          <p>{a.verified && a.reason !== "comparison" ? tr("Reconcile each linked account before resuming.") : labelFor(help)}</p>
          <p className="muted">{tr("Opened")} {when(a.opened)}{a.acknowledged && " " + tr("· Acknowledged") + " " + when(a.acknowledged)}</p>
          {!a.local && <p>{tr("Choose the")} {channels[a.channel]} {tr("account to act on this alert.")}</p>}
          <div className="work-actions">
            {a.local && !a.acknowledged && <button disabled={saving} className="secondary"
              onClick={() => send({ ...target, action: "acknowledge" })}>{tr("Acknowledge")}</button>}
            {feed && <button disabled={saving} className="secondary"
              onClick={() => send({ ...target, action: "retry_calendar" })}>{tr("Retry calendar")}</button>}
            {a.reason === "mapping" && <a href="#booking-mappings">{tr("Review mappings")}</a>}
          </div>
          {feed && a.generation > 0 && <form className="task-form" onSubmit={e => {
            e.preventDefault();
            send({ ...target, generation: a.generation, action: "verify_calendar", evidence: String(new FormData(e.currentTarget).get("evidence")).trim() });
          }}>
            <label>{tr("Channel confirmation reference")}<input name="evidence" required maxLength={160}/></label>
            <p>{tr("Check all affected records against calendar snapshot")} {a.generation}{tr(". Omit guest details and private links.")}</p>
            <button disabled={saving}>{tr("Verify calendar evidence")}</button>
          </form>}
        </div>;
      })}
    </article>)}
    <details>
      <summary>{tr("Recovery history")}</summary>
      {!data.history.length && <p>{tr("No recovery activity recorded.")}</p>}
      {data.history.map((h, index) => <p key={index}>
        <strong>{serviceName(h.action)}</strong>{h.unit && " · " + h.unit} · {h.actor} · {when(h.at)}<br/>
        {h.before && labelFor(h.before) + " → "}{labelFor(h.after)}{h.receipt && <><br/>{tr("Reference ·")} {h.receipt}</>}
      </p>)}
    </details>
  </div>;
}
