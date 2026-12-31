import { tr, labelFor, locale } from "./i18n";
import { type ServiceDirectory as Directory, serviceUnits, ChannelReceipt } from "./guest-service";
import { useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useApi, operationFor } from "./api";
import { RecordView } from "./records";
import { bookingDate, scheduleDate, serviceName, useSave } from "./scheduling";

const endpoint = "/booking/cases";
const cases = "/workspace/guest-cases";
type Case = {
  production: boolean; received:boolean; mappingId?: string; listing?: string; room?: string; destination?: string;
  id: string; propertyId: string; property: string; channel: string; unit: string; admin: string;
  kind: string; severity: string; responsible: string; summary: string; category: string;
  threadId: string; stayId: string; ruleVersion: string; submitUntil: string; respondUntil?: string; disputeUntil?: string;
  basis: string; remedy: string; currency: string; requested: number; approved: number | null;
  state: string; externalId: string; revision: number; settlement: string;
};
type Entry = {
  receipt?: string; deadline?: string; revision: number; action: string; at: string; actor: string; note?: string; amount?: number; currency?: string;
  outcome: string; reason: string; inspectionEvent?: string; workerClaimId?: string;
};
type Source = { id: string; name: string; at: string };
type Detail = Case & {
  history: Entry[]; photos: Source[]; claims: Source[]; restriction: string; receiptRestriction?: string;
  stays: { id: string; name: string; arrival: string; state: string; damage?:{arrangement:string; limitMinor:number; currency:string; checkout:string; deadline:string; filing:boolean} }[];
  routes: Record<string, { mode: string; reason: string; effective: string }>;
  pending?: { id: string; operation: string; outcome: string; request: { note: string } };
};
type Index = { cases: Case[]; categories: Record<string,string[]> };
type Thread = {id: string; connectionId: string; unitId: string; guest: string; ambiguous: boolean};

function money(value: number, currency: string) {
  return new Intl.NumberFormat(locale(), { style: "currency", currency }).format(value / 100);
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
  const [params] = useSearchParams();
  const [selected, selectUnit] = useState(0);
  const units = serviceUnits(directory, "claim.read", params.get("mapping")).filter(u =>
    !thread || u.connectionId === thread.connectionId && u.unitId === thread.unitId);
  if (thread?.ambiguous) return <p>{tr("Verify the conversation before opening a case.")}</p>;
  if (!units.length) return <p>{tr("Confirm a unit and claim.read permission in")} <Link to="/workspace/properties/booking-accounts">{tr("Booking accounts")}</Link> {tr("first.")}</p>;
  return <details open={!!thread || params.has("mapping")}>
    <summary>{tr("Open a case")}{thread && " · " + thread.guest}</summary>
    <form className="task-form" onSubmit={e => {
      e.preventDefault();
      const data = new FormData(e.currentTarget);
      const get = (key: string) => String(data.get(key)).trim();
      const { connectionId, propertyId, unitId, mappingId } = units[Number(get("unit"))];
      void change(endpoint, { action: "open", mappingId, externalId: data.has("externalId") ? get("externalId") : undefined,
        deadline: data.get("deadline") ? new Date(get("deadline")).toISOString() : undefined, connectionId, propertyId, unitId, threadId: thread?.id, kind,
        category: get("category"), severity: get("severity"), responsible: get("responsible"), note: get("summary") },
        k => navigate(cases + "/" + k.id));
    }}>
      <label>{tr("Property, unit and account")}<select name="unit" value={selected} onChange={e => selectUnit(Number(e.target.value))}>{units.map((u, i) => <option key={i} value={i}>{u.name}</option>)}</select></label>
      <label>{tr("Type")}<select value={kind} onChange={e => select(e.target.value)}>
        <option value="guest">{tr("Guest complaint")}</option><option value="host">{tr("Host claim")}</option>
      </select></label>
      <label>{tr("Category")}<select name="category" key={kind}>{categories[kind].map(c => <option key={c} value={c}>{serviceName(c)}</option>)}</select></label>
      <label>{tr("Severity")}<select name="severity"><option value="minor">{tr("minor")}</option><option value="major">{tr("major")}</option><option value="critical">{tr("critical")}</option></select></label>
      <label>{tr("Responsible party")}<select name="responsible"><option value="admin">{tr("admin")}</option><option value="guest">{tr("guest")}</option><option value="host">{tr("host")}</option><option value="channel">{tr("channel")}</option></select></label>
      {kind === "guest" && units[selected]?.mappingId && <>
        <label>{tr("Existing channel complaint ID, if received")}<input name="externalId" maxLength={160}/></label>
        <label>{tr("Verified response deadline, if available")}<input type="datetime-local" name="deadline"/></label>
      </>}
      <label>{tr("Summary")}<textarea name="summary" maxLength={4000} required/></label>
      <button disabled={saving}>{tr("Save local case")}</button>
      {error && <p className="error" role="alert">{labelFor(error)}</p>}
    </form>
  </details>;
}

function CaseIndex({ index }: { index: Index }) {
  const [params] = useSearchParams();
  const id = params.get("thread");
  const list = index.cases.filter(k => (!id || k.threadId === id) && (!params.has("mapping") || params.get("mapping") === k.mappingId));
  return <>
    <h1>{tr("Guest complaints and host claims")}</h1>
    <p>{tr("Use sample details for simulated accounts. To keep a conversation linked, open the case from the")} <Link to="/workspace/guest-inbox">{tr("guest inbox")}</Link>.</p>
    {(id || params.has("mapping")) && <Link to={cases}>{tr("All cases")}</Link>}
    <RecordView<Directory> path="/booking/accounts">{directory => id ?
      <RecordView<Thread> key={id} path={"/booking/guest-inbox/" + encodeURIComponent(id)}>{thread =>
        <Intake directory={directory} categories={index.categories} thread={thread}/>}</RecordView> :
      <Intake directory={directory} categories={index.categories}/>}</RecordView>
    {!list.length && <p>{tr("No cases yet.")}</p>}
    <ul className="records">{list.map(k => <li key={k.id}>
      <Link to={cases + "/" + k.id}>
        <strong>{k.property} · {serviceName(k.category)}</strong>
        <span>{k.production ? tr("Production") : tr("Simulator")} · {k.unit} · {k.channel} · {labelFor(k.severity)} · {serviceName(k.state)}</span>
        <span>{k.summary}</span>
        {k.requested > 0 && <span>{money(k.requested, k.currency)} {tr("requested · Settlement")} {labelFor(k.settlement)}</span>}
      </Link>
    </li>)}</ul>
  </>;
}

function CaseDetail({ initial }: { initial: Detail }) {
  const api = useApi();
  const [k, set] = useState(initial);
  const [stay, selectStay] = useState(k.stayId);
  const [action, choose] = useState("manual");
  const { change, error, saving } = useCaseSave();
  const submit = (data: object) => change(endpoint + "/" + k.id, { ...data, revision: k.revision }, updated => {
    set(updated);
    selectStay(updated.stayId);
    choose("manual");
  });
  const remote = k.production && !k.mappingId ? undefined : ({ open: "submit", submitted: "respond", disputed: "escalate" } as Record<string,string>)[k.state];
  const deposit = k.ruleVersion === "vrbo-deposit-pilot-1" || k.channel === "vrbo" && k.kind === "host" && !!k.mappingId;
  const damage = k.stays.find(s => s.id === stay)?.damage;
  const pending = k.pending;
  const route = k.routes["claim." + remote];
  const financial = ["resolve","decision"].includes(action);
  const missingStay = k.production && !k.mappingId && !(financial ? k.stayId : stay);
  const deadline = k.state === "open" ? k.mappingId && !k.stayId ? undefined : k.submitUntil : k.state === "submitted" ? k.respondUntil :
    ["decided","disputed"].includes(k.state) ? k.disputeUntil : undefined;
  return <>
    <Link className="back" to={cases}>{tr("All cases")}</Link>
    <h1>{k.property} · {serviceName(k.category)}</h1>
    <p>{k.unit} · {k.channel} · {k.kind === "host" ? tr("Host claim") : tr("Guest complaint")} · {labelFor(k.severity)}</p>
    <p>{k.summary}</p>
    {k.received && <p>{tr("Received channel complaint ·")} {k.externalId}</p>}
    <p>{tr("Admin")} {k.admin} {tr("· Responsible party")} {labelFor(k.responsible)}</p>
    <div className="page-actions">
      {k.threadId && <Link to={"/workspace/guest-inbox/" + k.threadId}>{tr("Guest conversation")}</Link>}
      {k.stayId && <Link to={"/workspace/bookings/" + k.stayId}>{tr("Stay earnings")}</Link>}
      {k.stayId && <Link to={"/workspace/properties/" + k.propertyId + "/reservations#" + k.stayId}>{tr("Linked reservation")}</Link>}
      <Link to={cases + "/" + k.id + "/records"}>{tr("Evidence, repairs and settlement")}</Link>
      <Link to="/workspace/properties/booking-accounts">{tr("Booking accounts")}</Link>
    </div>
    <section>
      <h2>{serviceName(k.state)} · {k.externalId || tr("Local case")}</h2>
      <p>{serviceName(k.remedy)} {tr("· Requested")} {money(k.requested,k.currency)}
        {k.approved !== null && " " + tr("· Approved") + " " + money(k.approved,k.currency)}</p>
      {k.basis && <p>{deposit ? tr("Deposit arrangement") : tr("Alternative basis")} · {k.basis}</p>}
      <p>{tr("Settlement")} {labelFor(k.settlement)}. {k.mappingId ? tr("Manual channel checks only.") : k.production ? tr("Direct Reve · local decision.") : tr("Simulated channel actions.")} {tr("No payments are issued.")}</p>
      {k.mappingId && <p>{tr("Listing")} {k.listing} {tr("· Room")} {k.room}. <a href={k.destination} target="_blank" rel="noreferrer">{tr("Check channel case")}</a></p>}
      <p>{k.mappingId ? tr("Channel terms · deadlines in your time zone") : k.production ? tr("Direct Reve terms") : tr("Synthetic rules ·") + " " + k.ruleVersion}{deadline && " · " + (k.state === "open" ? tr("Submit") : k.state === "submitted" ? tr("Respond") : tr("Escalate")) + " " + tr("before") + " " + scheduleDate(deadline)}</p>
      {remote && !pending && <p role="status">{tr("Claim")} {labelFor(remote)} · {k.mappingId ? route.effective ? tr("Manual check") : labelFor(route.reason) : labelFor(route.mode) + " · " + labelFor(route.effective || route.reason)} {labelFor(k.restriction)}</p>}
      {pending ? <>
        <p>{labelFor(pending.operation)} · {serviceName(pending.outcome)} · {pending.request.note}</p>
        {k.mappingId ? <form className="task-form" onSubmit={e => {
          e.preventDefault();
          const data = Object.fromEntries(new FormData(e.currentTarget));
          void submit({...data, action:"decide",proposalId:pending.id,deadline:data.deadline ? new Date(String(data.deadline)).toISOString() : undefined});
        }}>
          {route.effective && !k.receiptRestriction ? <>
            {k.restriction ? <p role="status">{tr("Do not take a new action. Record a receipt only if the channel already accepted this action.")}</p> :
              <p>{tr("Check the original case before acting manually. Record the result once verified.")}</p>}
            <ChannelReceipt/>
            {remote === "submit" && <label>{tr("Verified response deadline, if available")}<input type="datetime-local" name="deadline"/></label>}
            <button disabled={saving}>{tr("Record channel receipt")}</button>
          </> : <p role="status">{labelFor(route.reason)} {labelFor(k.receiptRestriction ?? "")}</p>}
          <button disabled={saving} type="button" className="secondary" onClick={() => submit({action:"decline",proposalId:pending.id})}>{tr("Discard unsent action")}</button>
        </form> : <div className="work-actions">
          {pending.outcome === "pending" ?
            <button disabled={saving} onClick={() => submit({ action: "reconcile", proposalId: pending.id })}>{tr("Check receipt")}</button> : <>
              <button disabled={saving} onClick={() => submit({ action: pending.outcome === "manual" ? "decide" : "approve", proposalId: pending.id })}>{tr("Confirm action")}</button>
              <button className="secondary" disabled={saving} onClick={() => submit({ action: "decline", proposalId: pending.id })}>{tr("Discard")}</button>
            </>}
        </div>}
      </> : k.state !== "resolved" && <form className="task-form" key={k.revision} onSubmit={e => {
        e.preventDefault();
        const data = new FormData(e.currentTarget);
        const val = (name: string) => String(data.get(name) ?? "").trim();
        const [type, id] = val("evidence").split("/");
        void submit({ action, deadline:data.get("deadline") ? new Date(val("deadline")).toISOString() : undefined,
          ...(action === "decision" && k.mappingId ? {listing:val("listing"),room:val("room"),externalId:val("externalId"),receipt:val("receipt")} : {}), note: val("note"), ...(id ? { [type]: id } : {}),
          ...(action === "prepare" ? { remedy: val("remedy"), currency: val("currency"), basis: val("basis"), stayId: val("stayId") } : {}),
          ...(action === "prepare" || financial ? { amount: Number(val("amount")) } : {}) });
      }}>
        <label>{tr("Next step")}<select value={action} onChange={e => choose(e.target.value)}>
          <option value="manual">{tr("Record manual follow-up")}</option>
          {(k.state === "open" || k.received && k.state === "submitted") && <option value="prepare">{tr("Prepare remedy or link stay")}</option>}
          <option value="evidence">{tr("Link evidence or worker claim")}</option>
          {remote && (!k.mappingId || route.effective && !k.restriction) && <option value={remote}>{tr("Propose")} {remote === "submit" ? tr("submission") : remote === "respond" ? tr("response") : tr("escalation")}</option>}
          {["submitted","escalated"].includes(k.state) && (!k.mappingId || k.routes["claim.status"].effective) && <option value="decision">{tr("Record provider decision")}</option>}
          {k.state === "decided" && <option value="dispute">{tr("Dispute decision")}</option>}
          <option value="resolve">{tr("Record final local outcome")}</option>
        </select></label>
        {action === "prepare" && <>
          {k.mappingId && !k.received && !deposit && <label>{tr("Verified submission deadline")}<input name="deadline" type="datetime-local" step="1" required/></label>}
          {k.production && !k.mappingId && <p>{tr("Link the Direct stay for any refund or recovery.")}</p>}
          <label>{tr("Stay")}<select name="stayId" required={!!k.mappingId} value={stay} onChange={e => selectStay(e.target.value)}>
            <option value="">{tr("No stay")}</option>
            {k.stays.map(s => <option key={s.id} value={s.id}>{s.name} · {bookingDate(s.arrival)} · {labelFor(s.state)}</option>)}
          </select></label>
          {deposit && k.mappingId && stay && (damage ? <>
            <p>{damage.arrangement} {tr("· Limit")} {money(damage.limitMinor,damage.currency)} {tr("· Checkout")} {scheduleDate(damage.checkout)}</p>
            <p>{damage.filing ? tr("Filing rights verified") : tr("Filing unavailable")}</p>
            <label>{tr("Verified filing deadline")}<input name="deadline" readOnly value={damage.deadline}/></label>
          </> : <p role="alert">{tr("No verified deposit terms for this reservation. Check the arrangement and deadline with the owner in Vrbo.")}</p>)}
          <label>{k.mappingId ? tr("Eligibility and verified terms") : deposit ? tr("Document the eligible deposit arrangement and limit") : tr("Document an alternative basis if needed")}<textarea name="basis" required={!!k.mappingId} defaultValue={k.basis} maxLength={4000}/></label>
          <label>{tr("Remedy")}<select name="remedy" defaultValue={k.remedy}><option value="service">{tr("Service only")}</option>
            {k.kind === "guest" ? <><option value="partial_refund">{tr("Partial refund")}</option><option value="full_refund">{tr("Full refund")}</option></> :
              <option value="recovery">{tr("Recovery")}</option>}</select></label>
          <label>{tr("Currency")}<select name="currency" defaultValue={k.currency}><option>USD</option><option>DOP</option></select></label>
        </>}
        {action === "evidence" && <label>{tr("Internal reference")}<select name="evidence" required>
          <option value="">{tr("Select a property record")}</option>
          {k.photos.map(p => <option key={p.id} value={"inspectionEvent/" + p.id}>{tr("Inspection ·")} {p.name} · {scheduleDate(p.at)}</option>)}
          {k.claims.map(c => <option key={c.id} value={"workerClaimId/" + c.id}>{tr("Worker claim ·")} {c.name} · {scheduleDate(c.at)}</option>)}
        </select></label>}
        {action === "decision" && k.mappingId && <>
          <ChannelReceipt/>
          <label>{tr("Verified escalation deadline, if available")}<input type="datetime-local" name="deadline"/></label>
        </>}
        {(action === "prepare" || financial) && <label>{financial ? tr("Approved") : tr("Requested")} {tr("amount in cents")}
          <input key={action} name="amount" type="number" step={1} min={0} max={missingStay ? 0 : financial ? k.requested : 999999999999}
            required defaultValue={financial ? k.approved ?? 0 : k.requested}/></label>}
        <label>{action === remote ? k.mappingId ? tr("Statement for manual review") : tr("Simulated provider statement") : tr("Internal note")}
          <textarea key={action} name="note" maxLength={4000} required={!["prepare","evidence"].includes(action)}/></label>
        <button disabled={saving || action === "prepare" && deposit && !!k.mappingId && !damage?.filing}>{action === remote ? k.mappingId ? tr("Prepare manual action") : tr("Propose simulated action") : tr("Save case update")}</button>
      </form>}
      {error && <p className="error" role="alert">{labelFor(error)}</p>}
    </section>
    <section><h2>{tr("Case history")}</h2>
      {k.history.map(e => <article key={e.revision}>
        <strong>{serviceName(e.action)} · {serviceName(e.outcome)}</strong>
        <p>{e.actor} · {scheduleDate(e.at)} {tr("· Revision")} {e.revision}</p>
        {e.amount != null && <p>{money(e.amount,e.currency || k.currency)}</p>}
        {e.receipt && <p>{tr("Receipt ·")} {e.receipt}</p>}{e.deadline && <p>{tr("Deadline ·")} {scheduleDate(e.deadline)}</p>}
        {e.note && <p>{e.note}</p>}{e.reason && <p>{e.reason}</p>}
        {e.inspectionEvent && <a href={api.media("/api/v1" + endpoint + "/" + k.id + "/photos/" + e.inspectionEvent)} target="_blank" rel="noreferrer">{tr("Inspection photo")}</a>}
        {e.workerClaimId && <p>{tr("Worker claim ·")} {e.workerClaimId}</p>}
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
