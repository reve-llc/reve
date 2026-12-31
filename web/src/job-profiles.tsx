import { tr, labelFor, locale } from "./i18n";
import { useState, type FormEvent } from "react";
import { Link, useParams } from "react-router-dom";
import { useApi, type ChecklistVersion, type Job, type Property, type PropertyWorker } from "./api";
import { RecordView } from "./records";
import { localTime, serviceName, useSave } from "./scheduling";

type Rule = {
  id: string; title: string; kind: "workflow" | "task"; templateId?: string; instructions?: string;
  checkinMode?: string; checkoutAccessMethod?: string; assignment: string; workerId?: string;
  trigger: string; offsetMinutes?: number; time?: string; day?: number; windowMinutes: number;
};
type Profile = { name: string; revision: number; zone: string; rules: Rule[] };
type Stay = { id: string; checkin: string; checkout: string };
type Automation = {
  revision: number; profile: string; zone: string; stays: Stay[];
  assignments: Record<string, { workerId: string; templateId?: string }>;
};
type Options = { templates: ChecklistVersion[]; workers: PropertyWorker[] };
const deviceZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
function weekdays() {
  const format = new Intl.DateTimeFormat(locale(), { weekday: "long", timeZone: "UTC" });
  // The scheduler numbers Monday through Sunday from 1 to 7.
  return Array.from({ length: 7 }, (_, i) => format.format(Date.UTC(2024, 0, i + 1)));
}

function profileLabel(name: string) {
  return name === "Default" ? tr("Default") : name;
}

const assignments: Record<string, string> = {property: "Property worker", worker: "Specific worker", unassigned: "Leave unassigned"};
const triggers: Record<string, string> = {checkin: "Guest check-in", checkout: "Guest checkout", daily: "Daily", weekly: "Weekly", monthly: "Monthly"};

function when(rule: Rule) {
  const time = rule.time ? localTime(rule.time) : "";
  if (rule.trigger === "daily") return tr("Every day at {{time}}", { time });
  if (rule.trigger === "weekly") return tr("Every {{day}} at {{time}}", { day: weekdays()[rule.day! - 1], time });
  if (rule.trigger === "monthly") return tr("Day {{day}} of each month at {{time}}", { day: rule.day!.toLocaleString(locale()), time });
  const n = rule.offsetMinutes ?? 0;
  const event = labelFor(triggers[rule.trigger]);
  if (!n) return event;
  return tr(n > 0 ? "{{minutes}} min after {{event}}" : "{{minutes}} min before {{event}}", {
    minutes: Math.abs(n).toLocaleString(locale()), event,
  });
}

function WorkerOptions({ workers }: {workers: PropertyWorker[]}) {
  return workers.map(w => <option key={w.id} value={w.id}>{w.name}</option>);
}

export function AssignJob({job}: {job: Job}) {
  const api = useApi();
  const { save, saving, error } = useSave();
  return <RecordView<PropertyWorker[]> path={`/properties/${job.propertyId}/workers`}>{workers =>
    workers.length ? <form className="task-form" onSubmit={event => {
      event.preventDefault();
      const workerId = new FormData(event.currentTarget).get("workerId");
      void save(async () => {
        await api(`/jobs/${job.id}/assignment`, {method:"PUT", body:{workerId}});
        location.reload();
      });
    }}>
      <label>{tr("Property worker")}<select required defaultValue="" name="workerId">
        <option value="" disabled>{tr("Choose a worker")}</option><WorkerOptions workers={workers}/>
      </select></label>
      <button disabled={saving}>{tr("Assign job")}</button>
      {error && <p role="alert">{labelFor(error)}</p>}
    </form> : <p>{tr("Invite a worker to this property to assign the job.")}</p>
  }</RecordView>;
}

export function JobProfiles() {
  return <>
    <Link className="back" to="/workspace/jobs">{tr("Jobs")}</Link><h1>{tr("Job profiles")}</h1>
    <RecordView<Profile[]> path="/job-profiles">{profiles =>
      <RecordView<ChecklistVersion[]> path="/checklist-templates">{templates =>
        <RecordView<PropertyWorker[]> path="/job-profiles/workers">{workers =>
          <Profiles initial={profiles} templates={templates} workers={workers}/>
        }</RecordView>
      }</RecordView>
    }</RecordView>
  </>;
}

function Profiles({initial, templates, workers}: Options & {initial: Profile[]}) {
  const api = useApi();
  const [profiles, setProfiles] = useState(initial);
  const [name, setName] = useState("Default");
  const [editing, edit] = useState<Rule | null>();
  const [notice, setNotice] = useState("");
  const { save, saving, error } = useSave();
  const selected = profiles.find(p => p.name === name);
  const profile = selected ?? { name: "", revision: 0, zone: deviceZone, rules: [] };
  function put(next: Profile) {
    setNotice("");
    void save(async () => {
      const updated = await api<Profile>("/job-profiles", { method:"PUT", body: {...next, zone:next.zone || deviceZone} });
      setProfiles(selected ? profiles.map(p => p.name === name ? updated : p) : [...profiles, updated]);
      setName(updated.name);
      edit(undefined);
      setNotice(updated.name);
    });
  }
  return <>
    {error && <p role="alert">{labelFor(error)}</p>}
    {notice && <p role="status">{tr("Saved {{name}}. Changes apply to future jobs.", { name: profileLabel(notice) })}</p>}
    {editing !== undefined ? <RuleEditor rule={editing} templates={templates} workers={workers} saving={saving}
      cancel={() => edit(undefined)} submit={rule => {
        const remaining = profile.rules.filter(item => item.id !== editing?.id);
        if (!rule) put({...profile, rules:remaining});
        else put({...profile, rules: editing ? profile.rules.map(item => item.id === editing.id ? rule : item) : [...remaining, rule]});
      }}/> : <>
      <form className="task-form" key={name} onSubmit={event => {
        event.preventDefault();
        const values = new FormData(event.currentTarget);
        put({...profile, name:name || String(values.get("name")).trim(), zone:String(values.get("zone"))});
      }}>
        <label>{tr("Profile")}<select value={name} disabled={saving} onChange={e => {setName(e.target.value); setNotice("");}}>
          {profiles.map(p => <option key={p.name} value={p.name}>{profileLabel(p.name)}</option>)}
          <option value="">{tr("Create another profile")}</option>
        </select></label>
        {!selected && <label>{tr("New profile name")}<input name="name" required maxLength={80}/></label>}
        <p>{name === "Default" ? tr("Applies to every property without its own profile.") : tr("Only properties selecting this profile use these rules.")}</p>
        <label>{tr("Time zone")}<input required name="zone" defaultValue={profile.zone || deviceZone} list="zones"/></label>
        <Zones/>
        <button disabled={saving} className={selected ? "secondary" : ""}>{selected ? tr("Save time zone") : tr("Create profile")}</button>
      </form>
      {selected && <section>
        <h2>{tr("Automatic jobs")}</h2>
        <ul className="records">{profile.rules.map(rule => <li key={rule.id}>
          <strong>{rule.title}</strong><p>{when(rule)} · {rule.kind === "task" ? tr("Task") : tr("Workflow")} · {workers.find(w => w.id === rule.workerId)?.name ?? labelFor(assignments[rule.assignment])}</p>
          <button disabled={saving} className="secondary" onClick={() => edit(rule)}>{tr("Edit")} {rule.title}</button>
        </li>)}</ul>
        <button disabled={saving || profile.rules.length >= 64} onClick={() => {edit(null); setNotice("");}}>{tr("Add rule")}</button>
      </section>}
    </>}
  </>;
}

function Zones() {
  return <datalist id="zones">
    {["UTC", ...Intl.supportedValuesOf("timeZone")].map(zone => <option key={zone} value={zone}/>)}
  </datalist>;
}

function RuleEditor({rule, templates, workers, saving, submit, cancel}: Options & {
  rule:Rule | null; saving:boolean; submit:(rule?:Rule) => void; cancel:()=>void;
}) {
  const [trigger, setTrigger] = useState(rule?.trigger ?? "checkout");
  const [template, setTemplate] = useState(rule ? rule.templateId ?? "" : templates[0]?.templateId ?? "");
  const [assignment, setAssignment] = useState(rule?.assignment ?? "property");
  const [relation, setRelation] = useState(Math.sign(rule?.offsetMinutes ?? 0));
  const service = templates.find(item => item.templateId === template)?.serviceType;
  const guest = trigger === "checkin" || trigger === "checkout";
  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const text = (key: string) => String(fields.get(key) ?? "");
    submit({
      id:rule?.id ?? crypto.randomUUID(), title:text("title"), trigger, assignment,
      workerId:text("worker") || undefined, windowMinutes:Number(text("window")),
      kind:template ? "workflow" : "task", templateId:template || undefined, instructions:text("instructions"),
      checkinMode:text("mode"), checkoutAccessMethod:text("access"),
      offsetMinutes:guest ? relation * Number(text("offset")) : undefined,
      time:text("time"), day:Number(text("day")),
    });
  }
  return <form className="task-form" onSubmit={save}>
    <h2>{rule ? tr("Edit rule") : tr("New rule")}</h2>
    <label>{tr("Job title")}<input required name="title" maxLength={120} defaultValue={rule?.title}/></label>
    <label>{tr("Job type and workflow")}<select value={template} onChange={e => setTemplate(e.target.value)}>
      <option value="">{tr("Task · optional evidence")}</option>
      {templates.map(t => <option key={t.templateId} value={t.templateId}>{serviceName(t.serviceType)} · {t.title}</option>)}
    </select></label>
    {!template && <label>{tr("Task instructions")}<textarea name="instructions" maxLength={2000} defaultValue={rule?.instructions}/></label>}
    {service === "guest_checkin" && <label>{tr("Check-in mode")}<select name="mode" defaultValue={rule?.checkinMode}>
      <option value="staffed">{tr("Staffed")}</option><option value="self">{tr("Self")}</option>
    </select></label>}
    {service === "guest_checkout" && <label>{tr("Access")}<select name="access" defaultValue={rule?.checkoutAccessMethod}>
      <option value="concierge">{tr("Concierge")}</option><option value="lockbox">{tr("Lockbox")}</option>
    </select></label>}
    <label>{tr("Trigger")}<select value={trigger} onChange={e => setTrigger(e.target.value)}>
      {Object.entries(triggers).map(([id,label]) => <option key={id} value={id}>{labelFor(label)}</option>)}
    </select></label>
    {guest ? <>
      <label>{tr("Timing")}<select value={relation} onChange={e => setRelation(Number(e.target.value))}>
        <option value="-1">{tr("Before")}</option><option value="0">{tr("At")}</option><option value="1">{tr("After")}</option>
      </select></label>
      {relation !== 0 && <label>{tr("Minutes")}<input required type="number" name="offset" min="1" max="525600" defaultValue={Math.abs(rule?.offsetMinutes ?? 0) || 30}/></label>}
    </> : <>
      {trigger === "weekly" && <label>{tr("Weekday")}<select name="day" defaultValue={rule?.day}>
        {weekdays().map((day,i) => <option value={i+1} key={i}>{day}</option>)}
      </select></label>}
      {trigger === "monthly" && <label>{tr("Day of month (last day if shorter)")}<input name="day" type="number" required min="1" max="31" defaultValue={rule?.day ?? 1}/></label>}
      <label>{tr("Local time")}<input name="time" type="time" required defaultValue={rule?.time ?? "09:00"}/></label>
    </>}
    <label>{tr("Access duration in minutes")}<input required name="window" type="number" min="1" max="10080" defaultValue={rule?.windowMinutes ?? 120}/></label>
    <label>{tr("Assignment")}<select value={assignment} onChange={e => setAssignment(e.target.value)}>
      {Object.entries(assignments).map(([id,label]) => <option key={id} value={id}>{labelFor(label)}</option>)}
    </select></label>
    {assignment === "worker" && <label>{tr("Worker")}<select required name="worker" defaultValue={rule?.workerId ?? ""}>
      <option value="">{tr("Choose a worker")}</option><WorkerOptions workers={workers}/>
    </select></label>}
    <p>{tr("If the worker is unavailable at a property, the job stays unassigned.")}</p>
    <button disabled={saving}>{tr("Save rule")}</button>
    <button disabled={saving} type="button" className="secondary" onClick={cancel}>{tr("Cancel")}</button>
    {rule && <button disabled={saving} type="button" className="secondary" onClick={() => {
      if (confirm(tr("Remove this rule for future jobs?"))) submit();
    }}>{tr("Remove rule")}</button>}
  </form>;
}

export function PropertySchedule() {
  const { id } = useParams();
  const path = "/properties/" + id;
  return <>
    <Link className="back" to={`/workspace/properties/${id}`}>{tr("Property")}</Link>
    <h1>{tr("Automatic jobs and stays")}</h1>
    <RecordView<Property> key={path} path={path}>{property =>
      <RecordView<Automation> path={path+"/automation"}>{initial =>
        <RecordView<Profile[]> path="/job-profiles">{profiles =>
          <RecordView<ChecklistVersion[]> path="/checklist-templates">{templates =>
            <RecordView<PropertyWorker[]> path={path+"/workers"}>{workers =>
              <ScheduleSettings {...{property, initial, profiles, templates, workers}}/>
            }</RecordView>
          }</RecordView>
        }</RecordView>
      }</RecordView>
    }</RecordView>
  </>;
}

function deviceTime(value: string) {
  const date = new Date(value);
  return new Date(date.getTime() - date.getTimezoneOffset()*60000).toISOString().slice(0,16);
}

function ScheduleSettings({property, initial, profiles, templates, workers}: Options & {
  property:Property; initial:Automation; profiles:Profile[];
}) {
  const api = useApi();
  const {save, saving, error} = useSave();
  const [saved, setSaved] = useState(initial);
  const [profile, setProfile] = useState(initial.profile || "Default");
  const [staff, setStaff] = useState(initial.assignments);
  const [stays, setStays] = useState(initial.stays);
  const [notice, setNotice] = useState("");
  const selected = profiles.find(p => p.name === profile)!;
  const groups = new Map<string,Rule[]>();
  for (const rule of selected.rules) {
    const service = rule.kind === "task" ? "@task" : templates.find(t => t.templateId === rule.templateId)?.serviceType;
    if (service) groups.set(service, [...(groups.get(service) ?? []), rule]);
  }
  function submit(event:FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    void save(async () => {
      const dates = stays.map(stay => {
        function instant(field:"checkin"|"checkout") {
          const value = String(fields.get(stay.id+field));
          return stay[field] && deviceTime(stay[field]) === value ? stay[field] : new Date(value).toISOString();
        }
        const checkin = instant("checkin"), checkout = instant("checkout");
        if (new Date(checkout) <= new Date(checkin)) throw new Error("Choose a checkout after check-in.");
        return {id:stay.id,checkin,checkout};
      });
      const assignments = Object.fromEntries(Object.entries(staff).map(([key,item]) => [key,
        {...item, workerId:workers.some(w => w.id === item.workerId) ? item.workerId : ""}]));
      const updated = await api<Automation>(`/properties/${property.id}/automation`, {
        method:"PUT", body:{revision:saved.revision, profile, zone:fields.get("zone"), assignments, stays:dates}
      });
      setSaved(updated);
      setStays(updated.stays);
      setNotice("Property schedule saved.");
    });
  }
  return <form className="task-form" onSubmit={submit} onChange={() => setNotice("")}>
    <h2>{property.name}</h2>
    <label>{tr("Profile")}<select value={profile} onChange={e => setProfile(e.target.value)}>
      {profiles.map(p => <option key={p.name} value={p.name}>{profileLabel(p.name)}</option>)}
    </select></label>
    <p>{profile === "Default" ? tr("Uses the default rules.") : tr("Replaces the default rules for this property.")}</p>
    <Link to="/workspace/jobs/profiles">{tr("Manage job profiles")}</Link>
    <label>{tr("Property time zone")}<input name="zone" list="zones" placeholder={selected.zone || deviceZone} defaultValue={initial.zone}/></label>
    <Zones/>
    <p>{tr("Leave blank to repeat jobs in the profile time zone (")}{selected.zone || deviceZone}).</p>
    <h2>{tr("Guest stays")}</h2>
    <p>{tr("Enter stays in device time (")}{deviceZone}{tr("). Only future triggers create jobs.")}</p>
    {stays.map(stay => <fieldset key={stay.id}>
      <label>{tr("Check-in")}<input type="datetime-local" name={stay.id+"checkin"} required defaultValue={stay.checkin && deviceTime(stay.checkin)}/></label>
      <label>{tr("Checkout")}<input type="datetime-local" name={stay.id+"checkout"} required defaultValue={stay.checkout && deviceTime(stay.checkout)}/></label>
      <button type="button" className="secondary" onClick={() => {setStays(stays.filter(s => s !== stay)); setNotice("");}}>{tr("Remove stay")}</button>
    </fieldset>)}
    <button type="button" className="secondary" disabled={stays.length >= 512} onClick={() => {
      setStays([...stays,{id:crypto.randomUUID(),checkin:"",checkout:""}]); setNotice("");
    }}>{tr("Add stay")}</button>
    {[...groups].map(([service,rules]) => {
      const item = staff[service] ?? {workerId:""};
      return <fieldset key={service}>
        <legend>{service === "@task" ? tr("Tasks") : serviceName(service)}</legend>
        {rules.map(rule => <p key={rule.id}>{rule.title} · {when(rule)}</p>)}
        {rules.some(rule => rule.assignment === "property") && <label>{tr("Property worker")}
          <select value={item.workerId} onChange={e => setStaff({...staff,[service]:{...item,workerId:e.target.value}})}>
            <option value="">{tr("Unassigned")}</option><WorkerOptions workers={workers}/>
          </select>
        </label>}
        {service !== "@task" && <label>{tr("Workflow")}
          <select value={item.templateId ?? ""} onChange={e => setStaff({...staff,[service]:{...item,templateId:e.target.value}})}>
            <option value="">{tr("Use profile workflow")}</option>
            {templates.filter(t => t.serviceType === service).map(t => <option key={t.templateId} value={t.templateId}>{t.title}</option>)}
          </select>
        </label>}
      </fieldset>;
    })}
    {error && <p role="alert">{labelFor(error)}</p>}
    {notice && <p role="status">{labelFor(notice)}</p>}
    <button disabled={saving}>{tr("Save property schedule")}</button>
  </form>;
}
