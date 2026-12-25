import { scheduleDate } from "./scheduling";
import { useState, useEffect, useRef } from "react";
import { api, operationFor, type Role } from "./api";

type Inspection = {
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

export function Inspections({ role }: { role: Role }) {
  const [queue, load] = useState<Queue>(),
    [busy, wait] = useState(false),
    [error, setError] = useState("");
  const operation = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const refresh = () => api<Queue>("/inspections").then(load);
  useEffect(() => {
    refresh().catch((e) => setError(e.message));
  }, []);
  async function submit(data: object, form: HTMLFormElement) {
    wait(true);
    setError("");
    try {
      operation.current = operationFor(operation.current, data);
      await api("/inspections", { method: "POST", body: { ...data, operation: operation.current.id } });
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
      <h1>Inspections</h1>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {!queue && !error && <p>Loading inspections…</p>}
      {role === "manager" &&
        queue &&
        (queue.people?.length ? (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              const form = new FormData(e.currentTarget);
              const [job, inspector] = String(form.get("person")).split(".");
              void submit(
                { action: "assign", job, inspector, note: form.get("standards"), required: form.has("required") },
                e.currentTarget,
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
                reader.onload = () => void submit({ ...change, photo: String(reader.result).split(",")[1] }, form);
                reader.readAsDataURL(file);
              } else void submit(change, form);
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
              {role === "inspector" && ["assigned", "corrected"].includes(i.state) && (
                <>
                  <button disabled={busy} value="passed">
                    Pass inspection
                  </button>
                  <button className="secondary" disabled={busy} value="returned">
                    Request correction
                  </button>
                </>
              )}
              {role === "worker" && i.state === "returned" && (
                <button disabled={busy} value="corrected">
                  Request verification
                </button>
              )}
              {role !== "owner" && (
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
