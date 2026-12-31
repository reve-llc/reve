import { tr, labelFor } from "./i18n";
import { ChatAction } from "./chat";
import { useRef, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useApi, APIError, operationFor, type Job, type Property, type Role, type SpendingRequest } from "./api";
import { RecordView } from "./records";
import { scheduleDate } from "./scheduling";

const statusLabel = {
  pending: "Awaiting approval", approved: "Approved", declined: "Declined",
  submitted: "Submitted", automatically_approved: "Automatically approved",
} as const;

function spendingStatus(request: SpendingRequest) {
  return tr(statusLabel[request.approvalEvaluation?.outcome === "automatic" ? "automatically_approved" : request.status]);
}

export function SpendingList({ role, canCreate }: { role: Role; canCreate:boolean }) {
  return <>
    <h1>{tr("Spending")}</h1>
    {canCreate && <div className="page-actions">
      <Link to="/workspace/spending/new">{tr("New spending request")}</Link>
    </div>}
    {role === "owner" && <div className="page-actions">
      <Link to="/workspace/spending/approval-rules">{tr("Automatic approvals")}</Link>
    </div>}
    <RecordView<SpendingRequest[]> path="/workspace/spending-requests">{(requests) => role === "owner"
      ? <>
        <section aria-labelledby="pending-approvals">
          <h2 id="pending-approvals">{tr("Approvals")}</h2>
          <SpendingRows requests={requests.filter((request) => request.status === "pending")} empty={tr("No pending approvals.")} />
        </section>
        <section aria-labelledby="spending-history">
          <h2 id="spending-history">{tr("Spending history")}</h2>
          <SpendingRows requests={requests.filter((request) => request.status !== "pending")} empty={tr("No spending decisions yet.")} />
        </section>
      </>
      : <SpendingRows requests={requests} empty={tr("No spending requests yet.")} />}
    </RecordView>
  </>;
}

function SpendingRows({ requests, empty }: { requests: SpendingRequest[]; empty: string }) {
  return requests.length ? <ul className="records">{requests.map((request) => <li key={request.id}>
    <Link to={request.id}>
      <strong>{request.amount} {request.currency} · {request.category}</strong>
      <span>{request.propertyName} · {spendingStatus(request)}</span>
    </Link>
  </li>)}</ul> : <p className="muted">{empty}</p>;
}

export function NewSpendingRequest() {
  const [query] = useSearchParams();
  const propertyId = query.get("propertyId") ?? "";
  const sourceClaim = query.get("claim") ?? "";
  const jobId = query.get("jobId") ?? "";
  return <>
    <Link className="back" to={sourceClaim && jobId ? `/workspace/jobs/${jobId}#claim-${sourceClaim}` : "/workspace/spending"}>{tr("Back")}</Link>
    <h1>{tr("New spending request")}</h1>
    <RecordView<Property[]> path="/properties">{(properties) =>
      <SpendingForm key={query.toString()} properties={properties} propertyId={propertyId} jobId={jobId} sourceClaim={sourceClaim}
        workerPurchase={query.get("purchase") === "worker"} repair={query.get("repair") === "true"} />}
    </RecordView>
  </>;
}

function SpendingForm({ properties, propertyId, jobId, sourceClaim, workerPurchase, repair }: {
  properties: Property[]; propertyId: string; jobId: string; sourceClaim: string; workerPurchase: boolean; repair: boolean;
}) {
  const api = useApi();
  const initial = properties.find((property) => property.id === propertyId);
  const [property, setProperty] = useState(initial?.id ?? properties[0]?.id ?? "");
  const [job, setJob] = useState(jobId);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const operation = useRef<{ payload: string; id: string }>(undefined);
  const inFlight = useRef(false);
  const navigate = useNavigate();

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (inFlight.current) return;
    const fields = new FormData(event.currentTarget);
    const draft = {
      propertyId: property, jobId: job, sourceClaimId: sourceClaim, workerPurchase,
      category: String(fields.get("category")).trim(),
      amount: String(fields.get("amount")).trim(),
      currency: String(fields.get("currency")).trim().toUpperCase(),
      reason: String(fields.get("reason")).trim(),
      quote: String(fields.get("quote")).trim(),
    };
    operation.current = operationFor(operation.current, draft);
    inFlight.current = true;
    setBusy(true);
    setError("");
    try {
      const request = await api<SpendingRequest>("/spending-requests", {
        method: "POST", body: { ...draft, operationId: operation.current.id },
      });
      navigate("/workspace/spending/" + request.id, { replace: true });
    } catch (error) {
      setError(error instanceof Error ? error.message : "Could not submit the request.");
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }

  if (!properties.length || (sourceClaim && (!initial || !jobId))) {
    return <p className="muted">{sourceClaim ? tr("This claim is unavailable.") : tr("You need an assigned property to request spending.")}</p>;
  }

  return <form className="task-form" onSubmit={submit}>
    {sourceClaim ? <p>{tr("Property ·")} {initial?.name}</p> : <label>{tr("Property")}<select value={property} disabled={busy}
      onChange={(event) => { setProperty(event.target.value); setJob(""); }}>
      {properties.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
    </select></label>}
    <label>{tr("Category")}<input name="category" required maxLength={80} /></label>
    <label>{tr("Amount")}<input name="amount" required inputMode="decimal" maxLength={19} /></label>
    <label>{tr("Currency code")}<input name="currency" required maxLength={3} autoCapitalize="characters" defaultValue="DOP" /></label>
    <label>{tr("Reason")}<textarea name="reason" required rows={3} maxLength={2000} /></label>
    {workerPurchase && <p>{tr("The worker can purchase eligible items once this proposal is approved.")}</p>}
    <label>{repair ? tr("Technician quote") : tr("Quote (optional)")}<textarea name="quote" rows={2} maxLength={2000} required={repair} /></label>
    {sourceClaim
      ? <p>{tr("Linked to the")} <Link to={`/workspace/jobs/${jobId}#claim-${sourceClaim}`}>{tr("original worker claim")}</Link>.</p>
      : <RecordView<Job[]> path={"/jobs?propertyId=" + property}>{(jobs) =>
        <label>{tr("Related job (optional)")}<select value={job} disabled={busy} onChange={(event) => setJob(event.target.value)}>
          <option value="">{tr("No related job")}</option>
          {jobs.map((item) => <option key={item.id} value={item.id}>{item.title}</option>)}
        </select></label>}
    </RecordView>}
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
    <button disabled={busy}>{busy ? tr("Submitting…") : tr("Submit spending request")}</button>
  </form>;
}

export function SpendingDetails({ role }: { role: Role }) {
  const { id } = useParams();
  return <>
    <Link className="back" to="/workspace/spending">{tr("Back to spending")}</Link>
    <h1>{tr("Spending request")}</h1>
    <RecordView<SpendingRequest> path={"/spending-requests/" + id}>{(request) =>
      <SpendingRecord key={request.id} initial={request} role={role} />}
    </RecordView>
  </>;
}

function SpendingRecord({ initial, role }: { initial: SpendingRequest; role: Role }) {
  const api = useApi();
  const [request, setRequest] = useState(initial);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const operation = useRef<{ payload: string; id: string }>(undefined);
  const inFlight = useRef(false);
  const path = "/spending-requests/" + request.id;
  const evaluation = request.approvalEvaluation;

  async function decide(decision: "approved" | "declined") {
    if (inFlight.current) return;
    const draft = { decision, note: note.trim() };
    operation.current = operationFor(operation.current, draft);
    inFlight.current = true;
    setBusy(true);
    setError("");
    try {
      setRequest(await api<SpendingRequest>(path + "/decision", {
        method: "POST", body: { ...draft, operationId: operation.current.id },
      }));
    } catch (error) {
      setError(error instanceof Error ? error.message : "Could not record the decision.");
      if (error instanceof APIError && error.status === 409) {
        try {
          setRequest(await api<SpendingRequest>(path));
        } catch {
          // Preserve the decision error if the refresh also fails.
        }
      }
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }

  return <>
    <div className="page-actions">
      <ChatAction label={tr("Discuss request")} context={{ scope: "property", reference: { kind: "spending", id: request.id } }} />
    </div>
    <dl className="details">
      <div><dt>{tr("Status")}</dt><dd>{spendingStatus(request)}</dd></div>
      {evaluation && <div><dt>{tr("Approval rule at submission")}</dt><dd>
        {evaluation.outcome === "automatic" ? tr("Below") : tr("At or above")} {tr("the")}{" "}
        {evaluation.category ? tr("Category") + " · " + evaluation.category + " ·" : tr("general")} {tr("limit of")} {evaluation.limit} {request.currency}.
      </dd></div>}
      <div><dt>{tr("Amount")}</dt><dd>{request.amount} {request.currency}</dd></div>
      <div><dt>{tr("Property")}</dt><dd>{request.propertyName}</dd></div>
      <div><dt>{tr("Category")}</dt><dd>{request.category}</dd></div>
      <div><dt>{tr("Reason")}</dt><dd>{request.reason}</dd></div>
      {request.workerPurchase && <div><dt>{tr("Fulfillment")}</dt><dd>{tr("Worker purchase")}</dd></div>}
      {request.quote && <div><dt>{tr("Quote")}</dt><dd>{request.quote}</dd></div>}
      {request.jobId && <div><dt>{tr("Related job")}</dt><dd>
        <Link to={"/workspace/jobs/" + request.jobId}>{request.jobTitle}</Link>
      </dd></div>}
      {request.sourceClaimId && <div><dt>{tr("Source")}</dt><dd>
        <Link to={`/workspace/jobs/${request.jobId}#claim-${request.sourceClaimId}`}>{tr("View original claim")}</Link>
      </dd></div>}
    </dl>
    {role === "owner" && request.status === "pending" && <section className="task-form">
      <label>{tr("Decision note (optional)")}<textarea value={note} disabled={busy} rows={2} maxLength={2000}
        onChange={(event) => setNote(event.target.value)} /></label>
      <div className="work-actions">
        <button type="button" disabled={busy} onClick={() => void decide("approved")}>{tr("Approve request")}</button>
        <button type="button" className="secondary" disabled={busy} onClick={() => void decide("declined")}>{tr("Decline request")}</button>
      </div>
    </section>}
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
    <section>
      <h2>{tr("History")}</h2>
      <ul className="work-history">
        {request.history.map((event) => <li key={event.kind}>
          <strong>{tr(statusLabel[event.kind])}</strong>
          <small>{event.actor} · {scheduleDate(event.at)}</small>
          {event.note && <p>{event.note}</p>}
        </li>)}
      </ul>
    </section>
  </>;
}
