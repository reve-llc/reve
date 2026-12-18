import { ChatAction } from "./chat";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";

import { api, type Job, type JobWork, type Role, type SupplyItem } from "./api";
import { scheduleDate } from "./scheduling";
import { SupplyRows, supplyItems, type SupplyRow } from "./supply-rows";

const resolutionLabel = { resolved: "Resolved", follow_up: "Follow-up job scheduled", spending_request: "Spending request created" };

type SupplyAction =
  | { kind: "pickup"; picked: number[] }
  | { kind: "supplies"; items: SupplyItem[]; note: string }
  | { kind: "service"; note: string }
  | { kind: "resolve"; claimId: string; note: string };

export function JobSupplies({ job, initial, role }: { job: Job; initial: JobWork["supplies"]; role: Role }) {
  const [supplies, setSupplies] = useState(initial);
  const [form, setForm] = useState<"supplies" | "service">();
  const [resolution, setResolution] = useState<string>();
  const [rows, setRows] = useState<SupplyRow[]>([{ name: "", quantity: "1" }]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const pending = useRef(false);
  const operation = useRef<{ key: string; id: string } | undefined>(undefined);
  const pickList = job.pickList ?? [];
  const worker = role === "worker";
  const manager = role === "manager";

  useEffect(() => {
    const target = window.location.hash.slice(1);
    if (target.startsWith("claim-")) document.getElementById(target)?.scrollIntoView();
  }, []);

  async function send(action: SupplyAction) {
    if (pending.current) return;
    pending.current = true;
    setBusy(true);
    setError("");
    setStatus("");
    const key = JSON.stringify(action);
    const current = operation.current?.key === key ? operation.current : { key, id: crypto.randomUUID() };
    operation.current = current;
    try {
      const result = await api<JobWork>(`/jobs/${job.id}/supplies`, {
        method: "POST", body: { operationId: current.id, ...action },
      });
      setSupplies(result.supplies);
      if (action.kind === "pickup") setStatus("Pickup confirmed.");
      else if (action.kind === "resolve") {
        setResolution(undefined);
        setStatus("Claim resolved.");
      } else {
        setForm(undefined);
        setRows([{ name: "", quantity: "1" }]);
        setStatus("Claim sent.");
      }
      operation.current = undefined;
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Could not save this claim action. Try again.");
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  function submitClaim(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const note = String(new FormData(event.currentTarget).get("note") ?? "").trim();
    if (form === "supplies") void send({ kind: form, items: supplyItems(rows), note });
    if (form === "service") void send({ kind: form, note });
  }

  if (!pickList.length && !worker && !manager) return null;
  return <section aria-label="Supplies and claims">
    {!!pickList.length && <form className="task-form" onSubmit={(event) => {
      event.preventDefault();
      const amounts = new FormData(event.currentTarget).getAll("picked").map(Number);
      void send({ kind: "pickup", picked: amounts });
    }}>
      <h2>Storage pick list</h2>
      {worker && !supplies.pickup && <p>Enter the quantities you picked up. Any shortage goes to your manager.</p>}
      {pickList.map((item, index) => <fieldset key={index}>
        <legend>{item.name}</legend>
        <p>{item.storageLocation} · Required {item.quantity}</p>
        {supplies.pickup ? <p>Picked {supplies.pickup.picked[index]}</p> : worker &&
          <label>Picked quantity for {item.name}
            <input name="picked" type="number" min={0} max={item.quantity} required />
          </label>}
      </fieldset>)}
      {worker && !supplies.pickup && <button disabled={busy}>Confirm pickup</button>}
    </form>}
    {(worker || manager) && <section id="worker-claims" className="job-work">
      <h2>Worker claims</h2>
      {worker && <div className="work-actions">
        <button className="secondary" type="button" disabled={busy} aria-expanded={form === "supplies"}
          onClick={() => setForm("supplies")}>Request supplies</button>
        <button className="secondary" type="button" disabled={busy} aria-expanded={form === "service"}
          onClick={() => setForm("service")}>Request extra service</button>
      </div>}
      {form && <form key={form} className="task-form" onSubmit={submitClaim}>
        {form === "supplies" && <SupplyRows rows={rows} setRows={setRows} />}
        <label>{form === "service" ? "Service description" : "Notes (optional)"}
          <textarea name="note" rows={2} maxLength={2000} required={form === "service"} />
        </label>
        <div className="work-actions">
          <button disabled={busy}>Send claim</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => setForm(undefined)}>Cancel</button>
        </div>
      </form>}
      {!supplies.claims.length && <p className="muted">No claims for this job.</p>}
      {!!supplies.claims.length && <ul className="work-history">
        {supplies.claims.map((claim) => <li key={claim.id} id={`claim-${claim.id}`}>
          <strong>{claim.kind === "supplies" ? "Supply claim" : "Extra service claim"}</strong>
          <small>{claim.worker} · {scheduleDate(claim.createdAt)}</small>
          {!!claim.items.length && <ul>{claim.items.map((item, index) => <li key={index}>
            {item.quantity} × {item.name}{item.storageLocation && ` · ${item.storageLocation}`}
          </li>)}</ul>}
          {claim.note && <p>{claim.note}</p>}
          {!claim.resolution && <p>Open</p>}
          {claim.resolution && <p>
            {resolutionLabel[claim.resolution]}
            {claim.resolvedBy && ` by ${claim.resolvedBy}`}
            {claim.resolvedAt && ` · ${scheduleDate(claim.resolvedAt)}`}
            {claim.resolutionNote && ` · ${claim.resolutionNote}`}
          </p>}
          {claim.followUpJobId && <Link to={`/workspace/jobs/${claim.followUpJobId}`}>View follow-up job</Link>}
          {claim.spendingRequestId && <Link to={`/workspace/spending/${claim.spendingRequestId}`}>View spending request</Link>}
          <div className="work-actions">
            <ChatAction label="Discuss claim" context={{ scope: "job", reference: { kind: "claim", id: claim.id } }} />
          </div>
          {manager && !claim.resolution && <div className="work-actions">
            <button className="secondary" type="button" disabled={busy}
              onClick={() => setResolution(claim.id)}>Resolve claim</button>
            <Link to={`/workspace/jobs/schedule/${job.propertyId}?claim=${claim.id}&sourceJob=${job.id}`}>Schedule follow-up</Link>
            <Link to={`/workspace/spending/new?propertyId=${job.propertyId}&jobId=${job.id}&claim=${claim.id}`}>Create spending request</Link>
          </div>}
          {!claim.resolution && resolution === claim.id && <form className="task-form" onSubmit={(event) => {
            event.preventDefault();
            const note = String(new FormData(event.currentTarget).get("reason") ?? "").trim();
            void send({ kind: "resolve", claimId: claim.id, note });
          }}>
            <label>Resolution reason<textarea name="reason" rows={2} required maxLength={2000} /></label>
            <div className="work-actions">
              <button disabled={busy}>Save resolution</button>
              <button type="button" className="secondary" disabled={busy} onClick={() => setResolution(undefined)}>Cancel</button>
            </div>
          </form>}
        </li>)}
      </ul>}
    </section>}
    {status && <p role="status">{status}</p>}
    {error && <p role="alert" className="error">{error}</p>}
  </section>;
}
