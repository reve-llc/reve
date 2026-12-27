import { useState } from "react";
import { useApi } from "./api";
import { RecordView } from "./records";
import { scheduleDate, serviceName, useSave } from "./scheduling";

type Price = { currency: string; amount: number };
type Fields = {
  rate?: Price; fee?: Price; minimum?: number; closedToArrival?: boolean; closedToDeparture?: boolean;
  maintenance?: boolean; hold?: boolean;
};
type Difference = {
  field: string; desired: string; closure?: string; verification?: string; observed?: string; revision?: number; at?: string;
  status: string; decision?: string; reason?: string; readReason?: string;
};
type Plan = { id: string; currency: string; model?: string; occupancy?: string; roomType?: string };
type NightField = {
  field: string; plan: Plan; read: boolean; manual: boolean; api: boolean; check: boolean; verify: boolean;
  proposed?: string; observed?: string; confirmed?: string; latest?: string; receipt?: string; pending: boolean; outcome?: string;
};
type Supply = { restore?: boolean; listing: string; room: string; dashboard: string; fields: NightField[] | null };
type Night = {
  night: string; revision: number; remaining: number; availableUnits: number; conflict: boolean; bookings: number; blocks: number;
  protection?: string[]; settings: Fields; channels: { native?: boolean; mappingId: string; name: string; unrouted?: boolean; fields: Difference[]; supply?: Supply }[];
};

const labels: Record<string, string> = {
  remaining: "Available units", rate: "Nightly rate", fee: "Fee", minimum: "Minimum stay",
  closedToArrival: "Closed to arrivals", closedToDeparture: "Closed to departures",
  maintenance: "Maintenance", hold: "Temporary hold",
};

function format(key: string, value?: string) {
  if (!value) return "Unset";
  if (key === "rate" || key === "fee") {
    const [code, amount] = value.split(" ");
    return code + " " + (Number(amount) / 100).toFixed(2);
  }
  return value === "true" ? "Yes" : value === "false" ? "No" : value;
}

function ProviderField({ item, mappingId, remaining, send }: {
  item: NightField; mappingId: string; remaining: number; send: (action: string, body: object) => void;
}) {
  const { field, plan, pending, latest } = item;
  const [observe, setObserve] = useState(false);
  const identity = { field, plan, mappingId, latest };
  const money = field === "rate" || field === "fee";
  const compare = pending || observe || (!item.api && !item.manual);
  const available = item.read || item.api || item.manual || pending;
  if (field === "remaining" && !available && !item.latest) return null;
  return <details open={pending || undefined}>
    <summary>{labels[field]} · {pending ? "Awaiting verification" : !available ? "Unavailable" :
      item.confirmed ? format(field, item.confirmed) : item.read && !item.manual && !item.api ? "Read only" : "Review"}</summary>
    <p>Proposed · {format(field, item.proposed)}<br/>
      Observed · {item.read ? format(field, item.observed) : "No separate read permission"}<br/>
      Last confirmed · {format(field, item.confirmed)} {item.receipt && " · " + item.receipt}</p>
    {item.outcome === "unchanged" && item.proposed && <p>Compare the observed value before proposing another change.</p>}
    {!available ? <p>Check permission for this field on the channel.</p> : <>
      {pending && <p role="status">Check the original operation before repeating it. Operation {latest}</p>}
      {pending && item.check && <button className="secondary" onClick={() => send("check", { ...identity, id: latest })}>Check API receipt</button>}
      {!pending && item.read && (item.manual || item.api) && <label>
        <input type="checkbox" checked={observe} onChange={e => setObserve(e.target.checked)} /> Record an observation only
      </label>}
      {pending && !item.verify ? <p>Restore manual access to verify this operation on the channel.</p> :
      <form className="task-form" key={String(compare)+latest} onSubmit={e => {
        e.preventDefault();
        const form = new FormData(e.currentTarget);
        const raw = String(form.get("value"));
        const value = money ? plan.currency + " " + Math.round(Number(raw) * 100) : raw;
        const action = (e.nativeEvent as SubmitEvent).submitter as HTMLButtonElement;
        send(action.value, { ...identity, id: pending ? latest : crypto.randomUUID(), value,
          listing: form.get("listing"), room: form.get("room"), evidence: form.get("evidence") });
      }}>
        <label>{compare ? "Observed" : "Proposed"} {labels[field].toLowerCase()} {plan.currency && money && " · " + plan.currency}
          {money ? <input name="value" type="number" required min={field === "fee" ? 0 : 0.01} max="9999999999.99" step="0.01" /> :
            field === "minimum" ? <input name="value" type="number" required min="1" max="365" /> :
            field === "remaining" ? <input name="value" type="number" required min="0" max="1" readOnly={!compare} defaultValue={compare ? "" : remaining} /> :
            <select name="value" required defaultValue=""><option value="" disabled>Choose…</option>
              <option value="true">Yes</option><option value="false">No</option>
            </select>}
        </label>
        {compare ? <>
          <label>Confirm listing ID<input name="listing" required maxLength={160}/></label>
          <label>Confirm room or allocation ID<input name="room" required maxLength={160}/></label>
          <label>Provider reference<input name="evidence" required maxLength={160}/></label>
          <button value={pending ? "readback" : "observe"}>{pending ? "Record readback" : "Save observation"}</button>
        </> : <>
          {item.manual && <button className="secondary" value="manual">Start manual change</button>}
          {item.api && <button value="dispatch">Send {labels[field].toLowerCase()} via API</button>}
        </>}
      </form>}
    </>}
  </details>;
}

function NightControls({ initial, path, refresh, production }: { initial: Night; production: boolean; path: string; refresh: () => Promise<void> }) {
  const api = useApi();
  const [data, set] = useState(initial);
  const [field, select] = useState<keyof Fields>("rate");
  const { save, saving, error } = useSave();
  const native = data.channels.find(c => c.native);
  const value = data.settings[field];
  const price = typeof value === "object" ? value : undefined;
  const send = (action: string, change?: object) => save(async () => {
    const next = await api<Night>(path, { method: "POST", body: { action, revision: data.revision, ...change } });
    set(next);
    if (next.blocks !== data.blocks) await refresh();
  });
  return <fieldset disabled={saving}>
    <legend>{data.remaining ? "Available" : "Unavailable"} · {data.bookings} reservations · {data.blocks} blocks</legend>
    <p>Available units at this property · {data.availableUnits}</p>
    {data.conflict && <p className="error">Conflicting occupancy. Review the reservations and blocks below.</p>}
    {data.protection?.length && <div role="status">
      <strong>Admin approval required for all new bookings on this unit</strong>
      <p>Review {data.protection.map(serviceName).join(", ")}. Verify affected dates, then run Reconcile now in Synchronization for each linked account.</p>
    </div>}
    <div className="work-actions">
      {(["hold", "maintenance"] as const).map(key => <button className="secondary" key={key}
        onClick={() => send("edit", { settings: { [key]: !data.settings[key] } })}>
        {data.settings[key] ? "End " : "Add "}{labels[key].toLowerCase()}
      </button>)}
    </div>
    {(!production || native) && <details>
      <summary>Change {native && "Direct Reve "}prices and restrictions</summary>
      <form key={data.revision} className="task-form" onSubmit={e => {
        e.preventDefault();
        const form = new FormData(e.currentTarget);
        const input = form.get("value");
        const setting = form.has("currency") ? { amount: Math.round(Number(input) * 100), currency: form.get("currency") }
          : field === "minimum" ? Number(input) : input === "yes";
        send(native ? "direct_price" : "edit", { mappingId: native?.mappingId, settings: { [field]: setting } });
      }}>
        <label>Field<select value={field} onChange={e => select(e.target.value as keyof Fields)}>
          {["rate", "fee", "minimum", "closedToArrival", "closedToDeparture"].map(key =>
            <option key={key} value={key}>{labels[key]}</option>)}
        </select></label>
        {field === "rate" || field === "fee" ? <>
          <label>Currency<select name="currency" key={field} defaultValue={price?.currency ?? "USD"}>
            <option>USD</option><option>DOP</option>
          </select></label>
          <label>Amount<input key={field} name="value" type="number" required step="0.01"
            min={field === "rate" ? 0.01 : 0} max={9999999999.99} defaultValue={price && (price.amount / 100).toFixed(2)} /></label>
        </> : field === "minimum" ?
          <label>Nights<input key={field} name="value" type="number" required min="1" max="365" defaultValue={data.settings.minimum} /></label> :
          <label>{labels[field]}<select name="value" key={field} defaultValue={value ? "yes" : "no"}>
            <option value="yes">Yes</option><option value="no">No</option>
          </select></label>}
        <button>Save for {data.night}</button>
      </form>
    </details>}
    <div className="work-actions">
      {!production && <button className="secondary" onClick={() => send("sync")}>Sync differences</button>}
      <button className="secondary" onClick={() => save(async () => set(await api<Night>(path)))}>Refresh inventory</button>
    </div>
    {error && <p className="error" role="alert">{error}</p>}
    {data.channels.map(c => <article key={c.mappingId}>
      <h3>{c.name}</h3>
      {c.unrouted && <p>A stay has no verified source listing. All listings on this unit share the closure.</p>}
      {c.fields.map(f => <div key={f.field}>
        <p><strong>{labels[f.field]} · {format(f.field, f.desired)}</strong> · {serviceName(f.status)}</p>
        {f.observed && <p>Channel value · {format(f.field, f.observed)} · revision {f.revision} {f.at && scheduleDate(f.at)}</p>}
        {f.closure && <p><strong>Closure · {serviceName(f.closure)}</strong></p>}
        {f.reason && <p>{f.reason}</p>}
        {f.verification && <>
          <p className="error">External instant bookings are still possible. A calendar export does not confirm closure.</p>
          <details>
            <summary>Verify a manual closure</summary>
            <p>Check the listing on the channel. Close {data.night} if needed and confirm it is unavailable. Keep guest details out of the reference.</p>
            <form className="task-form" key={f.verification} onSubmit={e => {
              e.preventDefault();
              const evidence = String(new FormData(e.currentTarget).get("evidence")).trim();
              send("verify_closure", { mappingId: c.mappingId, verification: f.verification, evidence });
            }}>
              <label>Channel confirmation reference<input name="evidence" required maxLength={160} /></label>
              <button>Record verified closure</button>
            </form>
          </details>
        </>}
        {f.readReason && !["source", "free", "unsynchronized"].includes(f.status) && <p className="muted">{f.readReason}</p>}
        {f.decision && ["approval", "manual"].includes(f.status) && <div className="work-actions">
          <button onClick={() => send(f.status === "approval" ? "approve" : "decide", { decision: f.decision })}>
            {f.status === "approval" ? "Approve" : "Confirm decision"}
          </button>
          <button className="secondary" onClick={() => send("decline", { decision: f.decision })}>Decline</button>
        </div>}
      </div>)}
      {c.supply && <>
        {c.supply.restore && <p role="alert">An outstanding action needs verification. Restore the original plan and permissions before another change.</p>}
        {c.supply.dashboard && <p>Listing {c.supply.listing} · Room {c.supply.room} · <a href={c.supply.dashboard} target="_blank" rel="noopener noreferrer">Open channel</a></p>}
        {!c.supply.fields?.some(f => f.field === "rate") && <p>No verified rate plan. Calendar feeds carry occupancy only.</p>}
        {c.supply.fields?.map(f => {
          const plan = [f.plan.id, f.plan.roomType, f.plan.model, f.plan.occupancy, f.plan.currency].filter(Boolean).join(" · ");
          return <div key={f.field+plan}>
            {f.field === "rate" && <h4>Plan {plan}</h4>}
            <ProviderField item={f} mappingId={c.mappingId} remaining={data.remaining} send={send} />
          </div>;
        })}
      </>}
    </article>)}
  </fieldset>;
}

export function Inventory({ path, unit, day, refresh, production = false }: {
  path: string; unit: string; production?: boolean; day: string; refresh: () => Promise<void>;
}) {
  const url = path.replace(/\/reservations$/, "/inventory") + "?unitId=" + unit + "&night=" + day;
  return <section>
    <h2>Availability and prices · {day}</h2>
    {production ? <p>Production · Holds affect this unit across listings. Verify each external change on its channel. Manual changes send nothing.</p> :
      <p>Use synthetic data. Each channel follows its own routing and approval rules.</p>}
    <RecordView<Night> key={url} path={url}>
      {initial => <NightControls production={production} initial={initial} path={url} refresh={refresh} />}
    </RecordView>
  </section>;
}
