import { calendarDay, tr, labelFor, locale, quantity } from "../i18n";
import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, operationFor } from "../api";

type QuotedNight = { night: string; rate: number; fee: number };
type Quote = { quoteId?: string; expiresAt?: string; currency: string; amount: number; nights?: QuotedNight[] };

export function NightlyQuote({ nights, currency, title }: { nights: QuotedNight[]; currency: string; title: string }) {
  return <details>
    <summary>{title}</summary>
    {nights.map(n => <p key={n.night}>{calendarDay(n.night)} {tr("· Rate")} {(n.rate / 100).toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 })} {currency} {tr("· Fee")} {(n.fee / 100).toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 })} {currency}</p>)}
  </details>;
}

export type Trip = {
  translations?: Record<string, { title?: string; policies?: string }>;
  review?: {rating:number; body:string; response?:string};
  native?: boolean; revision?: number; change?: import("./changes").Change;
  quoteExpiry?: string; policies?: string;
  id: string; listing: string; title?: string; arrival: string; departure: string; guests: number;
  quote: Quote; state: string; until?: string;
  quotedNights?: QuotedNight[];
  history?: { kind: string; arrival: string; departure: string; at: string }[];
  messages?: { guest: boolean; body: string; sentAt: string; files: string[] }[];
  cases?: { id: string; category: string; state: string; photos: { id: string; kind: string }[] }[];
};

export const path = "/direct/trips";
export const problem = (e: unknown) => e instanceof Error ? e.message : "Try again in a moment.";
export const total = (q: Quote) => (q.amount / 100).toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + " " + q.currency + " " + tr("total");
export const stayDates = (arrival: string, departure: string) =>
  tr("{{arrival}} to {{departure}}", { arrival: calendarDay(arrival), departure: calendarDay(departure) });

export function useQuotes(section: string, search: URLSearchParams): { loading?: boolean; quotes?: Record<string, Quote>; error?: string } {
  const arrival = search.get("start");
  const departure = search.get("end");
  const query = section === "stays" && arrival && departure ? new URLSearchParams({
    arrival, departure, breakdown: "1", guests: search.get("guests") || "1",
  }).toString() : "";
  const [data, set] = useState<{ query: string; quotes?: Record<string, Quote>; error?: string }>();
  useEffect(() => {
    if (!query) return;
    const controller = new AbortController();
    api<Record<string, Quote>>("/direct/search?" + query, { signal: controller.signal })
      .then(quotes => set({ query, quotes }))
      .catch(e => { if (!controller.signal.aborted) set({ query, error: problem(e) }); });
    return () => controller.abort();
  }, [query]);
  if (!query) return {};
  if (data?.query !== query) return { loading: true };
  return data;
}

// Reuse the operation ID on an unchanged retry after a lost response.
// No guest data or session credentials are stored in web storage.
export function useGuestAction(id = "") {
  const last = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function send(body: object, done: (trip: Trip) => void) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      last.current = operationFor(last.current, body);
      if (!id) await api("/direct/session", { method: "POST" });
      const result = await api<Trip>(path + (id ? "/" + id : ""), { method: "POST", body: { ...body, id: last.current.id } });
      last.current = undefined;
      done(result);
    } catch (e) {
      setError(problem(e));
    } finally {
      setBusy(false);
    }
  }
  return { send, busy, error };
}

export function StartTrip({ listing, search, quote }: { listing: string; search: URLSearchParams; quote: Quote }) {
  const navigate = useNavigate();
  const { send, busy, error } = useGuestAction();
  const arrival = search.get("start") ?? "", departure = search.get("end") ?? "", guests = Number(search.get("guests") || 1);
  return <form className="direct-form" onSubmit={e => {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const action = (e.nativeEvent as SubmitEvent).submitter?.getAttribute("value") ?? "inquire";
    void send({ action, listing, arrival, departure, guests, quotedNights: quote.nights, quoteId: quote.quoteId, expiresAt: quote.expiresAt,
      quote: { currency: quote.currency, amount: quote.amount }, guest: String(data.get("guest")).trim(),
      body: String(data.get("body")).trim() }, trip => navigate("/trips/" + trip.id));
  }}>
    <h2>{tr("Request a stay")}</h2>
    <p>{stayDates(arrival, departure)} · {quantity("guest", guests)}</p>
    <strong>{total(quote)}</strong>
    {quote.nights && <NightlyQuote title={tr("Rates and fees by night")} nights={quote.nights} currency={quote.currency} />}
    {quote.expiresAt ? <p><strong>Direct Reve</strong> {tr("· Quote expires")} {new Date(quote.expiresAt).toLocaleString(locale())}{tr(". Refresh to check the latest price.")}</p> :
      <p>{tr("Demo only. Use sample details.")}</p>}
    <p>{tr("Questions leave dates open. Requests hold dates for 15 minutes while the property decides. No payment is taken.")}</p>
    <label>{tr("Guest name")}<input name="guest" maxLength={100} autoComplete="off" required /></label>
    <label>{tr("Question or note")}<textarea name="body" maxLength={1000} /></label>
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
    <div className="work-actions">
      <button value="request" disabled={busy}>{tr("Request dates")}</button>
      <button className="secondary" value="inquire" disabled={busy}>{tr("Ask a question")}</button>
    </div>
    <p className="rentals-place">{tr("Return to My trips in this browser for updates. Anyone using this browser can see your trips.")}</p>
  </form>;
}
