import { useState } from "react";
import { api } from "./api";
import { RecordView } from "./records";
import { useSave } from "./scheduling";

type Stream = {
  id: string; method: string; kind: string; checkpoint: number;
  lastSuccess: string | null; retryAt: string | null; attempts: number; problem: string;
  lag: number; pending: number; uncertain: number; waiting: number; conflicts: number;
};
type Status = { streams: Stream[] };
type Props = { connection: string; active: string[]; methods: Record<string, string> };

export function BookingSync({ connection, active, methods }: Props) {
  const [refresh, setRefresh] = useState(0);
  const { save, saving, error } = useSave();
  const path = "/booking/accounts/" + connection + "/sync";
  return <section>
    <h2>Synchronization</h2>
    <RecordView<Status> path={path} key={refresh}>{({ streams }) => <>
      {!streams.length && <p>No simulated changes received yet.</p>}
      {streams.map(s => <div key={s.id}>
        <h3>{methods[s.method]} · {s.kind === "reservation.read" ? "Reservations" : "Availability"}</h3>
        <p>Last successful poll · {s.lastSuccess ? new Date(s.lastSuccess).toLocaleString() : "Never"}<br/>
          Through position {s.checkpoint} · {s.lag} positions behind · {s.pending} acknowledgments pending</p>
        {!active.includes(s.method) && <p>Restore method access before resuming.</p>}
        {s.problem === "gap" && <p>Supply the missing feed starting at position {s.checkpoint + 1}. Later changes are held.</p>}
        {s.problem === "import" && <p>Import interrupted. Check property access and the source, then replay.</p>}
        {s.problem && <p>{s.attempts >= 5 ? "Automatic retries paused." :
          s.retryAt && "Next attempt · " + new Date(s.retryAt).toLocaleString()}</p>}
        {s.waiting > 0 && <p>Confirm the listing mappings below and replay {s.waiting} waiting changes.</p>}
        {s.conflicts > 0 && <p role="alert">{s.conflicts} overlaps or conflicting records. Verify references and dates with the source before sending corrections.</p>}
        {s.uncertain > 0 && <p role="alert">{s.uncertain} deliveries need review. Replay checks their status before any retry.</p>}
        <button className="secondary" disabled={saving || !active.includes(s.method)} onClick={() => void save(async () => {
          await api<Status>(path, { method: "POST", body: { action: "replay", method: s.method, kind: s.kind } });
          setRefresh(n => n + 1);
        })}>Replay changes and check deliveries</button>
      </div>)}
    </>}</RecordView>
    {error && <p role="alert" className="error">{error}</p>}
    <button className="secondary" disabled={saving} onClick={() => setRefresh(n => n + 1)}>Refresh sync status</button>
  </section>;
}
