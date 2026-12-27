import { useEffect, useState, type FormEvent } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api";
import { listings } from "./catalog";
import { NightlyQuote, path, problem, total, useGuestAction, type Trip } from "./direct";

const label = (s: string) => s.replaceAll("_", " ");
const property = (t: Trip) => t.title || listings.find(l => l.id === t.listing)?.name || "Direct stay";

export function GuestTrips() {
  const { id } = useParams();
  const [version, reload] = useState(0);
  const [visible, show] = useState(!document.hidden);
  useEffect(() => {
    const check = () => { show(!document.hidden); reload(n => n + 1); };
    document.addEventListener("visibilitychange", check);
    window.addEventListener("pageshow", check);
    return () => {
      document.removeEventListener("visibilitychange", check);
      window.removeEventListener("pageshow", check);
    };
  }, []);
  return <main className="rentals-width rentals-detail direct-trips">
    <Link className="back" to={id ? "/trips" : "/stays"}>{id ? "My trips" : "Find a stay"}</Link>
    {visible && <TripView key={(id ?? "") + version} id={id} refresh={() => reload(n => n + 1)} />}
  </main>;
}

function TripView({ id, refresh }: { id?: string; refresh: () => void }) {
  const [view, set] = useState<Trip | Trip[]>();
  const [error, fail] = useState("");
  useEffect(() => {
    const c = new AbortController();
    api<Trip | Trip[]>(path + (id ? "/" + encodeURIComponent(id) : ""), { signal: c.signal })
      .then(set).catch(() => { if (!c.signal.aborted) fail("Trip unavailable. Use the browser where you made the request."); });
    return () => c.abort();
  }, [id]);
  if (error) return <p role="alert">{error} <button onClick={refresh}>Try again</button></p>;
  if (!view) return <p role="status">Checking your trips…</p>;
  if (!Array.isArray(view)) return <TripDetails trip={view} update={set} refresh={refresh} />;
  return <>
    <h1>My trips</h1>
    <p>Demo trips are private to this browser for up to 90 days. Payments and refunds are simulated.</p>
    {!view.length && <p>No trips here yet. <Link to="/stays">Search dates</Link></p>}
    {view.map(t => <article key={t.id}>
      <h2><Link to={"/trips/" + t.id}>{property(t)}</Link></h2>
      <p>{t.arrival} to {t.departure} · {label(t.state)}</p>
    </article>)}
    {view.length > 0 && <button className="secondary" onClick={() => {
      if (window.confirm("End guest access on this browser? You will lose access to these trips. Your reservations will remain.")) {
        void api("/direct/session", { method: "DELETE" }).then(refresh).catch(e => fail(problem(e)));
      }
    }}>End guest access</button>}
  </>;
}

function TripDetails({ trip: t, update, refresh }: { trip: Trip; update: (t: Trip) => void; refresh: () => void }) {
  const { send, busy, error } = useGuestAction(t.id);
  const base = "/api/v1" + path + "/" + t.id;
  useEffect(() => {
    if (!t.until || t.state !== "request") return;
    const timer = window.setTimeout(refresh, Math.max(1000, Date.parse(t.until) - Date.now() + 500));
    return () => window.clearTimeout(timer);
  }, [t.until, t.state, refresh]);
  function submit(e: FormEvent<HTMLFormElement>, action: "case" | "message") {
    e.preventDefault();
    const form = e.currentTarget;
    const data = new FormData(form);
    void send({ action, body: data.get("body"),
      ...(action === "case" && { category: data.get("category"), refund: Math.round(Number(data.get("refund")) * 100) }) },
    next => { update(next); form.reset(); });
  }
  return <>
    <h1>{property(t)}</h1>
    <p>{t.arrival} to {t.departure} · {t.guests} {t.guests === 1 ? "guest" : "guests"}</p>
    <p>{total(t.quote)} · Simulated. No payment taken.</p>
    <p role="status"><strong>{t.state === "request" && t.until ? "Awaiting a decision · Held until " +
      new Date(t.until).toLocaleString() : label(t.state)}</strong></p>
    <div className="work-actions">
      {t.state === "inquiry" && <button disabled={busy} onClick={() => void send({ action: "request" }, update)}>Request a 15-minute hold</button>}
      <button className="secondary" disabled={busy} onClick={refresh}>Refresh</button>
    </div>
    {["declined", "expired", "cancelled"].includes(t.state) && <Link to="/stays">Search other dates</Link>}
    {t.quotedNights && <NightlyQuote title="Original nightly quote" nights={t.quotedNights} currency={t.quote.currency} />}
    {t.history && <details>
      <summary>Trip history</summary>
      <ol>{t.history.map((event, i) => <li key={i}>
        <strong>{label(event.kind)}</strong> · {event.arrival} to {event.departure}<br/>
        {new Date(event.at).toLocaleString()}
      </li>)}</ol>
    </details>}
    <h2>Conversation</h2>
    {t.messages?.map((m, i) => <article key={i}>
      <strong>{m.guest ? "You" : "Property"}</strong> · {new Date(m.sentAt).toLocaleString()}
      <p>{m.body}</p>
      {m.files.map((file, n) => <p key={file}><a href={base + "/files/" + file}>Download attachment {n + 1}</a></p>)}
    </article>)}
    <form className="direct-form" onSubmit={e => submit(e, "message")}>
      <label>Message the property<textarea required name="body" maxLength={1000} /></label>
      <button disabled={busy}>Send message</button>
    </form>
    {t.cases?.map(c => <article role="status" key={c.id}>
      <strong>{label(c.category)} · {label(c.state)}</strong>
      {c.photos.map((p, n) => <p key={p.id}><a href={base + "/cases/" + c.id + "/" + p.kind + "/" + p.id}>Shared photo {n + 1}</a></p>)}
    </article>)}
    {["confirmed", "active", "completed", "cancelled", "no_show"].includes(t.state) && <details>
      <summary>Report an issue or request a refund</summary>
      <form className="direct-form" onSubmit={e => submit(e, "case")}>
        <label>Issue<select name="category">
          {["missing_amenities", "incorrect_listing", "cleaning", "access", "maintenance", "cancellation_dispute", "payment_dispute"].map(c =>
            <option key={c} value={c}>{label(c)}</option>)}
        </select></label>
        <label>What happened?<textarea required name="body" maxLength={1000} /></label>
        <label>Requested refund in {t.quote.currency} (optional)<input name="refund" type="number" min="0" max={t.quote.amount / 100} step="0.01" /></label>
        <button disabled={busy}>Submit issue for review</button>
      </form>
    </details>}
    {error && <p role="alert" className="error">{error}</p>}
  </>;
}
