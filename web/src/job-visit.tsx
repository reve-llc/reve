import { tr, labelFor } from "./i18n";
import { useRef, useState } from "react";
import { useApi, type JobVisit, type JobWork, type VisitEvent } from "./api";
import { scheduleDate } from "./scheduling";

const events = [
  { kind: "arrival", title: "Arrival", action: "Record arrival" },
  { kind: "departure", title: "Departure", action: "Record departure" },
] as const;

export function JobVisitPanel({ jobId, initial, worker }: { jobId: string; initial: JobVisit; worker: boolean }) {
  const api = useApi();
  const [visit, setVisit] = useState(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const sending = useRef(false);
  const pending = useRef<Partial<Record<VisitEvent, { operationId: string; at: string }>>>({});

  async function record(kind: VisitEvent) {
    if (sending.current) return;
    sending.current = true;
    setBusy(true);
    setError("");
    const operation = pending.current[kind] ??= { operationId: crypto.randomUUID(), at: new Date().toISOString() };
    try {
      const work = await api<JobWork>("/jobs/" + encodeURIComponent(jobId) + "/visit", {
        method: "POST",
        body: { ...operation, kind },
      });
      setVisit(work.visit);
      delete pending.current[kind];
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Could not record the visit event. Try again.");
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  return <section className="job-work" aria-label={tr("Visit")}>
    <h2>{tr("Visit")}</h2>
    <dl className="details" aria-live="polite">
      {events.map(({ kind, title, action }) => {
        const at = visit[kind];
        return <div key={kind}>
          <dt>{tr(title)}</dt>
          <dd>{at ? <time dateTime={at}>{scheduleDate(at)}</time> :
            worker ? <button type="button" disabled={busy} onClick={() => void record(kind)}>{tr(action)}</button> :
            tr("Not recorded")}</dd>
        </div>;
      })}
    </dl>
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
  </section>;
}
