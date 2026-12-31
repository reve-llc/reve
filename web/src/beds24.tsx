import { tr, labelFor, locale } from "./i18n";
import { useState } from "react";
import { useApi } from "./api";
import { RecordView } from "./records";
import { bookingDate, useSave } from "./scheduling";

type Price = { version: string; amount: number; currency: string; basis: string; limitations: string };
type Decision = { version: number; enabled: boolean; operations: string[] | null; reason: string };
type Scan = { full: boolean; through?: string; page: number; failed: boolean; next: string };
type Review = { delivery: string; reference: string; evidence: string; receipt: string };
type Stopped = Omit<Review, "receipt"> & { arrival: string; departure: string; start?: string; finish?: string; state?: string };
type Status = { stopped: Stopped[]; closures: { night: string; confirmed: boolean }[]; pending: number; missing: number; unverified: number; managerReceipts: number; retryAt?: string; scans: Scan[] };
type View = Decision & {
  terms?: string; offer?: Price; destination?: string; available?: string[]; hourlyLimit?: number;
  history: (Decision & { actor: string; at: string; offer: Price })[]; status: Status;
};

const reads = "reservation.read", events = "event.receive", block = "availability.block", check = "operation.status";
const date = (s: string) => new Date(s).toLocaleString(locale());
const price = (p: Price) => [p.currency, (p.amount / 100).toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 }), p.basis].join(" ");
const coverage = (ops: string[] | null) => [
  ops?.includes(reads) && tr("Booking checks"), ops?.includes(events) && tr("Webhooks"),
  ops?.includes(block) && tr("Automatic closure and verification"),
].filter(Boolean).join(" · ");

type Props = { connection: string; property: string; mapping: string; label: string };

export function Beds24({ connection, mapping, property, label }: Props) {
  const path = "/booking/accounts/" + connection + "/beds24?propertyId=" + property + "&mapping=" + mapping;
  return <section className="task-form-width" style={{ overflowWrap: "anywhere" }}>
    <RecordView<View> path={path}>{v => <Controls initial={v} path={path} label={label} />}</RecordView>
  </section>;
}

function Controls({ initial, path, label }: { initial: View; path: string; label: string }) {
  const [v, setView] = useState(initial);
  const [generation, reset] = useState(0);
  const { saving, save, error } = useSave();
  const api = useApi();
  const { status, offer, available = [] } = v;
  const state = v.enabled ? "Enabled" : offer ? "Off" : "Unavailable";
  const change = (action: "enable" | "disable" | "refresh" | "review", operations?: string[], review?: Review) => {
    void save(async () => {
      const next = await api<View>(path, action === "refresh" ? {} : {
        method: "POST", body: { id: crypto.randomUUID(), action, review, version: v.version,
          ...(action === "enable" && { accepted: offer, terms: v.terms, operations }) },
      });
      setView(next);
      reset(n => n + 1);
    });
  };
  return <details>
    <summary>{tr("Beds24 ·")} {labelFor(state)} · {label}</summary>
    <p>{tr("Optional paid connector. Calendar and verified email run independently. No automatic fallback.")}</p>
    {v.reason && <p role="status">{labelFor(v.reason)}</p>}
    {offer ? <>
      <h3>{price(offer)}</h3>
      <p>{tr("Offer")} {offer.version} · {v.destination}</p>
      <p>{offer.limitations}</p>
      <p>{tr("Checks every five minutes and a nightly comparison share a limit of")} {v.hourlyLimit} {tr("requests per hour across this Beds24 account. Provider limits may delay checks.")}</p>
    </> : <p>{tr("Ask the operator to check the current assignment, price and channel permissions.")}</p>}
    {available.includes(block) && <p>{tr("Automatic closure blacks out the entire room on every channel linked to it in Beds24. Reopen manually. A Beds24 receipt confirms only the manager update. Check each channel separately because instant bookings may still arrive.")}</p>}
    {status.managerReceipts > 0 && <p role="alert">{tr("Confirmed at Beds24 ·")} {status.managerReceipts} {tr("awaiting channel verification.")}</p>}
    {v.enabled ? <>
      <strong>{tr("Approved routes ·")} {coverage(v.operations)}</strong>
      <p>{tr("Disabling stops future calls and queued work. Check any outstanding closures directly. Manage subscription billing in Beds24.")}</p>
      <button disabled={saving} className="secondary" onClick={() => change("disable")}>{tr("Disable Beds24")}</button>
      {status.scans.length === 0 && <p>{tr("Awaiting the first check.")}</p>}
      {status.scans.map(s => <p key={String(s.full)}>
        {s.full ? tr("Nightly comparison") : tr("Booking changes")} · {s.through ? tr("Checked through") + " " + date(s.through) : tr("No completed check")}<br/>
        {s.failed ? tr("Review needed ·") + " " : ""}{tr("Page")} {s.page} {tr("· Next check from")} {date(s.next)}
      </p>)}
      {status.retryAt && <p role="alert">{tr("Account paused until")} {date(status.retryAt)}{tr(". Check the provider limit.")}</p>}
    </> : offer && <form key={generation} className="task-form" onSubmit={e => {
      e.preventDefault();
      const data = new FormData(e.currentTarget);
      const ops = [reads];
      if (data.has("webhooks")) ops.push(events);
      if (data.has("closure")) ops.push(block, check);
      change("enable", ops);
    }}>
      <fieldset disabled={saving}>
        <legend>{tr("Choose routes for this assignment")}</legend>
        <label><input type="checkbox" name="bookings" required /> {tr("Check bookings and recover changes")}</label>
        {available.includes(events) && <label><input type="checkbox" name="webhooks" /> {tr("Receive booking webhooks and verify each change")}</label>}
        {available.includes(block) && <label><input type="checkbox" name="closure" /> {tr("Automatically close protected nights in Beds24 and check the result.")}</label>}
      </fieldset>
      <label><input type="checkbox" required disabled={saving} /> {tr("I approve")} {price(offer)} {tr("and the selected routes for")} {label}.</label>
      <button disabled={saving}>{tr("Approve and enable Beds24")}</button>
    </form>}
    {(status.pending > 0 || status.unverified > 0 || status.missing > 0) && <p role="alert">
      {tr("Unverified notifications")} {status.pending} {tr("· Missing bookings")} {status.missing} {tr("· Unverified closures")} {status.unverified}{tr(". Check the channel and")} <a href="#booking-sync">{tr("reconcile before reopening")}</a>.
    </p>}
    {status.closures.length > 0 && <details>
      <summary>{tr("Check closures in the reservation calendar · First 20 nights")}</summary>
      {status.closures.map(c => <p key={c.night}>{bookingDate(c.night)} · {c.confirmed ? tr("Beds24 confirmed") : tr("Beds24 result uncertain")} {tr("· Verify on channel")}</p>)}
    </details>}
    {status.stopped.map(d => <details key={d.delivery}>
      <summary>{tr("Stopped notification ·")} {d.reference} · {bookingDate(d.arrival)} {tr("to")} {bookingDate(d.departure)}</summary>
      {d.evidence ? <form className="task-form" key={d.evidence} onSubmit={e => {
        e.preventDefault();
        const data = new FormData(e.currentTarget);
        change("review", undefined, {delivery:d.delivery, evidence:d.evidence, reference:String(data.get("reference")), receipt:String(data.get("receipt"))});
      }}>
        <p>{tr("Independent record ·")} {labelFor(d.state ?? "")} · {d.start} {tr("to")} {d.finish}{tr(". Check this status and these dates on the original channel. Resolve only if they match. Reconcile afterwards.")}</p>
        <label>{tr("Confirm booking reference")}<input required name="reference" maxLength={160}/></label>
        <label>{tr("Channel receipt or status reference")}<input required name="receipt" maxLength={160}/></label>
        <button disabled={saving}>{tr("Record matching channel check")}</button>
      </form> : <p>{tr("Import a confirmed reservation or cancellation from verified email or the authorized channel API before resolving this notification.")}</p>}
    </details>)}
    {error && <p role="alert" className="error">{labelFor(error)} {tr("Refresh before retrying.")}</p>}
    <button className="secondary" disabled={saving} onClick={() => change("refresh")}>{tr("Refresh Beds24")}</button>
    {v.history.length > 0 && <details>
      <summary>{tr("Recent approval history")}</summary>
      {v.history.map(d => <article key={d.version}>
        <strong>{d.enabled ? tr("Enabled") : tr("Disabled")} · {date(d.at)}</strong>
        <p>{d.actor} · {labelFor(d.reason)}</p>
        <p>{price(d.offer)} {tr("· Offer")} {d.offer.version}<br/>{coverage(d.operations)}</p>
      </article>)}
    </details>}
  </details>;
}
