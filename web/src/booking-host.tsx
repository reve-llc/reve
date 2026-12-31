import { calendarDay, tr, labelFor, locale } from "./i18n";
import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { useApi } from "./api";
import { RecordView } from "./records";
import { methodLabel } from "./booking-policy";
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
// Host feedback names the invalid form field by its stable wire identifier.
// Keep submitted text, channel references and receipts out of this lookup.
function hostError(message: string) {
  const match = /^Check the (\w+) field, dates and any deadline\.$/.exec(message);
  if (!match || !Object.hasOwn(labels, match[1])) return labelFor(message);
  return tr("Check the {{field}} field, dates and any deadline.", { field: labelFor(labels[match[1]]) });
}

function instruction(feature: Feature) {
  const claim = /^Verify eligibility and amount\. File manually in the (.+) and save the provider case reference\.$/.exec(feature.instruction);
  if (!claim) return labelFor(feature.instruction);
  return tr("Verify eligibility and amount. File manually in the {{provider}} and save the provider case reference.", {
    provider: labelFor(claim[1]),
  });
}

function field(name: string, view: View) {
  const label = labelFor(labels[name]);
  if (["requestChecked","checked","private","rights","content","licensed"].includes(name)) return <label key={name}>
    <input name={name} type="checkbox" required value="yes" /> {label}</label>;
  if (name === "roomType" && view.lodging?.roomTypeId) return <label key={name}>{label}
    <input name={name} value={view.lodging.roomTypeId} readOnly/></label>;
  if (name === "ratePlan" && view.agoda?.ratePlans?.length) return <label key={name}>{label}
    <select name={name} required defaultValue=""><option value="" disabled>{tr("Choose a plan…")}</option>
      {view.agoda.ratePlans.map(p => <option key={p.id} value={p.id}>{p.id} · {p.currency}</option>)}
    </select></label>;
  if (name === "ratePlan" && view.room?.ratePlans?.length) return <label key={name}>{label}
    <select name={name} required defaultValue=""><option value="" disabled>{tr("Choose a plan…")}</option>
      {view.room.ratePlans.map(p => <option key={p.id} value={p.id}>{p.id} · {p.occupancy} · {p.currency}</option>)}
    </select></label>;
  if (name === "thread" || name === "reference" || choices[name]) {
    const options = name === "thread" ? view.threads.map(t => [t.thread, t.thread + " · " + (t.reference || tr("Inquiry"))])
      : name === "reference" ? view.stays.map(s => [s.reference, [s.reference,calendarDay(s.arrival),calendarDay(s.departure),labelFor(s.state)].join(" · ")])
      : choices[name].map(s => [s, labelFor(s)]);
    return <label key={name}>{label}<select name={name} required defaultValue="">
      <option disabled value="">{options.length ? tr("Choose…") : tr("No matching record. Check the source first.")}</option>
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
      <label>{tr("Rate plan")}<select required value={plan?.key || ""} onChange={e => setPlanKey(e.target.value)}>
        <option value="" disabled>{tr("Choose a plan…")}</option>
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
      <option value="" disabled>{tr("Choose…")}</option>
      {choices.decision.map(value => <option key={value} value={value}>{labelFor(value)}</option>)}
    </select></label>
    <label>{decision === "create" ? tr("Creation reference") : labels.request}<input name="request" required maxLength={160}/></label>
    {fields.filter(n => n !== "request" && n !== "decision" && !(n === "requestChecked" && decision === "create")).map(n => field(n,view))}
  </>;
  return fields.map(name => field(name,view));
}

function DamageFields({view,fields,saving}: {view:View; fields:string[]; saving:boolean}) {
  const [reference,setReference] = useState("");
  const d = view.damage?.[reference];
  return <>
    <label>{tr("Vrbo reservation ID")}<select name="reference" value={reference} required onChange={e => setReference(e.target.value)}>
      <option disabled value="">{tr("Choose a rental…")}</option>
      {view.stays.map(s => <option key={s.reference} value={s.reference}>{s.reference} · {calendarDay(s.departure)} · {labelFor(s.state)}</option>)}
    </select></label>
    {reference && (d ? <>
      <p>{d.arrangement} {tr("· Limit")} {(d.limitMinor/100).toFixed(2)} {d.currency} {tr("· Checkout")} {d.checkout}</p>
      <p>{d.filing ? tr("Filing rights checked") : tr("Filing rights unavailable")} {tr("· Verify checkout and file within 14 days or the earlier provider deadline.")}</p>
      <label>{tr("Verified filing deadline")}<input name="deadline" readOnly value={d.deadline}/></label>
    </> : <p role="alert">{tr("No verified deposit terms for this reservation. Check the arrangement and deadline with the owner in Vrbo.")}</p>)}
    {fields.filter(name => name !== "reference" && name !== "deadline").map(name => field(name,view))}
    <button disabled={saving || !d?.deadline}>{tr("Save preparation")}</button>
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
    {!refreshCalendar && <h2>{provider} {tr("host guide")}</h2>}
    <div className="task-form"><label>{tr("Mapped listing")}<select value={key} onChange={e => select(e.target.value)}>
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
    {number === 22 ? tr("Guest trips link") : tr("Open") + " " + provider + " " + tr("in a new tab")}</a>;
  return <>
    <p>{view.agoda || view.lodging ? tr("Production · review each") + " " + provider + " " + tr("permission") : production ? tr("Production · authorized reads") : tr("Synthetic · sample data only")} {tr("· Preparations stay in Reve until you act.")}
      {" "}{tr("No automated site actions or paid services. Keep private details out of drafts.")}</p>
    {view.approval && <p role="alert" className="error">{tr("Admin approval required for this unit. Instant bookings remain possible until closure is verified.")}</p>}
    {!refreshCalendar && <p><Link to={"/workspace/properties/"+listing.propertyId+"/reservations?unit="+listing.unitId}>{tr("Property calendar and closures")}</Link></p>}
    {view.agoda && <details open={[2,13,14,15,17,19,23,24,25,26,27].includes(number)}>
      <summary>{tr("Agoda property")} {listing.listingId} {tr("· Room")} {listing.externalUnitId}</summary>
      {!view.agoda.mapped && <p role="alert">{tr("Confirm this room and property in Agoda YCS before enabling access.")}</p>}
      <p>{tr("Rate plans ·")} {view.agoda.ratePlans?.map(p => p.id+" · "+p.currency).join(", ") || tr("Check plans and currency in Agoda YCS")}</p>
      <p>{tr("Booking retrieval ·")} {view.methods["reservation.read"]?.map(methodLabel).join(", ") || tr("Check bookings in Agoda YCS")}</p>
      <p>{tr("Room calendar ·")} {view.methods["availability.read"]?.includes("calendar") ? tr("Connected") : tr("Verify availability in Agoda YCS")}</p>
      <p>{tr("Messaging ·")} {view.agoda.messaging && view.methods["message.read"] ? tr("Enrolled. Check each conversation.") : tr("Unavailable. Continue in Agoda YCS.")}</p>
    </details>}
    {view.lodging && <details open={[2,13,14,15,17,19].includes(number)}>
      <summary>{tr("Expedia property")} {listing.listingId} {tr("· Allocation")} {listing.externalUnitId}</summary>
      <p>{tr("Room type ·")} {view.lodging.roomTypeId || tr("Resolve the allocation in Partner Central")}</p>
      <p>{tr("Rate plans ·")} {view.lodging.ratePlans?.map(p => [p.id,p.pricingModel,p.occupancy,p.currency].join(" · ")).join(", ") || tr("Verify rates and pricing models in Partner Central")}</p>
      <p>{view.lodging.calendar ? tr("Calendar sharing authorized") : tr("Check calendar eligibility in Partner Central")}</p>
      <p>{tr("API imports ·")} {view.methods["reservation.read"]?.includes("api") ? view.lodging.changes?.join(", ") : tr("Unavailable. Check verified notices and Partner Central.")}</p>
    </details>}
    {view.rental && <details open={number === 2 || number === 18 || number === 32}>
      <summary>{tr("Vrbo listing")} {listing.listingId} {tr("· Rental unit")} {listing.externalUnitId}</summary>
      <p>{view.rental.owner ? tr("Rental owner verified") : tr("Check rental owner access")} · {view.rental.calendar ? tr("Calendar sharing authorized") : tr("Verify calendar sharing")}</p>
      <p>{view.rental.inbox ? tr("Inbox access verified") : tr("Verify inbox access")} · {view.rental.manager ? tr("Manager linked. Check each permission.") : tr("No verified integrated manager")}</p>
    </details>}
    {view.room && <details open={number === 2 || number === 19}>
      <summary>{tr("Accommodation")} {listing.listingId} {tr("· Room")} {listing.externalUnitId}</summary>
      <p>{view.room.capacity === 1 ? tr("One independently mapped room") : tr("Verify room capacity and calendar eligibility in the Extranet.")}</p>
      <p>{tr("Connection types ·")} {view.room.connections?.join(", ") || tr("Check the Extranet")}</p>
      <p>{tr("Reservation format ·")} {view.room.reservationFormat || tr("No verified API format")}</p>
      <p>{tr("Rate plans ·")} {view.room.ratePlans?.map(p => [p.id,p.occupancy,p.currency].join(" · ")).join(", ") || tr("Check plans, occupancy and currency in the Extranet.")}</p>
    </details>}
    {pending.length > 0 && <p role="status">{tr("Check status before repeating an action.")} {pending.map(a =>
      <button key={a.id} className="secondary" disabled={saving} onClick={() => choose(a.feature)}>{labelFor(view.features[a.feature-1].name)}</button>)}</p>}
    <div className="task-form">
      <label>{tr("Host task")}<select disabled={saving} value={number} onChange={e => {choose(Number(e.target.value));setNotice("");}}>
        {view.features.filter(item => !refreshCalendar || item.number >= 18 && item.number <= 21).map(item => <option key={item.number} value={item.number}>{item.number}. {labelFor(item.name)}</option>)}
      </select></label>
      <p>{instruction(f)}</p>
      <details><summary>{tr("Permissions for this listing")}</summary>
        {f.operations.map(op => <p key={op}>{op} · {view.methods[op]?.map(methodLabel).join(", ") || tr("Remote route unavailable")}
          {service && (listing.guestService?.includes(op) ? " " + tr("· Manual permission checked") : " " + tr("· Manual access unavailable"))}
          {!service && permission && f.fields && op !== "operation.status" && (permission.manual?.includes(op) ? " " + tr("· Manual permission checked") : " " + tr("· Verify manual permission with the owner"))}
          {!view.methods[op]?.length && view.requirements?.[op] && <> · {labelFor(view.requirements[op].approval)}. {labelFor(view.requirements[op].next)}</>}
        </p>)}
        <p>{tr("Provider program, host consent and each operation scope require separate approval. Manual checks never grant automation.")}</p>
      </details>
      <button className="secondary" disabled={saving} onClick={() => act("refresh",{},"Status refreshed.")}>{tr("Refresh status")}</button>
    </div>
    {error && <p role="alert" className="error">{hostError(error)}</p>}
    {notice && <p role="status">{labelFor(notice)}</p>}
    {!f.fields && production && <p>{destination}</p>}
    {(view.lodging || view.agoda) && f.fields && <p>{tr("Check restricted actions with the authorized owner in")} {partner}. {pending.some(a => a.feature === number) ? null : destination}</p>}
    {service && <p>{tr("Check the assignment, deadline and any earlier receipt in")} {" "}
      <Link to={"/workspace/guest-" + (number <= 30 ? "reviews" : "cases") + "?mapping=" + view.mapping}>
        {number <= 30 ? tr("Guest reviews") : tr("Guest cases")}
      </Link>{tr(". Only that workspace can record a new response or claim.")}</p>}
    {number >= 34 && <p>{tr("Check statement permissions before entering provider amounts in")} {" "}
      <Link to="/workspace/booking-accounting">{tr("Booking accounting")}</Link>{tr(". Settlement is simulated.")}</p>}
    {number === 5 && <details>
      <summary>{tr("Link an anonymous calendar block")}</summary>
      <p>{tr("Check the exact event UID against the host record. A name or matching dates alone cannot establish a link.")}</p>
      <form className="task-form" onSubmit={e => act("link",values(e),"Calendar linked. Run Reconcile now.")}>
        {field("reference",view)}
        <label>{tr("Calendar event UID")}<input name="uid" required maxLength={160}/></label>
        <label>{tr("Confirm channel listing ID")}<input name="listing" required maxLength={160}/></label>
        <label>{tr("Host verification reference")}<input name="receipt" required maxLength={160}/></label>
        <button disabled={saving}>{tr("Verify and link")}</button>
      </form>
    </details>}
    {(view.lodging || view.agoda) && (number === 13 || number === 14) && <>
      <form className="task-form" onSubmit={e => {e.preventDefault();act("refresh",{},"Nightly availability updated.");}}>
        <label>{tr("First night to compare")}<input type="date" required value={night} onChange={e => setNight(e.target.value)}/></label>
        <button disabled={saving}>{tr("Compare 14 nights")}</button>
      </form>
      <p>{tr("Local inventory includes holds, maintenance and disputed nights. Verify the count in")} {partner} {tr("before reopening sales.")}</p>
      {!view.nights?.length && <p>{tr("Confirm the room mapping first.")}</p>}
      {view.nights?.map(n => <p key={n.night}><strong>{n.night}</strong> · {n.remaining} {tr("of")} {n.rooms} {tr("available ·")} {n.bookings} {tr("booked")}
        {n.unassigned > 0 && <strong> · {n.unassigned} {tr("unassigned")}</strong>}
        {n.oversold && <strong className="error"> {tr("· Oversold")}</strong>}
      </p>)}
    </>}
    {view.room && production && number >= 23 && number <= 27 && <p>
      {view.room.messaging_api_rtb_enabled ? tr("Request-to-book messaging checked. Verify the reply window and recipient.")
        : tr("Pre-booking replies are held. Check the Extranet inbox before the request expires.")} {destination}
    </p>}
    {number >= 23 && number <= 27 && <details open><summary>{tr("Guest history")}</summary>
      {!view.threads.length && <p>{tr("No permitted messages yet.")}</p>}
      {view.threads.map(t => <details key={t.thread}><summary>{t.thread} · {t.reference || (t.stage && labelFor(t.stage)) || tr("Inquiry")} · {labelFor(t.state) || tr("No linked stay")}</summary>
        {production && <Link to={"/workspace/guest-inbox/" + t.id}>{tr("Open conversation in Guest inbox")}</Link>}
        {view.agoda && <p>{t.writable ? tr("Writable conversation") : tr("Read only")} · {t.files ? tr("Files eligible") : tr("Omit files")}</p>}
        {t.messages.map((m,i) => <p key={i}>{m}</p>)}
      </details>)}
    </details>}
    {!service && f.fields && showForm && <form key={number+id} className="task-form" onSubmit={e => {
      act("prepare",{id,fields:values(e)},"Saved locally. Review the details before starting.");
    }}>
      {view.rental && number === 32 ? <DamageFields view={view} fields={f.fields} saving={saving}/> : <PreparationFields fields={f.fields} view={available}/>}
      {!(view.rental && number === 32) && <button disabled={saving}>{tr("Save preparation")}</button>}
    </form>}
    {history.map(a => <details key={a.id} open={!a.checked}>
      <summary>{labelFor(a.outcome) || (a.started ? tr("Awaiting status check") : tr("Prepared locally"))} · {new Date(a.prepared).toLocaleString(locale())}</summary>
      {Object.entries(a.fields).map(([name,value]) => <p key={name}><strong>{name === "request" && a.fields.decision === "create" ? tr("Creation reference") : labelFor(labels[name])}</strong> · {choices[name] ? labelFor(value) : value}</p>)}
      {a.checked ? <p>{a.receipt} · {new Date(a.checked).toLocaleString(locale())}</p> : a.started ? <>
        {a.bridge && status && <button disabled={saving} onClick={() => act("check",{id:a.id},"Check the result below. An outstanding action still needs verification.")}>{tr("Check API receipt")}</button>}
        <p>{tr("Check the exact listing and result. Do not repeat an uncertain change.")} {production && destination}</p>
        <form className="task-form" onSubmit={e => {
          const {outcome,...data} = values(e);
          act(outcome,{id:a.id,...data},"Status recorded. Verify any outstanding closure separately.");
        }}>
          <label>{tr("Confirm channel listing ID")}<input name="listing" required maxLength={160}/></label>
          <label>{tr("Receipt or checked status reference")}<input name="receipt" required maxLength={160}/></label>
          {view.agoda && <label>{tr("Confirm Agoda room ID")}<input name="allocation" required maxLength={160}/></label>}
          {view.lodging && <label>{tr("Confirm Expedia allocation ID")}<input name="allocation" required maxLength={160}/></label>}
          {((view.rental || view.lodging) && number >= 25 && number <= 27 || view.agoda && a.fields.thread) && <label>{tr("Confirm traveler thread ID")}<input name="thread" required maxLength={160}/></label>}
          {(number === 19 || a.fields.decision === "accept" || a.fields.decision === "create") && <label>{tr("Verified confirmation code")}<input name="reference" maxLength={160}/></label>}
          <label>{tr("Observed result")}<select name="outcome" required defaultValue=""><option disabled value="">{tr("Choose…")}</option>
            <option value="verified">{tr("Verified as prepared")}</option><option value="unchanged">{tr("Verified no change")}</option>
          </select></label>
          <button disabled={saving}>{tr("Record status")}</button>
        </form>
      </> : <div className="work-actions">
        {dispatch && (number === 15 || a.fields.inventory === "block" || view.threads.some(t => t.thread === a.fields.thread && t.state && (!view.agoda || t.writable))) &&
          <button disabled={saving} onClick={() => act("dispatch",{id:a.id},"Check the result below. Verify outstanding actions before retrying.")}>
            {number === 14 ? tr("Block room via API") : number === 15 ? tr("Send rate update via API") : tr("Send traveler reply via API")}
          </button>}
        {service ? null : production && (number === 18 && a.fields.decision !== "decline" || number === 20) ?
          <form className="task-form" onSubmit={e => act("start",{ id:a.id, ...values(e) },"Awaiting a status check. No action sent.")}>
            <label>{tr("Current channel total")}<input name="quote" type="number" required min="0.01" step="0.01" /></label>
            {field("currency",view)}
            <button disabled={saving}>{tr("Start manual check")}</button>
          </form> :
          <button disabled={saving} onClick={() => act("start",{id:a.id},"Awaiting a status check. No action sent.")}>{tr("Start manual check")}</button>}
        <button disabled={saving} className="secondary" onClick={() => act("discarded",{id:a.id},"Preparation discarded.")}>{tr("Discard")}</button>
      </div>}
    </details>)}
  </>;
}
