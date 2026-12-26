import { scheduleDate } from "./scheduling";
import { useState, useEffect, useRef } from "react";
import { useApi, operationFor, type Profile } from "./api";

type Inspection = {
  actor: Profile;
  id: string;
  title: string;
  property: string;
  scheduled_at?: string;
  standards: string;
  state: string;
  required: boolean;
  inspector: string;
  history: {
    action: string;
    operation: string;
    note: string;
    severity: string;
    author: string;
    at: string;
    photo?: string;
  }[];
};
type Queue = {
  records: Inspection[];
  people?: { job: string; id: string; title: string; name: string; property: string }[];
};

export function Inspections({ profiles, findings=false }: { profiles:Profile[];findings?:boolean }) {
  const api = useApi();
  const [queue, load] = useState<Queue>(),
    [busy, wait] = useState(false),
    [error, setError] = useState("");
  const operation = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const admin=profiles.find(p=>p.role==="manager");
  const headers=(p:Profile)=>({"X-Reve-Context":p.id,"X-Reve-Profile":p.id});
  const refresh = async () => {
    const queues=await Promise.all(profiles.map(actor=>api<Queue>("/inspections",{headers:headers(actor)})));
    const records=new Map<string,Inspection>();
    const priority=(i:Inspection)=>i.actor.role===(i.state==="returned"?"worker":"inspector")?3:i.actor.role==="manager"?2:i.actor.role==="owner"?0:1;
    queues.forEach((q,index)=>q.records.forEach(item=>{
      const row={...item,actor:profiles[index]}, current=records.get(row.id);
      if(!current||priority(row)>priority(current))records.set(row.id,row);
    }));
    load({people:queues.find(q=>q.people)?.people,records:[...records.values()].filter(i=>!findings||i.history.length)});
  };
  useEffect(() => {
    refresh().catch((e) => setError(e.message));
  }, []);
  async function submit(data: object, form: HTMLFormElement, actor:Profile) {
    wait(true);
    setError("");
    try {
      operation.current = operationFor(operation.current, data);
      await api("/inspections", { method: "POST", headers:headers(actor), body: { ...data, operation: operation.current.id } });
      form.reset();
      await refresh();
      operation.current = undefined;
    } catch (e) {
      setError((e as Error).message);
    } finally {
      wait(false);
    }
  }
  return (
    <>
      <h1>{findings?"Findings":"Inspections"}</h1>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {!queue && !error && <p>Loading inspections…</p>}
      {admin && !findings &&
        queue &&
        (queue.people?.length ? (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              const form = new FormData(e.currentTarget);
              const [job, inspector] = String(form.get("person")).split(".");
              void submit(
                { action: "assign", job, inspector, note: form.get("standards"), required: form.has("required") },
                e.currentTarget, admin,
              );
            }}
          >
            <label>
              Job and inspector
              <select required name="person">
                {queue.people.map((p) => (
                  <option key={p.job + p.id} value={p.job + "." + p.id}>
                    {p.property} · {p.title} · {p.name}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Checklist, standards and known issues
              <textarea required name="standards" maxLength={3000} />
            </label>
            <label>
              <input type="checkbox" name="required" defaultChecked /> Required before check-in
            </label>
            <button disabled={busy}>Assign inspection</button>
          </form>
        ) : (
          <p>Invite an inspector to a property with a job to assign a check.</p>
        ))}
      {queue?.records.length === 0 && <p>No inspections assigned.</p>}
      {queue?.records.map((i) => (
        <section key={i.id}>
          <h2>
            {i.property} · {i.title}
          </h2>
          <p>
            {i.inspector} · {i.state} {i.required && i.state !== "passed" && "· Required before check-in"}
          </p>
          {i.scheduled_at && <p>{scheduleDate(i.scheduled_at)}</p>}
          <p>{i.standards}</p>
          {i.history.map((h) => (
            <details key={h.operation}>
              <summary>
                {h.author} · {h.action} · {h.severity} · {h.at.slice(0, 16)}
              </summary>
              <p>{h.note}</p>
              {h.photo && <Evidence data={h.photo} />}
            </details>
          ))}
          <form
            onSubmit={(e) => {
              e.preventDefault();
              const form = e.currentTarget,
                data = new FormData(form);
              const action = (e.nativeEvent as SubmitEvent).submitter?.getAttribute("value");
              const change = { action, id: i.id, note: data.get("note"), severity: data.get("severity") };
              const file = data.get("photo") as File;
              if (file?.size) {
                if (file.size > 8 * 1024 * 1024) {
                  setError("Use a JPEG up to 8 MiB.");
                  return;
                }
                const reader = new FileReader();
                reader.onload = () => void submit({ ...change, photo: String(reader.result).split(",")[1] }, form, i.actor);
                reader.readAsDataURL(file);
              } else void submit(change, form, i.actor);
            }}
          >
            <label>
              Findings or message
              <textarea name="note" required maxLength={3000} />
            </label>
            <label>
              Severity
              <select name="severity">
                <option>minor</option>
                <option>major</option>
                <option>critical</option>
              </select>
            </label>
            <label>
              Evidence (JPEG)
              <input type="file" name="photo" capture="environment" accept="image/jpeg" />
            </label>
            <div className="page-actions">
              {i.actor.role === "inspector" && ["assigned", "corrected"].includes(i.state) && (
                <>
                  <button disabled={busy} value="passed">
                    Pass inspection
                  </button>
                  <button className="secondary" disabled={busy} value="returned">
                    Request correction
                  </button>
                </>
              )}
              {i.actor.role === "worker" && i.state === "returned" && (
                <button disabled={busy} value="corrected">
                  Request verification
                </button>
              )}
              {i.actor.role !== "owner" && (
                <button disabled={busy} className="secondary" value="message">
                  Send message
                </button>
              )}
              <button disabled={busy} className="secondary" value="maintenance">
                Report maintenance
              </button>
            </div>
          </form>
        </section>
      ))}
    </>
  );
}

function Evidence({ data }: { data: string }) {
  const [url, set] = useState("");
  useEffect(() => {
    const bytes = Uint8Array.from(atob(data), (c) => c.charCodeAt(0));
    const url = URL.createObjectURL(new Blob([bytes], { type: "image/jpeg" }));
    set(url);
    return () => URL.revokeObjectURL(url);
  }, [data]);
  return url ? <img alt="Inspection evidence" className="inspection-photo" src={url} /> : null;
}
