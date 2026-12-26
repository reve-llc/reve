import { ChatAction } from "./chat";
import { useRef, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useApi, APIError, operationFor, type IncomeReceipt, type Property, type PropertyActivityEntry, type Role } from "./api";
import { RecordView } from "./records";
import { scheduleDate, serviceName } from "./scheduling";

const dateOnly = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeZone: "UTC" });
function receivedDate(value: string) {
  return dateOnly.format(new Date(value + "T00:00:00Z"));
}

export function PropertyActivity({ property }: { property: Property }) {
  return <section>
    <h2>Property activity</h2>
    <RecordView<PropertyActivityEntry[]> path={`/properties/${property.id}/activity`}>{(entries) => entries.length
      ? <ul className="records">{entries.map((entry) => <li key={entry.kind + entry.id}>
        {entry.kind === "income_received"
          ? <Link to={`/workspace/income/${entry.id}`}>
            <strong>{entry.amount} {entry.currency}</strong>
            <span>Income received · {receivedDate(entry.receivedDate)}</span>
            <span className="muted income-reference">{entry.reference}{entry.version > 1 ? " · Corrected" : ""}</span>
          </Link>
          : <Link to={`/workspace/jobs/${entry.id}`}>
            <strong>{entry.title}</strong>
            <span>{serviceName(entry.serviceType)} completed · {scheduleDate(entry.completedAt)}</span>
          </Link>}
      </li>)}</ul>
      : <p className="muted">Received income and completed services will appear here.</p>}
    </RecordView>
  </section>;
}

export function NewIncomeReceipt() {
  const { id } = useParams();
  const navigate = useNavigate();
  return <>
    <Link className="back" to={`/workspace/properties/${id}`}>Back to property</Link>
    <h1>Record received income</h1>
    <RecordView<Property> key={id} path={`/properties/${id}`}>{(property) => <>
      <p>{property.name}</p>
      <IncomeForm path={`/properties/${property.id}/income-receipts`} onSaved={(record) => {
        navigate(`/workspace/income/${record.id}`, { replace: true });
      }} />
    </>}</RecordView>
  </>;
}

export function IncomeDetails({ role }: { role: Role }) {
  const { id } = useParams();
  return <>
    <h1>Income receipt</h1>
    <RecordView<IncomeReceipt> key={id} path={`/income-receipts/${id}`}>{(record) =>
      <IncomeRecord initial={record} canCorrect={role === "manager"} />}
    </RecordView>
  </>;
}

function IncomeRecord({ initial, canCorrect }: { initial: IncomeReceipt; canCorrect: boolean }) {
  const api = useApi();
  const [record, setRecord] = useState(initial);
  const [editing, setEditing] = useState(false);
  const [saved, setSaved] = useState(false);
  const path = `/income-receipts/${record.id}`;
  return <>
    <div className="page-actions">
      <ChatAction label="Discuss receipt" context={{ scope: "property", reference: { kind: "income", id: record.id } }} />
    </div>
    <dl className="details">
      <div><dt>Property</dt><dd><Link to={`/workspace/properties/${record.propertyId}`}>{record.propertyName}</Link></dd></div>
      <div><dt>Amount received</dt><dd>{record.amount} {record.currency}</dd></div>
      <div><dt>Received date</dt><dd>{receivedDate(record.receivedDate)}</dd></div>
      <div><dt>Reference</dt><dd className="income-reference">{record.reference}</dd></div>
    </dl>
    {saved && <p role="status" className="income-status">Correction recorded.</p>}
    {canCorrect && (editing ? <section>
      <h2>Correct receipt</h2>
      <IncomeForm path={path + "/corrections"} initial={record}
        onSaved={(updated) => { setRecord(updated); setEditing(false); setSaved(true); }}
        onCancel={() => setEditing(false)}
        onReload={async () => { setRecord(await api<IncomeReceipt>(path)); setEditing(false); }} />
    </section> : <section><button className="secondary" onClick={() => { setEditing(true); setSaved(false); }}>Correct receipt</button></section>)}
    <section className="details">
      <h2>Receipt history</h2>
      <ol className="income-history">{record.history.map((revision) => <li key={revision.version}>
        <p><strong>{revision.version === 1 ? "Recorded" : "Corrected"}</strong> · {revision.actor} · {scheduleDate(revision.recordedAt)}</p>
        <p className="income-reference">{revision.amount} {revision.currency} · {receivedDate(revision.receivedDate)} · {revision.reference}</p>
        {revision.reason && <p className="income-reference">{revision.reason}</p>}
      </li>)}</ol>
    </section>
  </>;
}

function IncomeForm({ path, initial, onSaved, onCancel, onReload }: {
  path: string; initial?: IncomeReceipt; onSaved: (result: IncomeReceipt) => void;
  onCancel?: () => void; onReload?: () => Promise<void>;
}) {
  const api = useApi();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [conflict, setConflict] = useState(false);
  const operation = useRef<{ payload: string; id: string }>(undefined);
  const inFlight = useRef(false);

  async function run(action: () => Promise<void>) {
    if (inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    setError("");
    setConflict(false);
    try {
      await action();
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Could not save the receipt. Try again.");
      setConflict(failure instanceof APIError && failure.status === 409);
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const value = (key: string) => String(fields.get(key) ?? "").trim();
    const draft = {
      amount: value("amount"), currency: value("currency").toUpperCase(), receivedDate: value("receivedDate"),
      reference: value("reference"), ...(initial && { expectedVersion: initial.version, reason: value("reason") }),
    };
    await run(async () => {
      operation.current = operationFor(operation.current, draft);
      const result = await api<IncomeReceipt>(path, { method: "POST", body: { ...draft, operationId: operation.current.id } });
      onSaved(result);
    });
  }

  return <form className="task-form" onSubmit={submit}>
    <label>Amount received<input name="amount" disabled={busy} required inputMode="decimal" maxLength={19} defaultValue={initial?.amount} /></label>
    <label>Currency code<input name="currency" disabled={busy} required maxLength={3} autoCapitalize="characters" defaultValue={initial?.currency ?? "DOP"} /></label>
    <label>Received date<input type="date" name="receivedDate" disabled={busy} required defaultValue={initial?.receivedDate} /></label>
    <label>Reference<input name="reference" disabled={busy} required maxLength={200} defaultValue={initial?.reference} /></label>
    {initial && <label>Correction reason<textarea name="reason" disabled={busy} rows={3} required maxLength={2000} /></label>}
    {error && <p className="error" role="alert">{error}</p>}
    <div className="page-actions">
      <button disabled={busy}>{busy ? "Saving…" : initial ? "Save correction" : "Record receipt"}</button>
      {onCancel && <button className="secondary" type="button" disabled={busy} onClick={onCancel}>Cancel</button>}
      {conflict && onReload && <button className="secondary" type="button" disabled={busy} onClick={() => void run(onReload)}>Reload receipt</button>}
    </div>
  </form>;
}
