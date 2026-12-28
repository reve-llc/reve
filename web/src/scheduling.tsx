import { useRef, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useApi, type ChecklistStep, type EvidenceKind, type FulfillmentPolicy, type ChecklistVersion, type Job, type Property, type PropertyChecklistSettings, type PropertyWorker } from "./api";
import { SupplyRows, supplyItems, type SupplyRow } from "./supply-rows";
import { RecordView } from "./records";

const dateTime = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium", timeStyle: "short",
});

export function scheduleDate(value: string) {
  return dateTime.format(new Date(value));
}

export function serviceName(value: string) {
  if (value === "guest_checkin") return "Guest check-in";
  const words = value.replaceAll("_", " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export function useSave() {
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const pending = useRef(false);
  async function save(action: () => Promise<void>) {
    if (pending.current) return;
    pending.current = true;
    setSaving(true);
    setError("");
    try {
      await action();
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Could not save. Try again.");
    } finally {
      pending.current = false;
      setSaving(false);
    }
  }
  return { save, saving, error };
}

function ChecklistStepsEditor({ label, steps, onChange, allowEmpty = false }: {
  label: string; steps: ChecklistStep[]; onChange: (steps: ChecklistStep[]) => void; allowEmpty?: boolean;
}) {
  function update(index: number, change: Partial<ChecklistStep>) {
    onChange(steps.map((step, i) => i === index ? { ...step, ...change } : step));
  }

  return <fieldset className="checklist-editor">
    <legend>{label}</legend>
    {steps.map((step, index) => <fieldset key={index}>
      <legend>Step {index + 1}</legend>
      <label>Step title<input value={step.title} maxLength={120} required
        onChange={(event) => update(index, { title: event.currentTarget.value })} /></label>
      <label>Where to stand and what to frame<textarea rows={2} value={step.position ?? ""} maxLength={300}
        onChange={(event) => update(index, { position: event.currentTarget.value })} /></label>
      <label>Step instructions<textarea rows={2} value={step.instructions} maxLength={600}
        onChange={(event) => update(index, { instructions: event.currentTarget.value })} /></label>
      <label>Capture<select value={step.requiredEvidence?.[0] ?? "photo"} disabled={step.preEntry}
        onChange={event => update(index, { requiredEvidence: [event.target.value as EvidenceKind] })}>
        <option value="photo">Photo</option><option value="video">Video</option>
      </select></label>
      {index === 0 && <label className="check-control">
        <input type="checkbox" checked={step.preEntry ?? false} onChange={event =>
          update(index, { preEntry: event.target.checked, requiredEvidence: ["photo"] })} />
        Exterior photo before entry
      </label>}
      {(steps.length > 1 || allowEmpty) && <button className="secondary" type="button"
        aria-label={`Remove step ${index + 1}`} onClick={() => onChange(steps.filter((_, i) => i !== index))}>Remove step</button>}
    </fieldset>)}
    <button className="secondary" type="button" disabled={steps.length >= 32}
      onClick={() => onChange([...steps, { title: "", instructions: "", requiredEvidence: ["photo"] }])}>Add step</button>
  </fieldset>;
}

function ChecklistEditor({ previous, onSaved }: { previous?: ChecklistVersion; onSaved: () => void }) {
  const api = useApi();
  const [steps, setSteps] = useState<ChecklistStep[]>(previous?.steps ?? [{ title: "", instructions: "", requiredEvidence: ["photo"] }]);
  const { save, saving, error } = useSave();

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = Object.fromEntries(new FormData(event.currentTarget));
    const orderedSteps = steps;
    void save(async () => {
      if (previous) {
        await api(`/checklist-templates/${previous.templateId}/versions`, {
          method: "POST", body: { previousVersion: previous.version, steps: orderedSteps },
        });
      } else {
        await api("/checklist-templates", { method: "POST", body: { ...fields, steps: orderedSteps } });
      }
      onSaved();
    });
  }

  return <form className="task-form" onSubmit={submit}>
    {previous
      ? <h2>Update {previous.title}</h2>
      : <>
        <h2>New checklist template</h2>
        <label>Checklist title<input name="title" maxLength={120} required /></label>
        <label>Service type<input name="serviceType" placeholder="For example, Cleaning" maxLength={48} required /></label>
      </>}
    <ChecklistStepsEditor label="Steps" steps={steps} onChange={setSteps} />
    {error && <p className="error" role="alert">{error}</p>}
    <button disabled={saving}>{previous ? "Publish new version" : "Create checklist template"}</button>
  </form>;
}

export function ChecklistTemplates() {
  const [selected, setSelected] = useState<ChecklistVersion>();
  const [revision, setRevision] = useState(0);
  return <>
    <Link className="back" to="/workspace/jobs">Jobs</Link>
    <h1>Checklist templates</h1>
    {revision > 0 && <p role="status">Checklist version published.</p>}
    <RecordView<ChecklistVersion[]> key={revision} path="/checklist-templates">{(templates) => <>
      {templates.length > 0 && <ul className="template-list">
        {templates.map((template) => <li key={template.id}>
          <span><strong>{template.title}</strong><span className="muted"> {serviceName(template.serviceType)}, version {template.version}</span></span>
          <button type="button" className="secondary" aria-label={`Update ${template.title}`}
            onClick={() => setSelected(template)}>Update</button>
        </li>)}
      </ul>}
      {selected && <button className="secondary" type="button" onClick={() => setSelected(undefined)}>New checklist template</button>}
      <ChecklistEditor key={selected?.id ?? "new"} previous={selected}
        onSaved={() => { setRevision(revision + 1); setSelected(undefined); }} />
    </>}</RecordView>
  </>;
}

function PropertyInstructionsForm({
  path, settings,
}: { path: string; settings: PropertyChecklistSettings }) {
  const api = useApi();
  const { save, saving, error } = useSave();
  const [saved, setSaved] = useState(false);
  const shared = useRef({ entry: settings.accessInstructions ?? "", policy: settings.fulfillment });
  const [mode, setMode] = useState<FulfillmentPolicy["mode"]>(settings.fulfillment?.mode ?? "storage_only");
  const [evidenceSteps, setEvidenceSteps] = useState<ChecklistStep[]>(settings.evidenceSteps ?? []);
  const [supplies, setSupplies] = useState<SupplyRow[]>(
    () => (settings.supplies ?? []).map((item) => ({ ...item, quantity: String(item.quantity) })),
  );

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaved(false);
    const fields = new FormData(event.currentTarget);
    const accessInstructions = String(fields.get("accessInstructions"));
    const instructions = String(fields.get("instructions"));
    const problemSpots = String(fields.get("problemSpots")).split("\n").map((line) => line.trim()).filter(Boolean);
    const fulfillment: FulfillmentPolicy = { mode, storage: String(fields.get("storage")).trim() };
    if (mode === "capped_purchase") {
      fulfillment.eligibleItems = String(fields.get("eligibleItems")).split("\n").map((item) => item.trim()).filter(Boolean);
      fulfillment.cap = String(fields.get("cap")).trim();
      fulfillment.currency = String(fields.get("currency")).trim();
    }
    void save(async () => {
      // Other service forms edit these same property fields. Send only changes.
      const previous = shared.current.policy;
      const changed = mode !== (previous?.mode ?? "storage_only") || fulfillment.storage !== (previous?.storage ?? "") ||
        fulfillment.cap !== previous?.cap || fulfillment.currency !== previous?.currency ||
        fulfillment.eligibleItems?.join("\n") !== previous?.eligibleItems?.join("\n");
      await api(path, { method: "PUT", body: {
        instructions, problemSpots, evidenceSteps, supplies: supplyItems(supplies),
        accessInstructions: accessInstructions === shared.current.entry ? undefined : accessInstructions,
        fulfillment: changed ? fulfillment : undefined,
      } });
      shared.current = { entry: accessInstructions, policy: fulfillment };
      setSaved(true);
    });
  }

  return <form className="task-form" onSubmit={submit} onChange={() => setSaved(false)}>
    <label>Property entry instructions
      <textarea name="accessInstructions" rows={3} maxLength={2000} defaultValue={settings.accessInstructions} />
    </label>
    <label>Checklist instructions<textarea name="instructions" rows={3} maxLength={2000} defaultValue={settings.instructions} /></label>
    <label>Recurring problem spots <span className="muted">(one per line)</span>
      <textarea name="problemSpots" rows={3} defaultValue={settings.problemSpots.join("\n")} />
    </label>
    {error && <p role="alert" className="error">{error}</p>}
    <ChecklistStepsEditor label="Property checklist steps" steps={evidenceSteps} onChange={setEvidenceSteps} allowEmpty />
    <fieldset className="checklist-editor">
      <legend>Storage pick list</legend>
      <SupplyRows rows={supplies} setRows={setSupplies} storage />
    </fieldset>
    <fieldset className="checklist-editor">
      <legend>Supply fulfillment for this property</legend>
      <label>Fulfillment policy
        <select value={mode} onChange={(event) => setMode(event.currentTarget.value as FulfillmentPolicy["mode"])}>
          <option value="storage_only">Storage only</option>
          <option value="capped_purchase">Storage + capped purchases</option>
        </select>
      </label>
      <label>Default storage for unlisted items<input name="storage" maxLength={160} defaultValue={settings.fulfillment?.storage} /></label>
      {mode === "capped_purchase" && <>
        <label>Eligible items (one item name per line)
          <textarea name="eligibleItems" rows={3} required defaultValue={settings.fulfillment?.eligibleItems?.join("\n")} />
        </label>
        <label>Purchase cap per shortage claim<input name="cap" inputMode="decimal" required defaultValue={settings.fulfillment?.cap} /></label>
        <label>Currency code<input name="currency" maxLength={3} required defaultValue={settings.fulfillment?.currency} /></label>
      </>}
    </fieldset>
    {saved && <p role="status">Property settings saved.</p>}
    <button disabled={saving}>Save property settings</button>
  </form>;
}

function PropertyInstructions({ property, templates }: { property: Property; templates: ChecklistVersion[] }) {
  const [selected, setSelected] = useState<string>();
  const services = [...new Set(templates.map(({ serviceType }) => serviceType))];
  const service = selected ?? services[0];
  if (!service) return <p><Link to="/workspace/jobs/checklists">Create a checklist template</Link> to configure instructions for its service type.</p>;
  const path = `/properties/${property.id}/checklist-settings/${service}`;
  return <>
    <label className="task-form-width">Service type
      <select value={service} onChange={(event) => setSelected(event.currentTarget.value)}>
        {services.map((item) => <option key={item} value={item}>{serviceName(item)}</option>)}
      </select>
    </label>
    <RecordView<PropertyChecklistSettings> key={path} path={path}>{(settings) =>
      <PropertyInstructionsForm path={path} settings={settings} />
    }</RecordView>
  </>;
}

export function PropertyChecklistPage() {
  const { id = "" } = useParams();
  return <>
    <Link className="back" to={`/workspace/properties/${id}`}>Property</Link>
    <h1>Property checklist instructions</h1>
    <RecordView<Property> key={id} path={`/properties/${id}`}>{(property) => <>
      <h2>{property.name}</h2>
      <RecordView<ChecklistVersion[]> path="/checklist-templates">{(templates) =>
        <PropertyInstructions property={property} templates={templates} />
      }</RecordView>
    </>}</RecordView>
  </>;
}

function ScheduleJobForm({ property, workers, templates, jobs, sourceClaimId }: {
  property: Property; workers: PropertyWorker[]; templates: ChecklistVersion[]; jobs: Job[]; sourceClaimId?: string;
}) {
  const api = useApi();
  const [task, setTask] = useState(!templates.length && !sourceClaimId);
  const [relative, setRelative] = useState(false);
  const [templateId, setTemplateId] = useState(templates[0]?.id ?? "");
  const navigation = useNavigate();
  const { save, saving, error } = useSave();
  const service = task ? undefined : templates.find((template) => template.id === templateId)?.serviceType;
  const prerequisiteJobs = service === "cleaning" ? jobs.filter((job) => job.checkoutAccessMethod) :
    service === "guest_checkin" ? jobs.filter((job) => job.checklist?.serviceType === "cleaning") : [];
  const cleaning = service === "cleaning";

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const instant = (field: string) => {
      const date = new Date(String(fields.get(field) ?? ""));
      if (Number.isNaN(date.valueOf())) throw new Error("Enter a valid date and time.");
      return date.toISOString();
    };
    void save(async () => {
      const job = await api<Job>("/jobs", {
        method: "POST",
        body: {
          title: fields.get("title"),
          propertyId: property.id,
          sourceClaimId,
          workerId: fields.get("workerId"),
          kind: task ? "task" : "workflow",
          instructions: task ? fields.get("instructions") : undefined,
          checklistVersionId: task ? undefined : fields.get("checklistVersionId"),
          checkoutAccessMethod: fields.get("checkoutAccessMethod") || undefined,
          checkinMode: fields.get("checkinMode") || undefined,
          prerequisiteJobId: fields.get("prerequisiteJobId") || undefined,
          accessStart: instant("accessStart"),
          accessEnd: instant("accessEnd"),
          ...(relative
            ? { guestArrivalAt: instant("guestArrivalAt"), leadMinutes: Number(fields.get("leadMinutes")) }
            : { scheduledAt: instant("scheduledAt") }),
        },
      });
      navigation(`/workspace/jobs/${job.id}`, { replace: true });
    });
  }

  if (!workers.length) return <p>Invite a worker to {property.name} before scheduling a job.</p>;
  if (!templates.length && sourceClaimId) return <p><Link to="/workspace/jobs/checklists">Create a checklist template</Link> before scheduling a job.</p>;
  return <form className="task-form" onSubmit={submit}>
    <label>Job title<input name="title" maxLength={120} required /></label>
    <label>Assigned worker<select name="workerId">{workers.map((worker) => <option value={worker.id} key={worker.id}>{worker.name}</option>)}</select></label>
    {!sourceClaimId && <label>Job type<select value={task ? "task" : "workflow"} onChange={e => setTask(e.target.value === "task")}>
      <option value="workflow" disabled={!templates.length}>Workflow</option><option value="task">Task</option>
    </select></label>}
    {task ? <label>Task instructions<textarea name="instructions" maxLength={2000} /></label> :
    <label>Checklist version<select name="checklistVersionId" value={templateId}
      onChange={(event) => setTemplateId(event.currentTarget.value)}>
      {templates.map((template) => <option value={template.id} key={template.id}>{template.title}, version {template.version}</option>)}
    </select></label>}
    {service === "guest_checkout" && <label>Checkout access method
      <select name="checkoutAccessMethod" defaultValue="" required>
        <option value="" disabled>Choose an access method</option>
        <option value="concierge">Concierge</option>
        <option value="lockbox">Lockbox</option>
      </select>
    </label>}
    {service === "guest_checkin" && <label>Check-in mode
      <select name="checkinMode" defaultValue="" required>
        <option value="" disabled>Choose a check-in mode</option>
        <option value="staffed">Staffed check-in</option>
        <option value="self">Self check-in</option>
      </select>
    </label>}
    {prerequisiteJobs.length > 0 && <label>{cleaning ? "Guest checkout prerequisite" : "Cleaning prerequisite"}
      <select key={service} name="prerequisiteJobId" defaultValue="">
        <option value="">{cleaning ? "None · standalone cleaning" : "None · standalone check-in"}</option>
        {prerequisiteJobs.map((job) => <option key={job.id} value={job.id}>{job.title}
          {job.schedule && " · " + scheduleDate(job.schedule.scheduledAt ?? job.schedule.dueAt)}</option>)}
      </select>
    </label>}
    <fieldset>
      <legend>Schedule</legend>
      <p className="muted">Times use your device time zone ({Intl.DateTimeFormat().resolvedOptions().timeZone}).</p>
      <label>Scheduling method<select value={relative ? "relative" : "manual"} onChange={(event) => setRelative(event.currentTarget.value === "relative")}>
        <option value="manual">Manual</option><option value="relative">Before guest arrival</option>
      </select></label>
      {relative ? <>
        <label>Guest arrival<input name="guestArrivalAt" type="datetime-local" required /></label>
        <label>Minutes before guest arrival<input name="leadMinutes" type="number" min={1} max={2147483647} required /></label>
      </> : <label>Scheduled time<input name="scheduledAt" type="datetime-local" required /></label>}
      <label>Access window start<input name="accessStart" type="datetime-local" required /></label>
      <label>Access window end<input name="accessEnd" type="datetime-local" required /></label>
    </fieldset>
    {error && <p role="alert" className="error">{error}</p>}
    <button disabled={saving}>{sourceClaimId ? "Schedule follow-up" : "Schedule job"}</button>
  </form>;
}

export function ScheduleJobPage() {
  const { id = "" } = useParams();
  const [query] = useSearchParams();
  const sourceClaimId = query.get("claim") ?? undefined;
  const sourceJob = query.get("sourceJob");
  return <>
    {sourceClaimId && sourceJob
      ? <Link className="back" to={`/workspace/jobs/${sourceJob}#claim-${sourceClaimId}`}>Source claim</Link>
      : <Link className="back" to={`/workspace/properties/${id}`}>Property</Link>}
    <h1>{sourceClaimId ? "Schedule a follow-up job" : "Schedule a job"}</h1>
    <RecordView<Property> key={id} path={`/properties/${id}`}>{(property) => <>
      <h2>{property.name}</h2>
      <RecordView<PropertyWorker[]> path={`/properties/${id}/workers`}>{(workers) =>
        <RecordView<ChecklistVersion[]> path="/checklist-templates">{(templates) =>
          <RecordView<Job[]> path={`/jobs?propertyId=${id}`}>{(jobs) =>
            <ScheduleJobForm property={property} workers={workers} templates={templates} jobs={jobs} sourceClaimId={sourceClaimId} />
          }</RecordView>
        }</RecordView>
      }</RecordView>
    </>}</RecordView>
  </>;
}

export function JobPlanDetails({ job }: { job: Job }) {
  const { schedule, checklist } = job;
  if (!schedule || !checklist) return null;
  const time = schedule.scheduledAt ?? schedule.dueAt;
  return <>
    <section className="details">
      <h2>Schedule</h2>
      <p className="muted">Device time ({Intl.DateTimeFormat().resolvedOptions().timeZone})</p>
      <dl>
        <div><dt>{schedule.scheduledAt ? "Scheduled time" : "Due time"}</dt><dd>{scheduleDate(time)}</dd></div>
        {schedule.guestArrivalAt && <div><dt>Guest arrival</dt><dd>{scheduleDate(schedule.guestArrivalAt)}</dd></div>}
        <div><dt>Access window</dt><dd>{scheduleDate(schedule.accessStart)} – {scheduleDate(schedule.accessEnd)}</dd></div>
      </dl>
    </section>
    {job.kind === "task" ? <p>{checklist.steps[0]?.instructions}</p> : <section>
      <h2>{checklist.title}, version {checklist.version}</h2>
      <p className="muted">{serviceName(checklist.serviceType)}</p>
      {checklist.propertyInstructions && <div className="checklist-note">
        <h3>Property instructions</h3><p>{checklist.propertyInstructions}</p>
      </div>}
      {checklist.problemSpots.length > 0 && <div className="checklist-note">
        <h3>Recurring problem spots</h3><ul>{checklist.problemSpots.map((spot, index) => <li key={index}>{spot}</li>)}</ul>
      </div>}
    </section>}
  </>;
}
