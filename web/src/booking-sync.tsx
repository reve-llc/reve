import { tr, labelFor, locale } from "./i18n";
import { useState } from "react";
import { Link } from "react-router-dom";
import { BookingRecovery, type Recovery } from "./booking-recovery";
import { useApi } from "./api";
import { RecordView } from "./records";
import { bookingDate, useSave } from "./scheduling";

type Stream = {
  lastAttempt: string | null; connector: string; nextPollAt: string | null; pollFailures: number;
  id: string; method: string; kind: string; checkpoint: number;
  lastSuccess: string | null; retryAt: string | null; attempts: number; problem: string;
  stale: boolean; duplicates: number; lag: number; pending: number; uncertain: number; waiting: number; conflicts: number;
};
type Monitor = Recovery & {
  asOf: string; queueSeconds: number; uncertain: number; unmatched: number; unsettled: number;
  accessUntil?: string; claimDue?: string; requestDue?: string;
};
type Comparison = {
  requestedAt: string; completedAt: string | null; manual: boolean;
  checks: {
    property: string; checkedAt: string | null; sources: number; attempts: number;
    findings: { unit: string; source: string; reason: string; arrival: string; departure: string }[];
  }[];
};
type Status = { streams: Stream[]; monitor: Monitor; reconciliation?: Comparison };
const reasons: Record<string, string> = {
  unlinked: "Block without a verified reference", missing: "Missing booking", disagreement: "Dates or status disagree", overlap: "Overlapping stays or blocks",
  disputed: "Disputed nights blocked", ambiguous: "Check the reservation reference",
  receipt: "Receipt unconfirmed", calendar: "Check the calendar feed",
};
type Props = { connection: string; active: string[]; methods: Record<string, string>; direct?: boolean };

function Activity({ monitor: m }: { monitor: Monitor }) {
  const asOf = Date.parse(m.asOf);
  const minutes = Math.floor(m.queueSeconds / 60);
  function deadline(at: string | undefined, leadMinutes: number, label: string, action: string) {
    if (!at) return null;
    const remaining = Date.parse(at) - asOf;
    const due = remaining <= leadMinutes * 60000;
    return <p role={due ? "alert" : undefined}>
      {labelFor(label)} · {new Date(at).toLocaleString(locale())}
      {due && <><br/><strong>{remaining <= 0 ? tr("Past due.") : tr("Due soon.")}</strong> {labelFor(action)}</>}
    </p>;
  }
  return <>
    <p>{tr("Checked")} {new Date(m.asOf).toLocaleString(locale())} {tr("· Oldest queued work")} {new Intl.NumberFormat(locale(), { style: "unit", unit: minutes ? "minute" : "second" }).format(minutes || m.queueSeconds)}</p>
    {minutes >= 5 && <p role="alert">{tr("Work has waited at least five minutes. Check the feed, permissions and pending deliveries.")}</p>}
    {m.uncertain > 0 && <p role="alert"><strong>{tr("Unconfirmed operations ·")} {m.uncertain}.</strong> {tr("Check original receipts before retrying.")}</p>}
    {deadline(m.accessUntil, 1440, "Browser permission ends", "Check provider permission and pair with the Owner again.")}
    {deadline(m.requestDue, 5, "Next reservation request expires", "Review pending requests on the reservation calendar.")}
    {deadline(m.claimDue, 1440, "Next case deadline", "Review the current decision and source cutoff in Guest cases.")}
    {m.unsettled > 0 && <p role="alert"><Link to="/workspace/guest-cases">{tr("Guest cases")}</Link> {tr("· Incomplete settlements ·")} {m.unsettled}</p>}
    {m.unmatched > 0 && <p role="alert"><Link to="/workspace/booking-accounting">{tr("Booking accounting")}</Link> {tr("· Unmatched allocations ·")} {m.unmatched}{tr(". Check simulated receipts and adjustments.")}</p>}
  </>;
}

export function BookingSync({ connection, active, methods, direct }: Props) {
  const api = useApi();
  const [refresh, setRefresh] = useState(0);
  const { save, saving, error } = useSave();
  const path = "/booking/accounts/" + connection + "/sync";
  const send = (body: object) => void save(async () => {
    await api<Status>(path, { method: "POST", body });
    setRefresh(n => n + 1);
  });
  return <section>
    <h2 id="booking-sync">{tr("Synchronization")}</h2>
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
    <RecordView<Status> path={path} key={refresh}>{({ streams, monitor, reconciliation: run }) => <>
      <BookingRecovery data={monitor} calendar={active.includes("calendar")} saving={saving} send={send}/>
      <Activity monitor={monitor}/>
      <h3>{tr("Reservation reconciliation")}</h3>
      <p>{direct ? tr("Compare Direct stays, holds and decision receipts.") :
        tr("Compare saved records after an outage. Check disputed dates with the channel before reopening any nights.")}</p>
      {!run ? <p>{tr("No comparison yet.")}</p> : <>
        <p>{run.manual ? tr("On demand") : tr("Nightly")} · {run.completedAt ?
          tr("Completed") + " " + new Date(run.completedAt).toLocaleString(locale()) :
          tr("Pending since") + " " + new Date(run.requestedAt).toLocaleString(locale())}</p>
        {!run.checks.length && run.completedAt && <p>{tr("No mapped properties to check.")}</p>}
        {run.checks.map((check, i) => <div key={i}>
          <p><strong>{check.property}</strong> · {!check.checkedAt ?
            (check.attempts ? tr("Interrupted. Retry to finish.") : tr("Waiting")) :
            direct ? tr("Direct stays and holds checked") : check.sources + (check.sources === 1 ? " " + tr("source record") : " " + tr("source records"))}</p>
          {check.checkedAt && (!check.findings.length ? <p>{tr("No differences found.")}</p> :
            <ul>{check.findings.map((item, j) => <li key={j}>
              {item.unit && <strong>{item.unit} · </strong>}{labelFor(methods[item.source] || item.source)} · {labelFor(reasons[item.reason] || item.reason)}
              {item.arrival && <><br/>{bookingDate(item.arrival)} {tr("to")} {bookingDate(item.departure)} {tr("(checkout)")}</>}
            </li>)}</ul>)}
        </div>)}
      </>}
      <button className="secondary" disabled={saving} onClick={() => send({ action: "reconcile" })}>{tr("Reconcile now")}</button>
      {!direct && !streams.length && <p>{tr("No reservation or availability feed started yet.")}</p>}
      {streams.map(s => <div key={s.id}>
        <h3>{labelFor(methods[s.method])} · {s.kind === "reservation.read" ? tr("Reservations") : tr("Availability")}</h3>
        {s.connector === "beds24" && <p>{tr("See Beds24 below for the current assignment, quota and approval.")}</p>}
        {s.connector === "production" && <p>{s.method === "calendar" ? tr("Scheduled every 15 minutes. Check each mapped feed below.") :
          s.method === "email" ? tr("On delivery from the authorized relay.") : tr("On webhook delivery and every 5 minutes, subject to quota.")}</p>}
        {s.pollFailures > 0 && <p role="alert">{tr("Recovery polls failed ·")} {s.pollFailures}{tr(". Check adapter access and quota.")}</p>}
        {s.nextPollAt && active.includes(s.method) && <p>{tr("Next recovery poll ·")} {new Date(s.nextPollAt).toLocaleString(locale())}</p>}
        <p>{tr("Last attempt ·")} {s.lastAttempt ? new Date(s.lastAttempt).toLocaleString(locale()) : tr("Never")}</p>
        <p>{s.connector === "production" ? tr("Last successful import") : tr("Last successful poll")} · {s.lastSuccess ? new Date(s.lastSuccess).toLocaleString(locale()) : tr("Never")}<br/>
          {tr("Through position")} {s.checkpoint} · {s.lag} {s.lag === 1 ? tr("position") : tr("positions")} {tr("behind ·")} {s.pending} {s.pending === 1 ? tr("acknowledgment") : tr("acknowledgments")} {tr("pending")}<br/>
          {s.attempts} {tr("consecutive poll")} {s.attempts === 1 ? tr("failure") : tr("failures")} · {s.duplicates} {tr("duplicate")} {s.duplicates === 1 ? tr("delivery") : tr("deliveries")} {tr("ignored")}</p>
        {s.stale && active.includes(s.method) && <p role="alert">{tr("Poll overdue. Check the scheduler and method access.")}</p>}
        {!active.includes(s.method) && <p>{tr("Restore method access before resuming.")}</p>}
        {s.problem === "gap" && <p>{tr("Supply the missing feed starting at position")} {s.checkpoint + 1}{tr(". Later changes are held.")}</p>}
        {s.problem === "import" && <p>{tr("Import interrupted. Check property access and the source, then replay.")}</p>}
        {s.problem && <p>{s.attempts >= 5 ? tr("Automatic retries paused.") :
          s.retryAt && tr("Next attempt ·") + " " + new Date(s.retryAt).toLocaleString(locale())}</p>}
        {s.waiting > 0 && <p>{tr("Confirm the listing mappings below and replay")} {s.waiting} {tr("waiting changes.")}</p>}
        {s.conflicts > 0 && <p role="alert">{s.conflicts} {tr("overlaps or conflicting records. Verify references and dates with the source before sending corrections.")}</p>}
        {s.uncertain > 0 && <p role="alert">{s.uncertain} {tr("deliveries need review. Replay checks their status before any retry.")}</p>}
        {s.connector === "production" && s.method === "api" && active.includes(s.method) &&
          <button className="secondary" disabled={saving || !!s.nextPollAt && Date.parse(s.nextPollAt) > Date.parse(monitor.asOf)}
            onClick={() => send({ action: "backfill", streamId: s.id })}>{tr("Backfill from API")}</button>}
        {s.connector === "simulator" && s.problem === "gap" && s.method !== "browser" && active.includes(s.method) &&
          <form className="task-form" onSubmit={event => {
            event.preventDefault();
            const form = new FormData(event.currentTarget);
            void save(async () => {
              const events = JSON.parse(String(form.get("events")));
              await api<Status>(path, { method: "POST", body: { action: "backfill", method: s.method, kind: s.kind, events } });
              setRefresh(n => n + 1);
            });
          }}>
            <label>{tr("Synthetic changes from position")} {s.checkpoint + 1} {tr("(JSON array)")}<textarea required name="events"/></label>
            <button disabled={saving}>{tr("Backfill missing changes")}</button>
          </form>}
        {s.connector !== "beds24" && <button className="secondary" disabled={saving || !active.includes(s.method)}
          onClick={() => send({ action: "replay", method: s.method, kind: s.kind })}>{tr("Replay changes and check deliveries")}</button>}
      </div>)}
    </>}</RecordView>
    <button className="secondary" disabled={saving} onClick={() => setRefresh(n => n + 1)}>{tr("Refresh sync status")}</button>
  </section>;
}
