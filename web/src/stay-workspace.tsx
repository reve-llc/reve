import { useApi } from "./api";
import { useEffect, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import { RecordView } from "./records";

type Dates = { arrival: string; departure: string };
type Stay = Dates & {
  id: string; propertyId: string; property: string; unit: string; channel: string; state: string;
  production?: boolean; pending: boolean; guest?: string; reference?: string;
};
type Receipt = { date: string; received: string; shares: { stayId: string; amount: string }[] };
type Line = {
  label: string; amount: string; reference?: string; net?: string; fee?: string; caseId?: string; journalId?: string;
};
type Detail = {
  stages?: { label: string; total: string; net?: string; outstanding?: string; lines: Line[] }[];
  cases?: {
    id: string; category: string; remedy: string; state: string; settlement: string; approved?: string;
    photos?: { id: string; kind: string }[];
  }[];
  threads?: string[];
  jobs: { id: string; title: string; state: string }[];
  history: (Dates & { revision: number; kind: string })[];
};
type View = { admin: boolean; stays: Stay[]; receipts?: Receipt[]; detail?: Detail };

const home = "/workspace/bookings";
const dates = (s: Dates) => s.arrival + " to " + s.departure;
const caption = (s: Stay) => [s.unit, s.channel, s.production ? "Production" : "Demo", s.state.replaceAll("_", " "), s.guest, s.reference].filter(Boolean).join(" · ");

function Results({ stays, receipts, admin }: View) {
  if (!stays.length) return <p role="status">No matching stays. Try a different property or date.</p>;
  const byId = new Map(stays.map(s => [s.id, s]));
  return <>
    {receipts?.map((r, i) => <article key={i}>
      <h2>Received {r.received}</h2>
      <p>{r.date} · Matching stays</p>
      {r.shares.map(share => {
        const s = byId.get(share.stayId)!;
        return <p key={s.id}><Link to={home + "/" + s.id + (admin ? "" : "?statement")}>{s.property} · {dates(s)}</Link> · {share.amount}</p>;
      })}
    </article>)}
    <h2>Reservations</h2>
    {stays.map(s => <article key={s.id}>
      <Link to={home + "/" + s.id + (admin ? "" : "?statement")}>{s.property} · {dates(s)}</Link>
      <p>{caption(s)}{s.pending && " · Sync pending"}</p>
    </article>)}
  </>;
}

function Reservation({ stay, detail, admin }: { stay: Stay; detail: Detail; admin: boolean }) {
  const api = useApi();
  return <>
    <h2>{stay.property} · {dates(stay)}</h2>
    <p>{caption(stay)}</p>
    {stay.pending && <p role="status">Sync pending. Refresh before relying on these dates.</p>}
    <div className="page-actions">
      <Link to={"/workspace/properties/" + stay.propertyId + "/reservations#" + stay.id}>Reservation calendar</Link>
      {admin && <Link to="/workspace/booking-accounting">Booking accounting</Link>}
    </div>
    {!detail.stages?.length && <p>No matched earnings yet. Check the booking with the Admin.</p>}
    {detail.stages?.map((stage, index) => <article key={index}>
      <h2>{stage.label} · {stage.total}</h2>
      {stage.net && <p>After management fees · <strong>{stage.net}</strong></p>}
      {stage.outstanding && <p className="error">Unmatched {stage.outstanding}. Check the payout and receipt.</p>}
      {stage.lines.map((line, i) => <p key={i}>
        {line.label} · <strong>{line.amount}</strong>{line.reference && " · " + line.reference}
        {line.net && <><br/>Fee {line.fee} · Owner allocation {line.net}</>}
        {detail.cases?.some(c => c.id === line.caseId) && <> · <a href={"#case-" + line.caseId}>Case decision</a></>}
        {line.journalId && <> · <Link to={"/workspace/finance/Accounting" + (admin ? "" : "?statement") + "#entry-" + line.journalId}>Statement entry</Link></>}
      </p>)}
    </article>)}
    {detail.cases?.map(c => <article key={c.id} id={"case-" + c.id}>
      <h2>{c.category.replaceAll("_", " ")} · {c.state}</h2>
      <p>{c.remedy.replaceAll("_", " ")}{c.approved && " · Approved " + c.approved} · Settlement {c.settlement}</p>
      <div className="page-actions">
        {admin && <Link to={"/workspace/guest-cases/" + c.id}>Review case</Link>}
        {c.photos?.map((photo, i) => <a key={photo.id} href={api.media("/api/v1/booking/cases/" + c.id +
          (admin ? "/records/" : "/shared/") + photo.kind + "/" + photo.id)}>Photo {i + 1}</a>)}
      </div>
    </article>)}
    {detail.threads?.map((id, i) => <p key={id}><Link to={"/workspace/guest-inbox/" + id}>Guest conversation {i + 1}</Link></p>)}
    {admin && !detail.threads?.length && <p>No verified conversation. Check the <Link to="/workspace/guest-inbox">guest inbox</Link>.</p>}
    {detail.jobs.map(job => <p key={job.id}><Link to={"/workspace/jobs/" + job.id}>{job.title}</Link> · {job.state.replaceAll("_", " ")}</p>)}
    <h2>Stay history</h2>
    {detail.history.map(e => <p key={e.revision}>Revision {e.revision} · {e.kind.replaceAll("_", " ")} · {dates(e)}</p>)}
  </>;
}

export function StayWorkspace() {
  const { id } = useParams();
  const [params] = useSearchParams();
  const [query, search] = useState("");
  const [revision, reload] = useState(0);
  const [visible, show] = useState(!document.hidden);
  const refresh = () => reload(n => n + 1);
  useEffect(() => {
    const check = () => {
      if (document.hidden) search("");
      show(!document.hidden);
      refresh();
    };
    window.addEventListener("pageshow", check);
    document.addEventListener("visibilitychange", check);
    return () => {
      window.removeEventListener("pageshow", check);
      document.removeEventListener("visibilitychange", check);
    };
  }, []);
  if (!visible) return null;
  const filter = new URLSearchParams();
  for (const key of ["propertyId", "jobId"]) if (params.has(key)) filter.set(key, params.get(key)!);
  const scoped = filter.size > 0;
  if (query) filter.set("q", query);
  const path = "/booking/stays" + (id ? "/" + encodeURIComponent(id) : "?" + filter);
  return <div className="reservations">
    {(id || scoped) && <Link className="back" to={home}>All stays</Link>}
    <h1>Stay earnings</h1>
    {!id && <form className="page-actions" style={{ alignItems: "end" }} onSubmit={e => {
      e.preventDefault();
      search(String(new FormData(e.currentTarget).get("search")).trim());
      refresh();
    }}>
      <label>Search stays<input name="search" type="search" defaultValue={query} autoComplete="off"/></label>
      <button>Search</button>
    </form>}
    <RecordView<View> key={path + ":" + revision} path={path}>{view => <>
      <p className="muted">Simulated settlement{!view.admin && " · Your share only"}</p>
      {view.detail ? <Reservation stay={view.stays[0]} detail={view.detail} admin={view.admin} /> : <Results {...view}/>}
      {id && <button onClick={refresh}>Refresh</button>}
    </>}</RecordView>
  </div>;
}
