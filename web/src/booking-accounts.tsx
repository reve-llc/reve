import { BookingHost } from "./booking-host";
import { GuestRules } from "./guest-rules";
import { ReservationOperations } from "./reservation-operations";
import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { useApi } from "./api";
import { BookingCalendars } from "./booking-calendars";
import { RecordView } from "./records";
import { BookingPolicy } from "./booking-policy";
import { BookingEmail } from "./booking-email";
import { BrowserPanel } from "./booking-browser";
import { BookingSync } from "./booking-sync";
import { useSave } from "./scheduling";

const path = "/booking/accounts";
const channels: Record<string, string> = {
  "booking.com": "Booking.com", airbnb: "Airbnb", vrbo: "Vrbo", expedia: "Expedia", agoda: "Agoda",
};
const directHomes: Record<string, string> = {
  "10000000-0000-4000-8000-000000000001": "mare", "10000000-0000-4000-8000-000000000002": "jacaranda",
};
const methods: Record<string, string> = { api: "API", calendar: "Calendar", email: "Email" };
const permissions: Record<string, string> = {
  "availability.block":"Block rooms", "rate.update":"Update rates", "message.send":"Send guest messages",
  "event.receive":"Receive webhooks", "event.changes":"Poll changes",
  "inquiry.read":"Read inquiries", "conversation.read":"Read guest conversations",
  "event.acknowledge": "Acknowledge events", "operation.status": "Check delivery status",
  "message.read": "Read message notices", "claim.read": "Read claim notices",
  "payout.read": "Read payout notices", "attachment.read": "Read attachments",
  "connection.sync": "Sync", "listing.read": "Read listings",
  "reservation.read": "Read reservations", "availability.read": "Read availability",
};
type Named = { id: string; name: string };
type Property = Named & { units: (Named & { production: boolean })[] };
function unitsFor(properties: Property[], production: boolean) {
  return properties.map(p => ({ ...p, units: p.units.filter(u => u.production === production) }));
}
type Access = {
  method: string; health: string; revoked: boolean;
  capabilities: { operation: string; available: boolean; requiredGrant: string; limitation?: string }[];
};
type Identity = { listingId: string; externalUnitId: string };
type Listing = Identity & {
  key: string; title: string; unitName: string; amenities: string[]; state: "pending" | "conflict" | "confirmed";
  reviewPropertyId: string; propertyId: string; unitId: string;
};
type Connection = {
  hostGuide: boolean;
  mode: "production" | "synthetic";
  id: string; account: { channel: string; externalId: string }; revision: number;
  listings: Listing[]; methods: Access[]; waiting: (Identity & { count: number })[];
};
type Directory = { properties: Property[]; connections: Connection[] };
type Change = (body: object, notice: string) => void;

function fields(event: FormEvent<HTMLFormElement>) {
  event.preventDefault();
  const form = new FormData(event.currentTarget);
  return (name: string) => String(form.get(name) ?? "").trim();
}

export function BookingAccounts() {
  return <>
    <Link className="back" to="/workspace/properties">Properties</Link>
    <h1>Booking accounts</h1>
    <p>Use synthetic accounts for tests. Production requires operator approval for each source. Never enter passwords, keys or guest information.</p>
    <RecordView<Directory> path={path}>{initial => <Accounts initial={initial}/>}</RecordView>
  </>;
}

function Accounts({ initial }: { initial: Directory }) {
  const api = useApi();
  const [{ properties, connections }, setDirectory] = useState(initial);
  const linked = new URLSearchParams(location.search).get("account");
  const [selected, select] = useState(initial.connections.find(c => c.id === linked)?.id ?? initial.connections[0]?.id ?? "");
  const [production, setProduction] = useState(false);
  const [notice, setNotice] = useState("");
  const { save, saving, error } = useSave();
  const current = connections.find(c => c.id === selected);
  const change: Change = (body, message) => {
    setNotice("");
    void save(async () => {
      const next = await api<Directory>(path, { method: "POST", body });
      setDirectory(next);
      if (!current) select(next.connections.find(c => !connections.some(old => old.id === c.id))?.id ?? "");
      setNotice(message);
    });
  };
  return <>
    {connections.length > 0 && <form className="task-form">
      <label>Channel account<select disabled={saving} value={selected} onChange={event => {
        select(event.target.value);
        setNotice("");
      }}>
        {connections.map(c => <option key={c.id} value={c.id}>{channels[c.account.channel] ?? "Direct Reve"} · {c.account.externalId} · {c.mode}</option>)}
        <option value="">Connect another account</option>
      </select></label>
    </form>}
    {error && <p className="error" role="alert">{error}</p>}
    {notice && <p role="status">{notice}</p>}
    {current ? <Account key={current.id + current.revision} account={current} properties={unitsFor(properties, current.mode === "production")} saving={saving}
      change={(body, message) => change({ ...body, connectionId: current.id, revision: current.revision }, message)} />
      : <>
        {unitsFor(properties, false).filter(p => directHomes[p.id] && !connections.some(c => c.account.channel === "direct" && c.account.externalId === directHomes[p.id])).map(p =>
          <details key={p.id}>
            <summary>Direct stays at {p.name}</summary>
            <form className="task-form" onSubmit={event => {
              const get = fields(event);
              change({ action: "publish_direct", propertyId: p.id, unitId: get("unitId") },
                "Direct demo requests enabled. Review requests on the property calendar.");
            }}>
              <p>Publish simulated availability and nightly prices for this demo home. Guests can hold dates for 15 minutes. Decisions start in manual mode.</p>
              {p.units.length ? <label>Shared unit<select name="unitId" defaultValue="" required>
                <option value="" disabled>Choose a unit</option>
                {p.units.map(u => <option key={u.id} value={u.id}>{u.name}</option>)}
              </select></label> : <p>This creates one whole-property unit.</p>}
              <button disabled={saving}>Enable direct demo requests</button>
            </form>
          </details>)}
        <form className="task-form" onSubmit={event => {
        const get = fields(event);
        change({ action: "connect", mode: get("mode"), account: { channel: get("channel"), externalId: get("externalId") },
          method: get("method") }, production ? "Production account connected. Confirm a listing and configure each source." : "Simulated account connected. Add a listing to review its property.");
      }}>
        <label>Account mode<select name="mode" value={production ? "production" : "synthetic"}
          onChange={e => setProduction(e.target.value === "production")}>
          <option value="synthetic">Synthetic · test data</option>
          <option value="production">Production · authorized sources</option>
        </select></label>
        {production && <p>Choose the method your operator approved. Add other sources after connecting. No paid service will be activated.</p>}
        <label>Channel<select name="channel">{Object.entries(channels).map(([id, label]) => <option key={id} value={id}>{label}</option>)}</select></label>
        <label>{production ? "Channel account ID" : "Sample account ID"}<input key={String(production)} name="externalId" required maxLength={160}/></label>
        <label>Initial method<select key={String(production)} name="method" defaultValue={production ? "calendar" : "api"}>{Object.entries(methods).map(([id, label]) => <option key={id} value={id}>{label}</option>)}</select></label>
        <button disabled={saving}>{production ? "Connect production account" : "Connect simulated account"}</button>
      </form></>}
  </>;
}

function Account({ account, properties, saving, change }: {
  account: Connection; properties: Property[]; saving: boolean; change: Change;
}) {
  if (account.account.channel === "direct") {
    const mapped = properties.filter(p => account.listings.some(l => l.propertyId === p.id));
    return <>
      {mapped.map(p => <section key={p.id}>
        <h2>{p.name} · Direct stays</h2>
        <p>Use the simulator switch below to publish or pause new demo requests. The guest conversation stays available.</p>
        <Link to={"/workspace/properties/" + p.id + "/reservations"}>Review requests</Link>
      </section>)}
      <BookingSync connection={account.id} active={[]} methods={methods} direct />
      <ReservationOperations connection={account.id} properties={mapped} />
      <GuestRules connection={account.id} properties={mapped} />
      <BookingPolicy connection={account.id} properties={mapped} />
    </>;
  }
  const production = account.mode === "production";
  const active = account.methods.filter(m => m.capabilities.some(c => c.operation === "connection.sync" && c.available));
  const catalog = active.find(m => m.capabilities.some(c => c.operation === "listing.read" && c.available));
  return <>
    <section>
      <h2>Connection methods</h2>
      {production && <p><strong>Production · approved sources only.</strong> Calendar and verified email run independently once configured. The optional API needs a free approved adapter. Check external availability before accepting a booking.</p>}
      <ul className="template-list">{Object.entries(methods).map(([method, label]) => {
        const access = account.methods.find(m => m.method === method);
        const enabled = access && !access.revoked;
        return <li key={method}>
          <div><strong>{label}</strong> · {access?.health ?? "Not connected"}
            {production && method === "email" && access?.health === "operator approval missing" &&
              <p>Ask the operator to approve the sender, forwarding domain and relay signing key. Then create a new forwarding address below.</p>}
            {access && <details><summary>Permissions</summary>
              {access.capabilities.map(cap => <p key={cap.operation}>
                {permissions[cap.operation]} ({cap.requiredGrant}) · {cap.available ? "Allowed" : cap.limitation}
              </p>)}
            </details>}
          </div>
          <button disabled={saving} className="secondary" onClick={() => change(
            { action: enabled ? "revoke" : "authorize", method },
            enabled ? label + " access revoked." : label + (production ? " access enabled." : " access enabled in the simulator."),
          )}>{enabled ? "Revoke" : access ? "Reconnect" : "Add"} {label}</button>
        </li>;
      })}</ul>
    </section>
    {active.some(m => m.method === "email") && <BookingEmail connection={account.id} production={production} />}
    {!production && <BrowserPanel connection={account.id} />}
    <BookingSync connection={account.id} active={active.map(m => m.method)} methods={{...methods,browser:"Owner browser"}} />
    <section>
      <h2 id="booking-mappings">Listings and units</h2>
      <p>New records wait for a confirmed mapping. Multiple listings can share one Reve unit. Reassigning a listing keeps past stays at their original property.</p>
      {account.waiting.map(row => <p key={JSON.stringify([row.listingId,row.externalUnitId])}>
        {row.listingId} · {row.externalUnitId} · {row.count} waiting for review or replay
      </p>)}
      {account.listings.map(item => <Mapping key={item.key} item={item} properties={properties} change={change} saving={saving}/>)}
      {active.length ? <details open={!account.listings.length}>
        <summary>Add or update a {production ? "production" : "simulated"} listing</summary>
        <form className="task-form" onSubmit={event => {
          const get = fields(event);
          change({ action: catalog ? "import" : "identify", method: (catalog ?? active[0]).method,
            propertyId: get("propertyId"), listingId: get("listingId"), externalUnitId: get("externalUnitId"),
            title: get("title"), unitName: get("unitName"), amenities: get("amenities").split(",").map(a => a.trim()).filter(Boolean),
          }, "Listing saved. Review the property and unit below.");
        }}>
          {!catalog && <p>This connection cannot retrieve listings. Enter known identifiers manually.</p>}
          <label>Suggested property<select name="propertyId">{properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
          <label>Channel listing ID<input name="listingId" required maxLength={160}/></label>
          <label>Listing name<input name="title" required maxLength={160}/></label>
          <label>Channel unit ID<input name="externalUnitId" required maxLength={160}/></label>
          <label>Channel unit name<input name="unitName" required maxLength={160}/></label>
          <label>Amenities, separated by commas<input name="amenities" maxLength={1000}/></label>
          <button disabled={saving}>Save listing for review</button>
        </form>
      </details> : <p>Reconnect a method to add listings.</p>}
    </section>
    {account.hostGuide && <BookingHost connection={account.id} provider={channels[account.account.channel]}
      production={production} listings={account.listings.filter(l => l.state === "confirmed").map(l => {
        const property = properties.find(p => p.id === l.propertyId);
        return {...l,label: property?.name + " · " + property?.units.find(u => u.id === l.unitId)?.name};
      })}/>}
    {(!production || account.hostGuide) && <ReservationOperations connection={account.id}
      properties={properties.filter(p => account.listings.some(l => l.state === "confirmed" && l.propertyId === p.id))} />}
    {!production && <>
    <GuestRules connection={account.id}
      properties={properties.filter(p => account.listings.some(l => l.state === "confirmed" && l.propertyId === p.id))} />
    <BookingPolicy connection={account.id}
      properties={properties.filter(p => account.listings.some(l => l.state === "confirmed" && l.propertyId === p.id))} />
    </>}
    {active.some(m => m.method === "calendar") && <BookingCalendars connection={account.id} />}
    {account.methods.some(m => !m.revoked) && <section>
      <button className="secondary" disabled={saving} onClick={() => {
        if (window.confirm("Revoke all methods for this " + account.mode + " account? The existing mappings will be kept.")) {
          change({ action: "disconnect" }, "All methods disconnected. Mappings retained.");
        }
      }}>Disconnect account</button>
    </section>}
  </>;
}

function Mapping({ item, properties, saving, change }: {
  item: Listing; properties: Property[]; saving: boolean; change: Change;
}) {
  const current = properties.find(p => p.id === item.propertyId);
  const [propertyId, setProperty] = useState(item.reviewPropertyId);
  const property = properties.find(p => p.id === propertyId)!;
  const [unitId, setUnit] = useState(property.units.length ? "" : "new");
  return <form className="task-form" onSubmit={event => {
    const get = fields(event);
    change({ action: "confirm", key: item.key, propertyId, unitId: unitId === "new" ? "" : unitId, newUnit: get("newUnit") },
      "Mapping confirmed for " + property.name + ".");
  }}>
    <fieldset disabled={saving}>
      <legend><strong>{item.title} · {item.unitName}</strong></legend>
      <p>Listing {item.listingId} · Unit {item.externalUnitId}<br/>{item.amenities.join(", ")}</p>
      {current && <p>Mapped to {current.name} · {current.units.find(u => u.id === item.unitId)?.name}</p>}
      {item.state === "conflict" && <p role="alert" className="error">Conflicting property suggestions. Verify this listing before processing new records.</p>}
      <details open={item.state !== "confirmed"}>
        <summary>{item.state === "confirmed" ? "Reassign unit" : "Pending confirmation"}</summary>
        <label>Reve property<select value={propertyId} onChange={event => {
          setProperty(event.target.value);
          setUnit(properties.find(p => p.id === event.target.value)?.units.length ? "" : "new");
        }}>{properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
        <label>Reve unit<select required value={unitId} onChange={event => setUnit(event.target.value)}>
          <option value="" disabled>Choose a unit</option>
          {property.units.map(u => <option key={u.id} value={u.id}>{u.name}</option>)}
          <option value="new">Create a new unit</option>
        </select></label>
        {unitId === "new" && <label>New unit name<input name="newUnit" required maxLength={160}/></label>}
        <div className="work-actions"><button>Confirm mapping</button></div>
      </details>
    </fieldset>
  </form>;
}
