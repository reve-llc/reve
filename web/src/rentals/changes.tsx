import { calendarDay, tr, labelFor, locale } from "../i18n";
import { useState } from "react";
import { api } from "../api";
import { NightlyQuote, path, problem, stayDates, total, useGuestAction, type Trip } from "./direct";

export type Change = {
  kind: "modify" | "cancel";
  status: "review" | "expired" | "superseded" | "confirmed" | "declined" | "contact";
  arrival?: string; departure?: string; until?: string;
};

type Offer = {
  amount: number; currency: string; quoteId: string; expiresAt: string;
  nights: NonNullable<Trip["quotedNights"]>;
};

const progress = {
  review: "Awaiting a decision. Your confirmed trip is unchanged.",
  expired: "The offer expired. Check other dates or message the property.",
  superseded: "The trip changed before this request was decided. Check the current details.",
  confirmed: "Confirmed by the property.",
  declined: "Declined by the property. Contact the property to discuss another option.",
  contact: "Contact the property to complete this request.",
};

export function TripChanges({ trip, update }: { trip: Trip; update: (t: Trip) => void }) {
  const change = trip.change;
  const [offer, setOffer] = useState<Offer>();
  const [dates, setDates] = useState({ arrival: trip.arrival, departure: trip.departure });
  const [checking, setChecking] = useState(false);
  const [issue, setIssue] = useState("");
  const { send, busy, error } = useGuestAction(trip.id);
  const canAsk = trip.state === "confirmed" && trip.revision && change?.status !== "review";
  if (!canAsk && !change) return null;
  function done(next: Trip) {
    setOffer(undefined);
    setIssue("");
    setDates({ arrival: next.arrival, departure: next.departure });
    update(next);
  }
  return <section>
    {change && <p role="status"><strong>{change.kind === "cancel" ? tr("Cancellation") : tr("Date change")}</strong>
      {change.arrival && change.departure && " · " + stayDates(change.arrival, change.departure)}<br/>
      {labelFor(progress[change.status])}
      {change.status === "review" && change.until && " " + tr("Offer expires") + " " + new Date(change.until).toLocaleString(locale()) + tr(". Use Refresh to check.")}
    </p>}
    {canAsk && <>
      <details>
        <summary>{tr("Change dates")}</summary>
        <form className="direct-form" onSubmit={async e => {
          e.preventDefault();
          setChecking(true);
          setIssue("");
          setOffer(undefined);
          try {
            setOffer(await api<Offer>(path + "/" + trip.id + "/quote", {
              method: "POST", body: { ...dates, revision: trip.revision },
            }));
          } catch (e) { setIssue(problem(e)); }
          finally { setChecking(false); }
        }}>
          <p>{tr("Before arrival day you can request different dates at the same total. The original nights stay booked until approval.")}</p>
          {(["arrival", "departure"] as const).map(k => <label key={k}>{k === "arrival" ? tr("New arrival") : tr("New departure")}
            <input type="date" value={dates[k]} required disabled={checking || busy} onChange={e => {
              setDates({ ...dates, [k]: e.target.value });
              setIssue("");
              setOffer(undefined);
            }}/>
          </label>)}
          <button disabled={checking || busy}>{tr("Check new dates")}</button>
          {issue && <p role="alert" className="error">{labelFor(issue)}</p>}
        </form>
        {offer && <>
          <p><strong>{total(offer)}</strong> {tr("· Offer expires")} {new Date(offer.expiresAt).toLocaleString(locale())}</p>
          <NightlyQuote nights={offer.nights} currency={offer.currency} title={tr("Replacement rates and fees")} />
          <button disabled={busy || checking} onClick={() => void send({
            ...dates, action: "modify", revision: trip.revision, quoteId: offer.quoteId, expiresAt: offer.expiresAt,
            quote: { amount: offer.amount, currency: offer.currency }, quotedNights: offer.nights,
          }, done)}>{tr("Request date change")}</button>
        </>}
      </details>
      <details>
        <summary>{tr("Cancel stay")}</summary>
        <p>{tr("The property may confirm immediately. Cancellation does not issue a refund. Check your terms with the property.")}</p>
        <button className="secondary" disabled={busy || checking} onClick={() => {
          if (window.confirm(tr("Request cancellation of this stay from {{arrival}} to {{departure}}?", {
            arrival: calendarDay(trip.arrival), departure: calendarDay(trip.departure),
          }))) {
            void send({ action: "cancel", revision: trip.revision }, done);
          }
        }}>{tr("Request cancellation")}</button>
      </details>
    </>}
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
  </section>;
}
