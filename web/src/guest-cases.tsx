import { useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useApi, operationFor } from "./api";
import { RecordView } from "./records";
import { scheduleDate, serviceName, useSave } from "./scheduling";

const endpoint = "/booking/cases";
const cases = "/workspace/guest-cases";
type Case = {
  id: string; propertyId: string; property: string; channel: string; unit: string; admin: string;
  kind: string; severity: string; responsible: string; summary: string; category: string;
  threadId: string; stayId: string; ruleVersion: string; submitUntil: string; respondUntil?: string; disputeUntil?: string;
  basis: string; remedy: string; currency: string; requested: number; approved: number | null;
  state: string; externalId: string; revision: number; settlement: string;
};
type Entry = {
  revision: number; action: string; at: string; actor: string; note?: string; amount?: number; currency?: string;
  outcome: string; reason: string; inspectionEvent?: string; workerClaimId?: string;
};
type Source = { id: string; name: string; at: string };
type Detail = Case & {
  history: Entry[]; photos: Source[]; claims: Source[]; restriction: string;
  stays: { id: string; name: string; arrival: string; state: string }[];
  routes: Record<string, { mode: string; reason: string; effective: string }>;
  pending?: { id: string; operation: string; outcome: string; request: { note: string } };
};
type Index = { cases: Case[]; categories: Record<string,string[]> };
type Directory = {
  properties: { id: string; name: string; units: { id: string; name: string }[] }[];
  connections: { id: string; account: { channel: string; externalId: string };
    listings: { propertyId: string; unitId: string; state: string }[] }[];
};
type Thread = {id: string; connectionId: string; unitId: string; guest: string; ambiguous: boolean};

function money(value: number, currency: string) {
  return new Intl.NumberFormat(undefined, { style: "currency", currency }).format(value / 100);
}

function useCaseSave() {
  const api = useApi();
  const operation = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const { saving, save, error } = useSave();
  const change = (path: string, data: object, done: (k: Detail) => void) => save(async () => {
    operation.current = operationFor(operation.current, data);
    const result = await api<Detail>(path, { method: "POST", body: { ...data, id: operation.current.id } });
    operation.current = undefined;
    done(result);
  });
  return { saving, change, error };
}

function Intake({ directory, categories, thread }: { directory: Directory; categories: Index["categories"]; thread?: Thread }) {
  const [kind, select] = useState("guest");
  const navigate = useNavigate();
  const { saving, change, error } = useCaseSave();
  const units = directory.connections.flatMap(c => c.listings.filter(l => l.state === "confirmed" &&
    (!thread || c.id === thread.connectionId && l.unitId === thread.unitId)).map(l => {
    const p = directory.properties.find(p => p.id === l.propertyId);
    return { connectionId: c.id, propertyId: l.propertyId, unitId: l.unitId,
      name: [p?.name, p?.units.find(u => u.id === l.unitId)?.name, c.account.channel, c.account.externalId].join(" · ") };
  }));
  if (thread?.ambiguous) return <p>Verify the conversation before opening a case.</p>;
  if (!units.length) return <p>Confirm a unit in <Link to="/workspace/properties/booking-accounts">Booking accounts</Link> first.</p>;
  return <details open={!!thread}>
    <summary>Open a case{thread && " · " + thread.guest}</summary>
    <form className="task-form" onSubmit={e => {
      e.preventDefault();
      const data = new FormData(e.currentTarget);
      const get = (key: string) => String(data.get(key)).trim();
      const { connectionId, propertyId, unitId } = units[Number(get("unit"))];
      void change(endpoint, { action: "open", connectionId, propertyId, unitId, threadId: thread?.id, kind,
        category: get("category"), severity: get("severity"), responsible: get("responsible"), note: get("summary") },
        k => navigate(cases + "/" + k.id));
    }}>
      <label>Property, unit and account<select name="unit">{units.map((u, i) => <option key={i} value={i}>{u.name}</option>)}</select></label>
      <label>Type<select value={kind} onChange={e => select(e.target.value)}>
        <option value="guest">Guest complaint</option><option value="host">Host claim</option>
      </select></label>
      <label>Category<select name="category" key={kind}>{categories[kind].map(c => <option key={c} value={c}>{serviceName(c)}</option>)}</select></label>
      <label>Severity<select name="severity"><option>minor</option><option>major</option><option>critical</option></select></label>
      <label>Responsible party<select name="responsible"><option>admin</option><option>guest</option><option>host</option><option>channel</option></select></label>
      <label>Summary<textarea name="summary" maxLength={4000} required/></label>
      <button disabled={saving}>Save local case</button>
      {error && <p className="error" role="alert">{error}</p>}
    </form>
  </details>;
}

function CaseIndex({ index }: { index: Index }) {
  const [params] = useSearchParams();
  const id = params.get("thread");
  const list = index.cases.filter(k => !id || k.threadId === id);
  return <>
    <h1>Guest complaints and host claims</h1>
    <p>Use sample details for simulated accounts. To keep a conversation linked, open the case from the <Link to="/workspace/guest-inbox">guest inbox</Link>.</p>
    {id && <Link to={cases}>All cases</Link>}
    <RecordView<Directory> path="/booking/accounts">{directory => id ?
      <RecordView<Thread> key={id} path={"/booking/guest-inbox/" + encodeURIComponent(id)}>{thread =>
        <Intake directory={directory} categories={index.categories} thread={thread}/>}</RecordView> :
      <Intake directory={directory} categories={index.categories}/>}</RecordView>
    {!list.length && <p>No cases yet.</p>}
    <ul className="records">{list.map(k => <li key={k.id}>
      <Link to={cases + "/" + k.id}>
        <strong>{k.property} · {serviceName(k.category)}</strong>
        <span>{k.unit} · {k.channel} · {k.severity} · {serviceName(k.state)}</span>
        <span>{k.summary}</span>
        {k.requested > 0 && <span>{money(k.requested, k.currency)} requested · Settlement {k.settlement}</span>}
      </Link>
    </li>)}</ul>
  </>;
}

function CaseDetail({ initial }: { initial: Detail }) {
  const api = useApi();
  const [k, set] = useState(initial);
  const [action, choose] = useState("manual");
  const { change, error, saving } = useCaseSave();
  const submit = (data: object) => change(endpoint + "/" + k.id, { ...data, revision: k.revision }, updated => {
    set(updated);
    choose("manual");
  });
  const remote = ({ open: "submit", submitted: "respond", disputed: "escalate" } as Record<string,string>)[k.state];
  const deposit = k.ruleVersion === "vrbo-deposit-pilot-1";
  const pending = k.pending;
  const route = k.routes["claim." + remote];
  const financial = ["resolve","decision"].includes(action);
  const deadline = k.state === "open" ? k.submitUntil : k.state === "submitted" ? k.respondUntil :
    ["decided","disputed"].includes(k.state) ? k.disputeUntil : undefined;
  return <>
    <Link className="back" to={cases}>All cases</Link>
    <h1>{k.property} · {serviceName(k.category)}</h1>
    <p>{k.unit} · {k.channel} · {k.kind === "host" ? "Host claim" : "Guest complaint"} · {k.severity}</p>
    <p>{k.summary}</p>
    <p>Admin {k.admin} · Responsible party {k.responsible}</p>
    <div className="page-actions">
      {k.threadId && <Link to={"/workspace/guest-inbox/" + k.threadId}>Guest conversation</Link>}
      {k.stayId && <Link to={"/workspace/bookings/" + k.stayId}>Stay earnings</Link>}
      {k.stayId && <Link to={"/workspace/properties/" + k.propertyId + "/reservations#" + k.stayId}>Linked reservation</Link>}
      <Link to={cases + "/" + k.id + "/records"}>Evidence, repairs and settlement</Link>
      <Link to="/workspace/properties/booking-accounts">Booking accounts</Link>
    </div>
    <section>
      <h2>{serviceName(k.state)} · {k.externalId || "Local case"}</h2>
      <p>{serviceName(k.remedy)} · Requested {money(k.requested,k.currency)}
        {k.approved !== null && " · Approved " + money(k.approved,k.currency)}</p>
      {k.basis && <p>{deposit ? "Deposit arrangement" : "Alternative basis"} · {k.basis}</p>}
      <p>Settlement {k.settlement}. All channel actions are simulated. No payments are issued.</p>
      <p>Synthetic rules · {k.ruleVersion}{deadline && " · " + (k.state === "open" ? "Submit" : k.state === "submitted" ? "Respond" : "Escalate") + " before " + scheduleDate(deadline)}</p>
      {remote && !pending && <p role="status">Claim {remote} · {route.mode} · {route.effective || route.reason} {k.restriction}</p>}
      {pending ? <>
        <p>{pending.operation} · {serviceName(pending.outcome)} · {pending.request.note}</p>
        <div className="work-actions">
          {pending.outcome === "pending" ?
            <button disabled={saving} onClick={() => submit({ action: "reconcile", proposalId: pending.id })}>Check receipt</button> : <>
              <button disabled={saving} onClick={() => submit({ action: pending.outcome === "manual" ? "decide" : "approve", proposalId: pending.id })}>Confirm action</button>
              <button className="secondary" disabled={saving} onClick={() => submit({ action: "decline", proposalId: pending.id })}>Discard</button>
            </>}
        </div>
      </> : k.state !== "resolved" && <form className="task-form" key={k.revision} onSubmit={e => {
        e.preventDefault();
        const data = new FormData(e.currentTarget);
        const val = (name: string) => String(data.get(name) ?? "").trim();
        const [type, id] = val("evidence").split("/");
        void submit({ action, note: val("note"), ...(id ? { [type]: id } : {}),
          ...(action === "prepare" ? { remedy: val("remedy"), currency: val("currency"), basis: val("basis"), stayId: val("stayId") } : {}),
          ...(action === "prepare" || financial ? { amount: Number(val("amount")) } : {}) });
      }}>
        <label>Next step<select value={action} onChange={e => choose(e.target.value)}>
          <option value="manual">Record manual follow-up</option>
          {k.state === "open" && <option value="prepare">Prepare remedy or link stay</option>}
          <option value="evidence">Link evidence or worker claim</option>
          {remote && <option value={remote}>Propose {remote === "submit" ? "submission" : remote === "respond" ? "response" : "escalation"}</option>}
          {k.state === "submitted" && <option value="decision">Record provider decision</option>}
          {k.state === "decided" && <option value="dispute">Dispute decision</option>}
          <option value="resolve">Record final local outcome</option>
        </select></label>
        {action === "prepare" && <>
          <label>Stay<select name="stayId" defaultValue={k.stayId}>
            <option value="">No stay</option>
            {k.stays.map(s => <option key={s.id} value={s.id}>{s.name} · {s.arrival} · {s.state}</option>)}
          </select></label>
          <label>{deposit ? "Document the eligible deposit arrangement and limit" : "Document an alternative basis if needed"}<textarea name="basis" defaultValue={k.basis} maxLength={4000}/></label>
          <label>Remedy<select name="remedy" defaultValue={k.remedy}><option value="service">Service only</option>
            {k.kind === "guest" ? <><option value="partial_refund">Partial refund</option><option value="full_refund">Full refund</option></> :
              <option value="recovery">Recovery</option>}</select></label>
          <label>Currency<select name="currency" defaultValue={k.currency}><option>USD</option><option>DOP</option></select></label>
        </>}
        {action === "evidence" && <label>Internal reference<select name="evidence" required>
          <option value="">Select a property record</option>
          {k.photos.map(p => <option key={p.id} value={"inspectionEvent/" + p.id}>Inspection · {p.name} · {scheduleDate(p.at)}</option>)}
          {k.claims.map(c => <option key={c.id} value={"workerClaimId/" + c.id}>Worker claim · {c.name} · {scheduleDate(c.at)}</option>)}
        </select></label>}
        {(action === "prepare" || financial) && <label>{financial ? "Approved" : "Requested"} amount in cents
          <input key={action} name="amount" type="number" step={1} min={0} max={financial ? k.requested : 999999999999}
            required defaultValue={financial ? k.approved ?? 0 : k.requested}/></label>}
        <label>{action === remote ? "Simulated provider statement" : "Internal note"}
          <textarea key={action} name="note" maxLength={4000} required={!["prepare","evidence"].includes(action)}/></label>
        <button disabled={saving}>{action === remote ? "Propose simulated action" : "Save case update"}</button>
      </form>}
      {error && <p className="error" role="alert">{error}</p>}
    </section>
    <section><h2>Case history</h2>
      {k.history.map(e => <article key={e.revision}>
        <strong>{serviceName(e.action)} · {serviceName(e.outcome)}</strong>
        <p>{e.actor} · {scheduleDate(e.at)} · Revision {e.revision}</p>
        {e.amount != null && <p>{money(e.amount,e.currency || k.currency)}</p>}
        {e.note && <p>{e.note}</p>}{e.reason && <p>{e.reason}</p>}
        {e.inspectionEvent && <a href={api.media("/api/v1" + endpoint + "/" + k.id + "/photos/" + e.inspectionEvent)} target="_blank" rel="noreferrer">Inspection photo</a>}
        {e.workerClaimId && <p>Worker claim · {e.workerClaimId}</p>}
      </article>)}
    </section>
  </>;
}

export function GuestCases() {
  const { id } = useParams();
  return <div className="reservations" style={{ overflowWrap: "anywhere" }}>
    {id ? <RecordView<Detail> key={id} path={endpoint + "/" + encodeURIComponent(id)}>{k => <CaseDetail initial={k}/>}</RecordView>
      : <RecordView<Index> path={endpoint}>{index => <CaseIndex index={index}/>}</RecordView>}
  </div>;
}
