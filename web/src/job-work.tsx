import { tr, labelFor, locale } from "./i18n";
import { useRef, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { useApi, type ChecklistStep, type EvidenceKind, type Job, type JobWork, type Role, type WorkAction, type WorkState } from "./api";
import { LiveCapture } from "./live-capture";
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

export const actionLabel: Record<WorkAction, string> = {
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
    {steps && <JobWorkPanel key={work.history.at(-1)?.reportId} path={path} work={work} setWork={setWork} job={job} steps={steps} role={role} refresh={refresh} />}
    {role === "worker" && steps ? <details open={location.hash.startsWith("#claim-")}>
      <summary>{tr("Visit, supplies and claims")}</summary>
      <JobVisitPanel jobId={job.id} initial={work.visit} worker />
      <JobSupplies job={job} work={work} role={role} onChange={setWork} />
    </details> : <>
      <JobVisitPanel jobId={job.id} initial={work.visit} worker={role === "worker"} />
      <JobSupplies job={job} work={work} role={role} onChange={setWork} />
    </>}
  </>;
}

function JobWorkPanel({ path, work, setWork, job, steps, role, refresh }: {
  path: string; work: JobWork; setWork: (value: JobWork) => void; job: Job; steps: ChecklistStep[]; role: Role; refresh: () => void;
}) {
  const api = useApi();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [options, setOptions] = useState(false);
  const [action, setAction] = useState<WorkAction>();
  const outstanding = useRef({ key: "", id: "" });
  const gate = work.entryGate;
  const prerequisite = gate?.requirement === "cleaning" ? tr("Cleaning") : tr("Guest checkout");
  const active = work.state === "in_progress";
  const reviewing = work.state === "blocked" || work.state === "flagged";
  const current = work.completedSteps;
  const status = job.kind === "task" && work.state === "completed" ? "Task completed" : work.checkinOutcome ? checkinOutcomeLabel[work.checkinOutcome] :
    job.checkoutAccessMethod && work.state === "completed" ? "Checkout verified" : workStateLabel[work.state];
  const managerActions: WorkAction[] = ["resume", "rework"];
  if (!work.supplies.claims.some(claim => claim.linked && claim.tracked && claim.kind === "repair" && !claim.resolution)) {
    managerActions.push("exception");
  }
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
    const reportId = role === "manager" ? work.history.at(-1)?.reportId : undefined;
    const fields = { attempt: work.attempt, kind, reportId, ...extra };
    const key = JSON.stringify(fields);
    if (outstanding.current.key !== key) outstanding.current = { key, id: crypto.randomUUID() };
    if (await run(() => api(path, { method: "POST", body: { operationId: outstanding.current.id, ...fields } }))) {
      outstanding.current = { key: "", id: "" };
      setAction(undefined);
      setOptions(false);
    }
  }

  function report(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const note = String(new FormData(event.currentTarget).get("note") ?? "").trim();
    if (action) void mutate(action, { note });
  }

  return <section className="job-work" aria-label={job.kind === "task" ? tr("Task") : tr("Job checklist")}>
    {gate && <div>
      <p role="status">{gate.state === "blocked" ? tr("Entry blocked · awaiting {{step}}", { step: prerequisite }) :
        gate.releasedBy === "exception" ? tr("Entry released by manager exception") : tr("Entry released · {{step}} verified", { step: prerequisite })}</p>
      {gate.prerequisiteJobId && <Link to={`/workspace/jobs/${gate.prerequisiteJobId}`}>{tr("View")} {prerequisite}</Link>}
    </div>}
    <div className="work-summary">
      <p role="status"><strong>{labelFor(status)}</strong>{job.kind !== "task" && <> · {current} {tr("of")} {steps.length} {tr("steps verified")}</>}
        {work.completedAt && <span className="muted"> · {scheduleDate(work.completedAt)}</span>}
      </p>
      {(role !== "worker" || gate?.state === "blocked" || !active) &&
        <button type="button" className="secondary" onClick={refresh} disabled={busy}>{job.kind === "task" ? tr("Refresh task") : tr("Refresh checklist")}</button>}
    </div>
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
    {role === "worker" ? <>
      {active && gate?.state !== "blocked" && steps[current] &&
        <CurrentStop key={work.attempt + "-" + current} step={steps[current]} index={current} count={steps.length}
          work={work} busy={busy} path={path} job={job}
          capture={(id, file) => run(() => api(path + `/evidence/${id}?attempt=${work.attempt}&step=${current}${job.kind === "task" ? "" : "&advance=true"}`, { method: "PUT", body: file }))}
          complete={() => void mutate("step", { step: current })} />}
      <button className="secondary" type="button" onClick={() => setOptions(!options)} aria-expanded={options}>{tr("Job options")}</button>
      {options && <>
        <div className="work-actions">
          <button type="button" className="secondary" onClick={refresh} disabled={busy}>{tr("Refresh")}</button>
          {active && (["block", "flag"] as const).map(kind =>
            <button type="button" key={kind} className="secondary" disabled={busy} onClick={() => setAction(kind)}>{labelFor(actionLabel[kind])}</button>)}
        </div>
        {work.evidence.filter(item => item.attempt === work.attempt).map(item =>
          <p key={item.mediaId}>{steps[item.step]?.title} · <EvidenceLink item={item} /></p>)}
      </>}
    </> : <>
      {job.kind !== "task" && role === "manager" && work.state === "completed" && work.evidence.some(item => item.attempt === work.attempt) &&
        <SelectReference steps={steps} work={work} busy={busy} save={positions =>
          run(() => api(path + "/reference", { method: "PUT", body: { positions } }))} />}
      {job.kind === "task" ? work.evidence.filter(item => item.attempt === work.attempt)
        .map(item => <EvidenceLink key={item.mediaId} item={item} />) : <ol className="work-steps">
        {steps.map((step, index) => <li key={index}>
          <h3>{step.title}</h3>
          <p>{index < current ? tr("Verified") : index === current && active ? tr("Current step") : tr("Pending")}
            {step.preEntry && " " + tr("· Before entry")}</p>
          {step.position && <p>{tr("Where to stand ·")} {step.position}</p>}
          {step.instructions && <p>{step.instructions}</p>}
          {!!step.requiredEvidence?.length && <p>{tr("Required evidence ·")} {evidenceList(step.requiredEvidence)}</p>}
          {work.evidence.filter(item => item.step === index && item.attempt === work.attempt)
            .map(item => <EvidenceLink key={item.mediaId} item={item} />)}
        </li>)}
      </ol>}
      {role === "manager" && reviewing && <div className="work-actions">
        {managerActions.map(kind => <button key={kind} type="button" className="secondary" disabled={busy}
          aria-expanded={action === kind} onClick={() => setAction(kind)}>{labelFor(actionLabel[kind])}</button>)}
      </div>}
    </>}
    {action && <form className="task-form" onSubmit={report}>
      {action === "exception_release" && <p>{tr("Confirm that the guest has left and cleaning can access the property.")}</p>}
      <label>{labelFor(actionLabel[action])} {tr("notes")}<textarea key={action} name="note" rows={3} maxLength={2000} required /></label>
      <button disabled={busy}>{labelFor(actionLabel[action])}</button>
    </form>}
    {(role !== "worker" || options) && work.history.length > 0 && <section>
      <h3>{tr("Review history")}</h3>
      <ul className="work-history">
        {work.history.map((event, index) => <li key={index}>
          <strong>{labelFor(actionLabel[event.kind])}</strong><p>{event.note}</p>
          <small>{event.actor} · {scheduleDate(event.at)} {tr("· Attempt")} {event.attempt}</small>
        </li>)}
      </ul>
    </section>}
    {(role !== "worker" || options) && work.evidence.some((item) => item.attempt < work.attempt) && <details>
      <summary>{tr("Evidence from previous attempts")}</summary>
      {work.evidence.filter((item) => item.attempt < work.attempt).map((item) =>
        <div key={item.mediaId}>{tr("Attempt")} {item.attempt} · {steps[item.step]?.title} · <EvidenceLink item={item} /></div>)}
    </details>}
  </section>;
}

function evidenceList(kinds: EvidenceKind[]) {
  return new Intl.ListFormat(locale()).format(kinds.map(labelFor));
}

function EvidenceLink({ item }: { item: JobWork["evidence"][number] }) {
  const api = useApi();
  return <a className="evidence-link" href={api.media(`/api/v1/media/${item.mediaId}`)} target="_blank" rel="noreferrer">{tr("View")} {labelFor(item.kind)}</a>;
}

function SelectReference({ steps, work, busy, save }: {
  steps: ChecklistStep[]; work: JobWork; busy: boolean; save: (positions: string[]) => Promise<boolean>;
}) {
  const [editing, setEditing] = useState(false);
  if (work.reference?.isSource) return <p role="status">{tr("This is the reference walkthrough.")}</p>;
  if (!editing) return <button type="button" onClick={() => setEditing(true)}>
    {work.reference ? tr("Replace reference") : tr("Set as reference")}
  </button>;
  return <form className="task-form" onSubmit={event => {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    void save(steps.map((_, i) => String(fields.get("position-" + i)).trim()));
  }}>
    <p>{tr("Workers assigned this property and checklist will see the last photo and video from each step. Check for private details before sharing.")}</p>
    {steps.map((step, index) => <label key={index}>{index + 1}. {step.title} {tr("· Where to stand")}
      <textarea required maxLength={300} name={"position-" + index} defaultValue={work.reference?.positions[index] ?? step.position} />
    </label>)}
    <div className="work-actions">
      <button disabled={busy}>{work.reference ? tr("Confirm replacement") : tr("Use this walkthrough")}</button>
      <button type="button" className="secondary" disabled={busy} onClick={() => setEditing(false)}>{tr("Cancel")}</button>
    </div>
  </form>;
}

function CurrentStop({ step, index, count, work, path, job, busy, complete, capture }: {
  step: ChecklistStep; index: number; count: number; work: JobWork; path: string; job: Job; busy: boolean;
  complete: () => void; capture: (id: string, file: File) => Promise<boolean>;
}) {
  const api = useApi();
  const [extra, setExtra] = useState<EvidenceKind>();
  const [loaded, setLoaded] = useState<string>();
  const [unavailable, setUnavailable] = useState(false);
  const examples = work.reference?.examples.filter(item => item.step === index) ?? [];
  const captured = work.evidence.filter(item => item.step === index && item.attempt === work.attempt).map(item => item.kind);
  const task = job.kind === "task";
  const requested = task ? extra : step.requiredEvidence?.[0] ?? "photo";
  const kind = requested && !captured.includes(requested) ? requested : undefined;
  const reference = examples.find(item => item.kind === kind);
  const position = work.reference?.positions[index] || step.position ||
    (step.preEntry ? tr("Stay outside the entrance and face the door. Include the whole doorway.")
      : tr("Stand facing the area named in this step. Step back until the whole area fits in view."));
  return <section className="current-stop">
    {job.kind === "task" ? <p>{tr("Photo or video evidence is optional.")}</p> : <>
    <p role="status">{tr("Step")} {index + 1} {tr("of")} {count}{step.preEntry && " " + tr("· Before entry")}</p>
    <h3>{step.title}</h3>
    <p><strong>{tr("Where to stand")}</strong><br />{position}</p></>}
    {step.instructions && <p>{step.instructions}</p>}
    {!!captured.length && <p>{tr("Captured ·")} {evidenceList([...new Set(captured)])}</p>}
    {kind ? <>
      <div className="capture-pair">
        {reference ? <div>
          <strong>{tr("Match this")} {labelFor(kind)}</strong>
          {unavailable ? <p>{tr("Reference unavailable. Check your connection and refresh.")}</p> :
            kind === "photo" ? <img src={api.media(`/api/v1${path}/reference/${reference.mediaId}`)} onLoad={() => setLoaded(reference.mediaId)} onError={() => setUnavailable(true)} alt={tr("Reference photo")} /> :
              <video src={api.media(`/api/v1${path}/reference/${reference.mediaId}`)} onLoadedMetadata={() => setLoaded(reference.mediaId)} onError={() => setUnavailable(true)} aria-label={tr("Reference video")} playsInline controls />}
        </div> : job.kind !== "task" && <p>{tr("No reference")} {labelFor(kind)} {tr("yet. Follow the position above.")}</p>}
        <LiveCapture key={kind} kind={kind} busy={busy || !!reference && (unavailable || loaded !== reference.mediaId)} onUse={async (file, id) => {
          const accepted = await capture(id, file);
          if (accepted) { setExtra(undefined); setUnavailable(false); }
          return accepted;
        }} />
      </div>
      {task && <button type="button" className="secondary" onClick={() => setExtra(undefined)}>{tr("Cancel extra capture")}</button>}
    </> : <>
      <button disabled={busy} type="button" onClick={complete}>{task ? tr("Done") : tr("Continue")}</button>
      {task && captured.length < 2 && <details>
        <summary>{tr("Add evidence")}</summary>
        {(["photo","video"] as const).filter(k => !captured.includes(k)).map(k =>
          <button key={k} type="button" className="secondary" onClick={() => setExtra(k)}>{tr("Add")} {labelFor(k)}</button>)}
      </details>}
    </>}
  </section>;
}
