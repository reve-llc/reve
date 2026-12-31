import { methodLabel } from "./booking-policy";
import { tr, labelFor } from "./i18n";
import { encodeGuestFile } from "./guest-file";
import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useApi, operationFor } from "./api";
import { RecordView } from "./records";
import { scheduleDate, serviceName, useSave } from "./scheduling";

const inbox = "/workspace/guest-inbox";
const endpoint = "/booking/guest-inbox";
const accounts = "/workspace/properties/booking-accounts";

type Thread = {
  production: boolean; native?: boolean;
  id: string; propertyId: string; property: string; unit: string; channel: string; externalId: string;
  guest: string; admin: string; reference: string; inquiryId: string; stayId: string; state: string;
  unread: number; latest?: string; replyUntil: string; retainUntil: string; ambiguous: boolean;
};
type Message = {
  id: string; externalId: string; revision: number; author: string; sentAt: string; body: string;
  source: string; method: string; operationId: string; delivery: string; reason: string;
  files: { id: string; mediaType: string }[];
};
type Conversation = Thread & {
  destination?: string; canRefresh?: boolean; sourceMore?: boolean; listing?: string; allocation?: string; dailyLimit?: number;
  messages: Message[]; replyReason: string; fileReason: string; mode: string; method: string;
};
type Directory = {
  properties: { id: string; name: string; units: { id: string; name: string }[] }[];
  connections: { mode: string; id: string; account: { channel: string; externalId: string };
    listings: { propertyId: string; unitId: string; state: string }[] }[];
};

function ImportMessage({ directory }: { directory: Directory }) {
  const api = useApi();
  const navigate = useNavigate();
  const { saving, error, save } = useSave();
  const units = directory.connections.filter(c => c.mode === "synthetic").flatMap(c => c.listings.filter(l => l.state === "confirmed").map(l => {
    const property = directory.properties.find(p => p.id === l.propertyId);
    const unit = property?.units.find(u => u.id === l.unitId);
    return { connectionId: c.id, unitId: l.unitId,
      name: [property?.name, unit?.name, c.account.channel, c.account.externalId].join(" · ") };
  }));
  if (!units.length) return null;
  return <details>
    <summary>{tr("Simulate an incoming message")}</summary>
    <p>{tr("Use fictional names and the same conversation ID as the inquiry. This requires the simulated API’s message.read grant.")}</p>
    <form className="task-form" onSubmit={e => {
      e.preventDefault();
      const data = new FormData(e.currentTarget);
      const field = (name: string) => String(data.get(name)).trim();
      const unit = units[Number(field("selection"))];
      void save(async () => {
        const result = await api<{ id: string }>(endpoint, { method: "POST", body: {
          connectionId: unit.connectionId, unitId: unit.unitId,
          author: field("author"), thread: field("thread"), reference: field("reference"),
          externalId: field("record"), revision: Number(field("revision")), body: field("body"),
          sentAt: new Date(field("sent")).toISOString(),
          replyUntil: field("until") ? new Date(field("until")).toISOString() : undefined,
        } });
        navigate(inbox + "/" + result.id);
      });
    }}>
      <label>{tr("Unit and account")}<select name="selection">{units.map((unit, i) =>
        <option value={i} key={i}>{unit.name}</option>)}</select></label>
      <label>{tr("Synthetic guest")}<input name="author" required maxLength={160}/></label>
      <label>{tr("Conversation ID")}<input name="thread" required maxLength={160}/></label>
      <label>{tr("Booking reference, if known")}<input name="reference" maxLength={160}/></label>
      <label>{tr("Message ID")}<input name="record" required maxLength={160}/></label>
      <label>{tr("Revision")}<input name="revision" type="number" min={1} required defaultValue={1}/></label>
      <label>{tr("Sent in your time zone")}<input type="datetime-local" name="sent" required/></label>
      <label>{tr("Reply deadline in your time zone, if supplied")}<input type="datetime-local" name="until"/></label>
      <label>{tr("Guest message")}<textarea name="body" required maxLength={4000}/></label>
      <button disabled={saving}>{tr("Import message")}</button>
      {error && <p className="error" role="alert">{labelFor(error)}</p>}
    </form>
  </details>;
}

function ThreadList() {
  const [q, search] = useState("");
  const [revision, refresh] = useState(0);
  return <>
    <h1>{tr("Guest inbox")}</h1>
    <p>{tr("Open a conversation to check the recipient, reply options and delivery. Use")} <Link to="/workspace/chat">{tr("Communications")}</Link> {tr("for internal notes.")}</p>
    <RecordView<Directory> path="/booking/accounts">{d => <ImportMessage directory={d}/>}</RecordView>
    <form className="task-form" onSubmit={e => {
      e.preventDefault();
      search(String(new FormData(e.currentTarget).get("q")).trim());
      refresh(r => r + 1);
    }}>
      <label>{tr("Search guests, properties or messages")}<input name="q" type="search" maxLength={200}/></label>
      <button>{tr("Search and refresh")}</button>
    </form>
    <RecordView<Thread[]> key={revision} path={endpoint + "?q=" + encodeURIComponent(q)}>{threads =>
      threads.length === 0 ? <p>{tr("No conversations found.")}</p> :
        <ul className="records">{threads.map(t => <li key={t.id}>
          <Link to={inbox + "/" + t.id}>
            <strong>{t.guest || tr("Guest unverified")} {t.unread > 0 && " · " + t.unread + " " + tr("unread")}</strong>
            <span>{t.property} · {t.unit} · {t.channel} · {t.native ? "Direct Reve" : t.production ? tr("Production") : tr("Simulated")} · {t.externalId}</span>
            <span className="muted">{t.ambiguous ? tr("Verify recipient") : serviceName(t.state || "conversation")}
              {t.latest && " · " + scheduleDate(t.latest)}</span>
          </Link>
        </li>)}</ul>
    }</RecordView>
  </>;
}

function ThreadDetail({ initial, path }: { initial: Conversation; path: string }) {
  const api = useApi();
  const [t, update] = useState(initial);
  const [now, setNow] = useState(Date.now);
  const expires = Date.parse(t.retainUntil);
  const deadline = Date.parse(t.replyUntil);
  useEffect(() => {
    const next = Math.min(deadline > now ? deadline : expires, expires);
    if (next <= now) return;
    const timer = window.setTimeout(() => setNow(Date.now()), Math.min(next - now, 60_000));
    return () => clearTimeout(timer);
  }, [expires, deadline, now]);
  const replyReason = t.replyReason || (deadline <= now ? "The reply window closed. Check the provider’s permitted contact options." : "");
  const { save, saving, error } = useSave();
  const operation = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const request = async (body?: object) => update(await api<Conversation>(path, body ? { method: "POST", body } : {}));
  const act = (action: string, id?: string) => save(() => request({ action, id }));
  const pending = t.production && t.messages.some(m => ["checking", "uncertain"].includes(m.delivery));
  if (expires <= now) return <Link to={inbox}>{tr("History expired. Return to the guest inbox.")}</Link>;
  return <>
    <Link className="back" to={inbox}>{tr("Guest inbox")}</Link>
    <h1>{t.guest || tr("Guest unverified")} · {t.property}</h1>
    <p>{t.unit} · {t.channel} · {t.native ? "Direct Reve" : t.production ? tr("Production") : tr("Simulated")} {tr("· Conversation")} {t.externalId} {tr("· Admin")} {t.admin}</p>
    {t.production && <p>{tr("Listing")} {t.listing} {tr("· Room or allocation")} {t.allocation} · {t.stayId ? serviceName(t.state) + " · " + t.reference : tr("No confirmed stay linked")}</p>}
    <p>{tr("Reply until")} {scheduleDate(t.replyUntil)} {tr("· History until")} {scheduleDate(t.retainUntil)}</p>
    <div className="page-actions">
      {!t.production && !t.native && t.stayId && <Link to={"/workspace/bookings/" + t.stayId}>{tr("Stay earnings")}</Link>}
      {!t.production && (t.stayId || t.inquiryId) && <Link to={"/workspace/properties/" + t.propertyId + "/reservations#" + (t.stayId || t.inquiryId)}>
        {serviceName(t.state)} · {t.reference}
      </Link>}
      <Link to={"/workspace/guest-cases?thread=" + t.id}>{tr("Guest cases")}</Link>
      {t.destination && <a href={t.destination} target="_blank" rel="noopener noreferrer">{tr("Open channel inbox")}</a>}
      {t.canRefresh && <button disabled={saving} onClick={() => act("refresh")}>{tr("Check channel for messages")}</button>}
      <Link to={accounts}>{tr("Booking accounts")}</Link>
      <button className="secondary" disabled={saving} onClick={() => save(() => request())}>{tr("Refresh")}</button>
      {t.unread > 0 && <button disabled={saving} onClick={() => act("read")}>{tr("Mark")} {t.unread} {tr("read")}</button>}
    </div>
    <section>
      <h2>{tr("Messages")}</h2>
      {t.sourceMore && <p role="status">{tr("More messages are available. Check the channel again to continue reading before replying.")}</p>}
      {!t.messages.length && <p>{tr("No messages yet.")}</p>}
      {t.messages.map(m => <article key={m.id}>
        <strong>{m.author} · {scheduleDate(m.sentAt)}</strong>
        <p style={{ whiteSpace: "pre-wrap" }}>{m.body}</p>
        {m.files.map((f, index) => <p key={f.id}><a download href={api.media("/api/v1" + path + "/files/" + f.id)}>
          {tr("Download attachment")} {index + 1} · {f.mediaType}
        </a></p>)}
        <small className="muted">{methodLabel(m.method || m.source)} · {m.externalId} {tr("· Revision")} {m.revision}</small>
        {m.operationId && <>
          <p role="status">{serviceName(m.delivery)} {labelFor(m.reason)}</p>
          {t.production && m.delivery === "checking" && <form className="task-form" onSubmit={e => {
            e.preventDefault();
            const values = Object.fromEntries(new FormData(e.currentTarget));
            void save(() => request({ ...values, id: m.operationId }));
          }}>
            <p>{tr("Check the sent message in the original conversation before recording delivery.")}</p>
            <label>{tr("Confirm listing ID")}<input name="listing" required maxLength={160}/></label>
            <label>{tr("Confirm room or allocation ID")}<input name="allocation" required maxLength={160}/></label>
            <label>{tr("Confirm conversation ID")}<input name="thread" required maxLength={160}/></label>
            <label>{tr("Provider receipt or status reference")}<input name="receipt" required maxLength={160}/></label>
            <label>{tr("Observed delivery")}<select name="action" required defaultValue="">
              <option value="" disabled>{tr("Choose…")}</option>
              <option value="verified">{tr("Verified sent")}</option>
              <option value="unchanged">{tr("Verified unsent")}</option>
            </select></label>
            <button disabled={saving}>{tr("Record delivery")}</button>
          </form>}
          {m.delivery === "queued" && <p>{tr("The scheduler checks queued replies each minute. Refresh to check delivery.")}</p>}
          {m.delivery === "uncertain" && <button disabled={saving} onClick={() => act("reconcile", m.operationId)}>{tr("Check receipt")}</button>}
          {t.production && ["draft", "observation"].includes(m.delivery) &&
            <button disabled={saving} className="secondary" onClick={() => act("decline", m.operationId)}>{tr("Discard")}</button>}
          {["approval", "manual"].includes(m.delivery) && <div className="work-actions">
            <button disabled={saving || (t.production ? pending || deadline <= now || (m.delivery === "manual" ? t.mode !== "manual" : t.mode !== "assisted") : !!replyReason)} onClick={() => act(m.delivery === "approval" ? "approve" : "decide", m.operationId)}>
              {m.delivery === "approval" ? tr("Approve reply") : t.production ? tr("Start manual check") : tr("Confirm reply")}
            </button>
            <button disabled={saving} className="secondary" onClick={() => act("decline", m.operationId)}>{tr("Discard")}</button>
          </div>}
        </>}
      </article>)}
    </section>
    <section>
      <h2>{tr("Reply to guest")}</h2>
      {replyReason && <p role="status">{labelFor(replyReason)}</p>}
      {pending && <p role="status">{tr("Verify the outstanding reply before sending another message.")}</p>}
      {!pending && (t.production || !replyReason) && <form className="task-form" onSubmit={e => {
        e.preventDefault();
        const form = e.currentTarget;
        const data = new FormData(form);
        void save(async () => {
          const reply = { mode: t.production ? t.mode : undefined, body: String(data.get("body")).trim(), file: await encodeGuestFile(data.get("file")) };
          operation.current = operationFor(operation.current, reply);
          await request({ action: "propose", id: operation.current.id, ...reply });
          operation.current = undefined;
          form.reset();
        });
      }}>
        <p>{t.native ? tr("Direct Reve delivery") : t.production ? t.method === "api" ? tr("Authorized API") : tr("Local draft") : tr("Simulated delivery ·") + " " + methodLabel(t.method)} · {serviceName(t.mode)} {tr("mode")}
          {t.mode === "automatic" && t.dailyLimit && " " + tr("· Up to") + " " + t.dailyLimit + " " + tr("per UTC day")}</p>
        <label>{tr("Message")}<textarea name="body" required maxLength={4000} disabled={saving}/></label>
        {t.fileReason ? <p className="muted">{labelFor(t.fileReason)}</p> :
          <label>{tr("JPEG, PNG or PDF up to 1 MiB")}<input name="file" type="file" disabled={saving} accept="image/jpeg,image/png,application/pdf"/></label>}
        <button disabled={saving || (t.production && t.method === "api" && deadline <= now)}>
          {!t.production ? tr("Propose reply") : t.mode === "automatic" ? tr("Send reply via API") : t.mode === "assisted" ? tr("Prepare for approval") : tr("Save draft")}
        </button>
      </form>}
      {error && <p className="error" role="alert">{labelFor(error)}</p>}
    </section>
  </>;
}

export function GuestInbox() {
  const { id } = useParams();
  const path = endpoint + "/" + encodeURIComponent(id ?? "");
  return <div className="reservations" style={{ overflowWrap: "anywhere" }}>
    {id ? <RecordView<Conversation> key={id} path={path}>{t => <ThreadDetail initial={t} path={path}/>}</RecordView>
      : <ThreadList/>}
  </div>;
}
