import { tr, labelFor, locale } from "./i18n";
import { useContext, useEffect, useState, type ReactNode } from "react";
import { Actor, api, APIError, type Access } from "./api";

type Part = { label?: string; text?: string; number?: string; currency?: string };
type Field = {
  labelParts?: Part[]; systemChoices?: boolean;
  key: string; label: string; type: string; value: string; optional?: boolean;
  choices?: { id: string; name: string }[]; max?: number;
};
type Action = { action: string; label: string; fields: Field[] };
type Row = {
  titleParts?: Part[]; detailParts?: Part[];
  company: string; subject: string; revision: number; title: string; section: string;
  detail: string; photo?: string; actions: Action[]; actor: string; path: string;
};
type Command = {
  actor: string; path: string;
  body: Pick<Row, "company" | "subject" | "revision"> & {
    operationId: string; action: string; values: Record<string, string>;
  };
};

const headers = (actor: string) => ({ "X-Reve-Profile": actor, "X-Reve-Context": actor });
const work = ["Available work", "My work"];
const day = "Start your working day";
const offline = ["collect", "depart", "deliver", "place"];
const message = (e: unknown) => e instanceof Error ? e.message : "Refresh and try again.";

// Free text can itself contain a separator or a complete system label.
function description(parts: Part[] | undefined, original: string) {
  if (!parts?.length) return original;
  return parts.map(({label, number, currency, text}) => {
    const amount = number && Number(number).toLocaleString(locale(), {
      minimumFractionDigits: number.includes(".") ? 2 : 0,
    });
    return [label && labelFor(label), amount, currency, text].filter(Boolean).join(" ");
  }).filter(Boolean).join(" · ");
}

function stockLabel(value: string) {
  const split = value.indexOf(" · ");
  return split < 0 || value === "Automatic purchase limit · 0 requires approval" || value === "Approved issue · keep together"
    ? labelFor(value) : labelFor(value.slice(0, split)) + value.slice(split);
}

function choiceName(field: Field, name: string) {
  if (field.systemChoices) return labelFor(name);
  if (field.key === "method") return stockLabel(name);
  if (field.key !== "actor") return name;
  const split = name.lastIndexOf(" · ");
  return split < 0 ? name : name.slice(0, split + 3) + labelFor(name.slice(split + 3));
}

const offlineLabels: Record<string, string> = {
  collect: "Collect", depart: "In transit", deliver: "Confirm delivery", place: "Confirm placement",
};

function Input({field, change, value}: { field: Field; change: (v:string) => void; value:string }) {
  const [error, setError] = useState("");
  const { choices, type, optional } = field;
  const label = field.labelParts ? description(field.labelParts, field.label)
    : field.key.includes("-") ? field.label : stockLabel(field.label);
  if (type === "multi") {
    const ids = value.split(",").filter(Boolean);
    return <fieldset><legend>{label}</legend>{choices?.map(c =>
      <label key={c.id}><input type="checkbox" checked={ids.includes(c.id)}
        onChange={e => change((e.target.checked ? [...ids,c.id] : ids.filter(id => id !== c.id)).join(","))} />{c.name}</label>
    )}</fieldset>;
  }
  if (type === "photo") return <label>{label}
    <input type="file" accept="image/jpeg,image/png" capture="environment" required={!optional} onChange={e => {
      change(""); setError("");
      const file = e.target.files?.[0];
      if (!file) return;
      if (file.size > 8*1024*1024) { setError("Choose a photo up to 8 MB."); return; }
      const reader = new FileReader();
      reader.onload = () => change(String(reader.result).split(",")[1]);
      reader.onerror = () => setError("Could not read this photo.");
      reader.readAsDataURL(file);
    }} />{error && <span role="alert">{labelFor(error)}</span>}</label>;
  if (type === "select") return <label>{label}<select required={!optional} value={value} onChange={e => change(e.target.value)}>
    <option value="">{tr("Choose")}</option>{choices?.map(c => <option key={c.id} value={c.id}>{choiceName(field, c.name)}</option>)}
  </select></label>;
  const counter = type === "number";
  return <label>{label}
    <span className={counter ? "stock-counter" : ""}>
      {counter && <button type="button" className="secondary" aria-label={tr("Decrease") + " " + label} disabled={+value <= 0} onClick={() => change(String(+value-1))}>−</button>}
      <input required={!optional} type={type} min={counter ? 0 : undefined} max={field.max} value={value} onChange={e => change(e.target.value)} />
      {counter && <button type="button" className="secondary" aria-label={tr("Increase") + " " + label} disabled={+value >= field.max!} onClick={() => change(String(+value+1))}>+</button>}
    </span>
  </label>;
}

function StockRecord({row, busy, submit}: {row:Row; busy:boolean; submit:(command:Command)=>Promise<void>}) {
  const [selected, select] = useState<Action | undefined>(row.actions.find(a => a.action === "count"));
  const [values, update] = useState<Record<string,string>>({});
  const [operation, setOperation] = useState(() => crypto.randomUUID());
  const [error, setError] = useState("");
  function choose(action?: Action) {
    select(action); update({}); setOperation(crypto.randomUUID()); setError("");
  }
  async function send(a:Action) {
    setError("");
    const { actor,path,company,subject,revision } = row;
    const fields = Object.fromEntries(a.fields.map(f => [f.key,values[f.key] ?? f.value]));
    try {
      await submit({actor,path,body:{company,subject,revision,operationId:operation,action:a.action,values:fields}});
      choose();
    } catch (e) { setError(message(e)); }
  }
  const title = description(row.titleParts, row.title);
  return <li>
    <h3>{title}</h3>
    <p>{description(row.detailParts, row.detail)}</p>
    {row.photo && <img loading="lazy" alt={title} src={"/api/v1/stock/photos/"+row.photo+"?workspaceProfile="+row.actor} />}
    {selected ? <form onSubmit={e => { e.preventDefault(); void send(selected); }}>
      {selected.fields.map(f => <Input key={f.key} field={f} value={values[f.key] ?? f.value} change={v => {
        setOperation(crypto.randomUUID()); update(old => ({...old,[f.key]:v}));
      }} />)}
      <div className="page-actions"><button disabled={busy}>{stockLabel(selected.label)}</button>
        {selected.action !== "count" && <button className="secondary" type="button" onClick={() => choose()}>{tr("Cancel")}</button>}
      </div>
    </form> : <div className="page-actions">{row.actions.map((a,i) =>
      <button key={a.action} className={i ? "secondary" : ""} disabled={busy}
        onClick={() => a.fields.length ? choose(a) : void send(a)}>{stockLabel(a.label)}</button>)}</div>}
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
  </li>;
}

export function Stock({access,job,opening=false,loading}: {access?:Access;job?:string;opening?:boolean;loading?:ReactNode}) {
  const actor = useContext(Actor)!;
  const actors = access ? access.profiles.filter(p=>["manager","worker"].includes(p.role)).map(p=>p.id).join(",") : actor;
  const [rows,setRows] = useState<Row[]>();
  const [section,setSection] = useState(work[0]);
  const [error,fail] = useState("");
  const [busy,saving] = useState(false);
  const [version,refresh] = useState(0);
  const [notice,notify] = useState("");
  const storage = "reve.pending.fulfillment."+actors;
  const [pending,keep] = useState<Command | null>(() => job || opening ? null : JSON.parse(localStorage.getItem(storage) ?? "null"));
  useEffect(()=>{
    const controller = new AbortController();
    const paths = job ? ["/stock?job="+job] : opening ? ["/workday"] : ["/workday","/fulfillment","/stock","/pocket-money"];
    fail("");
    Promise.all(actors.split(",").flatMap(actor=>paths.map(async path=>{
      const records = await api<Row[]>(path,{headers:headers(actor),signal:controller.signal});
      return records.map(r=>({...r,actor,path}));
    }))).then(groups=>{
      const result = new Map<string,Row>();
      for (const r of groups.flat()) {
        const key = [r.company,r.section,r.subject,r.title].join("/");
        if (!result.has(key) || result.get(key)!.actions.length < r.actions.length) result.set(key,r);
      }
      setRows([...result.values()]);
    }).catch(e=>{ if(!controller.signal.aborted) fail(message(e)); });
    return ()=>controller.abort();
  },[version,actors,job,opening]);
  async function submit(c:Command) {
    saving(true); notify("");
    try {
      await api(c.path,{method:"POST",headers:headers(c.actor),body:c.body});
      if (pending) { localStorage.removeItem(storage); keep(null); }
      notify("Confirmed by Reve."); refresh(v=>v+1);
      if(c.body.action==="claim") setSection("My work");
    } catch(e) {
      if (!(e instanceof APIError) && offline.includes(c.body.action)) {
        localStorage.setItem(storage,JSON.stringify(c)); keep(c);
      } else throw e;
    } finally { saving(false); }
  }
  const blocked = rows?.some(r=>r.section===day);
  if(opening && !rows && !error) return loading;
  if(opening && !blocked) return null;
  if(job && !error && !rows?.length) return null;
  const groups = [...new Set([...work,...(rows??[]).map(r=>r.section)])];
  const current = blocked ? day : job ? "Visit stock" : section;
  const list = rows?.filter(r=>r.section===current);
  return <section className="stock">
    {!job && !opening && <h1>{tr("Supplies")}</h1>}
    {blocked || job ? <h2>{labelFor(current)}</h2> :
      <label>{tr("View")}<select value={section} onChange={e=>setSection(e.target.value)}>
        {groups.map(g=><option key={g} value={g}>{labelFor(g)}</option>)}
      </select></label>}
    {!opening && <button className="secondary" disabled={busy} onClick={()=>refresh(v=>v+1)}>{tr("Refresh")}</button>}
    {pending && <div role="status">{tr("Saved on this device. Reconnect to confirm")} {labelFor(offlineLabels[pending.body.action] ?? pending.body.action)}.
      <button disabled={busy} onClick={()=>void submit(pending).catch(e=>fail(message(e)))}>{tr("Retry sync")}</button>
      <button className="secondary" onClick={()=>{if(confirm(tr("Discard this unsynced action?"))){localStorage.removeItem(storage);keep(null);}}}>{tr("Discard")}</button>
    </div>}
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
    {notice && <p role="status">{labelFor(notice)}</p>}
    {!rows && !error && <p>{tr("Loading supplies…")}</p>}
    {list?.length===0 && <p>{section==="My work"?tr("No work claimed. Choose Available work to claim a quantity."):tr("No outstanding work here.")}</p>}
    <ul className="records">{list?.map((r,i)=><StockRecord key={[r.actor,r.subject,r.revision,i].join("/")} row={r} busy={busy||!!pending&& !blocked} submit={submit}/>)}</ul>
  </section>;
}
