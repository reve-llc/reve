import { tr, labelFor } from "./i18n";
import { type ServiceDirectory as Directory, serviceUnits, ChannelReceipt } from "./guest-service";
import { useRef, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { useApi, operationFor } from "./api";
import { RecordView } from "./records";
import { scheduleDate, serviceName, useSave } from "./scheduling";

const endpoint = "/booking/reviews";
const reviews = "/workspace/guest-reviews";
const accounts = "/workspace/properties/booking-accounts";
type Review = {
  production: boolean; mappingId?: string; listing?: string; room?: string; destination?: string;
  id: string; property: string; propertyId: string; unit: string; channel: string; externalId: string;
  version: number; revision: number; rating: number; scale: number; reviewedAt: string; replyUntil?: string;
  withdrawn: boolean; assignee: string; resolved: boolean; outcome: string; controller: boolean; stayId?: string;
};
type Detail = Review & {
  draft: string; reason: string; canRecord: boolean; proposalRevision?: number; mode: string; options: string[][];
  published?: { actor: string; at: string; reference: string; response: string; revision: number };
  actions: { actor: string; at: string; detail: string; action: string; revision: number }[];
  history: { revision: number; rating?: number; scale?: number; body?: string; at: string }[];
  team: { id: string; name: string }[];
};

function ImportReview({ directory }: { directory: Directory }) {
  const api = useApi();
  const navigate = useNavigate();
  const { saving, save, error } = useSave();
  const [withdrawn, withdraw] = useState(false);
  const [params] = useSearchParams();
  const units = serviceUnits(directory, "review.read", params.get("mapping"));
  if (!units.length) return <p>{tr("Review import requires permission for this assignment. Guests review Direct Reve stays from My trips.")}</p>;
  return <details open={params.has("mapping")}>
    <summary>{tr("Import a review or revision")}</summary>
    <p>{tr("For production, copy permitted content and the exact reply window from the authorized channel. Use fictional details for synthetic accounts. Check review.read in")} <Link to={accounts}>{tr("Booking accounts")}</Link>.</p>
    <form className="task-form" onSubmit={event => {
      event.preventDefault();
      const data = new FormData(event.currentTarget);
      const get = (name: string) => String(data.get(name) ?? "").trim();
      const unit = units[Number(get("unit"))];
      void save(async () => {
        const result = await api<{ id: string }>(endpoint, { method: "POST", body: {
          mappingId: unit.mappingId, connectionId: unit.connectionId, unitId: unit.unitId, externalId: get("external"), revision: Number(get("revision")),
          reviewedAt: new Date(get("reviewedAt")).toISOString(), reference: get("reference"), withdrawn,
          rating: Number(get("rating")), scale: Number(get("scale")), body: get("body"),
          replyUntil: get("until") ? new Date(get("until")).toISOString() : undefined,
        } });
        navigate(reviews + "/" + result.id);
      });
    }}>
      <label>{tr("Property, unit and account")}<select name="unit">{units.map((u, i) => <option key={i} value={i}>{u.name}</option>)}</select></label>
      <label>{tr("Provider review ID")}<input name="external" required maxLength={160}/></label>
      <label>{tr("Revision")}<input type="number" name="revision" defaultValue={1} min={1} required/></label>
      <label>{tr("Review date in your time zone")}<input name="reviewedAt" type="datetime-local" required/></label>
      <label><input type="checkbox" checked={withdrawn} onChange={e => withdraw(e.target.checked)}/> {tr("Withdraw and clear review content")}</label>
      {!withdrawn && <>
        <label>{tr("Exact booking reference, if known")}<input name="reference" maxLength={160}/></label>
        <label>{tr("Rating")}<input name="rating" type="number" min={1} max={100} required/></label>
        <label>{tr("Out of")}<input name="scale" type="number" min={1} max={100} defaultValue={5} required/></label>
        <label>{tr("Permitted review text")}<textarea name="body" maxLength={4000}/></label>
        <label>{tr("Reply deadline in your time zone, blank for read-only")}<input name="until" type="datetime-local"/></label>
      </>}
      <button disabled={saving}>{tr("Import review")}</button>
      {error && <p className="error" role="alert">{labelFor(error)}</p>}
    </form>
  </details>;
}

function summary(r: Review) {
  return r.withdrawn ? tr("Withdrawn") : r.rating + "/" + r.scale + " · " + (r.outcome === "confirmed" ? tr("Published") : serviceName(r.outcome));
}

function ReviewList({ items }: { items: Review[] }) {
  const [open, filter] = useState(false);
  const [params] = useSearchParams();
  const rows = items.filter(r => (!params.has("mapping") || params.get("mapping") === r.mappingId) && (!open || !r.resolved));
  return <>
    <h1>{tr("Guest reviews")}</h1>
    <p>{tr("Keep follow-up private. Check each response in its original channel or in the Direct guest’s trip.")}</p>
    {params.has("mapping") && <Link to={reviews}>{tr("All reviews")}</Link>}
    <RecordView<Directory> path="/booking/accounts">{d => <ImportReview directory={d}/>}</RecordView>
    <label><input type="checkbox" checked={open} onChange={e => filter(e.target.checked)}/> {tr("Open follow-up only")}</label>
    {!rows.length && <p>{tr("No matching reviews. Check your assignments or")} <Link to={accounts}>{tr("booking accounts")}</Link>.</p>}
    <ul className="records">{rows.map(r => <li key={r.id}><Link to={reviews + "/" + r.id}>
      <strong>{r.property} · {summary(r)}</strong>
      <span>{r.production ? tr("Production") : tr("Simulator")} · {r.channel} · {r.unit} · {r.externalId} · {scheduleDate(r.reviewedAt)}</span>
      <span>{r.assignee} {tr("· Follow-up")} {r.resolved ? tr("resolved") : tr("open")}</span>
    </Link></li>)}</ul>
  </>;
}

function ReviewDetail({ initial, path }: { initial: Detail; path: string }) {
  const api = useApi();
  const [r, update] = useState(initial);
  const [parts, choose] = useState([0, 0, 0]);
  const [lost, drop] = useState(false);
  const op = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const { saving, save, error } = useSave();
  function act(action: string, args: object = {}) {
    void save(async () => {
      const data = { version: r.version, action, ...args };
      op.current = operationFor(op.current, data);
      update(await api<Detail>(path, { method: "POST", body: { ...data, id: op.current.id } }));
      op.current = undefined;
    });
  }
  const deciding = ["approval", "manual"].includes(r.outcome);
  const editable = !r.withdrawn && !deciding && !["pending", "confirmed"].includes(r.outcome);
  const preview = r.options.map((group, i) => group[parts[i]]).filter(Boolean).join(" ");
  return <>
    <Link className="back" to={reviews}>{tr("Guest reviews")}</Link>
    <h1>{r.property} · {summary(r)}</h1>
    <p>{r.unit} · {r.channel} · {r.externalId} {tr("· Revision")} {r.revision} · {scheduleDate(r.reviewedAt)}</p>
    {r.stayId && <Link to={"/workspace/properties/" + r.propertyId + "/reservations#" + r.stayId}>{tr("Open linked stay")}</Link>}
    <p>{r.history[0].body || (r.withdrawn ? tr("Review content removed.") : tr("No permitted text."))}</p>
    <details><summary>{tr("Review history")}</summary>{r.history.map(h => <p key={h.revision}>
      {tr("Revision")} {h.revision} {tr("· Imported")} {scheduleDate(h.at)} {h.rating && " · " + h.rating + "/" + h.scale} {h.body}
    </p>)}</details>
    <button className="secondary" disabled={saving} onClick={() => save(async () => update(await api<Detail>(path)))}>{tr("Refresh status")}</button>
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
    <fieldset disabled={saving}>
      <section>
        <h2>{r.mappingId ? tr("Manual channel response") : r.production ? tr("Private response · Direct Reve") : tr("Public response · Simulator")}</h2>
        {r.mappingId && <p>{tr("Listing")} {r.listing} {tr("· Room")} {r.room}{tr(". Reve records the result without posting to the channel.")}</p>}
        {r.replyUntil && <p>{tr("Reply until")} {scheduleDate(r.replyUntil)}</p>}
        {r.published ? <>
          <p>{r.published.response}</p>
          <p>{tr("Published by")} {r.published.actor} · {scheduleDate(r.published.at)} {tr("· Revision")} {r.published.revision} · {r.published.reference}</p>
        </> : <>
          {r.reason && <p role="status">{labelFor(r.reason)}</p>}
          {r.controller && <Link to={accounts}>{tr("Booking accounts")}</Link>}
          {r.draft && <p>{tr("Saved response ·")} {r.draft}</p>}
          {editable && <details><summary>{tr("Compose response")}</summary>
            <div className="task-form">
              <p>{tr("Choose approved phrases. Guest details, evidence and internal notes stay private.")}</p>
              {r.options.map((group, i) => <label key={i}>{labelFor(["Opening", "Response", "Closing"][i])}
                <select value={parts[i]} onChange={e => choose(parts.map((v, n) => i === n ? Number(e.target.value) : v))}>
                  {group.map((option, j) => <option key={j} value={j}>{option || tr("Omit")}</option>)}
                </select>
              </label>)}
              <p>{preview}</p>
              <button onClick={() => act("draft", { phrases: parts })}>{tr("Save draft")}</button>
            </div>
          </details>}
          {r.controller && r.draft && editable && !r.reason && <div className="task-form">
            {!r.production && <label><input type="checkbox" checked={lost} onChange={e => drop(e.target.checked)}/> {tr("Simulate a lost acknowledgment")}</label>}
            <button onClick={() => act("propose", { lost })}>
              {r.mode === "automatic" ? tr("Publish saved response") : r.mode === "observation" ? tr("Record observation") : tr("Propose saved response")}
            </button>
          </div>}
          {r.controller && deciding && r.mappingId && <form className="task-form" onSubmit={e => {
            e.preventDefault();
            act("decide", Object.fromEntries(new FormData(e.currentTarget)));
          }}>
            {r.canRecord && <>
              <p>{r.reason || r.proposalRevision !== r.revision
                ? tr("Do not post a new reply. Record only a verified response to revision {{revision}}.", { revision: r.proposalRevision ?? "—" })
                : tr("Check for an existing reply before posting the approved response manually.")} <a href={r.destination} target="_blank" rel="noreferrer">{tr("Open channel")}</a></p>
              <ChannelReceipt review/>
              <button>{tr("Record verified response")}</button>
            </>}
            <button type="button" className="secondary" onClick={() => act("decline")}>{tr("Discard unsent response")}</button>
          </form>}
          {r.controller && deciding && !r.mappingId && <div className="work-actions">
            <button disabled={!!r.reason} onClick={() => act(r.outcome === "manual" ? "decide" : "approve")}>{tr("Approve and publish")}</button>
            <button className="secondary" onClick={() => act("decline")}>{tr("Discard proposal")}</button>
          </div>}
          {r.controller && r.outcome === "pending" && <button onClick={() => act("reconcile")}>{tr("Check receipt")}</button>}
          {!r.controller && <p>{tr("The connecting Admin controls publication.")}</p>}
        </>}
      </section>
      <section>
        <h2>{tr("Internal follow-up ·")} {r.resolved ? tr("Resolved") : tr("Open")}</h2>
        <p>{tr("Assigned to")} {r.assignee}</p>
        {r.controller && !r.production && <form className="task-form" onSubmit={e => {
          e.preventDefault(); act("assign", { assignee: new FormData(e.currentTarget).get("staff") });
        }}>
          <label>{tr("Responder")}<select name="staff">{r.team.map(member => <option key={member.id} value={member.id}>{member.name}</option>)}</select></label>
          <button className="secondary">{tr("Assign and open follow-up")}</button>
        </form>}
        <form key={r.version} className="task-form" onSubmit={e => {
          e.preventDefault();
          const data = new FormData(e.currentTarget);
          act(String(data.get("action")), { note: String(data.get("note")).trim() });
        }}>
          <label>{tr("Internal action")}<select name="action">
            <option value="note">{tr("Add note")}</option>
            <option value={r.resolved ? "reopen" : "resolve"}>{r.resolved ? tr("Reopen") : tr("Resolve")}</option>
          </select></label>
          <label>{tr("Internal note")}<textarea name="note" required maxLength={4000}/></label>
          <button>{tr("Save follow-up")}</button>
        </form>
        {r.actions.map((a, i) => <p key={i}><strong>{a.actor} · {serviceName(a.action)} {tr("· Revision")} {a.revision}</strong><br/>{scheduleDate(a.at)} · {a.detail}</p>)}
      </section>
    </fieldset>
  </>;
}

export function GuestReviews() {
  const { id } = useParams();
  const path = endpoint + "/" + encodeURIComponent(id ?? "");
  return <div className="reservations" style={{ overflowWrap: "anywhere" }}>
    {id ? <RecordView<Detail> key={id} path={path}>{r => <ReviewDetail initial={r} path={path}/>}</RecordView>
      : <RecordView<Review[]> path={endpoint}>{items => <ReviewList items={items}/>}</RecordView>}
  </div>;
}
