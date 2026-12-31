import { tr, labelFor, locale } from "./i18n";
import { useRef, useState, type FormEvent } from "react";
import { Link, useParams } from "react-router-dom";
import { useApi, operationFor } from "./api";
import { RecordView } from "./records";
import { scheduleDate, serviceName, useSave } from "./scheduling";

type Option = { id: string; name: string };
type Source = Option & {
  kind: string; revision: number; linked: boolean; shareable: boolean; job?: string;
  file: boolean; guest: boolean; owner: boolean;
};
type Settlement = {
  reference: string; kind: string; currency: string; requested: number; approved: number;
  matched: number; outstanding: number;
};
type View = {
  revision: number; caseRevision: number; property: string; thread: string; canMatch: boolean; canShareWithGuest: boolean;
  workers: Option[]; templates: Option[]; sources: Source[]; settlement?: Settlement;
  history: { revision: number; caseRevision: number; at: string; actor: string; action: string;
    kind: string; audience: string; source: string; sourceRevision: number;
    reference?: string; amount?: number; currency?: string }[];
};

const key = (s: Source) => s.kind + "/" + s.id;
const money = (n: number, currency: string) => new Intl.NumberFormat(locale(), { style: "currency", currency }).format(n / 100);

function Amount({ currency }: { currency?: string }) {
  return <>
    {!currency && <label>{tr("Currency")}<select name="currency"><option>USD</option><option>DOP</option></select></label>}
    <label>{tr("Amount")} {currency}<input type="text" inputMode="decimal" required name="amount"
      pattern="[0-9]{1,10}([.][0-9]{1,2})?" placeholder="60.00" /></label>
  </>;
}

function CaseFile({ initial, path }: { initial: View; path: string }) {
  const api = useApi();
  const [v, setView] = useState(initial);
  const [notice, notify] = useState("");
  const [preview, show] = useState(false);
  const { saving, error, save } = useSave();
  const operation = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const endpoint = path + "/records";
  const linked = v.sources.filter(s => s.linked);
  const jobs = linked.filter(s => s.kind === "job");
  const available = v.sources.filter(s => !s.linked);
  const settlement = v.settlement;

  function act(action: string, fields: object, message: string) {
    notify("");
    void save(async () => {
      const data = { action, revision: v.revision, caseRevision: v.caseRevision, ...fields };
      operation.current = operationFor(operation.current, data);
      setView(await api<View>(endpoint, { method: "POST", body: { ...data, id: operation.current.id } }));
      operation.current = undefined;
      notify(message);
    });
  }
  function submit(e: FormEvent<HTMLFormElement>, action: string) {
    e.preventDefault();
    const data = new FormData(e.currentTarget);
    const get = (name: string) => String(data.get(name) ?? "").trim();
    if (action === "link") {
      const [kind, source] = get("source").split("/");
      return act(action, { kind, source }, "Source linked.");
    }
    if (action === "repair") {
      return act(action, { title: get("title"), worker: get("worker"), template: get("template"),
        start: new Date(get("start")).toISOString(), end: new Date(get("end")).toISOString() }, "Repair scheduled.");
    }
    const [units, cents = ""] = get("amount").split(".");
    const amount = Number(units + cents.padEnd(2, "0"));
    if (action === "match") {
      return act(action, { amount, currency: settlement?.currency, reference: get("reference") }, "Simulated receipt matched.");
    }
    act(action, { amount, currency: get("currency"), kind: "job", source: get("job"), title: get("title"),
      quote: get("quote") }, "Repair spending submitted. Open the request for its approval status.");
  }
  return <div style={{ overflowWrap: "anywhere" }}>
    <h1>{v.property} {tr("· Case records")}</h1>
    <div className="page-actions">
      <button className="secondary" disabled={saving} onClick={() => save(async () => {
        setView(await api<View>(endpoint)); notify("Records refreshed.");
      })}>{tr("Refresh")}</button>
      {v.thread && <Link to={"/workspace/guest-inbox/" + v.thread}>{tr("Guest conversation")}</Link>}
    </div>
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
    {notice && <p role="status">{labelFor(notice)}</p>}
    <fieldset disabled={saving} style={{ minWidth: 0, border: 0, padding: 0, margin: 0 }}>
      <section>
        <h2>{tr("Evidence and related work")}</h2>
        {available.length > 0 && <form className="task-form" onSubmit={e => submit(e, "link")}>
          <label>{tr("Source record")}<select required name="source" style={{ maxWidth: "100%" }}>
            {available.map(s => <option key={key(s)} value={key(s)}>{serviceName(s.kind)} · {s.name} · {s.id.slice(0, 8)}</option>)}
          </select></label>
          <button>{tr("Link source")}</button>
        </form>}
        <p>{tr("Links keep the original permissions. Review each photo before approving it for the guest or current property Owners. On Direct trips, guests can see approved photos on their own complaints.")}</p>
        {!linked.length && <p className="muted">{tr("No linked records yet.")}</p>}
        {linked.map(s => <article key={key(s)}>
          <strong>{serviceName(s.kind)} · {s.name}</strong>
          <p className="muted">{s.id} {tr("· revision")} {s.revision}</p>
          <div className="page-actions">
            {s.job && <Link to={"/workspace/jobs/" + s.job + (s.kind === "worker_claim" ? "#claim-" + s.id : "")}>{tr("Open job")}</Link>}
            {s.kind === "spending" && <Link to={"/workspace/spending/" + s.id}>{tr("Review spending")}</Link>}
            {s.file && <a href={api.media("/api/v1" + endpoint + "/" + key(s))}>{tr("Download evidence")}</a>}
            {(["guest", "owner"] as const).map(audience => {
              if (!s[audience] && (!s.shareable || (audience === "guest" && !v.canShareWithGuest))) return null;
              const action = s[audience] ? "revoke" : "share";
              return <button key={audience} className="secondary" onClick={() => act(action, {
                kind: s.kind, source: s.id, audience,
              }, "Photo permissions updated.")}>{s[audience] ? tr("Remove access for") + " " : tr("Approve photo for") + " "}
                {audience === "guest" ? tr("guest") : tr("Owners")}</button>;
            })}
          </div>
        </article>)}
        {v.canShareWithGuest && <button className="secondary" onClick={() => show(!preview)} aria-expanded={preview}>{tr("Guest preview")}</button>}
        {v.canShareWithGuest && preview && <RecordView<Pick<Source, "id" | "kind">[]> key={v.revision} path={path + "/preview"}>{photos =>
          photos.length ? <ul>{photos.map((photo, i) => <li key={photo.id}><a href={api.media("/api/v1" + path + "/preview/" + photo.kind + "/" + photo.id)}>{tr("Photo")} {i + 1}</a></li>)}</ul>
            : <p>{tr("No photos shared.")}</p>
        }</RecordView>}
      </section>
      <section>
        <h2>{tr("Repair and spending")}</h2>
        <p>{tr("Workers see job details. Owners see spending requests. Leave guest information out of both.")}</p>
        <details>
          <summary>{tr("Schedule a repair")}</summary>
          {!v.templates.length ? <Link to="/workspace/jobs/checklists">{tr("Publish a repair or maintenance checklist")}</Link> :
            !v.workers.length ? <p>{tr("Assign a Worker to this property first.")}</p> :
            <form key={v.revision} className="task-form" onSubmit={e => submit(e, "repair")}>
              <label>{tr("Job title")}<input required name="title" maxLength={120} /></label>
              <label>{tr("Checklist")}<select name="template">{v.templates.map(x => <option key={x.id} value={x.id}>{x.name}</option>)}</select></label>
              <label>{tr("Worker")}<select name="worker">{v.workers.map(x => <option key={x.id} value={x.id}>{x.name}</option>)}</select></label>
              <label>{tr("Start in your time zone")}<input type="datetime-local" name="start" required /></label>
              <label>{tr("End in your time zone")}<input type="datetime-local" name="end" required /></label>
              <button>{tr("Schedule and link job")}</button>
            </form>}
        </details>
        <details>
          <summary>{tr("Request repair spending")}</summary>
          {jobs.length === 0 ? <p>{tr("Link an existing job or schedule a repair first.")}</p> :
            <form key={v.revision} className="task-form" onSubmit={e => submit(e, "spend")}>
              <label>{tr("Linked job")}<select name="job">{jobs.map(x => <option key={x.id} value={x.id}>{x.name}</option>)}</select></label>
              <Amount />
              <label>{tr("Reason")}<input name="title" required maxLength={2000} /></label>
              <label>{tr("Technician quote")}<input name="quote" required maxLength={2000} /></label>
              <button>{tr("Submit for approval")}</button>
            </form>}
        </details>
      </section>
      <section>
        <h2>{tr("Simulated settlement")}</h2>
        {!settlement ? <p>{tr("A resolved case with an approved amount is required.")}</p> : <>
          <p>{settlement.kind === "host" ? tr("Host recovery") : tr("Guest refund")} · {settlement.reference}</p>
          <p>{tr("Requested")} {money(settlement.requested, settlement.currency)} {tr("· Approved")} {money(settlement.approved, settlement.currency)}
            {" · "}{tr("Matched")} {money(settlement.matched, settlement.currency)}</p>
          <strong>{tr("Outstanding")} {money(settlement.outstanding, settlement.currency)}</strong>
          {settlement.outstanding > 0 && (v.canMatch ?
            <form key={v.revision} className="task-form" onSubmit={e => submit(e, "match")}>
              <p>{tr("Use a confirmed synthetic receipt only. Matching moves no money.")}</p>
              <label>{tr("Receipt reference")}<input name="reference" required maxLength={160} /></label>
              <Amount currency={settlement.currency} />
              <button>{tr("Match simulated receipt")}</button>
            </form> : <p>{tr("Check the linked stay and settlement permission in Booking accounting. Demo receipts require the simulator.")}</p>)}
        </>}
      </section>
    </fieldset>
    <section>
      <h2>{tr("Record history")}</h2>
      {v.history.map(h => <p key={h.revision}>{scheduleDate(h.at)} · {h.actor} · {serviceName(h.action)} {h.audience}
        {" · "}{serviceName(h.kind)} {h.source} {tr("· source revision")} {h.sourceRevision} {tr("· case revision")} {h.caseRevision}
        {h.reference && h.amount && h.currency && " · " + h.reference + " · " + money(h.amount, h.currency)}</p>)}
      <p>{tr("Case decisions and original inspection or claim links appear in the case history.")}</p>
    </section>
  </div>;
}

export function CaseRecords() {
  const { id } = useParams();
  const path = "/booking/cases/" + encodeURIComponent(id ?? "");
  return <>
    <Link className="back" to={"/workspace/guest-cases/" + id}>{tr("Back to case")}</Link>
    <RecordView<View> key={path} path={path + "/records"}>{initial => <CaseFile initial={initial} path={path} />}</RecordView>
  </>;
}
