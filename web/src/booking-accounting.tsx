import { tr, labelFor, locale, calendarDay } from "./i18n";
import { useRef, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { useApi, operationFor } from "./api";
import { RecordView } from "./records";
import { serviceName, useSave } from "./scheduling";

type Money = { amount: number; currency: string; reference: string };
type Component = Money & {
  revision?: number; evidence?: string; id: string; stayId: string; ownerId: string; propertyId: string; stage: string; kind: string; date: string;
  outstanding: number; payoutId?: string; journalId?: string; reversalOf?: string; fee: number; ownerDelta: number;
};
type Account = {
  projections: { stayId: string; revision: number; label: string; kind: string; arrival: string; departure: string;
    quoted: number; currency: string; projected: number; delta: number | null }[];
  stays: { id: string; propertyId: string; label: string; production: boolean; direct: boolean;
    revision: number; mapping: string; state: string; payout: boolean; settlement: boolean }[];
  matches: (Money & { id: string; stayId: string })[];
  payouts: (Money & { id: string; account: string; confirmed: boolean; outstanding: number;
    conversion?: { numerator: number; denominator: number; evidence: string; date: string } })[];
  rows: Component[];
};
type Book = {
  properties: { id: string; name: string; owner: string; owner_name: string }[];
  items: (Money & { id: string; posted: boolean; historical: boolean; account: string; kind: string; review: string })[];
};

const format = (amount: number, currency: string) => currency + " " + (amount / 100).toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 });
function Entries({ data, book, saved }: { data: Account; book: Book; saved: () => void }) {
  const api = useApi();
  const [stay, choose] = useState(data.stays[0]?.id);
  const [kind, setKind] = useState(data.stays[0]?.direct ? "direct" : "gross");
  const { save, saving, error } = useSave();
  const operation = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const owners = (id: string) => book.properties.filter(p => p.id === id);
  const selected = data.stays.find(s => s.id === stay);
  const byId = new Map(data.stays.map(s => [s.id,s]));
  const shares = data.rows.filter(r => r.stage === "earned" && r.outstanding && byId.get(r.stayId)?.payout);
  const canMatch = (id: string) => data.rows.filter(r => r.payoutId === id).every(r => byId.get(r.stayId)?.settlement);
  const quote = data.projections?.slice().reverse().find(r => r.stayId === stay);
  const label = (r: Component) => [data.stays.find(s => s.id === r.stayId)?.label,
    owners(r.propertyId).find(o => o.owner === r.ownerId)?.owner_name, r.reference, serviceName(r.kind)].join(" · ");
  const change = (body: object) => save(async () => {
    operation.current = operationFor(operation.current, body);
    await api("/finance", { method: "POST", body: { ...body, operation: operation.current.id } });
    operation.current = undefined;
    saved();
  });
  function submit(event: FormEvent<HTMLFormElement>, action: string, id?: string) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const get = (name: string) => String(form.get(name) ?? "").trim();
    const num = (name: string) => Number(get(name));
    const record = { currency: get("currency"), date: get("date"), amount: num("amount"), reference: get("reference") };
    const key = "booking." + action;
    switch (action) {
      case "line":
        return change({ action: key, record, note: get("evidence"), booking: { stayId: stay,
          ...(selected?.production && { revision: selected.revision, mapping: selected.mapping }), stage: get("stage"), kind, caseMatch: get("match") },
          parts: owners(selected!.propertyId).filter(o => num(o.owner)).map(o => ({ owner: o.owner, percent: num(o.owner) })) });
      case "payout":
        return change({ action: key, record, account: get("account"), booking: {
          portions: shares.filter(r => num(r.id)).map(r => ({ share: r.id, amount: num(r.id) })) } });
      case "confirm":
        return change({ action: key, id, booking: { conversion: get("numerator") ? {
          numerator: num("numerator"), denominator: num("denominator"), date: get("date"), evidence: get("evidence") } : undefined } });
      case "withdraw":
        return change({ action: key, id, note: get("note") });
      case "correct":
        return change({ action: key, id, owner: get("owner"), note: get("note") });
      case "match":
        return change({ action: key, id: get("item"), booking: { payoutId: id } });
      case "rule":
        return change({ action, account: get("account"), property: get("property"), workflow: "booking",
          mode: get("mode"), rule: { currency: get("currency"), limit: num("limit") } });
    }
  }
  const currency = <label>{tr("Currency")}<select name="currency"><option>USD</option><option>DOP</option></select></label>;
  const date = <label>{tr("Business date")}<input name="date" type="date" required /></label>;
  const account = <label>{tr("Financial account")}<input name="account" required maxLength={150} /></label>;
  const fields = <>
    <label>{tr("Source reference")}<input name="reference" required maxLength={160} /></label>
    {date}{currency}
    <label>{tr("Signed amount in cents")}<input name="amount" type="number" required /></label>
  </>;

  const feedback = error && <p role="alert" className="error">{labelFor(error)}</p>;
  return <>
    {data.projections?.length > 0 && <details>
      <summary>{tr("Reservation quote changes")}</summary>
      <p>{tr("Compare each revision with the provider or Direct quote. A cancellation removes expected rent. Check penalties and refunds separately before recording any money.")}</p>
      {data.projections.map(r => <article key={r.stayId + "/" + r.revision}>
        <strong>{r.label}</strong>
        <p>{calendarDay(r.arrival)} {tr("to")} {calendarDay(r.departure)} {tr("· Revision")} {r.revision} · {serviceName(r.kind)}</p>
        <p>{tr("Quote")} {format(r.quoted, r.currency)} {tr("· Expected")} {format(r.projected, r.currency)}<br/>
          {r.delta === null ? tr("Currency changed. Compare both quotes separately.") : tr("Change") + " " + format(r.delta, r.currency)}</p>
      </article>)}
    </details>}
    {!selected ? <p>{tr("No eligible stays. Check the assignment and statement permission in Booking accounts.")}</p> : <details>
      <summary>{tr("Add a financial line")}</summary>
      <form className="task-form" onSubmit={e => submit(e, "line")}>
        <label>{tr("Reservation")}<select value={stay} onChange={e => { choose(e.target.value); setKind(byId.get(e.target.value)?.direct ? "direct" : "gross"); }}>
          {data.stays.map(s => <option key={s.id} value={s.id}>{s.label}</option>)}
        </select></label>
        {selected.production && <div role="status">
          <strong>{serviceName(selected.state)} {tr("· Revision")} {selected.revision}</strong>
          <p>{quote ? tr("Latest charge to check ·") + " " + format(quote.quoted,quote.currency) : tr("Check the amount and currency against the authorized statement.")}</p>
          <p>{selected.payout ? tr("Payouts enabled") : tr("Payouts unavailable")} · {selected.settlement ? tr("Matching enabled") : tr("Matching unavailable")}</p>
        </div>}
        <label>{tr("Stage")}<select name="stage"><option value="projected">{tr("projected")}</option><option value="confirmed">{tr("confirmed")}</option><option value="earned">{tr("earned")}</option></select></label>
        <label>{tr("Component")}<select value={kind} onChange={e => setKind(e.target.value)}>
          {["gross", "direct", "commission", "fee", "invoice", "tax", "refund", "cancellation", "adjustment", "recovery"]
            .filter(k => !selected.production || k !== (selected.direct ? "gross" : "direct")).map(k =>
            <option key={k} value={k}>{serviceName(k)}</option>)}
        </select></label>
        {["refund", "recovery"].includes(kind) && <label>{tr("Confirmed case receipt")}<select name="match" required={kind === "recovery"}>
          <option value="">{tr("No case receipt")}</option>
          {data.matches.filter(m => m.stayId === stay).map(m =>
            <option key={m.id} value={m.id}>{m.reference} · {format(m.amount, m.currency)}</option>)}
        </select></label>}
        <p>{tr("Enter deductions and refunds as negative amounts. Use Invoice for a separately billed commission.")}</p>
        <div key={stay} className="task-form">
          {fields}
          {selected.production && <label>{tr("Statement evidence")}
            <input name="evidence" maxLength={160} required placeholder={tr("Document and line number")}/>
            <small>{tr("Use the original gross once per stage. Enter channel fees separately as deductions. Keep guest and bank details private.")}</small>
          </label>}
        </div>
        <fieldset key={"owners-" + stay}><legend>{tr("Owner shares · 10,000 basis points total")}</legend>
          {owners(selected.propertyId).map(o => <label key={o.owner}>{o.owner_name}
            <input type="number" min="0" max="10000" name={o.owner} defaultValue={owners(selected.propertyId).length === 1 ? 10000 : ""}/>
          </label>)}
        </fieldset>
        <button disabled={saving}>{tr("Record line")}</button>
      </form>
    </details>}
    <details>
      <summary>{tr("Propose a payout")}</summary>
      {!shares.length ? <p>{tr("No unallocated earnings with payout access.")}</p> : <form className="task-form" onSubmit={e => submit(e, "payout")}>
        {account}{fields}
        <p>{tr("Enter signed cents in each line’s original currency. Leave unrelated lines empty. Keep production and demo stays separate. Supply conversion evidence at confirmation.")}</p>
        {shares.map(r => <label key={r.id}>{label(r)} · {format(r.outstanding, r.currency)} {tr("available")}
          <input type="number" name={r.id} min={Math.min(0, r.outstanding)} max={Math.max(0, r.outstanding)} /></label>)}
        <button disabled={saving}>{tr("Propose payout")}</button>
      </form>}
    </details>
    <details>
      <summary>{tr("Automatic bank matching")}</summary>
      <form className="task-form" onSubmit={e => submit(e, "rule")}>
        <p>{tr("Automatic matching requires a unique reference, exact amount and approval for the whole transfer at every property.")}</p>
        {account}{currency}
        <label>{tr("Property")}<select name="property" required>{Array.from(new Map(book.properties.map(p => [p.id,p.name]))).map(([id,name]) =>
          <option key={id} value={id}>{name}</option>)}</select></label>
        <label>{tr("Mode")}<select name="mode"><option value="manual">{tr("manual")}</option><option value="automatic">{tr("automatic")}</option></select></label>
        <label>{tr("Maximum transfer in cents")}<input type="number" name="limit" min="1"/></label>
        <button disabled={saving}>{tr("Save matching rule")}</button>
      </form>
    </details>
    {feedback}
    <h2>{tr("Payouts")}</h2>
    <p>{tr("Use")} <Link to="/workspace/finance/Reconciliation">{tr("Reconciliation")}</Link> {tr("to record a booking or refund bank row. Match only a verified simulated receipt.")}</p>
    {!data.payouts.length && <p>{tr("No payouts yet.")}</p>}
    {data.payouts.map(p => <details key={p.id}>
      <summary>{p.reference} · {format(p.amount,p.currency)} · {p.confirmed ? format(p.outstanding,p.currency) + " " + tr("outstanding") : tr("Awaiting confirmation")}</summary>
      <p>{p.account}{p.conversion && " " + tr("· Rate") + " " + p.conversion.numerator + "/" + p.conversion.denominator + " · " + calendarDay(p.conversion.date) + " · " + p.conversion.evidence}</p>
      {data.rows.filter(r => r.payoutId === p.id && r.stage !== "received").map(r => <p key={r.id}>{label(r)} · {format(r.amount,r.currency)}</p>)}
      {!p.confirmed ? <>
        <form className="task-form" onSubmit={e => submit(e, "confirm", p.id)}>
          {data.rows.some(r => r.payoutId === p.id && r.currency !== p.currency) && <>
            <p>{tr("Use payout minor units per original minor unit. Each share rounds to the nearest cent, ties away from zero.")}</p>
            <label>{tr("Rate numerator")}<input type="number" name="numerator" min="1" required /></label>
            <label>{tr("Rate denominator")}<input type="number" name="denominator" min="1" required /></label>
            {date}<label>{tr("Rate source")}<input name="evidence" required /></label>
          </>}
          <button disabled={saving}>{tr("Confirm simulated payout")}</button>
        </form>
        <form className="task-form" onSubmit={e => submit(e, "withdraw", p.id)}>
          <label>{tr("Reason for withdrawal")}<input name="note" required /></label>
          <button disabled={saving} className="secondary">{tr("Withdraw proposal")}</button>
        </form>
      </> : p.outstanding !== 0 && (!canMatch(p.id) ? <p>{tr("Check settlement access on every stay.")}</p> : <form className="task-form" onSubmit={e => submit(e, "match", p.id)}>
        <label>{tr("Bank receipt")}<select required name="item"><option value="">{tr("Choose a receipt")}</option>
          {book.items.filter(i => !i.posted && !i.historical && i.account === p.account && i.currency === p.currency && ["booking","refund"].includes(i.kind))
            .map(i => <option key={i.id} value={i.id}>{i.reference} · {format(i.amount,i.currency)} · {labelFor(i.review)}</option>)}
        </select></label>
        <button disabled={saving}>{tr("Match receipt")}</button>
      </form>)}
    </details>)}
    <h2>{tr("History")}</h2>
    {data.rows.map(r => <details key={r.id}>
      <summary>{calendarDay(r.date)} · {serviceName(r.stage)} · {format(r.amount,r.currency)} · {serviceName(r.kind)}</summary>
      <p>{label(r)} · <Link to={"/workspace/bookings/" + r.stayId}>{tr("View reservation")}</Link></p>
      {r.evidence && <p>{tr("Checked at revision")} {r.revision} · {r.evidence}</p>}
      {r.stage === "received" && <>
        <p>{tr("Management")} {format(r.fee,r.currency)} {tr("· Owner")} {format(r.ownerDelta,r.currency)}</p>
        {r.reversalOf ? <p>{tr("Reversal")}</p> : byId.get(r.stayId)?.settlement && !data.rows.some(s => s.reversalOf === r.journalId) &&
          <form className="task-form" onSubmit={e => submit(e, "correct",r.id)}>
            <label>{tr("Correct Owner")}<select name="owner" defaultValue={r.ownerId}>{owners(r.propertyId).map(o =>
              <option key={o.owner} value={o.owner}>{o.owner_name}</option>)}</select></label>
            <label>{tr("Correction evidence")}<input name="note" required /></label>
            <button disabled={saving}>{tr("Reverse and replace allocation")}</button>
          </form>}
      </>}
    </details>)}
  </>;
}

export function BookingAccounting() {
  const [version, refresh] = useState(0);
  return <>
    <h1>{tr("Booking accounting")}</h1>
    <p>{tr("Check each production stay against its approved statement. Only authorized stays appear. Payouts and bank receipts are simulated. No money moves.")}</p>
    <p>{tr("For demo stays, enable the simulator for lines, payouts and settlements in")} <Link to="/workspace/properties/booking-accounts">{tr("Booking accounts")}</Link>.</p>
    {version > 0 && <p role="status">{tr("Saved. Review the updated amounts below.")}</p>}
    <RecordView<Account> path="/booking/finance" key={version}>{data =>
      <RecordView<Book> path="/finance">{book => <Entries data={data} book={book} saved={() => refresh(v => v+1)}/>}</RecordView>
    }</RecordView>
  </>;
}
