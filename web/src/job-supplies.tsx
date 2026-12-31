import { tr, labelFor } from "./i18n";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";

import { useApi, type Job, type JobWork, type Role, type SupplyItem, type WorkerClaim } from "./api";
import { LiveCapture } from "./live-capture";
import { ChatAction } from "./chat";
import { scheduleDate } from "./scheduling";
import { SupplyRows, supplyItems, type SupplyRow } from "./supply-rows";

const resolutionLabel = { resolved: "Resolved", follow_up: "Follow-up job scheduled", spending_request: "Spending request created" };
const claimLabel = { supplies: "Supply claim", service: "Extra service claim", repair: "Repair request" };
const spendingLabel = { pending: "Awaiting spending approval", approved: "Spending approved", declined: "Spending declined" };

type SupplyAction =
  | { kind: "pickup"; picked: number[]; blocksReadiness: boolean }
  | { kind: "delivery" | "claim_pickup" | "claim_delivery"; picked: number[]; claimId?: string }
  | { kind: "supplies"; items: SupplyItem[]; note: string; blocksReadiness: boolean }
  | { kind: "service"; note: string }
  | { kind: "repair"; note: string; blocksReadiness: boolean }
  | { kind: "receipt"; claimId: string; currency: string; amount: string; picked: number[] }
  | { kind: "resolve"; claimId: string; note: string }
  | { kind: "repair_complete" | "storage_short" | "review_receipt" | "record_repayment"; claimId: string };

export function JobSupplies({ job, work, role, onChange }: { job: Job; work: JobWork; role: Role; onChange: (work: JobWork) => void }) {
  const api = useApi();
  const { supplies } = work;
  const [form, setForm] = useState<WorkerClaim["kind"]>();
  const [repairPhoto, setRepairPhoto] = useState<File>();
  const [resolution, setResolution] = useState<string>();
  const [rows, setRows] = useState<SupplyRow[]>([{ name: "", quantity: "1" }]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [status, setStatus] = useState("");
  const pending = useRef(false);
  const operation = useRef<{ key: string; id: string; file?: File } | undefined>(undefined);
  const pickList = job.pickList ?? [];
  const worker = role === "worker";
  const manager = role === "manager";

  useEffect(() => {
    const target = window.location.hash.slice(1);
    if (target.startsWith("claim-")) document.getElementById(target)?.scrollIntoView();
  }, []);

  async function send(action: SupplyAction, file?: File) {
    if (pending.current) return;
    pending.current = true;
    setBusy(true);
    setError("");
    setStatus("");
    const key = JSON.stringify(action);
    const current = operation.current?.key === key && operation.current.file === file ?
      operation.current : { key, id: crypto.randomUUID(), file };
    operation.current = current;
    try {
      const path = `/jobs/${job.id}/supplies`;
      let result: JobWork;
      if (file && (action.kind === "receipt" || action.kind === "repair")) {
        const query = new URLSearchParams({ kind: action.kind });
        if (action.kind === "receipt") {
          query.set("claimId", action.claimId);
          query.set("amount", action.amount);
          query.set("currency", action.currency);
          action.picked.forEach((quantity) => query.append("quantity", String(quantity)));
        } else {
          query.set("blocksReadiness", String(action.blocksReadiness));
        }
        result = await api<JobWork>(`${path}/photo/${current.id}?${query}`, {
          method: "PUT", body: file,
          headers: action.kind === "repair" ? { "X-Reve-Claim-Note": encodeURIComponent(action.note) } : undefined,
        });
      } else {
        result = await api<JobWork>(path, { method: "POST", body: { operationId: current.id, ...action } });
      }
      onChange(result);
      if (action.kind === "supplies" || action.kind === "service" || action.kind === "repair") {
        setForm(undefined);
        setRepairPhoto(undefined);
        setRows([{ name: "", quantity: "1" }]);
        setStatus("Claim sent.");
      } else if (action.kind === "resolve") {
        setResolution(undefined);
        setStatus("Claim resolved.");
      } else {
        setStatus("Saved.");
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
    const fields = new FormData(event.currentTarget);
    const note = String(fields.get("note") ?? "").trim();
    const blocksReadiness = fields.has("blocksReadiness");
    if (form === "supplies") void send({ kind: form, items: supplyItems(rows), note, blocksReadiness });
    if (form === "service") void send({ kind: form, note });
    if (form === "repair") {
      void send({ kind: form, note, blocksReadiness }, repairPhoto);
    }
  }

  if (!pickList.length && !worker && !manager) return null;
  return <section aria-label={tr("Supplies and claims")}>
    {!!pickList.length && <section className="task-form">
      <h2>{tr("Storage pick list")}</h2>
      <ul>{pickList.map((item, index) => <li key={index}>
        <strong>{item.name}</strong> · {item.storageLocation} {tr("· Required")} {item.quantity}
        {supplies.pickup && <> {tr("· Picked")} {supplies.pickup.picked[index]} {tr("· Delivered")} {supplies.pickup.delivered?.[index] ?? 0}</>}
      </li>)}</ul>
      {worker && !supplies.pickup && <QuantityForm items={pickList} limits={pickList.map((item) => item.quantity)} action="Confirm pickup"
        label={tr("Picked")} busy={busy} pickup onSubmit={(picked, fields) => send({
          kind: "pickup", picked, blocksReadiness: fields.has("blocksReadiness"),
        })} />}
      {worker && supplies.pickup && work.entryGate?.state !== "blocked" && <QuantityForm items={pickList}
        limits={supplies.pickup.picked.map((value, i) => value - (supplies.pickup?.delivered?.[i] ?? 0))}
        label={tr("Delivered")} action="Confirm storage delivery" busy={busy} onSubmit={(picked) => send({ kind: "delivery", picked })} />}
    </section>}
    {(worker || manager) && <section id="worker-claims" className="job-work">
      <h2>{tr("Worker claims")}</h2>
      {worker && <div className="work-actions">
        {(["supplies", "repair", "service"] as const).map((kind) => <button key={kind}
          className="secondary" type="button" disabled={busy} aria-expanded={form === kind} onClick={() => { setRepairPhoto(undefined); setForm(kind); }}>
          {{ supplies: tr("Request supplies"), repair: tr("Report a repair"), service: tr("Request extra service") }[kind]}
        </button>)}
      </div>}
      {form && <form key={form} className="task-form" onSubmit={submitClaim}>
        {form === "supplies" && <SupplyRows rows={rows} setRows={setRows} />}
        <label>{{ supplies: tr("Notes (optional)"), service: tr("Service description"), repair: tr("Repair description") }[form]}
          <textarea name="note" rows={2} maxLength={2000} required={form !== "supplies"} />
        </label>
        {form === "repair" && <div>
          <p>{tr("Problem photo (optional) · Stand back to include the damage and its location.")}</p>
          {repairPhoto ? <button type="button" className="secondary" onClick={() => setRepairPhoto(undefined)}>{tr("Remove photo")}</button>
            : <LiveCapture kind="photo" busy={busy} onUse={file => { setRepairPhoto(file); return true; }} />}
        </div>}
        {form !== "service" && <ReadinessCheckbox />}
        <div className="work-actions">
          <button disabled={busy}>{tr("Send claim")}</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => setForm(undefined)}>{tr("Cancel")}</button>
        </div>
      </form>}
      {!supplies.claims.length && <p className="muted">{tr("No claims for this job.")}</p>}
      {!!supplies.claims.length && <ul className="work-history">
        {supplies.claims.map((claim) => {
          const source = !claim.linked;
          const open = !claim.resolution;
          const pendingSpending = claim.spendingStatus && claim.spendingStatus !== "declined";
          const newSpending = `/workspace/spending/new?propertyId=${job.propertyId}&jobId=${job.id}&claim=${claim.id}`;
          return <li key={claim.id} id={`claim-${claim.id}`}>
            <strong>{labelFor(claimLabel[claim.kind])}</strong>
            <small className="claim-meta">{claim.worker} · {scheduleDate(claim.createdAt)}</small>
            {!!claim.items.length && <ul>{claim.items.map((item, index) => <li key={index}>
              {item.quantity} × {item.name}{item.storageLocation && ` · ${item.storageLocation}`}
              {claim.tracked && <> {tr("· Picked")} {claim.picked?.[index] ?? 0}
                {!!claim.purchased?.[index] && ` · ${tr("Purchased")} ${claim.purchased[index]}`}
                {" " + tr("· Delivered") + " "}{claim.delivered?.[index] ?? 0}</>}
            </li>)}</ul>}
            {claim.note && <p>{claim.note}</p>}
            {claim.problemPhotoId && <PhotoLink id={claim.problemPhotoId} label={tr("View problem photo")} />}
            <p>{claim.resolution ? labelFor(resolutionLabel[claim.resolution]) : tr("Open")}
              {claim.resolvedBy && ` · ${claim.resolvedBy}`}
              {claim.resolvedAt && ` · ${scheduleDate(claim.resolvedAt)}`}
              {claim.resolutionNote && ` · ${claim.resolutionNote}`}
              {open && claim.inventoryLinked && " " + tr("· Handled in Supplies")}
              {open && claim.blocksReadiness && " " + tr("· Blocks guest readiness")}
              {claim.spendingStatus && ` · ${labelFor(spendingLabel[claim.spendingStatus])}`}
            </p>
            {claim.purchase?.status === "authorized" && !claim.reimbursement &&
              <p>{tr("Purchase authorized up to")} {claim.purchase.limit} {claim.purchase.currency}.</p>}
            {claim.purchase?.status === "unavailable" && !claim.reimbursement && <p>{tr("Worker purchase unavailable. Check with your manager.")}</p>}
            {claim.reimbursement && <div>
              <p>{claim.reimbursement.amount} {claim.reimbursement.currency} · {claim.reimbursement.paidAt
                ? `${tr("Repaid")} ${scheduleDate(claim.reimbursement.paidAt)}`
                : claim.reimbursement.reviewedAt ? tr("Awaiting repayment") : tr("Receipt awaiting review")}</p>
              <PhotoLink id={claim.reimbursement.receiptId} label={tr("View receipt photo")} />
              {manager && source && !claim.reimbursement.paidAt && <div className="work-actions">
                <button type="button" className="secondary" disabled={busy} onClick={() => void send({
                  kind: claim.reimbursement?.reviewedAt ? "record_repayment" : "review_receipt", claimId: claim.id,
                })}>{claim.reimbursement.reviewedAt ? tr("Record repayment made") : tr("Mark receipt reviewed")}</button>
              </div>}
            </div>}
            <div className="work-actions">
              {claim.followUpJobId && source && <Link to={`/workspace/jobs/${claim.followUpJobId}`}>{tr("View follow-up job")}</Link>}
              {claim.spendingRequestId && <Link to={`/workspace/spending/${claim.spendingRequestId}`}>{tr("View spending request")}</Link>}
              {source && <ChatAction label={tr("Discuss claim")} context={{ scope: "job", reference: { kind: "claim", id: claim.id } }} />}
            </div>
            {manager && source && open && !claim.inventoryLinked && !claim.followUpJobId && <div className="work-actions">
              {!claim.tracked && <button className="secondary" type="button" disabled={busy}
                onClick={() => setResolution(claim.id)}>{tr("Resolve claim")}</button>}
              {!claim.spendingStatus || claim.spendingStatus === "approved" || claim.purchase ? <Link
                to={`/workspace/jobs/schedule/${job.propertyId}?claim=${claim.id}&sourceJob=${job.id}`}>
                {claim.kind === "repair" ? tr("Schedule technician") : claim.tracked ? tr("Schedule storage replenishment") : tr("Schedule follow-up")}
              </Link> : null}
              {!pendingSpending && <Link to={newSpending + (claim.kind === "repair" ? "&repair=true" : "")}>{tr("Create spending request")}</Link>}
              {claim.tracked && claim.kind === "supplies" && supplies.mode === "capped_purchase" && !pendingSpending &&
                (claim.storageShort ? <Link to={newSpending + "&purchase=worker"}>{tr("Authorize worker purchase")}</Link>
                  : <button type="button" className="secondary" disabled={busy}
                    onClick={() => void send({ kind: "storage_short", claimId: claim.id })}>{tr("Confirm storage shortage")}</button>)}
            </div>}
            {worker && open && claim.tracked && claim.assignedHere &&
              <WorkerFulfillment claim={claim} work={work} busy={busy} send={send} />}
            {open && resolution === claim.id && <form className="task-form" onSubmit={(event) => {
              event.preventDefault();
              const note = String(new FormData(event.currentTarget).get("reason") ?? "").trim();
              void send({ kind: "resolve", claimId: claim.id, note });
            }}>
              <label>{tr("Resolution reason")}<textarea name="reason" rows={2} required maxLength={2000} /></label>
              <div className="work-actions">
                <button disabled={busy}>{tr("Save resolution")}</button>
                <button type="button" className="secondary" disabled={busy} onClick={() => setResolution(undefined)}>{tr("Cancel")}</button>
              </div>
            </form>}
          </li>;
        })}
      </ul>}
    </section>}
    {status && <p role="status">{labelFor(status)}</p>}
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
  </section>;
}

function PhotoLink({ id, label }: { id: string; label: string }) {
  const api = useApi();
  return <a className="evidence-link" href={api.media(`/api/v1/media/${id}`)} target="_blank" rel="noreferrer">{label}</a>;
}

function ReadinessCheckbox() {
  return <label className="notification-choice"><input name="blocksReadiness" type="checkbox" /> {tr("This prevents guest readiness")}</label>;
}

function QuantityForm({ items, limits, label, action, busy, pickup, children, onSubmit }: {
  items: SupplyItem[]; limits: number[]; label: string; action: string; busy: boolean; pickup?: boolean;
  children?: React.ReactNode; onSubmit: (picked: number[], fields: FormData) => void;
}) {
  if (!pickup && !limits.some((quantity) => quantity > 0)) return null;
  return <form className="task-form" onSubmit={(event) => {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const picked = items.map((_, index) => Number(fields.get(`quantity-${index}`)));
    if (pickup || picked.some((value) => value > 0)) onSubmit(picked, fields);
  }}>
    {items.map((item, index) => (pickup || limits[index] > 0) && <label key={index}>{label} · {item.name} {tr("(up to")} {limits[index]})
      <input name={`quantity-${index}`} type="number" min={0} max={limits[index]} defaultValue={pickup ? undefined : 0} required />
    </label>)}
    {pickup && <ReadinessCheckbox />}
    {children}
    <button disabled={busy}>{labelFor(action)}</button>
  </form>;
}

function WorkerFulfillment({ claim, work, busy, send }: {
  claim: WorkerClaim; work: JobWork; busy: boolean; send: (action: SupplyAction, photo?: File) => Promise<void>;
}) {
  const [receipt, setReceipt] = useState<File>();
  const claimId = claim.id;
  if (claim.kind === "repair") {
    return claim.linked && <button type="button" disabled={busy || work.state !== "completed"}
      onClick={() => void send({ kind: "repair_complete", claimId })}>{tr("Confirm repair completed")}</button>;
  }
  return <>
    {claim.linked && <QuantityForm key={JSON.stringify(claim.picked)} items={claim.items}
      limits={claim.items.map((item, i) => item.quantity - (claim.picked?.[i] ?? 0) - (claim.purchased?.[i] ?? 0))}
      label={tr("Picked")} action="Confirm replenishment pickup" busy={busy} onSubmit={(picked) => send({ kind: "claim_pickup", claimId, picked })} />}
    {claim.purchase?.status === "authorized" && !claim.reimbursement && <QuantityForm items={claim.items}
      limits={claim.items.map((item, i) => claim.purchase?.eligible[i] ? item.quantity : 0)} label={tr("Purchased")} action="Submit receipt" busy={busy || !receipt}
      onSubmit={(picked, fields) => {
        if (receipt && claim.purchase) void send({
          kind: "receipt", claimId, currency: claim.purchase.currency, amount: String(fields.get("amount")).trim(), picked,
        }, receipt);
      }}>
      <label>{tr("Receipt total in")} {claim.purchase.currency}<input name="amount" inputMode="decimal" required /></label>
      <p>{tr("Hold your camera directly above the receipt. Include all four corners.")}</p>
      {receipt ? <button type="button" className="secondary" onClick={() => setReceipt(undefined)}>{tr("Retake receipt photo")}</button>
        : <LiveCapture kind="photo" busy={busy} onUse={file => { setReceipt(file); return true; }} />}
    </QuantityForm>}
    {(work.entryGate?.state !== "blocked" || claim.deliveryAllowed) && <QuantityForm key={JSON.stringify(claim.delivered)} items={claim.items}
      limits={claim.items.map((_, i) => (claim.picked?.[i] ?? 0) + (claim.purchased?.[i] ?? 0) - (claim.delivered?.[i] ?? 0))}
      label={tr("Delivered")} action="Confirm delivery" busy={busy} onSubmit={(picked) => send({ kind: "claim_delivery", claimId, picked })} />}
  </>;
}
