import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { useApi } from "./api";
import { RecordView } from "./records";
import { useSave } from "./scheduling";

type Listing = { guestService?:string[]; key: string; listingId: string; externalUnitId: string; propertyId: string; unitId: string; label: string };
type Feature = { number: number; name: string; instruction: string; destination: string; operations: string[]; fields: string[] | null };
type Action = { bridge?:boolean; id: string; feature: number; fields: Record<string,string>; prepared: string; started: string | null;
  checked: string | null; outcome: string; receipt: string };
type Room = { accommodationId:string; roomId:string; capacity:number; reservationFormat:string; messaging_api_rtb_enabled:boolean;
  ratePlans:{id:string; occupancy:string; currency:string}[] | null; connections:string[] | null };
type Rental = { owner:boolean; calendar:boolean; inbox:boolean; manager:boolean; manual:string[] | null };
type Damage = { arrangement:string; limitMinor:number; currency:string; checkout:string; deadline:string; filing:boolean };
type Lodging = { roomTypeId:string; calendar:boolean; manual:string[] | null; changes:string[] | null;
  ratePlans:{id:string; occupancy:string; currency:string; pricingModel:string}[] | null };
type Agoda = { mapped:boolean; messaging:boolean; manual:string[] | null; ratePlans:{id:string; currency:string}[] | null };
type Night = {night:string; rooms:number; bookings:number; remaining:number; unassigned:number; oversold:boolean};
type View = { inboxPolicy?:boolean; agoda?:Agoda; nights?:Night[]; lodging?:Lodging; rental?:Rental; damage?:Record<string,Damage>; room?:Room; requirements?:Record<string,{approval:string;next:string}>; mapping: string; features: Feature[]; methods: Record<string,string[]>; approval: boolean; history: Action[];
  stays: { reference: string; arrival: string; departure: string; state: string }[];
  threads: { id:string; writable?:boolean; files?:boolean; stage?:string; thread: string; reference: string; state: string; messages: string[] }[] };

const labels: Record<string,string> = {
  status:"Stay status", title:"Listing title", summary:"Details", locale:"Language", amenities:"Amenities", media:"Approved file reference",
  licensed:"I checked media rights", field:"Listing field", before:"Current channel value", after:"Proposed value",
  content:"Required content is complete", amount:"Amount", currency:"Currency", arrival:"First night", departure:"Departure (excluded)",
  checked:"I checked availability", sales:"Requested sales state", reason:"Reason", inventory:"Inventory action",
  component:"Fee component", basis:"Fee basis", minimum:"Minimum nights", checkin:"Arrivals", checkout:"Departures",
  requestChecked:"I checked this booking request in the Vrbo inbox", request:"Provider request ID", deadline:"Deadline (your local time)", decision:"Proposed decision", reference:"Confirmation code",
  thread:"Guest thread", draft:"Draft text", type:"File type", private:"I checked privacy and recipient",
  review:"Review ID", rights:"I checked publication rights", case:"Case reference", eligibility:"Eligibility and evidence",
  evidence:"Authorized evidence reference", quantity:"Remaining rooms (0 to block, 1 to release)",
  ratePlan:"Rate plan ID", occupancy:"Occupancy", roomType:"Room type ID", pricingModel:"Pricing model",
};
const choices: Record<string,string[]> = {
  currency:["USD","DOP"], sales:["pause","resume"], inventory:["block","release"], checkin:["allowed","closed"],
  checkout:["allowed","closed"], decision:["accept","decline","create"], status:["active","no_show","completed"], type:["JPEG","PNG","PDF"],
};
function field(name: string, view: View) {
  const label = labels[name];
  if (["requestChecked","checked","private","rights","content","licensed"].includes(name)) return <label key={name}>
    <input name={name} type="checkbox" required value="yes" /> {label}</label>;
  if (name === "roomType" && view.lodging?.roomTypeId) return <label key={name}>{label}
    <input name={name} value={view.lodging.roomTypeId} readOnly/></label>;
  if (name === "ratePlan" && view.agoda?.ratePlans?.length) return <label key={name}>{label}
    <select name={name} required defaultValue=""><option value="" disabled>Choose a plan…</option>
      {view.agoda.ratePlans.map(p => <option key={p.id} value={p.id}>{p.id} · {p.currency}</option>)}
    </select></label>;
  if (name === "ratePlan" && view.room?.ratePlans?.length) return <label key={name}>{label}
    <select name={name} required defaultValue=""><option value="" disabled>Choose a plan…</option>
      {view.room.ratePlans.map(p => <option key={p.id} value={p.id}>{p.id} · {p.occupancy} · {p.currency}</option>)}
    </select></label>;
  if (name === "thread" || name === "reference" || choices[name]) {
    const options = name === "thread" ? view.threads.map(t => [t.thread, t.thread + (t.reference ? " · " + t.reference : " · inquiry")])
      : name === "reference" ? view.stays.map(s => [s.reference, [s.reference,s.arrival,s.departure,s.state].join(" · ")])
      : choices[name].map(s => [s,s]);
    return <label key={name}>{label}<select name={name} required defaultValue="">
      <option disabled value="">{options.length ? "Choose…" : "No matching record. Check the source first."}</option>
      {options.map(([value,text]) => <option key={value} value={value}>{text}</option>)}
    </select></label>;
  }
  const type = ["arrival","departure"].includes(name) ? "date" : name === "deadline" ? "datetime-local" :
    ["amount","minimum","quantity"].includes(name) ? "number" : "text";
  return <label key={name}>{label}{["summary","draft","eligibility","reason","before","after","amenities","evidence"].includes(name)
    ? <textarea name={name} required maxLength={4000} rows={3}/>
    : <input name={name} required type={type} maxLength={160} step={name === "amount" ? "0.01" : undefined}
      min={name === "amount" ? "0.01" : name === "minimum" ? "1" : undefined}/>}</label>;
}

function PreparationFields({view,fields}: {view:View; fields:string[]}) {
  const [decision,setDecision] = useState("");
  const [planKey,setPlanKey] = useState("");
  const plans = fields.includes("ratePlan") && view.lodging?.ratePlans;
  if (plans && plans.length) {
    const options = plans.map(p => ({...p, key:[p.id,p.pricingModel,p.occupancy,p.currency].join(" · ")}));
    const plan = options.find(p => p.key === planKey);
    return <>
      <label>Rate plan<select required value={plan?.key || ""} onChange={e => setPlanKey(e.target.value)}>
        <option value="" disabled>Choose a plan…</option>
        {options.map(p => <option key={p.key} value={p.key}>{p.key}</option>)}
      </select></label>
      <input type="hidden" readOnly name="ratePlan" value={plan?.id || ""}/>
      <input type="hidden" readOnly name="pricingModel" value={plan?.pricingModel || ""}/>
      <input type="hidden" readOnly name="occupancy" value={plan?.occupancy || ""}/>
      <input type="hidden" readOnly name="currency" value={plan?.currency || ""}/>
      {fields.filter(n => !["ratePlan","pricingModel","occupancy","currency"].includes(n)).map(n => field(n,view))}
    </>;
  }
  if (view.rental && fields.includes("requestChecked")) return <>
    <label>{labels.decision}<select name="decision" required value={decision} onChange={e => setDecision(e.target.value)}>
      <option value="" disabled>Choose…</option>
      {choices.decision.map(value => <option key={value}>{value}</option>)}
    </select></label>
    <label>{decision === "create" ? "Creation reference" : labels.request}<input name="request" required maxLength={160}/></label>
    {fields.filter(n => n !== "request" && n !== "decision" && !(n === "requestChecked" && decision === "create")).map(n => field(n,view))}
  </>;
  return fields.map(name => field(name,view));
}

function DamageFields({view,fields,saving}: {view:View; fields:string[]; saving:boolean}) {
  const [reference,setReference] = useState("");
  const d = view.damage?.[reference];
  return <>
    <label>Vrbo reservation ID<select name="reference" value={reference} required onChange={e => setReference(e.target.value)}>
      <option disabled value="">Choose a rental…</option>
      {view.stays.map(s => <option key={s.reference} value={s.reference}>{s.reference} · {s.departure} · {s.state}</option>)}
    </select></label>
    {reference && (d ? <>
      <p>{d.arrangement} · Limit {(d.limitMinor/100).toFixed(2)} {d.currency} · Checkout {d.checkout}</p>
      <p>{d.filing ? "Filing rights checked" : "Filing rights unavailable"} · Verify checkout and file within 14 days or the earlier provider deadline.</p>
      <label>Verified filing deadline<input name="deadline" readOnly value={d.deadline}/></label>
    </> : <p role="alert">No verified deposit terms for this reservation. Check the arrangement and deadline with the owner in Vrbo.</p>)}
    {fields.filter(name => name !== "reference" && name !== "deadline").map(name => field(name,view))}
    <button disabled={saving || !d?.deadline}>Save preparation</button>
  </>;
}

export function BookingHost({ connection, provider, listings, production, refreshCalendar }: {
  refreshCalendar?: () => Promise<void>;
  connection: string; provider: string; listings: Listing[]; production: boolean;
}) {
  const [key,select] = useState(listings[0]?.key);
  const listing = listings.find(l => l.key === key);
  if (!listing) return null;
  const { propertyId, unitId } = listing;
  const path = "/booking/accounts/" + connection + "/host?" + new URLSearchParams({propertyId,unitId,listingKey:key});
  return <section>
    {!refreshCalendar && <h2>{provider} host guide</h2>}
    <div className="task-form"><label>Mapped listing<select value={key} onChange={e => select(e.target.value)}>
      {listings.map(l => <option key={l.key} value={l.key}>{l.label} · {l.listingId} / {l.externalUnitId}</option>)}
    </select></label></div>
    <RecordView<View> path={path} key={path}>{initial =>
      <Guide {...{initial, path, listing, provider, production, refreshCalendar}}/>
    }</RecordView>
  </section>;
}

function Guide({initial,path,listing,provider,production,refreshCalendar}: {
  refreshCalendar?: () => Promise<void>;
  initial: View; path: string; listing: Listing; provider: string; production: boolean;
}) {
  const api = useApi();
  const [view,setView] = useState(initial);
  const [number,choose] = useState(refreshCalendar ? 18 : 5);
  const [id,setID] = useState(() => crypto.randomUUID());
  const [notice,setNotice] = useState("");
  const [night,setNight] = useState(initial.nights?.[0]?.night || "");
  const {save,saving,error} = useSave();
  const f = view.features[number-1];
  const service = production && number >= 29 && number <= 33;
  const act = (action: string, body: object, success: string) => {
    setNotice("");
    void save(async () => {
      const next = await api<View>(night ? path+"&night="+encodeURIComponent(night) : path, action === "refresh" ? {} : {method:"POST",body:{action,feature:number,mapping:view.mapping,...body}});
      setView(next);
      if (refreshCalendar) await refreshCalendar();
      if (action === "prepare") setID(crypto.randomUUID());
      setNotice(success);
    });
  };
  const values = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const data = Object.fromEntries(new FormData(e.currentTarget)) as Record<string,string>;
    if (data.deadline && !(view.rental && number === 32)) data.deadline = new Date(data.deadline).toISOString();
    return data;
  };
  const partner = view.agoda ? "Agoda YCS" : "Partner Central";
  const permission = view.agoda || view.rental || view.lodging;
  const write = number === 14 && view.agoda ? "availability.block" : number === 15 ? "rate.update" : number === 25 ? "message.send" : "";
  const status = (view.lodging || view.agoda) && view.methods["operation.status"]?.includes("api");
  const dispatch = !(number === 25 && view.inboxPolicy) && status && write && view.methods[write]?.includes("api");
  const pending = view.history.filter(a => a.started && !a.checked && (!refreshCalendar || a.feature >= 18 && a.feature <= 21));
  const history = view.history.filter(a => a.feature === number);
  const threadTask = f.fields?.includes("thread");
  const canPrepare = (thread?:string) => !pending.some(a => a.fields.thread === thread &&
    (a.feature === number || thread && [25,26,27].includes(number) && [25,26,27].includes(a.feature)));
  const available = threadTask ? {...view, threads:view.threads.filter(t => canPrepare(t.thread) && (!view.agoda || number !== 26 || t.files))} : view;
  const showForm = threadTask ? available.threads.length > 0 : canPrepare();
  const destination = <a href={f.destination} target="_blank" rel="noopener noreferrer">
    {number === 22 ? "Guest trips link" : "Open " + provider + " in a new tab"}</a>;
  return <>
    <p>{view.agoda || view.lodging ? "Production · review each " + provider + " permission" : production ? "Production · authorized reads" : "Synthetic · sample data only"} · Preparations stay in Reve until you act.
      {" "}No automated site actions or paid services. Keep private details out of drafts.</p>
    {view.approval && <p role="alert" className="error">Admin approval required for this unit. Instant bookings remain possible until closure is verified.</p>}
    {!refreshCalendar && <p><Link to={"/workspace/properties/"+listing.propertyId+"/reservations?unit="+listing.unitId}>Property calendar and closures</Link></p>}
    {view.agoda && <details open={[2,13,14,15,17,19,23,24,25,26,27].includes(number)}>
      <summary>Agoda property {listing.listingId} · Room {listing.externalUnitId}</summary>
      {!view.agoda.mapped && <p role="alert">Confirm this room and property in Agoda YCS before enabling access.</p>}
      <p>Rate plans · {view.agoda.ratePlans?.map(p => p.id+" · "+p.currency).join(", ") || "Check plans and currency in Agoda YCS"}</p>
      <p>Booking retrieval · {view.methods["reservation.read"]?.join(", ") || "Check bookings in Agoda YCS"}</p>
      <p>Room calendar · {view.methods["availability.read"]?.includes("calendar") ? "Connected" : "Verify availability in Agoda YCS"}</p>
      <p>Messaging · {view.agoda.messaging && view.methods["message.read"] ? "Enrolled. Check each conversation." : "Unavailable. Continue in Agoda YCS."}</p>
    </details>}
    {view.lodging && <details open={[2,13,14,15,17,19].includes(number)}>
      <summary>Expedia property {listing.listingId} · Allocation {listing.externalUnitId}</summary>
      <p>Room type · {view.lodging.roomTypeId || "Resolve the allocation in Partner Central"}</p>
      <p>Rate plans · {view.lodging.ratePlans?.map(p => [p.id,p.pricingModel,p.occupancy,p.currency].join(" · ")).join(", ") || "Verify rates and pricing models in Partner Central"}</p>
      <p>{view.lodging.calendar ? "Calendar sharing authorized" : "Check calendar eligibility in Partner Central"}</p>
      <p>API imports · {view.methods["reservation.read"]?.includes("api") ? view.lodging.changes?.join(", ") : "Unavailable. Check verified notices and Partner Central."}</p>
    </details>}
    {view.rental && <details open={number === 2 || number === 18 || number === 32}>
      <summary>Vrbo listing {listing.listingId} · Rental unit {listing.externalUnitId}</summary>
      <p>{view.rental.owner ? "Rental owner verified" : "Check rental owner access"} · {view.rental.calendar ? "Calendar sharing authorized" : "Verify calendar sharing"}</p>
      <p>{view.rental.inbox ? "Inbox access verified" : "Verify inbox access"} · {view.rental.manager ? "Manager linked. Check each permission." : "No verified integrated manager"}</p>
    </details>}
    {view.room && <details open={number === 2 || number === 19}>
      <summary>Accommodation {listing.listingId} · Room {listing.externalUnitId}</summary>
      <p>{view.room.capacity === 1 ? "One independently mapped room" : "Verify room capacity and calendar eligibility in the Extranet."}</p>
      <p>Connection types · {view.room.connections?.join(", ") || "Check the Extranet"}</p>
      <p>Reservation format · {view.room.reservationFormat || "No verified API format"}</p>
      <p>Rate plans · {view.room.ratePlans?.map(p => [p.id,p.occupancy,p.currency].join(" · ")).join(", ") || "Check plans, occupancy and currency in the Extranet."}</p>
    </details>}
    {pending.length > 0 && <p role="status">Check status before repeating an action. {pending.map(a =>
      <button key={a.id} className="secondary" disabled={saving} onClick={() => choose(a.feature)}>{view.features[a.feature-1].name}</button>)}</p>}
    <div className="task-form">
      <label>Host task<select disabled={saving} value={number} onChange={e => {choose(Number(e.target.value));setNotice("");}}>
        {view.features.filter(item => !refreshCalendar || item.number >= 18 && item.number <= 21).map(item => <option key={item.number} value={item.number}>{item.number}. {item.name}</option>)}
      </select></label>
      <p>{f.instruction}</p>
      <details><summary>Permissions for this listing</summary>
        {f.operations.map(op => <p key={op}>{op} · {view.methods[op]?.join(", ") || "Remote route unavailable"}
          {service && (listing.guestService?.includes(op) ? " · Manual permission checked" : " · Manual access unavailable")}
          {!service && permission && f.fields && op !== "operation.status" && (permission.manual?.includes(op) ? " · Manual permission checked" : " · Verify manual permission with the owner")}
          {!view.methods[op]?.length && view.requirements?.[op] && <> · {view.requirements[op].approval}. {view.requirements[op].next}</>}
        </p>)}
        <p>Provider program, host consent and each operation scope require separate approval. Manual checks never grant automation.</p>
      </details>
      <button className="secondary" disabled={saving} onClick={() => act("refresh",{},"Status refreshed.")}>Refresh status</button>
    </div>
    {error && <p role="alert" className="error">{error}</p>}
    {notice && <p role="status">{notice}</p>}
    {!f.fields && production && <p>{destination}</p>}
    {(view.lodging || view.agoda) && f.fields && <p>Check restricted actions with the authorized owner in {partner}. {pending.some(a => a.feature === number) ? null : destination}</p>}
    {service && <p>Check the assignment, deadline and any earlier receipt in {" "}
      <Link to={"/workspace/guest-" + (number <= 30 ? "reviews" : "cases") + "?mapping=" + view.mapping}>
        {number <= 30 ? "Guest reviews" : "Guest cases"}
      </Link>. Only that workspace can record a new response or claim.</p>}
    {number >= 34 && <p>Check statement permissions before entering provider amounts in {" "}
      <Link to="/workspace/booking-accounting">Booking accounting</Link>. Settlement is simulated.</p>}
    {number === 5 && <details>
      <summary>Link an anonymous calendar block</summary>
      <p>Check the exact event UID against the host record. A name or matching dates alone cannot establish a link.</p>
      <form className="task-form" onSubmit={e => act("link",values(e),"Calendar linked. Run Reconcile now.")}>
        {field("reference",view)}
        <label>Calendar event UID<input name="uid" required maxLength={160}/></label>
        <label>Confirm channel listing ID<input name="listing" required maxLength={160}/></label>
        <label>Host verification reference<input name="receipt" required maxLength={160}/></label>
        <button disabled={saving}>Verify and link</button>
      </form>
    </details>}
    {(view.lodging || view.agoda) && (number === 13 || number === 14) && <>
      <form className="task-form" onSubmit={e => {e.preventDefault();act("refresh",{},"Nightly availability updated.");}}>
        <label>First night to compare<input type="date" required value={night} onChange={e => setNight(e.target.value)}/></label>
        <button disabled={saving}>Compare 14 nights</button>
      </form>
      <p>Local inventory includes holds, maintenance and disputed nights. Verify the count in {partner} before reopening sales.</p>
      {!view.nights?.length && <p>Confirm the room mapping first.</p>}
      {view.nights?.map(n => <p key={n.night}><strong>{n.night}</strong> · {n.remaining} of {n.rooms} available · {n.bookings} booked
        {n.unassigned > 0 && <strong> · {n.unassigned} unassigned</strong>}
        {n.oversold && <strong className="error"> · Oversold</strong>}
      </p>)}
    </>}
    {view.room && production && number >= 23 && number <= 27 && <p>
      {view.room.messaging_api_rtb_enabled ? "Request-to-book messaging checked. Verify the reply window and recipient."
        : "Pre-booking replies are held. Check the Extranet inbox before the request expires."} {destination}
    </p>}
    {number >= 23 && number <= 27 && <details open><summary>Guest history</summary>
      {!view.threads.length && <p>No permitted messages yet.</p>}
      {view.threads.map(t => <details key={t.thread}><summary>{t.thread} · {t.reference || t.stage || "Inquiry"} · {t.state || "No linked stay"}</summary>
        {production && <Link to={"/workspace/guest-inbox/" + t.id}>Open conversation in Guest inbox</Link>}
        {view.agoda && <p>{t.writable ? "Writable conversation" : "Read only"} · {t.files ? "Files eligible" : "Omit files"}</p>}
        {t.messages.map((m,i) => <p key={i}>{m}</p>)}
      </details>)}
    </details>}
    {!service && f.fields && showForm && <form key={number+id} className="task-form" onSubmit={e => {
      act("prepare",{id,fields:values(e)},"Saved locally. Review the details before starting.");
    }}>
      {view.rental && number === 32 ? <DamageFields view={view} fields={f.fields} saving={saving}/> : <PreparationFields fields={f.fields} view={available}/>}
      {!(view.rental && number === 32) && <button disabled={saving}>Save preparation</button>}
    </form>}
    {history.map(a => <details key={a.id} open={!a.checked}>
      <summary>{a.outcome || (a.started ? "Awaiting status check" : "Prepared locally")} · {new Date(a.prepared).toLocaleString()}</summary>
      {Object.entries(a.fields).map(([name,value]) => <p key={name}><strong>{name === "request" && a.fields.decision === "create" ? "Creation reference" : labels[name]}</strong> · {value}</p>)}
      {a.checked ? <p>{a.receipt} · {new Date(a.checked).toLocaleString()}</p> : a.started ? <>
        {a.bridge && status && <button disabled={saving} onClick={() => act("check",{id:a.id},"Check the result below. An outstanding action still needs verification.")}>Check API receipt</button>}
        <p>Check the exact listing and result. Do not repeat an uncertain change. {production && destination}</p>
        <form className="task-form" onSubmit={e => {
          const {outcome,...data} = values(e);
          act(outcome,{id:a.id,...data},"Status recorded. Verify any outstanding closure separately.");
        }}>
          <label>Confirm channel listing ID<input name="listing" required maxLength={160}/></label>
          <label>Receipt or checked status reference<input name="receipt" required maxLength={160}/></label>
          {view.agoda && <label>Confirm Agoda room ID<input name="allocation" required maxLength={160}/></label>}
          {view.lodging && <label>Confirm Expedia allocation ID<input name="allocation" required maxLength={160}/></label>}
          {((view.rental || view.lodging) && number >= 25 && number <= 27 || view.agoda && a.fields.thread) && <label>Confirm traveler thread ID<input name="thread" required maxLength={160}/></label>}
          {(number === 19 || a.fields.decision === "accept" || a.fields.decision === "create") && <label>Verified confirmation code<input name="reference" maxLength={160}/></label>}
          <label>Observed result<select name="outcome" required defaultValue=""><option disabled value="">Choose…</option>
            <option value="verified">Verified as prepared</option><option value="unchanged">Verified no change</option>
          </select></label>
          <button disabled={saving}>Record status</button>
        </form>
      </> : <div className="work-actions">
        {dispatch && (number === 15 || a.fields.inventory === "block" || view.threads.some(t => t.thread === a.fields.thread && t.state && (!view.agoda || t.writable))) &&
          <button disabled={saving} onClick={() => act("dispatch",{id:a.id},"Check the result below. Verify outstanding actions before retrying.")}>
            {number === 14 ? "Block room via API" : number === 15 ? "Send rate update via API" : "Send traveler reply via API"}
          </button>}
        {service ? null : production && (number === 18 && a.fields.decision !== "decline" || number === 20) ?
          <form className="task-form" onSubmit={e => act("start",{ id:a.id, ...values(e) },"Awaiting a status check. No action sent.")}>
            <label>Current channel total<input name="quote" type="number" required min="0.01" step="0.01" /></label>
            {field("currency",view)}
            <button disabled={saving}>Start manual check</button>
          </form> :
          <button disabled={saving} onClick={() => act("start",{id:a.id},"Awaiting a status check. No action sent.")}>Start manual check</button>}
        <button disabled={saving} className="secondary" onClick={() => act("discarded",{id:a.id},"Preparation discarded.")}>Discard</button>
      </div>}
    </details>)}
  </>;
}
