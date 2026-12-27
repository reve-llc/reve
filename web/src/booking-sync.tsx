import { useState } from "react";
import { Link } from "react-router-dom";
import { BookingRecovery, type Recovery } from "./booking-recovery";
import { useApi } from "./api";
import { RecordView } from "./records";
import { useSave } from "./scheduling";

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
      {label} · {new Date(at).toLocaleString()}
      {due && <><br/><strong>{remaining <= 0 ? "Past due." : "Due soon."}</strong> {action}</>}
    </p>;
  }
  return <>
    <p>Checked {new Date(m.asOf).toLocaleString()} · Oldest queued work {minutes ? minutes + " min" : m.queueSeconds + " s"}</p>
    {minutes >= 5 && <p role="alert">Work has waited at least five minutes. Check the feed, permissions and pending deliveries.</p>}
    {m.uncertain > 0 && <p role="alert"><strong>Unconfirmed operations · {m.uncertain}.</strong> Check original receipts before retrying.</p>}
    {deadline(m.accessUntil, 1440, "Browser permission ends", "Check provider permission and pair with the Owner again.")}
    {deadline(m.requestDue, 5, "Next reservation request expires", "Review pending requests on the reservation calendar.")}
    {deadline(m.claimDue, 1440, "Next case deadline", "Review the current decision and source cutoff in Guest cases.")}
    {m.unsettled > 0 && <p role="alert"><Link to="/workspace/guest-cases">Guest cases</Link> · Incomplete settlements · {m.unsettled}</p>}
    {m.unmatched > 0 && <p role="alert"><Link to="/workspace/booking-accounting">Booking accounting</Link> · Unmatched allocations · {m.unmatched}. Check simulated receipts and adjustments.</p>}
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
    <h2 id="booking-sync">Synchronization</h2>
    {error && <p role="alert" className="error">{error}</p>}
    <RecordView<Status> path={path} key={refresh}>{({ streams, monitor, reconciliation: run }) => <>
      <BookingRecovery data={monitor} calendar={active.includes("calendar")} saving={saving} send={send}/>
      <Activity monitor={monitor}/>
      <h3>Reservation reconciliation</h3>
      <p>{direct ? "Compare Direct stays, holds and decision receipts." :
        "Compare saved records after an outage. Check disputed dates with the channel before reopening any nights."}</p>
      {!run ? <p>No comparison yet.</p> : <>
        <p>{run.manual ? "On demand" : "Nightly"} · {run.completedAt ?
          "Completed " + new Date(run.completedAt).toLocaleString() :
          "Pending since " + new Date(run.requestedAt).toLocaleString()}</p>
        {!run.checks.length && run.completedAt && <p>No mapped properties to check.</p>}
        {run.checks.map((check, i) => <div key={i}>
          <p><strong>{check.property}</strong> · {!check.checkedAt ?
            (check.attempts ? "Interrupted. Retry to finish." : "Waiting") :
            direct ? "Direct stays and holds checked" : check.sources + (check.sources === 1 ? " source record" : " source records")}</p>
          {check.checkedAt && (!check.findings.length ? <p>No differences found.</p> :
            <ul>{check.findings.map((item, j) => <li key={j}>
              {item.unit && <strong>{item.unit} · </strong>}{methods[item.source] || item.source} · {reasons[item.reason] || item.reason}
              {item.arrival && <><br/>{item.arrival} to {item.departure} (checkout)</>}
            </li>)}</ul>)}
        </div>)}
      </>}
      <button className="secondary" disabled={saving} onClick={() => send({ action: "reconcile" })}>Reconcile now</button>
      {!direct && !streams.length && <p>No reservation or availability feed started yet.</p>}
      {streams.map(s => <div key={s.id}>
        <h3>{methods[s.method]} · {s.kind === "reservation.read" ? "Reservations" : "Availability"}</h3>
        {s.connector === "beds24" && <p>See Beds24 below for the current assignment, quota and approval.</p>}
        {s.connector === "production" && <p>{s.method === "calendar" ? "Scheduled every 15 minutes. Check each mapped feed below." :
          s.method === "email" ? "On delivery from the authorized relay." : "On webhook delivery and every 5 minutes, subject to quota."}</p>}
        {s.pollFailures > 0 && <p role="alert">Recovery polls failed · {s.pollFailures}. Check adapter access and quota.</p>}
        {s.nextPollAt && active.includes(s.method) && <p>Next recovery poll · {new Date(s.nextPollAt).toLocaleString()}</p>}
        <p>Last attempt · {s.lastAttempt ? new Date(s.lastAttempt).toLocaleString() : "Never"}</p>
        <p>{s.connector === "production" ? "Last successful import" : "Last successful poll"} · {s.lastSuccess ? new Date(s.lastSuccess).toLocaleString() : "Never"}<br/>
          Through position {s.checkpoint} · {s.lag} {s.lag === 1 ? "position" : "positions"} behind · {s.pending} {s.pending === 1 ? "acknowledgment" : "acknowledgments"} pending<br/>
          {s.attempts} consecutive poll {s.attempts === 1 ? "failure" : "failures"} · {s.duplicates} duplicate {s.duplicates === 1 ? "delivery" : "deliveries"} ignored</p>
        {s.stale && active.includes(s.method) && <p role="alert">Poll overdue. Check the scheduler and method access.</p>}
        {!active.includes(s.method) && <p>Restore method access before resuming.</p>}
        {s.problem === "gap" && <p>Supply the missing feed starting at position {s.checkpoint + 1}. Later changes are held.</p>}
        {s.problem === "import" && <p>Import interrupted. Check property access and the source, then replay.</p>}
        {s.problem && <p>{s.attempts >= 5 ? "Automatic retries paused." :
          s.retryAt && "Next attempt · " + new Date(s.retryAt).toLocaleString()}</p>}
        {s.waiting > 0 && <p>Confirm the listing mappings below and replay {s.waiting} waiting changes.</p>}
        {s.conflicts > 0 && <p role="alert">{s.conflicts} overlaps or conflicting records. Verify references and dates with the source before sending corrections.</p>}
        {s.uncertain > 0 && <p role="alert">{s.uncertain} deliveries need review. Replay checks their status before any retry.</p>}
        {s.connector === "production" && s.method === "api" && active.includes(s.method) &&
          <button className="secondary" disabled={saving || !!s.nextPollAt && Date.parse(s.nextPollAt) > Date.parse(monitor.asOf)}
            onClick={() => send({ action: "backfill", streamId: s.id })}>Backfill from API</button>}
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
            <label>Synthetic changes from position {s.checkpoint + 1} (JSON array)<textarea required name="events"/></label>
            <button disabled={saving}>Backfill missing changes</button>
          </form>}
        {s.connector !== "beds24" && <button className="secondary" disabled={saving || !active.includes(s.method)}
          onClick={() => send({ action: "replay", method: s.method, kind: s.kind })}>Replay changes and check deliveries</button>}
      </div>)}
    </>}</RecordView>
    <button className="secondary" disabled={saving} onClick={() => setRefresh(n => n + 1)}>Refresh sync status</button>
  </section>;
}
