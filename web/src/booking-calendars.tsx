import { useState } from "react";
import { useApi } from "./api";
import { RecordView } from "./records";
import { useSave } from "./scheduling";

type Calendar = {
  mapping: string; title: string; unit: string; configured: boolean; enabled: boolean; exporting: boolean;
  lastSuccess: string | null; next: string | null; problem: string; stale: boolean;
  blocks: { source: string; arrival: string; departure: string; conflict: boolean }[];
};
type Status = { calendars: Calendar[]; exportPath?: string };

export function BookingCalendars({ connection }: { connection: string }) {
  const api = useApi();
  const path = "/booking/accounts/" + connection + "/calendars";
  const [version, setVersion] = useState(0);
  const [link, setLink] = useState({ mapping: "", url: "" });
  const { save, saving, error } = useSave();
  function change(mapping: string, action: string) {
    void save(async () => {
      const result = await api<Status>(path, { method: "POST", body: { mapping, action } });
      if (result.exportPath) setLink({ mapping, url: location.origin + result.exportPath });
      if (action === "disable" && mapping === link.mapping) setLink({ mapping: "", url: "" });
      setVersion(n => n + 1);
    });
  }
  return <section>
    <h2>Calendar feeds</h2>
    <p>Calendars share occupied nights only. Dates use local time at the property. The checkout date is available for another arrival.</p>
    <RecordView<Status> key={version} path={path}>{({ calendars }) => <>
      {!calendars.length && <p>Confirm a listing and unit to start sharing dates.</p>}
      {calendars.map(c => <div key={c.mapping} className="task-form">
        <h3>{c.title} · {c.unit}</h3>
        <p>Last successful import · {c.lastSuccess ? new Date(c.lastSuccess).toLocaleString() : "Never"}<br/>
          {c.enabled && c.next ? "Next check · " + new Date(c.next).toLocaleString() : "Imports off"}</p>
        {c.stale && <p className="error" role="alert">Calendar may be out of date. {c.problem || "Check the scheduler before relying on these dates."}</p>}
        {!c.configured && <p>To import dates, have the operator configure an authorized iCal feed for mapping <code style={{ overflowWrap: "anywhere" }}>{c.mapping}</code>.</p>}
        <div className="work-actions">
          {c.configured && (!c.enabled || c.problem) && <button disabled={saving} onClick={() => change(c.mapping, "enable")}>
            {c.enabled ? "Reauthorize and retry" : "Enable imports every 15 minutes"}</button>}
          {c.enabled && <button className="secondary" disabled={saving} onClick={() => change(c.mapping, "pause")}>Pause imports</button>}
        </div>
        <p>Only share this private export link with an authorized calendar. Replacing or disabling it stops access through the old link.</p>
        <div className="work-actions">
          <button className="secondary" disabled={saving} onClick={() => {
            if (!c.exporting || window.confirm("Replace the current private link? The old link will stop working immediately.")) change(c.mapping, "rotate");
          }}>{c.exporting ? "Replace private link" : "Create private link"}</button>
          {c.exporting && <button className="secondary" disabled={saving} onClick={() => change(c.mapping, "disable")}>Disable export</button>}
        </div>
        {link.mapping === c.mapping && c.exporting && <label>Copy this private link now. It will only appear once.
          <input readOnly value={link.url} onFocus={e => e.currentTarget.select()}/>
        </label>}
        <strong>Occupied nights</strong>
        {!c.blocks.length && <p>No blocks or stays recorded.</p>}
        {c.blocks.map((b, i) => <p key={i}>{b.source} · {b.arrival} to {b.departure}
          {b.conflict && <strong className="error"> · Overlap — review both sources</strong>}</p>)}
      </div>)}
    </>}</RecordView>
    {error && <p className="error" role="alert">{error}</p>}
    <button disabled={saving} className="secondary" onClick={() => setVersion(n => n + 1)}>Refresh calendar status</button>
  </section>;
}
