import { tr, labelFor, locale } from "./i18n";
import { PropertyListings } from "./booking-listings";
import { Beds24 } from "./beds24";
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
import { BrowserPanel, ListingExport } from "./booking-browser";
import { BookingSync } from "./booking-sync";
import { useSave } from "./scheduling";

const path = "/booking/accounts";
const channels: Record<string, string> = {
  "booking.com": "Booking.com", airbnb: "Airbnb", vrbo: "Vrbo", expedia: "Expedia", agoda: "Agoda",
};
const directHomes: Record<string, string> = {
  "10000000-0000-4000-8000-000000000001": "mare", "10000000-0000-4000-8000-000000000002": "jacaranda",
};
const methods: Record<string, string> = { calendar: "Calendar", email: "Email", api: "API" };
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
export type Property = Named & { units: (Named & { production: boolean })[] };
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
  reviewPropertyId: string; propertyId: string; unitId: string; mappingId: string;
  matched: boolean; check?: string; gaps?: string[]; firstEmail: string | null; firstCalendar: string | null;
};
export type Connection = {
  hostGuide: boolean; setup: { dashboard: string; available: string[] };
  mode: "production" | "synthetic";
  id: string; account: { channel: string; externalId: string }; revision: number;
  listings: Listing[]; methods: Access[]; waiting: (Identity & { count: number; method: string })[];
};
type Preview = { id: string; dates: string[] };
type Directory = { preview?: Preview; properties: Property[]; connections: Connection[] };
type Notice = string | { property: string } | { method: string; state: string };
type Change = (body: object, notice: Notice) => void;

function fields(event: FormEvent<HTMLFormElement>) {
  event.preventDefault();
  const form = new FormData(event.currentTarget);
  return (name: string) => String(form.get(name) ?? "").trim();
}

export function BookingAccounts() {
  return <>
    <Link className="back" to="/workspace/properties">{tr("Properties")}</Link>
    <h1>{tr("Booking accounts")}</h1>
    <p>{tr("Use synthetic accounts for tests. Production requires operator approval for each source. Never enter passwords, keys or guest information.")}</p>
    <RecordView<Directory> path={path}>{initial => <Accounts initial={initial}/>}</RecordView>
  </>;
}

function Accounts({ initial }: { initial: Directory }) {
  const api = useApi();
  const [{ properties, connections }, setDirectory] = useState(initial);
  const linked = new URLSearchParams(location.search).get("account");
  const [selected, select] = useState(initial.connections.find(c => c.id === linked)?.id ?? initial.connections[0]?.id ?? "");
  const [production, setProduction] = useState(false);
  const [notice, setNotice] = useState<Notice>("");
  const { save, saving, error } = useSave();
  const current = connections.find(c => c.id === selected);
  function refresh() {
    void save(async () => {
      setDirectory(await api<Directory>(path));
      setNotice("Setup refreshed.");
    });
  }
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
    <PropertyListings properties={properties} connections={connections} channels={channels} homes={directHomes} refresh={refresh}/>
    {connections.length > 0 && <form className="task-form">
      <label>{tr("Channel account")}<select disabled={saving} value={selected} onChange={event => {
        select(event.target.value);
        setNotice("");
      }}>
        {connections.map(c => <option key={c.id} value={c.id}>{channels[c.account.channel] ?? "Direct Reve"} · {c.account.externalId} · {labelFor(c.mode)}</option>)}
        <option value="">{tr("Connect another account")}</option>
      </select></label>
    </form>}
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
    {notice && <p role="status">{typeof notice === "string" ? labelFor(notice) :
      "property" in notice ? tr("Mapping confirmed for ") + notice.property + "." :
      labelFor(notice.method) + " · " + labelFor(notice.state)}</p>}
    {current ? <Account key={current.id + current.revision} account={current} properties={unitsFor(properties, current.mode === "production")} saving={saving} refresh={refresh}
      change={(body, message) => change({ ...body, connectionId: current.id, revision: current.revision }, message)} />
      : <>
        {unitsFor(properties, false).filter(p => directHomes[p.id] && !connections.some(c => c.account.channel === "direct" && c.account.externalId === directHomes[p.id])).map(p =>
          <details key={p.id}>
            <summary>{tr("Direct stays at")} {p.name}</summary>
            <form className="task-form" onSubmit={event => {
              const get = fields(event);
              change({ action: "publish_direct", propertyId: p.id, unitId: get("unitId") },
                "Direct demo requests enabled. Review requests on the property calendar.");
            }}>
              <p>{tr("Publish simulated availability and nightly prices for this demo home. Guests can hold dates for 15 minutes. Decisions start in manual mode.")}</p>
              {p.units.length ? <label>{tr("Shared unit")}<select name="unitId" defaultValue="" required>
                <option value="" disabled>{tr("Choose a unit")}</option>
                {p.units.map(u => <option key={u.id} value={u.id}>{u.name}</option>)}
              </select></label> : <p>{tr("This creates one whole-property unit.")}</p>}
              <button disabled={saving}>{tr("Enable direct demo requests")}</button>
            </form>
          </details>)}
        <form className="task-form" onSubmit={event => {
        const get = fields(event);
        change({ action: "connect", mode: get("mode"), account: { channel: get("channel"), externalId: get("externalId") },
          method: get("method") }, production ? "Production account connected. Confirm a listing and configure each source." : "Simulated account connected. Add a listing to review its property.");
      }}>
        <label>{tr("Account mode")}<select name="mode" value={production ? "production" : "synthetic"}
          onChange={e => setProduction(e.target.value === "production")}>
          <option value="synthetic">{tr("Synthetic · test data")}</option>
          <option value="production">{tr("Production · authorized sources")}</option>
        </select></label>
        {production && <p>{tr("Start with an approved free calendar or verified email route. Add the other after connecting. Paid services stay off.")}</p>}
        <label>{tr("Channel")}<select name="channel">{Object.entries(channels).map(([id, label]) => <option key={id} value={id}>{label}</option>)}</select></label>
        <label>{production ? tr("Channel account ID") : tr("Sample account ID")}<input key={String(production)} name="externalId" required maxLength={160}/></label>
        <label>{tr("Initial method")}<select key={String(production)} name="method" defaultValue={production ? "calendar" : "api"}>{Object.entries(methods).filter(([id]) => !production || id !== "api").map(([id, label]) => <option key={id} value={id}>{labelFor(label)}</option>)}</select></label>
        <button disabled={saving}>{production ? tr("Connect production account") : tr("Connect simulated account")}</button>
      </form></>}
  </>;
}

function Account({ account, properties, saving, change, refresh }: {
  refresh: () => void;
  account: Connection; properties: Property[]; saving: boolean; change: Change;
}) {
  if (account.account.channel === "direct") {
    const mapped = properties.filter(p => account.listings.some(l => l.propertyId === p.id));
    return <>
      {mapped.map(p => <section key={p.id}>
        <h2>{p.name} {tr("· Direct stays")}</h2>
        {account.mode === "production" ?
          <p>{tr("Direct Reve · Production. Pause or unlist in Property listings to close new sales. Existing guests keep their trips and messages.")}</p> :
          <p>{tr("Use Property listings to pause or unlist new sales. Keep the simulator on to manage existing trips.")}</p>}
        <Link to={"/workspace/properties/" + p.id + "/reservations"}>{tr("Review requests")}</Link>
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
    <section className="task-form-width" style={{ overflowWrap: "anywhere" }}>
      <h2>{tr("Set up")} {channels[account.account.channel]}</h2>
      <p>{account.account.externalId} · {labelFor(account.mode)} {tr("· Free sources run independently. Beds24 requires separate Admin approval.")}</p>
      <ol>
        <li><a href="#booking-methods">{tr("Check permissions")}</a> {tr("for each source. Calendar and email work independently.")}</li>
        <li><a href="#booking-mappings">{tr("Verify listings and units")}</a> · {account.listings.filter(l => l.state === "confirmed").length} {tr("of")} {account.listings.length} {tr("confirmed.")} {account.waiting.length > 0 && <strong>{tr("Evidence awaiting review.")}</strong>}</li>
        <li><a href={active.some(m => m.method === "email") ? "#booking-email" : "#booking-methods"}>{tr("Test forwarding")}</a> {tr("and")} <a href={active.some(m => m.method === "calendar") ? "#booking-calendars" : "#booking-methods"}>{tr("validate each calendar")}</a>.</li>
        <li><a href="#booking-sync">{tr("Compare the first imports")}</a> {tr("with occupied nights on the channel before opening dates.")}</li>
      </ol>
      {account.listings.filter(l => l.state === "confirmed").map(l => {
        const property = properties.find(p => p.id === l.propertyId);
        return <p key={l.key}><strong>{property?.name} · {property?.units.find(u => u.id === l.unitId)?.name} · {l.listingId} / {l.externalUnitId}</strong><br/>
          {tr("First valid calendar ·")} {l.firstCalendar ? new Date(l.firstCalendar).toLocaleString(locale()) : tr("No import yet")}<br/>
          {tr("First linked email ·")} {l.firstEmail ? new Date(l.firstEmail).toLocaleString(locale()) : tr("No reservation yet")}
        </p>;
      })}
      <button className="secondary" disabled={saving} onClick={refresh}>{tr("Refresh setup")}</button>
      <details><summary>{tr("Check IDs in the host dashboard")}</summary>
        {production && <a href={account.setup.dashboard} target="_blank" rel="noreferrer">{tr("Open")} {channels[account.account.channel]} {tr("in another tab")}</a>}
        <p>{tr("Compare the account, listing and physical unit IDs. Copy only those IDs into Listings and units. Keep login details on the provider site.")}</p>
        <p>{tr("Automatic browser access requires written provider permission for each action and separate Owner authorization. The production import reads only an approved offline listing report.")}</p>
      </details>
    </section>
    <section>
      <h2 id="booking-methods">{tr("Connection methods")}</h2>
      {production && <p><strong>{tr("Production · approved sources only.")}</strong> {tr("Calendar and verified email run independently once configured. The optional API needs a free approved adapter. Check external availability before accepting a booking.")}</p>}
      <ul className="template-list">{Object.entries(methods).map(([method, label]) => {
        const access = account.methods.find(m => m.method === method);
        const enabled = access && !access.revoked;
        const supported = account.setup.available.includes(method);
        return <li key={method}>
          <div><strong>{labelFor(label)}</strong> · {access?.health ? labelFor(access.health) : (supported ? tr("Available · Free") : tr("Unavailable"))}
            {!supported && <p>{method === "api" ? tr("Optional. No approved free adapter for these mappings.") :
              method === "calendar" ? tr("Ask the operator to verify calendar access for this account.") : tr("Ask the operator to approve the sender and relay for this account.")}</p>}
            {production && method === "email" && access?.health === "operator approval missing" &&
              <p>{tr("Ask the operator to approve the sender, forwarding domain and relay signing key. Then create a new forwarding address below.")}</p>}
            {access && <details><summary>{tr("Permissions")}</summary>
              {access.capabilities.map(cap => <p key={cap.operation}>
                {labelFor(permissions[cap.operation])} ({cap.requiredGrant}) · {cap.available ? tr("Allowed") : labelFor(cap.limitation ?? "")}
              </p>)}
            </details>}
          </div>
          <button disabled={saving || (!supported && !enabled)} className="secondary" onClick={() => change(
            { action: enabled ? "revoke" : "authorize", method },
            { method: label, state: enabled ? "revoked" : production ? "Enabled" : "Enabled in the simulator" },
          )}>{enabled ? tr("Revoke") : access ? tr("Reconnect") : tr("Add")} {labelFor(label)}</button>
        </li>;
      })}</ul>
    </section>
    <section>
      <h2 id="booking-mappings">{tr("Listings and units")}</h2>
      <p>{tr("New records wait for a confirmed mapping. Multiple listings can share one Reve unit. Reassigning a listing keeps past stays at their original property.")}</p>
      {production && active.filter(m => ["calendar","email"].includes(m.method)).map(m =>
        <button key={m.method} disabled={saving} className="secondary" onClick={() => change({ action: "discover", method: m.method },
          "Checked operator records. Verify pending IDs and review held evidence.")}>{tr("Check verified")} {labelFor(methods[m.method])} {tr("IDs")}</button>)}
      {account.waiting.map(row => {
        const item = account.listings.find(l => l.listingId === row.listingId && l.externalUnitId === row.externalUnitId);
        return <form className="task-form" key={JSON.stringify([row.method,row.listingId,row.externalUnitId])} onSubmit={event => {
          const get = fields(event);
          if (item) change({ action: "replay_mapping", key: item.key, unitId: item.unitId, propertyId: item.propertyId, method: row.method },
            "Checked held evidence. If records remain, check permissions and source history before retrying.");
          else change({ action: "identify", method: row.method, listingId: row.listingId, externalUnitId: row.externalUnitId,
            propertyId: get("propertyId"), title: row.listingId, unitName: row.externalUnitId }, "Check the physical unit before confirming.");
        }}>
          <strong>{labelFor(methods[row.method] ?? row.method)} · {row.listingId} / {row.externalUnitId} · {row.count} {tr("waiting for review or replay")}</strong>
          {!item && <label>{tr("Property to review")}<select name="propertyId" required defaultValue="">
            <option value="" disabled>{tr("Choose a property")}</option>
            {properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select></label>}
          {item && item.state !== "confirmed" ? <p>{tr("Resolve the assignment below first.")}</p> :
            <button disabled={saving}>{item ? tr("Replay held evidence") : tr("Review discovered IDs")}</button>}
        </form>;
      })}
      {account.listings.map(item => <Mapping key={item.key} item={item} account={account} properties={properties} change={change} saving={saving}/>)}
      {active.length ? <details open={!account.listings.length}>
        <summary>{tr("Add or update a")} {production ? tr("production") : tr("simulated")} {tr("listing")}</summary>
        <form className="task-form" onSubmit={event => {
          const get = fields(event);
          change({ action: catalog ? "import" : "identify", method: (catalog ?? active[0]).method,
            propertyId: get("propertyId"), listingId: get("listingId"), externalUnitId: get("externalUnitId"),
            title: get("title"), unitName: get("unitName"), amenities: get("amenities").split(",").map(a => a.trim()).filter(Boolean),
          }, "Listing saved. Review the property and unit below.");
        }}>
          {!catalog && <p>{tr("This connection cannot retrieve listings. Enter known identifiers manually.")}</p>}
          <label>{tr("Suggested property")}<select name="propertyId">{properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
          <label>{tr("Channel listing ID")}<input name="listingId" required maxLength={160}/></label>
          <label>{tr("Listing name")}<input name="title" required maxLength={160}/></label>
          <label>{tr("Channel unit ID")}<input name="externalUnitId" required maxLength={160}/></label>
          <label>{tr("Channel unit name")}<input name="unitName" required maxLength={160}/></label>
          <label>{tr("Amenities, separated by commas")}<input name="amenities" maxLength={1000}/></label>
          <button disabled={saving}>{tr("Save listing for review")}</button>
        </form>
      </details> : <p>{tr("Reconnect a method to add listings.")}</p>}
    </section>
    {active.some(m => m.method === "email") && <BookingEmail connection={account.id} production={production} />}
    {active.some(m => m.method === "calendar") && <BookingCalendars connection={account.id} />}
    {production ? <ListingExport connection={account.id} /> : <BrowserPanel connection={account.id} />}
    <BookingSync connection={account.id} active={active.map(m => m.method)} methods={{...methods,channel_manager:"Beds24",browser:"Owner browser"}} />
    {production && account.hostGuide && account.listings.filter(l => l.state === "confirmed").map(l => {
      const p = properties.find(p => p.id === l.propertyId);
      return <Beds24 key={l.mappingId} connection={account.id} mapping={l.mappingId} property={l.propertyId}
        label={[p?.name, p?.units.find(u => u.id === l.unitId)?.name, l.listingId + " / " + l.externalUnitId].join(" · ")} />;
    })}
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
    {account.methods.some(m => !m.revoked) && <section>
      <button className="secondary" disabled={saving} onClick={() => {
        if (window.confirm(tr("Revoke all methods for this") + " " + labelFor(account.mode) + " " + tr("account? The existing mappings will be kept."))) {
          change({ action: "disconnect" }, "All methods disconnected. Mappings retained.");
        }
      }}>{tr("Disconnect account")}</button>
    </section>}
  </>;
}

function Mapping({ item, properties, saving, change, account }: {
  account: Connection; item: Listing; properties: Property[]; saving: boolean; change: Change;
}) {
  const current = properties.find(p => p.id === item.propertyId);
  const [propertyId, setProperty] = useState(item.reviewPropertyId);
  const property = properties.find(p => p.id === propertyId)!;
  const [unitId, setUnit] = useState(property.units.length ? "" : "new");
  const api = useApi();
  const review = useSave();
  const [preview, setPreview] = useState<Preview>();
  const [newUnit, setNewUnit] = useState("");
  const moving = current && unitId !== item.unitId;
  return <form className="task-form" onChange={() => setPreview(undefined)} onSubmit={event => {
    event.preventDefault();
    const target = { key: item.key, propertyId, unitId: unitId === "new" ? "" : unitId, newUnit: unitId === "new" ? newUnit.trim() : "" };
    if (moving && !preview) {
      void review.save(async () => {
        const result = await api<Directory>(path, {method:"POST", body: { action: "preview", ...target, connectionId: account.id, revision: account.revision }});
        setPreview(result.preview);
      });
    } else {
      change({ action: "confirm", ...target, previewId: preview?.id }, { property: property.name });
      setPreview(undefined);
    }
  }}>
    <fieldset disabled={saving || review.saving} style={{ overflowWrap: "anywhere" }}>
      <legend><strong>{item.title} · {item.unitName}</strong></legend>
      <p>{tr("Listing")} {item.listingId} {tr("· Unit")} {item.externalUnitId}<br/>{item.amenities.join(", ")}</p>
      {current && <p>{tr("Mapped to")} {current.name} · {current.units.find(u => u.id === item.unitId)?.name}</p>}
      {item.gaps?.length && <p role="alert">{tr("Ask the operator to verify")} {new Intl.ListFormat(locale()).format(item.gaps.map(g => labelFor(methods[g] ?? g)))} {tr("access for mapping")} {item.mappingId} {tr("before retrying.")}</p>}
      {item.matched && item.state === "confirmed" && <p>{tr("Matched automatically from the verified channel, account, listing and unit IDs. Capacity is unchanged.")}</p>}
      {item.state === "pending" && <p>{tr("Check the physical unit. A similar title or address cannot confirm a match.")}</p>}
      {item.check && <p className="error" role="alert">{labelFor(item.check)}</p>}
      {item.state === "conflict" && <p role="alert" className="error">{tr("Conflicting assignment. Verify this listing before processing new records.")}</p>}
      <details open={item.state !== "confirmed"}>
        <summary>{item.state === "confirmed" ? tr("Reassign unit") : tr("Pending confirmation")}</summary>
        <label>{tr("Reve property")}<select value={propertyId} onChange={event => {
          setProperty(event.target.value);
          setUnit(properties.find(p => p.id === event.target.value)?.units.length ? "" : "new");
        }}>{properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
        <label>{tr("Reve unit")}<select required value={unitId} onChange={event => setUnit(event.target.value)}>
          <option value="" disabled>{tr("Choose a unit")}</option>
          {property.units.map(u => <option key={u.id} value={u.id}>{u.name}</option>)}
          <option value="new">{tr("Create a new unit")}</option>
        </select></label>
        {unitId === "new" && <label>{tr("New unit name")}<input name="newUnit" required maxLength={160} value={newUnit} onChange={e => setNewUnit(e.target.value)}/></label>}
        {account.account.channel === "booking.com" && <p>{tr("Check quantity in the Extranet. Resolve pooled rooms to a single physical allocation before confirming.")}</p>}
        {review.error && <p className="error" role="alert">{labelFor(review.error)}</p>}
        {moving && preview && <div role="status">
          <strong>{current.name} → {property.name} · {unitId === "new" ? newUnit : property.units.find(u => u.id === unitId)?.name}</strong>
          <p>{unitId === "new" ? tr("Creates one physical unit.") : tr("Reuses inventory without adding capacity.")} {tr("Prior stays and guest history remain at the original unit. Old calendar links, browser access and webhook keys stop. Verify permissions again and reconcile both units.")}</p>
          <p>{preview.dates.length ? tr("Protect these dates on the destination until resolved or checked out") : tr("No open dates from this listing.")}</p>
          {preview.dates.map(date => <p key={date}>{date}</p>)}
        </div>}
        <div className="work-actions"><button>{moving ? preview ? tr("Confirm reassignment") : tr("Preview reassignment") : tr("Confirm mapping")}</button></div>
      </details>
    </fieldset>
  </form>;
}
