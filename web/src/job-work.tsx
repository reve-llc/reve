import { useRef, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { api, type ChecklistStep, type EvidenceKind, type Job, type JobWork, type Role, type WorkAction, type WorkState } from "./api";
import { JobSupplies } from "./job-supplies";
import { JobVisitPanel } from "./job-visit";
import { RecordView } from "./records";
import { scheduleDate } from "./scheduling";

export const workStateLabel: Record<WorkState, string> = {
  in_progress: "In progress",
  blocked: "Blocked · manager review",
  flagged: "Flagged · manager review",
  completed: "Service complete",
  exception: "Resolved by exception",
};

const actionLabel: Record<WorkAction, string> = {
  step: "Complete step",
  block: "Report a blocker",
  flag: "Flag for review",
  resume: "Clear and resume",
  rework: "Request rework",
  exception: "Record exception",
  exception_release: "Record exception and release cleaning",
};

const checkinOutcomeLabel: Record<NonNullable<JobWork["checkinOutcome"]>, string> = {
  staffed_handoff: "Key handoff recorded",
  ready_for_self_checkin: "Ready for self check-in",
};

const checkinActionLabel: Record<NonNullable<Job["checkinMode"]>, string> = {
  staffed: "Record key handoff",
  self: "Mark ready for self check-in",
};

export function JobWorkView({ job, role }: { job: Job; role: Role }) {
  const [revision, setRevision] = useState(0);
  const path = "/jobs/" + encodeURIComponent(job.id) + "/work";
  return <RecordView<JobWork> key={revision} path={path}>{(initial) =>
    <JobWorkContent initial={initial} path={path} job={job} role={role} refresh={() => setRevision((value) => value + 1)} />
  }</RecordView>;
}

function JobWorkContent({ initial, path, job, role, refresh }: {
  initial: JobWork; path: string; job: Job; role: Role; refresh: () => void;
}) {
  const [work, setWork] = useState(initial);
  const steps = job.checklist?.steps;
  return <>
    <JobVisitPanel jobId={job.id} initial={work.visit} worker={role === "worker"} />
    <JobSupplies job={job} work={work} role={role} onChange={setWork} />
    {steps && <JobWorkPanel path={path} work={work} setWork={setWork} job={job} steps={steps} role={role} refresh={refresh} />}
  </>;
}

function JobWorkPanel({ path, work, setWork, job, steps, role, refresh }: {
  path: string; work: JobWork; setWork: (value: JobWork) => void; job: Job; steps: ChecklistStep[]; role: Role; refresh: () => void;
}) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [action, setAction] = useState<WorkAction>();
  const outstanding = useRef({ key: "", id: "" });
  const gate = work.entryGate;
  const prerequisite = gate?.requirement === "cleaning" ? "cleaning" : "guest checkout";
  const active = work.state === "in_progress";
  const reviewing = work.state === "blocked" || work.state === "flagged";
  const current = work.completedSteps;
  const status = work.checkinOutcome ? checkinOutcomeLabel[work.checkinOutcome] :
    job.checkoutAccessMethod && work.state === "completed" ? "Checkout verified" : workStateLabel[work.state];
  const managerActions: WorkAction[] = ["resume", "rework", "exception"];
  if (job.checkoutAccessMethod) managerActions.push("exception_release");

  async function run(request: () => Promise<JobWork>) {
    if (busy) return false;
    setBusy(true);
    setError("");
    try {
      setWork(await request());
      return true;
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Could not save this work. Try again.");
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function mutate(kind: WorkAction, extra: { step?: number; note?: string }) {
    const fields = { attempt: work.attempt, kind, ...extra };
    const key = JSON.stringify(fields);
    if (outstanding.current.key !== key) outstanding.current = { key, id: crypto.randomUUID() };
    if (await run(() => api(path, { method: "POST", body: { operationId: outstanding.current.id, ...fields } }))) {
      outstanding.current = { key: "", id: "" };
      setAction(undefined);
    }
  }

  function report(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const note = String(new FormData(event.currentTarget).get("note") ?? "").trim();
    if (action) void mutate(action, { note });
  }

  return <section className="job-work" aria-label="Job checklist">
    {gate && <div>
      <p role="status">{gate.state === "blocked" ? `Entry blocked · awaiting ${prerequisite}` :
        gate.releasedBy === "exception" ? "Entry released by manager exception" : `Entry released · ${prerequisite} verified`}</p>
      {gate.prerequisiteJobId && <Link to={`/workspace/jobs/${gate.prerequisiteJobId}`}>View {prerequisite}</Link>}
    </div>}
    <div className="work-summary">
      <p role="status"><strong>{status}</strong> · {current} of {steps.length} steps verified
        {work.completedAt && <span className="muted"> · {scheduleDate(work.completedAt)}</span>}
      </p>
      <button type="button" className="secondary" onClick={refresh} disabled={busy}>Refresh checklist</button>
    </div>
    {error && <p role="alert" className="error">{error}</p>}
    <ol className="work-steps">
      {steps.map((step, index) => {
        const evidence = work.evidence.filter((item) => item.step === index && item.attempt === work.attempt);
        const ready = step.requiredEvidence?.every((kind) => evidence.some((item) => item.kind === kind)) ?? true;
        const canWork = role === "worker" && active && gate?.state !== "blocked" && index === current;
        const awaitingEntry = role === "worker" && index > current && steps[current]?.preEntry;
        const completeLabel = index === steps.length - 1 && job.checkinMode ?
          checkinActionLabel[job.checkinMode] : actionLabel.step;
        return <li key={index} className={index === current && active ? "current-step" : undefined}>
          <div>
            <h3>{step.title}</h3>
            <span className="muted">{index < current ? "Verified" :
              index === current && active && gate?.state !== "blocked" ? "Current step" : "Pending"}
              {step.preEntry && " · Before entry"}
            </span>
          </div>
          {awaitingEntry ? <p className="muted">Complete the exterior photo step first.</p> : <>
            {step.instructions && <p>{step.instructions}</p>}
            {!!step.requiredEvidence?.length && <p>Required evidence · {step.requiredEvidence.join(" and ")}</p>}
          </>}
          {evidence.map((item) => <EvidenceLink key={item.mediaId} item={item} />)}
          {canWork && <div className="work-actions">
            <EvidenceInput kind="photo" busy={busy} send={(operation, file) =>
              run(() => api(path + `/evidence/${operation}?attempt=${work.attempt}&step=${index}`, { method: "PUT", body: file }))} />
            <EvidenceInput kind="video" busy={busy} send={(operation, file) =>
              run(() => api(path + `/evidence/${operation}?attempt=${work.attempt}&step=${index}`, { method: "PUT", body: file }))} />
            <button type="button" disabled={busy || !ready} onClick={() => void mutate("step", { step: index })}>{completeLabel}</button>
          </div>}
        </li>;
      })}
    </ol>
    {((role === "worker" && active) || (role === "manager" && reviewing)) &&
      <div className="work-actions">
        {(role === "worker" ? ["block", "flag"] as const : managerActions).map((kind) =>
          <button type="button" key={kind} className="secondary" disabled={busy} aria-expanded={action === kind}
            onClick={() => setAction(kind)}>{actionLabel[kind]}</button>)}
      </div>}
    {action && <form className="task-form" onSubmit={report}>
      {action === "exception_release" && <p>Confirm that the guest has left and cleaning can access the property.</p>}
      <label>{actionLabel[action]} notes<textarea key={action} name="note" rows={3} maxLength={2000} required /></label>
      <button disabled={busy}>{actionLabel[action]}</button>
    </form>}
    {work.history.length > 0 && <section>
      <h3>Review history</h3>
      <ul className="work-history">
        {work.history.map((event, index) => <li key={index}>
          <strong>{actionLabel[event.kind]}</strong><p>{event.note}</p>
          <small>{event.actor} · {scheduleDate(event.at)} · Attempt {event.attempt}</small>
        </li>)}
      </ul>
    </section>}
    {work.evidence.some((item) => item.attempt < work.attempt) && <details>
      <summary>Evidence from previous attempts</summary>
      {work.evidence.filter((item) => item.attempt < work.attempt).map((item) =>
        <div key={item.mediaId}>Attempt {item.attempt} · {steps[item.step]?.title} · <EvidenceLink item={item} /></div>)}
    </details>}
  </section>;
}

function EvidenceLink({ item }: { item: JobWork["evidence"][number] }) {
  return <a className="evidence-link" href={`/api/v1/media/${item.mediaId}`} target="_blank" rel="noreferrer">View {item.kind}</a>;
}

function EvidenceInput({ kind, busy, send }: {
  kind: EvidenceKind; busy: boolean; send: (id: string, file: File) => Promise<boolean>;
}) {
  const [selection, setSelection] = useState<{ file: File; operation: string }>();
  const input = useRef<HTMLInputElement>(null);
  const cap = kind === "photo" ? "image/jpeg,image/png" : "video/mp4,video/webm";
  return <div>
    <label>{kind === "photo" ? "Photo evidence" : "Video evidence"}
      <input ref={input} disabled={busy} type="file" accept={cap} onChange={(event) => {
        const file = event.currentTarget.files?.[0];
        setSelection(file ? { file, operation: crypto.randomUUID() } : undefined);
      }} />
    </label>
    {selection && <button className="secondary" type="button" disabled={busy} onClick={async () => {
      if (await send(selection.operation, selection.file)) {
        setSelection(undefined);
        if (input.current) input.current.value = "";
      }
    }}>Upload {kind}</button>}
  </div>;
}
