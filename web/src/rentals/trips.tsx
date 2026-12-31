import { tr, labelFor, locale, quantity } from "../i18n";
import { useEffect, useState, type FormEvent } from "react";
import { Link, useParams } from "react-router-dom";
import { api } from "../api";
import { encodeGuestFile } from "../guest-file";
import { RecoverTrip, TripAccess } from "./access";
import { TripChanges } from "./changes";
import { listings } from "./catalog";
import { NightlyQuote, path, problem, stayDates, total, useGuestAction, type Trip } from "./direct";

const label = (s: string) => labelFor(s.replaceAll("_", " "));
const property = (t: Trip) => t.translations?.[locale()]?.title || t.title || listings.find(l => l.id === t.listing)?.name || tr("Direct stay");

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
    <Link className="back" to={id ? "/trips" : "/stays"}>{id ? tr("My trips") : tr("Find a stay")}</Link>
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
  if (error) return <p role="alert">{labelFor(error)} <button onClick={refresh}>{tr("Try again")}</button></p>;
  if (!view) return <p role="status">{tr("Checking your trips…")}</p>;
  if (!Array.isArray(view)) return <TripDetails trip={view} update={set} refresh={refresh} />;
  return <>
    <h1>{tr("My trips")}</h1>
    <p>{tr("Anyone using this browser can read your trips for up to 90 days. Payments and refunds are simulated.")}</p>
    <RecoverTrip />
    {!view.length && <p>{tr("No trips here yet.")} <Link to="/stays">{tr("Search dates")}</Link></p>}
    {view.map(t => <article key={t.id}>
      <h2><Link to={"/trips/" + t.id}>{property(t)}</Link></h2>
      <p>{t.native ? "Direct Reve" : tr("Demo")} · {stayDates(t.arrival, t.departure)} · {label(t.state)}</p>
    </article>)}
    {view.length > 0 && <button className="secondary" onClick={() => {
      if (window.confirm(tr("End guest access on this browser? Save recovery codes for Direct Reve trips first. Demo access will be lost. Your reservations will remain."))) {
        void api("/direct/session", { method: "DELETE" }).then(refresh).catch(e => fail(problem(e)));
      }
    }}>{tr("End guest access")}</button>}
  </>;
}

function TripDetails({ trip: t, update, refresh }: { trip: Trip; update: (t: Trip) => void; refresh: () => void }) {
  const { send, busy, error } = useGuestAction(t.id);
  const [original, setOriginal] = useState(false);
  const translated = t.translations?.[locale()]?.policies ??
    (!t.native && t.policies === "Demo stay only. No payment is taken." ? tr(t.policies) : undefined);
  const [fileIssue, setFileIssue] = useState("");
  const base = "/api/v1" + path + "/" + t.id;
  useEffect(() => {
    if (!t.until || t.state !== "request") return;
    const timer = window.setTimeout(refresh, Math.max(1000, Date.parse(t.until) - Date.now() + 500));
    return () => window.clearTimeout(timer);
  }, [t.until, t.state, refresh]);
  async function submit(e: FormEvent<HTMLFormElement>, action: "case" | "message") {
    e.preventDefault();
    const form = e.currentTarget;
    const data = new FormData(form);
    setFileIssue("");
    let file;
    try {
      file = await encodeGuestFile(data.get("file"));
    } catch (e) {
      setFileIssue(problem(e));
      return;
    }
    void send({ action, body: data.get("body"), file,
      ...(action === "case" && { category: data.get("category"), refund: Math.round(Number(data.get("refund")) * 100) }) },
    next => { update(next); form.reset(); });
  }
  return <>
    <h1>{property(t)}</h1>
    <p>{stayDates(t.arrival, t.departure)} · {quantity("guest", t.guests)}</p>
    <p>{t.native ? "Direct Reve" : tr("Demo")} · {total(t.quote)} {tr("· No payment taken.")}</p>
    {t.policies && <details><summary>{tr("Guest policies at booking")}</summary><p dir="auto">{original ? t.policies : translated || t.policies}</p>
      {translated && translated !== t.policies && <button className="secondary" onClick={() => setOriginal(!original)}>{original ? tr("View translation") : tr("View original")}</button>}</details>}
    {t.state === "inquiry" && t.quoteExpiry && <p>{tr("Quote expires")} {new Date(t.quoteExpiry).toLocaleString(locale())}. <Link to="/stays">{tr("Search for a new quote")}</Link></p>}
    <p role="status"><strong>{t.state === "request" && t.until ? tr("Awaiting a decision · Held until") + " " +
      new Date(t.until).toLocaleString(locale()) : label(t.state)}</strong></p>
    <div className="work-actions">
      {t.state === "inquiry" && <button disabled={busy} onClick={() => void send({ action: "request" }, update)}>{tr("Request a 15-minute hold")}</button>}
      <button className="secondary" disabled={busy} onClick={refresh}>{tr("Refresh")}</button>
    </div>
    {["declined", "expired", "cancelled"].includes(t.state) && <Link to="/stays">{tr("Search other dates")}</Link>}
    {t.quotedNights && <NightlyQuote title={tr("Original nightly quote")} nights={t.quotedNights} currency={t.quote.currency} />}
    {t.history && <details>
      <summary>{tr("Trip history")}</summary>
      <ol>{t.history.map((event, i) => <li key={i}>
        <strong>{label(event.kind)}</strong> · {stayDates(event.arrival, event.departure)}<br/>
        {new Date(event.at).toLocaleString(locale())}
      </li>)}</ol>
    </details>}
    {t.native && <TripChanges trip={t} update={update} />}
    {t.native && <TripAccess tripId={t.id} />}
    {t.review && (t.review.rating ? <article>
      <h2>{tr("Your review ·")} <bdi>{t.review.rating.toLocaleString(locale())}/{(5).toLocaleString(locale())}</bdi></h2>
      <p dir="auto">{t.review.body}</p>
      {t.review.response && <p><strong>{tr("Property response")}</strong><br/><bdi>{t.review.response}</bdi></p>}
    </article> : <details>
      <summary>{tr("Review your stay")}</summary>
      <p>{tr("Share feedback privately with the property. You can submit one review for this trip.")}</p>
      <form className="direct-form" onSubmit={e => {
        e.preventDefault();
        const data = new FormData(e.currentTarget);
        void send({action:"review",rating:Number(data.get("rating")),body:data.get("body")}, update);
      }}>
        <label>{tr("Stay rating")}<select name="rating" required defaultValue="">
          <option value="" disabled>{tr("Choose a rating")}</option>
          {[5,4,3,2,1].map(n => <option key={n} value={n}>{tr("{{rating}} out of {{max}}", { rating: n.toLocaleString(locale()), max: (5).toLocaleString(locale()) })}</option>)}
        </select></label>
        <label>{tr("Your feedback")}<textarea name="body" maxLength={1000} required/></label>
        <button disabled={busy}>{tr("Submit review")}</button>
      </form>
    </details>)}
    <h2>{tr("Conversation")}</h2>
    {t.messages?.map((m, i) => <article key={i}>
      <strong>{m.guest ? tr("You") : tr("Property")}</strong> · {new Date(m.sentAt).toLocaleString(locale())}
      <p dir="auto">{m.body}</p>
      {m.files.map((file, n) => <p key={file}><a href={base + "/files/" + file}>{tr("Download attachment")} {(n + 1).toLocaleString(locale())}</a></p>)}
    </article>)}
    <form className="direct-form" onSubmit={e => submit(e, "message")}>
      <label>{tr("Message the property")}<textarea required name="body" maxLength={1000} /></label>
      {t.native && <label>{tr("JPEG, PNG or PDF up to 1 MiB")}<input type="file" name="file" accept="image/jpeg,image/png,application/pdf" /></label>}
      {fileIssue && <p role="alert">{labelFor(fileIssue)}</p>}
      <button disabled={busy}>{tr("Send message")}</button>
    </form>
    {t.cases?.map(c => <article role="status" key={c.id}>
      <strong>{label(c.category)} · {label(c.state)}</strong>
      {c.photos.map((p, n) => <p key={p.id}><a href={base + "/cases/" + c.id + "/" + p.kind + "/" + p.id}>{tr("Shared photo")} {(n + 1).toLocaleString(locale())}</a></p>)}
    </article>)}
    {["confirmed", "active", "completed", "cancelled", "no_show"].includes(t.state) && <details>
      <summary>{tr("Report an issue or request a refund")}</summary>
      <form className="direct-form" onSubmit={e => submit(e, "case")}>
        <label>{tr("Issue")}<select name="category">
          {["missing_amenities", "incorrect_listing", "cleaning", "access", "maintenance", "cancellation_dispute", "payment_dispute"].map(c =>
            <option key={c} value={c}>{label(c)}</option>)}
        </select></label>
        <label>{tr("What happened?")}<textarea required name="body" maxLength={1000} /></label>
        <label>{tr("Requested refund in")} {t.quote.currency} {tr("(optional)")}<input name="refund" type="number" min="0" max={t.quote.amount / 100} step="0.01" /></label>
        <button disabled={busy}>{tr("Submit issue for review")}</button>
      </form>
    </details>}
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
  </>;
}
