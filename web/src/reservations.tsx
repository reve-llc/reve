import { tr, labelFor, locale } from "./i18n";
import { useEffect, useRef, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useApi, operationFor } from "./api";
import { BookingHost } from "./booking-host";
import { Inventory } from "./inventory";
import { RecordView } from "./records";
import { bookingDate, scheduleDate, serviceName, useSave } from "./scheduling";

type Route = { effective: string; mode: string; reason: string };
type Account = { id: string; name: string; units: string[]; simulator: boolean; native?: boolean; direct?: boolean; routes: Record<string, Route> };
type Revision = { revision: number; kind: string; at: string; arrival?: string; departure?: string };
type Entry = {
  id: string; unitId: string; reference?: string; connectionId?: string; arrival: string; departure: string;
  revision: number; state: string; history: Revision[];
};
type Stay = Entry & { channel: string; kind: string; conflict: boolean; upcoming: boolean };
type Inquiry = Entry & { direct?: { guests: number; amount: number; currency: string }; connectionId: string; guest: string; thread: string; conversation?: string; expiresAt?: string; stayId?: string };
type Command = {
  kind: string; unitId: string; target?: string; revision?: number; arrival?: string; departure?: string;
  guest?: string; reference?: string; thread?: string; expiresAt?: string;
};
type Decision = { id: string; connectionId: string; request: Command; outcome: string; reason: string };
type Calendar = {
  providers?: { provider: string; connection: string; propertyId: string; key: string; listingId: string; externalUnitId: string; unitId: string; label: string }[];
  name: string; admin: boolean; units: { id: string; name: string; production: boolean }[]; stays: Stay[];
  accounts?: Account[]; inquiries?: Inquiry[]; decisions?: Decision[];
};
type Send = (connectionId: string, command: Command, action?: string, id?: string) => void;

function localDate(date: Date) {
  return [date.getFullYear().toString().padStart(4, "0"), String(date.getMonth() + 1).padStart(2, "0"),
    String(date.getDate()).padStart(2, "0")].join("-");
}

function holds(stay: Stay, day: string) {
  return stay.state !== "cancelled" && stay.state !== "no_show" && stay.arrival <= day && stay.departure > day;
}

function Month({ stays, day, select }: { stays: Stay[]; day: string; select: (day: string) => void }) {
  const [month, setMonth] = useState(() => day ? new Date(day + "T12:00:00") : new Date());
  const date = (offset: number, n: number) => new Date(month.getFullYear(), month.getMonth() + offset, n);
  function shift(offset: number) {
    setMonth(date(offset, 1));
    select("");
  }
  return <section>
    <div className="reservation-month">
      <button className="secondary" onClick={() => shift(-1)} aria-label={tr("Previous month")}>‹</button>
      <strong>{month.toLocaleDateString(locale(), { month: "long", year: "numeric" })}</strong>
      <button className="secondary" onClick={() => shift(1)} aria-label={tr("Next month")}>›</button>
    </div>
    <div className="reservation-grid">
      {Array.from({length: 7}, (_, i) => <span key={i}>
        {new Date(Date.UTC(2024, 0, 7 + i)).toLocaleDateString(locale(), { weekday: "short", timeZone: "UTC" })}
      </span>)}
      {Array.from({ length: date(0, 1).getDay() }, (_, n) => <span key={"blank" + n} />)}
      {Array.from({ length: date(1, 0).getDate() }, (_, n) => {
        const iso = localDate(date(0, n + 1));
        const entries = stays.filter(s => holds(s, iso));
        const overlap = new Set(entries.map(s => s.unitId)).size < entries.length;
        const count = entries.length;
        const blocks = entries.filter(s => s.kind === "availability.read").length;
        return <button key={iso} aria-pressed={iso === day} className={count ? "occupied" : ""}
          aria-label={bookingDate(iso) + ", " + (count - blocks).toLocaleString(locale()) + " " + tr("reservations,") + " " + blocks.toLocaleString(locale()) + " " + tr("blocks") + (overlap ? tr(", conflict") : "")}
          onClick={() => select(iso === day ? "" : iso)}>
          {(n + 1).toLocaleString(locale())}<small>{count > 0 ? (overlap ? "! " : "") + count.toLocaleString(locale()) : " "}</small>
        </button>;
      })}
    </div>
    <p className="muted">{tr("Counts show reservations and blocks per night. An exclamation mark flags an overlap. Select a night to see details.")}</p>
    {day && <button className="secondary" onClick={() => select("")}>{tr("Show all dates")}</button>}
  </section>;
}

function History({ entry, title }: { entry: Entry; title: string }) {
  return entry.history.length > 0 ? <details>
    <summary>{title} {tr("· revision")} {entry.revision}</summary>
    <ol>{entry.history.map(h => <li key={h.revision}>
      {serviceName(h.kind)} {h.arrival && <>{bookingDate(h.arrival)} {tr("to")} {bookingDate(h.departure ?? "")}</>} · {scheduleDate(h.at)}
    </li>)}</ol>
  </details> : null;
}

function restriction(account: Account, kind: string) {
  if (!account.simulator && !account.native) return tr("Enable the booking simulator in Booking accounts.");
  if (kind === "inquire" || kind === "request") return "";
  const op = ["check_in", "no_show", "complete"].includes(kind) ? "modify" : kind;
  const route = account.routes["reservation." + op];
  return route?.effective === (account.native ? "native" : "simulator") ? "" : serviceName(op) + " · " + tr("Unavailable") + ". " +
    labelFor(route?.reason || "Choose the simulator for this operation in Booking accounts.");
}

function NewEntry({ view, send }: { view: Calendar; send: Send }) {
  const [choice, setChoice] = useState("");
  const [kind, setKind] = useState("inquire");
  const accounts = view.accounts?.filter(a => !a.direct);
  const account = accounts?.find(a => a.id === choice) ?? accounts?.[0];
  if (!account && view.accounts?.length) return <p>{tr("Start a direct request on the")} <Link to="/stays">{tr("guest page")}</Link>.</p>;
  if (!account) return <p>{tr("Confirm a listing and unit in Booking accounts to add a reservation.")}</p>;
  const reason = restriction(account, kind);
  return <details>
    <summary>{tr("Add an inquiry or reservation")}</summary>
    <form className="task-form" onSubmit={event => {
      event.preventDefault();
      const data = new FormData(event.currentTarget);
      const field = (name: string) => String(data.get(name)).trim();
      send(account.id, { kind, unitId: field("unit"), reference: field("reference"), thread: field("thread"),
        guest: field("guest"), arrival: field("arrival"), departure: field("departure") });
    }}>
      <label>{tr("Booking account")}<select value={account.id} onChange={e => setChoice(e.target.value)}>
        {accounts?.map(a => <option value={a.id} key={a.id}>{a.name}</option>)}
      </select></label>
      <label>{tr("Unit")}<select key={account.id} name="unit" required>
        {view.units.filter(u => account.units.includes(u.id)).map(u => <option key={u.id} value={u.id}>{u.name}</option>)}
      </select></label>
      <label>{tr("Type")}<select value={kind} onChange={e => setKind(e.target.value)}>
        <option value="inquire">{tr("Inquiry")}</option><option value="create">{tr("Direct reservation")}</option>
      </select></label>
      {reason ? <p className="muted">{reason}</p> : <>
        <label>{tr("Synthetic guest")}<input name="guest" required maxLength={160} /></label>
        <label>{tr("Conversation ID")}<input name="thread" required maxLength={160} /></label>
        <label>{tr("Booking reference")}<input name="reference" required maxLength={160} /></label>
        <label>{tr("Arrival")}<input type="date" name="arrival" required /></label>
        <label>{tr("Departure")}<input type="date" name="departure" required /></label>
        <button>{kind === "inquire" ? tr("Add inquiry") : tr("Propose reservation")}</button>
      </>}
    </form>
  </details>;
}

function EntryActions({ entry, account, send }: { entry: Entry; account?: Account; send: Send }) {
  if (!["confirmed", "active", "inquiry", "request"].includes(entry.state)) return null;
  if (!account?.units.includes(entry.unitId)) return <p>{tr("Check the current mapping and Admin access in Booking accounts.")}</p>;
  const command = (kind: string, fields?: Partial<Command>) => send(account.id, {
    kind, unitId: entry.unitId, target: entry.id, revision: entry.revision, ...fields,
  });
  const button = (kind: string, title: string) => {
    const reason = restriction(account, kind);
    return reason ? <p className="muted">{reason}</p> :
      <button className="secondary" onClick={() => command(kind)}>{labelFor(title)}</button>;
  };
  if (entry.state === "inquiry" && account.direct) return <p>{tr("The guest can request a hold in My trips.")}</p>;
  if (entry.state === "inquiry") return !account.simulator ? <p>{restriction(account, "request")}</p> :
    <form className="task-form" onSubmit={event => {
      event.preventDefault();
      const until = String(new FormData(event.currentTarget).get("expires"));
      command("request", { expiresAt: new Date(until).toISOString() });
    }}>
      <label>{tr("Request expires in your time zone")}<input type="datetime-local" name="expires" required /></label>
      <button>{tr("Record request")}</button>
    </form>;
  if (entry.state === "request") return <div className="work-actions">
    {button("accept", "Accept request")}{button("decline", "Decline request")}
  </div>;
  const reason = restriction(account, "modify");
  return <details>
    <summary>{tr("Manage stay")}</summary>
    {reason ? <p>{reason}</p> : <>
      <form className="task-form" onSubmit={event => {
        event.preventDefault();
        const data = new FormData(event.currentTarget);
        command("modify", { arrival: String(data.get("arrival")), departure: String(data.get("departure")) });
      }}>
        <label>{tr("Arrival")}<input name="arrival" type="date" defaultValue={entry.arrival} readOnly={entry.state === "active"} required /></label>
        <label>{tr("Departure")}<input name="departure" type="date" defaultValue={entry.departure} required /></label>
        <button>{tr("Change dates")}</button>
      </form>
      <div className="work-actions">{entry.state === "active" ? button("complete", "Complete stay") :
        <>{button("check_in", "Check in")}{button("no_show", "Mark no-show")}</>}</div>
    </>}
    <div className="work-actions">{button("cancel", "Cancel reservation")}</div>
  </details>;
}

function DirectQuote({ direct }: Inquiry) {
  return direct ? <p>{tr("Direct ·")} {direct.guests} {tr("guests ·")} {(direct.amount / 100).toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 })} {direct.currency} {tr("quoted")}</p> : null;
}

function Decisions({ view, send }: { view: Calendar; send: Send }) {
  if (!view.decisions?.length) return null;
  const entries = new Map([...view.stays, ...(view.inquiries ?? [])].map(e => [e.id, e]));
  const archived = (d: Decision) => ["confirmed", "declined", "observed"].includes(d.outcome);
  const past = view.decisions.filter(archived);
  function row({ id, connectionId, request, outcome, reason }: Decision) {
    const entry = entries.get(request.target ?? "");
    const stale = !!request.target && (!entry || entry.revision !== request.revision || entry.state === "expired");
    const respond = (action: string) => send(connectionId, request, action, id);
    return <article key={id}>
      <strong>{serviceName(request.kind)} · {request.reference || entry?.reference} · {serviceName(outcome)}</strong>
      <p>{view.accounts?.find(a => a.id === connectionId)?.name} · {view.units.find(u => u.id === request.unitId)?.name}
        {" · "}{bookingDate(request.arrival ?? entry?.arrival ?? "")} {tr("to")} {bookingDate(request.departure ?? entry?.departure ?? "")}</p>
      {request.guest && <p>{request.guest} · {request.thread}</p>}
      {reason && <p>{labelFor(reason)}</p>}
      {["manual", "approval"].includes(outcome) && <div className="work-actions">
        <button disabled={stale} onClick={() => respond(outcome === "approval" ? "approve" : "decide")}>
          {outcome === "approval" ? tr("Approve") : tr("Confirm decision")}
        </button>
        <button className="secondary" onClick={() => respond("decline")}>{tr("Discard proposal")}</button>
        {stale && <p>{tr("The booking changed. Discard this proposal and review the new revision.")}</p>}
      </div>}
      {outcome === "pending" && <button onClick={() => respond("reconcile")}>{tr("Check provider receipt")}</button>}
    </article>;
  }
  return <section>
    <h2>{tr("Reservation decisions")}</h2>
    {view.decisions.filter(d => !archived(d)).map(row)}
    {past.length > 0 && <details><summary>{tr("Past decisions (")}{past.length})</summary>{past.map(row)}</details>}
  </section>;
}

function CalendarView({ initial, path }: { initial: Calendar; path: string }) {
  const api = useApi();
  const [view, setView] = useState(initial);
  useEffect(() => {
    if (location.hash) document.getElementById(location.hash.slice(1))?.scrollIntoView();
  }, []);
  const query = new URLSearchParams(location.search);
  const night = query.get("night") ?? "";
  const [unit, setUnit] = useState(initial.units.find(u => u.id === query.get("unit"))?.id ?? "");
  const [day, select] = useState(unit && /^\d{4}-\d{2}-\d{2}$/.test(night) &&
    localDate(new Date(night + "T12:00:00")) === night ? night : "");
  const [epoch, reload] = useState(0);
  const inventoryUnit = unit || (view.units.length === 1 ? view.units[0].id : "");
  const { save, saving, error } = useSave();
  const operation = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const refreshCalendar = async () => setView(await api<Calendar>(path));
  const refresh = async () => { await refreshCalendar(); reload(n => n + 1); };
  const send: Send = (connectionId, command, action = "propose", id) => save(async () => {
    const data = { connectionId, command, action };
    operation.current = operationFor(operation.current, data);
    await api(path, { method: "POST", body: { ...data, id: id ?? operation.current.id } });
    await refresh();
    operation.current = undefined;
  });
  const account = (e: Entry) => view.accounts?.find(a => a.id === e.connectionId);
  const production = (id: string) => view.units.find(u => u.id === id)?.production;
  const unitName = (id: string) => {
    const selected = view.units.find(u => u.id === id);
    return selected?.name + (selected?.production ? " · Production" : " · Synthetic");
  };
  const stays = view.stays.filter(e => !unit || unit === e.unitId);
  const visible = stays.filter(s => !day || holds(s, day));
  const inquiries = view.inquiries?.filter(e => !e.stayId && (!unit || unit === e.unitId));
  return <div className="reservations">
    <h1>{view.name} {tr("· Reservation calendar")}</h1>
    <div className="page-actions">
      <button className="secondary" disabled={saving} onClick={() => save(refresh)}>{tr("Refresh")}</button>
      {view.admin && <Link to="/workspace/properties/booking-accounts">{tr("Booking accounts")}</Link>}
    </div>
    <label>{tr("Show units")}<select value={unit} onChange={e => setUnit(e.target.value)}>
      <option value="">{tr("All units")}</option>
      {view.units.map(u => <option key={u.id} value={u.id}>{unitName(u.id)}</option>)}
    </select></label>
    <Month stays={stays} day={day} select={select} />
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
    {view.admin && (!day || !inventoryUnit ?
      <p className="muted">{tr("Select a unit and night to manage availability, prices and restrictions.")}</p> :
      production(inventoryUnit) ? <Inventory key={epoch} path={path} unit={inventoryUnit} day={day} refresh={refreshCalendar} production /> :
      view.accounts?.some(a => a.units.includes(inventoryUnit)) ?
        <Inventory key={epoch} path={path} unit={inventoryUnit} day={day} refresh={refreshCalendar} /> :
        <p>{tr("Confirm a listing for this unit to manage inventory.")}</p>)}
    {view.providers?.filter(l => l.unitId === inventoryUnit).map(l => <details key={l.key}>
      <summary>{tr("Manage reservations ·")} {serviceName(l.provider)} · {l.label}</summary>
      <BookingHost connection={l.connection} provider={serviceName(l.provider)} listings={[l]} production refreshCalendar={refresh} />
    </details>)}
    <fieldset disabled={saving}>
      {view.admin && !production(inventoryUnit) && <section>
        <h2>{tr("Booking simulator")}</h2>
        <p>{tr("Use synthetic guests only. Changes stay in the pilot. Set each action’s routing and approval mode in Booking accounts.")}</p>
        <NewEntry key={view.inquiries?.length} view={view} send={send} />
      </section>}
      <Decisions view={view} send={send} />
      {!!inquiries?.length && <section>
        <h2>{tr("Inquiries and requests")}</h2>
        {inquiries.map(i => <article id={i.id} key={i.id}>
          <strong>{unitName(i.unitId)} · {i.guest} · {serviceName(i.state)}</strong>
          <p>{account(i)?.name} · {i.reference} {tr("· Conversation")} {i.thread}</p>
          <p>{bookingDate(i.arrival)} {tr("to")} {bookingDate(i.departure)}</p>
          <DirectQuote {...i} />
          {i.state === "request" && i.expiresAt && <p>{tr("Expires")} {scheduleDate(i.expiresAt)}</p>}
          {i.conversation && <Link to={"/workspace/guest-inbox/" + i.conversation}>{tr("Open guest conversation")}</Link>}
          <History entry={i} title={tr("Inquiry history")} />
          <EntryActions entry={i} account={account(i)} send={send} />
        </article>)}
      </section>}
      <section>
        <h2>{tr("Reservations and blocks ·")} {day || tr("All dates")}</h2>
        <p className="muted">{tr("Dates are local to the property. Departure leaves that night free unless another booking or block holds it.")}</p>
        {!visible.length && <p>{tr("No reservations or blocks for this selection.")}</p>}
        {visible.map(s => {
          const lead = view.inquiries?.find(i => i.stayId === s.id);
          const block = s.kind === "availability.read";
          return <article id={s.id} key={s.id + s.revision}>
            <strong>{unitName(s.unitId)} · {s.channel} · {block ? tr("Block") : tr("Reservation")} · {serviceName(s.state)}
              {s.upcoming && " " + tr("(upcoming)")}</strong>
            <p>{bookingDate(s.arrival)} {tr("to")} {bookingDate(s.departure)} {s.reference && " · " + s.reference}</p>
            {s.conflict && <p className="error">{tr("Conflict · Review overlapping dates for this unit.")}</p>}
            {lead && <><DirectQuote {...lead} /><p>{lead.guest} {tr("· Conversation")} {lead.thread}</p><History entry={lead} title={tr("Inquiry history")} /></>}
            {lead?.conversation && <Link to={"/workspace/guest-inbox/" + lead.conversation}>{tr("Open guest conversation")}</Link>}
            <History entry={s} title={tr("Reservation history")} />
            {!block && !production(s.unitId) && <Link to={"/workspace/bookings/" + s.id}>{tr("Stay earnings")}</Link>}
            {!block && (!production(s.unitId) || account(s)?.native) && view.admin && <EntryActions entry={s} account={account(s)} send={send} />}
          </article>;
        })}
      </section>
    </fieldset>
  </div>;
}

export function ReservationCalendar() {
  const { id } = useParams();
  const property = "/properties/" + encodeURIComponent(id ?? "");
  const path = property + "/reservations";
  return <>
    <Link className="back" to={"/workspace" + property}>{tr("Property")}</Link>
    <RecordView<Calendar> key={path} path={path}>{value => <CalendarView initial={value} path={path} />}</RecordView>
  </>;
}
