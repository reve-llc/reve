import { useRef, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { api, type ChecklistStep, type ChecklistVersion, type Job, type Property, type PropertyChecklistSettings, type PropertyWorker } from "./api";
import { RecordView } from "./records";

const dateTime = new Intl.DateTimeFormat(undefined, {
  dateStyle: "medium", timeStyle: "short",
});

export function scheduleDate(value: string) {
  return dateTime.format(new Date(value));
}

function serviceName(value: string) {
  const words = value.replaceAll("_", " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}

function useSave() {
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

function ChecklistEditor({ previous, onSaved }: { previous?: ChecklistVersion; onSaved: () => void }) {
  const [steps, setSteps] = useState<(ChecklistStep & { row: number })[]>(
    () => (previous?.steps ?? [{ title: "", instructions: "" }]).map((step, row) => ({ ...step, row })),
  );
  const nextRow = useRef(steps.length);
  const { save, saving, error } = useSave();

  function update(row: number, change: Partial<ChecklistStep>) {
    setSteps((current) => current.map((step) => step.row === row ? { ...step, ...change } : step));
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = Object.fromEntries(new FormData(event.currentTarget));
    const orderedSteps = steps.map(({ title, instructions }) => ({ title, instructions }));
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
    <fieldset className="checklist-editor">
      <legend>Steps</legend>
      {steps.map((step, index) => <fieldset key={step.row}>
        <legend>Step {index + 1}</legend>
        <label>Step title<input value={step.title} maxLength={120} required
          onChange={(event) => update(step.row, { title: event.currentTarget.value })} /></label>
        <label>Step instructions<textarea rows={2} value={step.instructions} maxLength={600}
          onChange={(event) => update(step.row, { instructions: event.currentTarget.value })} /></label>
        {steps.length > 1 && <button className="secondary" type="button"
          aria-label={`Remove step ${index + 1}`}
          onClick={() => setSteps((current) => current.filter((item) => item.row !== step.row))}>Remove step</button>}
      </fieldset>)}
      <button className="secondary" type="button" disabled={steps.length >= 32} onClick={() => {
        const row = nextRow.current++;
        setSteps((current) => [...current, { row, title: "", instructions: "" }]);
      }}>Add step</button>
    </fieldset>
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
  const { save, saving, error } = useSave();
  const [saved, setSaved] = useState(false);

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaved(false);
    const fields = new FormData(event.currentTarget);
    const instructions = String(fields.get("instructions"));
    const problemSpots = String(fields.get("problemSpots")).split("\n").map((line) => line.trim()).filter(Boolean);
    void save(async () => {
      await api(path, { method: "PUT", body: { instructions, problemSpots } });
      setSaved(true);
    });
  }

  return <form className="task-form" onSubmit={submit} onChange={() => setSaved(false)}>
    <label>Instructions<textarea name="instructions" rows={3} maxLength={2000} defaultValue={settings.instructions} /></label>
    <label>Recurring problem spots <span className="muted">(one per line)</span>
      <textarea name="problemSpots" rows={3} defaultValue={settings.problemSpots.join("\n")} />
    </label>
    {error && <p role="alert" className="error">{error}</p>}
    {saved && <p role="status">Instructions saved.</p>}
    <button disabled={saving}>Save instructions</button>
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

function ScheduleJobForm({ property, workers, templates }: {
  property: Property; workers: PropertyWorker[]; templates: ChecklistVersion[];
}) {
  const [relative, setRelative] = useState(false);
  const navigation = useNavigate();
  const { save, saving, error } = useSave();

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
          workerId: fields.get("workerId"),
          checklistVersionId: fields.get("checklistVersionId"),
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
  if (!templates.length) return <p><Link to="/workspace/jobs/checklists">Create a checklist template</Link> before scheduling a job.</p>;
  return <form className="task-form" onSubmit={submit}>
    <label>Job title<input name="title" maxLength={120} required /></label>
    <label>Assigned worker<select name="workerId">{workers.map((worker) => <option value={worker.id} key={worker.id}>{worker.name}</option>)}</select></label>
    <label>Checklist version<select name="checklistVersionId">
      {templates.map((template) => <option value={template.id} key={template.id}>{template.title}, version {template.version}</option>)}
    </select></label>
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
    <button disabled={saving}>Schedule job</button>
  </form>;
}

export function ScheduleJobPage() {
  const { id = "" } = useParams();
  return <>
    <Link className="back" to={`/workspace/properties/${id}`}>Property</Link>
    <h1>Schedule a job</h1>
    <RecordView<Property> key={id} path={`/properties/${id}`}>{(property) => <>
      <h2>{property.name}</h2>
      <RecordView<PropertyWorker[]> path={`/properties/${id}/workers`}>{(workers) =>
        <RecordView<ChecklistVersion[]> path="/checklist-templates">{(templates) =>
          <ScheduleJobForm property={property} workers={workers} templates={templates} />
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
    <section>
      <h2>{checklist.title}, version {checklist.version}</h2>
      <p className="muted">{serviceName(checklist.serviceType)}</p>
      {checklist.propertyInstructions && <div className="checklist-note">
        <h3>Property instructions</h3><p>{checklist.propertyInstructions}</p>
      </div>}
      {checklist.problemSpots.length > 0 && <div className="checklist-note">
        <h3>Recurring problem spots</h3><ul>{checklist.problemSpots.map((spot, index) => <li key={index}>{spot}</li>)}</ul>
      </div>}
      <ol className="checklist-steps">{checklist.steps.map((step, index) => <li key={index}>
        <strong>{step.title}</strong>{step.instructions && <p>{step.instructions}</p>}
      </li>)}</ol>
    </section>
  </>;
}
