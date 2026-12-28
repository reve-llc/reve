import { useEffect, useState, useRef, type FormEvent } from "react";
import { useApi, operationFor } from "./api";
import { Link, useLocation } from "react-router-dom";
import "./finance.css";

type Property = { id: string; name: string; owner: string; owner_name: string };
type Split = {
  property: string;
  owner: string;
  category: string;
  evidence: string;
  percent: number;
  amount: number;
  bill?: string;
};
type Item = {
  historical?: boolean;
  id: string;
  reference: string;
  booked: string;
  account: string;
  currency: string;
  amount: number;
  kind: string;
  counterparty: string;
  review: string;
  posted: boolean;
  deduction: number;
  source?: string;
};
type Terms = {
  id: string;
  property_id: string;
  owner_id: string;
  currency: string;
  effective: string;
  confirmed_at?: string;
  terms: {
    markup: number;
    management: number;
    limit: number;
    support: string;
    terminated?: boolean;
    categories?: string[];
    exclusions?: string[];
  };
};
type Charge = {
  booking_stay_id?: string;
  kind: string;
  id: string;
  property_id: string;
  name: string;
  reference: string;
  booked: string;
  currency: string;
  category: string;
  evidence: string;
  item: string;
  agreement: string;
  owner_delta: number;
  rate: number;
  fee: number;
  bank: number;
  discussion: string[];
  reversal_of?: string;
};
type Bill = {
  id: string;
  property_id: string;
  agreement: string;
  state: string;
  supplier: string;
  category: string;
  invoice: string;
  payment_ref?: string;
  account?: string;
  charge: number;
  cost: number;
  currency: string;
  due: string;
  simulated: boolean;
  owner_approved: boolean;
};
type Rule = {
  property_id: string;
  account: string;
  workflow: string;
  mode: string;
  version: number;
  settings: { counterparty?: string; parts?: Split[] };
};
export type Book = {
  timeline?: {
    property_id: string;
    property: string;
    actor: string;
    recorded_at: string;
    action: string;
    reference: string;
  }[];
  statements?: {
    closing: string;
    through: string;
    currency: string;
    property_id: string;
    owner_id: string;
    opening: number;
    movement: number;
    fees: number;
  }[];
  mock?: { record: { reference: string; date: string; currency: string; amount: number } }[];

  properties: Property[];
  terms: Terms[];
  entries: Charge[];
  items: Item[];
  bills: Bill[];
  rules: Rule[];
  events: { id: number; recorded_at: string; outcome: string; version: number; event: string }[];
  members?: { id: string; name: string; role: string; property_id: string }[];
  sources: {
    id: string;
    property_id: string;
    historical: boolean;
    filename: string;
    account: string;
    coverage_start: string;
    coverage_end: string;
    approved_at: string;
    participants?: Record<string, string>;
    preview: {
      attachments?: string[];
      rows?: {
        amount: number;
        currency: string;
        reference: string;
        date: string;
        kind: string;
        counterparty: string;
      }[];
      text?: string;
      candidates?: string[];
      messages?: { Author: string; Timestamp: string; Text: string; Attachment: string }[];
    };
  }[];
  evidence: {
    id: string;
    property_id: string;
    currency: string;
    amount: number;
    category: string;
    status: string;
    description: string;
  }[];
  lines: {
    booked: string;
    property_id: string;
    account: string;
    currency: string;
    amount: number;
    id: string;
  }[];
};
type Command = {
  action: string;
  id?: string;
  parts?: Split[];
  property?: string;
  note?: string;
  [key: string]: unknown;
};
type Send = (command: Command) => void;
export const sections = [
  "Overview",
  "Accounting",
  "Reconciliation",
  "Bills and payments",
  "Agreements",
  "Reports",
  "Automation",
  "Migration Center",
];
const money = (n: number, c: string) =>
  (n / 100).toLocaleString("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + " " + c;
const minor = (v: string) => Math.round(Number(v) * 100);
const unique = (values: string[]) => [...new Set(values)];
const sum = <T,>(rows: T[], get: (r: T) => number) => rows.reduce((s, x) => s + get(x), 0);
function pair(p: Property) {
  return p.id + "." + p.owner;
}
function selector(book: Book, value?: string, change?: (v: string) => void) {
  return (
    <select
      name="property"
      aria-label="Property and owner"
      required
      value={value}
      onChange={(e) => change?.(e.target.value)}
    >
      {book.properties.map((p) => (
        <option key={pair(p)} value={pair(p)}>
          {p.name} · {p.owner_name}
        </option>
      ))}
    </select>
  );
}
function calculate(book: Book, t: Item, parts: Split[]) {
  let pct = 0,
    allocated = 0;
  return parts.map((p) => {
    pct += p.percent;
    const cost = p.percent ? Math.round((Math.abs(t.amount) * pct) / 10000) - allocated : p.amount;
    allocated += cost;
    const contract = book.terms.find(
      (x) =>
        x.property_id === p.property &&
        x.owner_id === p.owner &&
        x.confirmed_at &&
        x.effective <= t.booked &&
        x.currency === t.currency,
    );
    const terms = contract?.terms;
    const excluded =
      terms?.exclusions?.includes(p.category) ||
      (terms?.categories?.length && !terms.categories.includes(p.category));
    const rate = excluded
      ? 0
      : ["booking", "income"].includes(t.kind)
        ? terms?.management
        : ["expense", "reimbursement"].includes(t.kind)
          ? terms?.markup
          : 0;
    const fee = Math.round(((cost + t.deduction) * (rate || 0)) / 10000);
    const bank = Math.sign(t.amount) * cost;
    const delta = ["transfer", "card repayment"].includes(t.kind) ? 0 : bank - fee;
    return {
      cost,
      bank,
      rate: rate || 0,
      fee,
      delta,
      contract: terms && !terms.terminated ? contract : undefined,
    };
  });
}
function Allocation({ book, t, send }: { book: Book; t: Item; send: Send }) {
  const blank = (p = book.properties[0]): Split => ({
    property: p?.id || "",
    owner: p?.owner || "",
    category: t.kind,
    evidence: "",
    percent: 0,
    amount: 0,
  });
  const eligible = book.evidence.filter(
    (x) => x.currency === t.currency && Math.round(x.amount * 100) === Math.abs(t.amount) + t.deduction,
  );
  const saved = book.rules?.find(
    (r, i, all) =>
      r.account === t.account &&
      r.workflow === "expenses" &&
      !all
        .slice(0, i)
        .some(
          (newer) =>
            newer.account === r.account &&
            newer.property_id === r.property_id &&
            newer.workflow === r.workflow,
        ) &&
      r.settings.counterparty === t.counterparty.toUpperCase() &&
      r.mode !== "manual",
  );
  const bill = book.bills.find(
    (b) =>
      b.state === "settled" &&
      b.payment_ref === t.reference &&
      b.account === t.account &&
      !b.simulated &&
      b.currency === t.currency &&
      b.cost === -t.amount &&
      b.supplier.toLowerCase() === t.counterparty.toLowerCase(),
  );
  const initial = blank(
    book.properties.find((p) => p.id === (bill?.property_id || eligible[0]?.property_id)),
  );
  const [parts, set] = useState<Split[]>(
    saved?.settings.parts?.length
      ? saved.settings.parts
      : [
          {
            ...initial,
            percent: 10000,
            bill: bill?.id,
            evidence: bill?.invoice || "",
            category: bill?.category || t.kind,
          },
        ],
  );
  const [percent, units] = useState(!!parts[0].percent);
  const [note, setNote] = useState("");
  const [edit, editing] = useState(false);
  const update = (i: number, changes: Partial<Split>) =>
    set(parts.map((p, j) => (j === i ? { ...p, ...changes } : p)));
  const result = calculate(book, t, parts);
  const ok =
    result.every((r, i) => r.contract && r.cost > 0 && parts[i].category && parts[i].evidence.trim()) &&
    (percent ? sum(parts, (p) => p.percent) === 10000 : sum(parts, (p) => p.amount) === Math.abs(t.amount));
  return (
    <section className="calc" aria-label="Selected transaction">
      <h2>{t.counterparty}</h2>
      <p>
        {t.account} · {t.booked} · {t.reference}
      </p>
      <div className="frow">
        <span>
          {t.historical ? "Historical" : "Statement"} · {t.kind}
        </span>
        <strong>{money(t.amount, t.currency)}</strong>
      </div>
      {t.deduction > 0 && (
        <p>
          Gross {money(t.amount + t.deduction, t.currency)} less {money(t.deduction, t.currency)} deductions
        </p>
      )}
      {t.posted && !edit ? (
        <>
          {book.entries
            .filter((e) => e.item === t.id)
            .map((e) => (
              <p key={e.id}>
                {e.name} · {e.category} · {money(e.owner_delta, t.currency)} · {e.evidence}
              </p>
            ))}
          <button className="secondary" onClick={() => editing(true)}>
            Correct allocation
          </button>
        </>
      ) : (
        <>
          {eligible.map((e) => (
            <button
              key={e.id}
              className="secondary"
              onClick={() =>
                set([
                  {
                    ...blank(book.properties.find((p) => p.id === e.property_id)),
                    percent: 10000,
                    category: e.category,
                    evidence: e.id,
                  },
                ])
              }
            >
              Use {e.status} · {e.description}
            </button>
          ))}
          <div className="frow">
            <h3>Property allocations</h3>
            <button
              className="secondary"
              onClick={() => {
                let running = 0,
                  prior = 0;
                const converted = parts.map((p, i) => {
                  if (percent) return { ...p, amount: result[i].cost, percent: 0 };
                  running += p.amount;
                  const through = Math.round((running * 10000) / Math.abs(t.amount));
                  const part = { ...p, amount: 0, percent: through - prior };
                  prior = through;
                  return part;
                });
                units(!percent);
                set(converted);
              }}
            >
              Use {percent ? "amounts" : "percentages"}
            </button>
          </div>
          {parts.map((p, i) => {
            const r = result[i];
            return (
              <div className="split" key={i}>
                <div className="frow">
                  {selector(book, p.property + "." + p.owner, (v) => {
                    const [property, owner] = v.split(".");
                    update(i, { property, owner, bill: undefined });
                  })}
                  {parts.length > 1 && (
                    <button className="secondary" onClick={() => set(parts.filter((_, n) => n !== i))}>
                      Remove
                    </button>
                  )}
                </div>
                <div className="fields">
                  <label>
                    {percent ? "Share %" : t.currency}
                    <input
                      type="number"
                      min="0"
                      step=".01"
                      value={(percent ? p.percent : p.amount) / 100 || ""}
                      onChange={(e) =>
                        update(
                          i,
                          percent ? { percent: minor(e.target.value) } : { amount: minor(e.target.value) },
                        )
                      }
                    />
                  </label>
                  <label>
                    Category
                    <input value={p.category} onChange={(e) => update(i, { category: e.target.value })} />
                  </label>
                  <label>
                    Evidence
                    <input
                      value={p.evidence}
                      placeholder="Receipt ID"
                      onChange={(e) => update(i, { evidence: e.target.value })}
                    />
                  </label>
                </div>
                {r.contract ? (
                  <>
                    <p>
                      Terms from {r.contract.effective} · {r.rate / 100}% fee
                    </p>
                    <div className="frow">
                      <span>
                        {money(r.cost, t.currency)} · fee {money(r.fee, t.currency)}
                      </span>
                      <b>{money(r.delta, t.currency)}</b>
                    </div>
                  </>
                ) : (
                  <p className="error">Confirm an effective agreement first.</p>
                )}
              </div>
            );
          })}
          <div className="actions">
            <button className="secondary" onClick={() => set([...parts, blank()])}>
              Add allocation
            </button>
            <button
              className="secondary"
              disabled={!ok}
              onClick={() =>
                send({
                  action: "rule",
                  property: parts[0].property,
                  account: t.account,
                  record: { counterparty: t.counterparty },
                  workflow: "expenses",
                  mode: "assisted",
                  parts: parts.map((p) => ({ ...p, bill: "", evidence: "" })),
                })
              }
            >
              Create rule
            </button>
          </div>
          {edit && (
            <label>
              Correction reason
              <input value={note} onChange={(e) => setNote(e.target.value)} />
            </label>
          )}
          <div className="actions">
            <button
              disabled={!ok || (edit && !note)}
              onClick={() => send({ action: edit ? "correct" : "post", id: t.id, parts, note })}
            >
              {edit ? "Reverse and replace" : "Confirm and post"}
            </button>
            {!edit && (
              <button className="secondary" onClick={() => send({ action: "evidence", id: t.id })}>
                Flag missing evidence
              </button>
            )}
          </div>
        </>
      )}
    </section>
  );
}

export function Reconciliation({
  book,
  send,
  initialMonth = "",
}: {
  book: Book;
  send: Send;
  initialMonth?: string;
}) {
  const [filter, choose] = useState("Needs review"),
    [active, pick] = useState(""),
    [account, bank] = useState(""),
    [currency, setCurrency] = useState(""),
    [month, setMonth] = useState(initialMonth),
    [property, setProperty] = useState("");
  const items = book.items.filter(
    (t) =>
      (!account || t.account === account) &&
      (!currency || t.currency === currency) &&
      t.booked.startsWith(month) &&
      (!property ||
        book.entries.some((e) => e.property_id === property && e.item === t.id) ||
        book.sources?.some((s) => s.property_id === property && s.id === t.source)),
  );
  const visible = items.filter((t) => (filter === "Needs review" ? !t.posted : filter === t.review));
  const current = visible.find((t) => t.id === active) || visible[0];
  const automatic = items.filter(
    (t) => t.posted && book.events?.some((e) => e.event === t.id && e.version),
  ).length;
  return (
    <>
      <div className="filters">
        <select aria-label="Account" value={account} onChange={(e) => bank(e.target.value)}>
          <option value="">All accounts</option>
          {unique(book.items.map((t) => t.account)).map((a) => (
            <option key={a}>{a}</option>
          ))}
        </select>
        <select aria-label="Property" value={property} onChange={(e) => setProperty(e.target.value)}>
          <option value="">All properties</option>
          {book.properties.map((p) => (
            <option value={p.id} key={pair(p)}>
              {p.name}
            </option>
          ))}
        </select>
        <select aria-label="Currency" value={currency} onChange={(e) => setCurrency(e.target.value)}>
          <option value="">All currencies</option>
          {unique(book.items.map((t) => t.currency)).map((c) => (
            <option key={c}>{c}</option>
          ))}
        </select>
        <label>
          Month
          <input type="month" value={month} onChange={(e) => setMonth(e.target.value)} />
        </label>
      </div>
      <p className="summary">
        {items.length} transactions · {automatic} automatic ·{" "}
        <b>{items.filter((t) => !t.posted).length} need review</b>
      </p>
      <div className="review">
        <section>
          <div className="actions">
            {["Needs review", "Missing evidence", "Matched", "Posted"].map((x) => (
              <button className="secondary" aria-pressed={filter === x} key={x} onClick={() => choose(x)}>
                {x}
              </button>
            ))}
          </div>
          <div
            onKeyDown={(e) => {
              if (["ArrowUp", "ArrowDown"].includes(e.key)) {
                e.preventDefault();
                const next = visible.indexOf(current) + (e.key === "ArrowUp" ? -1 : 1);
                e.currentTarget.querySelectorAll("button")[next]?.focus();
              }
            }}
          >
            {visible.map((t) => (
              <button
                key={t.id}
                className="transaction"
                aria-pressed={t === current}
                onFocus={() => pick(t.id)}
                onClick={() => pick(t.id)}
              >
                <span>
                  {t.counterparty}
                  <small>
                    {t.booked} · {t.reference}
                  </small>
                </span>
                <span>
                  {money(t.amount, t.currency)}
                  <small>{t.review}</small>
                </span>
              </button>
            ))}
            {!visible.length && <p>No transactions in this view.</p>}
          </div>
        </section>
        {current && <Allocation book={book} send={send} t={current} key={current.id + current.posted} />}
      </div>
    </>
  );
}

export function Statement({ book, send }: { book: Book; send: Send }) {
  const { hash } = useLocation();
  useEffect(() => {
    if (!hash.startsWith("#entry-")) return;
    const entry = document.getElementById(hash.slice(1));
    if (entry instanceof HTMLDetailsElement) {
      entry.open = true;
      entry.scrollIntoView();
    }
  }, [hash]);
  const [month, select] = useState("");
  const [property, choose] = useState("");
  const rows = book.entries.filter(
    (e) => (!property || e.property_id === property) && e.booked.startsWith(month),
  );
  return (
    <>
      <div className="filters">
        <input
          aria-label="Statement month"
          type="month"
          value={month}
          onChange={(e) => select(e.target.value)}
        />
        <select aria-label="Statement property" value={property} onChange={(e) => choose(e.target.value)}>
          <option value="">All properties</option>
          {book.properties.map((p) => (
            <option value={p.id} key={pair(p)}>
              {p.name}
            </option>
          ))}
        </select>
      </div>
      {unique([...book.entries, ...book.bills].map((e) => e.currency)).map((c) => {
        const entries = rows.filter((e) => e.currency === c);
        const subtotal = (...kinds: string[]) =>
          sum(
            entries.filter((e) => kinds.includes(e.kind)),
            (e) => e.bank,
          );
        const balance = sum(
          book.entries.filter(
            (e) =>
              e.currency === c &&
              (!property || e.property_id === property) &&
              (!month || e.booked.slice(0, 7) <= month),
          ),
          (e) => e.owner_delta,
        );
        const due = sum(
          book.bills.filter(
            (b) =>
              b.currency === c &&
              !b.simulated &&
              (!property || b.property_id === property) &&
              b.state !== "reconciled",
          ),
          (b) => b.charge,
        );
        return (
          <section key={c}>
            <h2>Available · {money(balance - due, c)}</h2>
            <p>
              {subtotal("opening") !== 0 && <>Opening balance {money(subtotal("opening"), c)} · </>}
              {subtotal("contribution", "distribution") !== 0 && (
                <>Owner transfers {money(subtotal("contribution", "distribution"), c)} · </>
              )}
              {subtotal("refund") !== 0 && <>Refunds {money(subtotal("refund"), c)} · </>}
              Income after deductions {money(subtotal("income", "booking"), c)} · Expenses{" "}
              {money(subtotal("expense", "reimbursement"), c)} · Fees{" "}
              {money(
                sum(entries, (e) => e.fee),
                c,
              )}{" "}
              · Outstanding today {money(due, c)}
            </p>
            {entries.map((e) => (
              <details key={e.id} id={"entry-" + e.id}>
                <summary>
                  {e.booked} · {e.name} · {e.booking_stay_id && "Simulated · "}{e.category} · {money(e.owner_delta, c)}
                </summary>
                <p>
                  {e.booking_stay_id && <Link to={"/workspace/bookings/" + e.booking_stay_id}>View reservation</Link>}{" "}
                  {e.reversal_of ? "Reversal · " : ""}
                  {e.reference} · {e.evidence}
                </p>
                <p>
                  Bank {money(e.bank, c)} · Fee {e.rate / 100}% · {money(e.fee, c)}
                </p>
                <p>
                  Agreement {e.agreement} · {book.terms.find((a) => a.id === e.agreement)?.terms.support}
                </p>
                {e.discussion.map((d, i) => (
                  <p key={i}>{d}</p>
                ))}
                <form
                  onSubmit={(ev) => {
                    ev.preventDefault();
                    send({
                      action: "discuss",
                      property: e.property_id,
                      id: e.id,
                      note: new FormData(ev.currentTarget).get("note") as string,
                    });
                  }}
                >
                  <label>
                    Ask about this charge
                    <input required name="note" />
                  </label>
                  <button>Send message</button>
                </form>
              </details>
            ))}
          </section>
        );
      })}
      {!rows.length && <p>No entries for this period.</p>}
    </>
  );
}

function EntryForm({ section, book, send }: { section: string; book: Book; send: Send }) {
  const [workflow, set] = useState("bank");
  const bill = section === "Bills and payments",
    terms = section === "Agreements",
    rule = section === "Automation",
    upload = section === "Migration Center";
  function submit(ev: FormEvent<HTMLFormElement>) {
    ev.preventDefault();
    const form = new FormData(ev.currentTarget);
    const field = (k: string) => String(form.get(k) || "").trim();
    const amount = (k: string) => minor(field(k));
    const [property, owner] = field("property").split(".");
    const account = field("account"),
      start = field("start"),
      end = field("end"),
      currency = field("currency");
    const record = {
      date: start,
      currency,
      amount: amount("amount"),
      deduction: amount("deduction"),
      kind: field("kind"),
      counterparty: field("supplier"),
      reference: field("reference"),
    };
    const settings = {
      supplier: field("supplier"),
      beneficiary: field("beneficiary"),
      category: field("category"),
      currency,
      limit: amount("limit"),
      cumulative: amount("cumulative"),
      start,
      end,
    };
    const base = { property, owner, account };
    if (upload) {
      const file = form.get("file") as File;
      const reader = new FileReader();
      reader.onload = () =>
        send({
          ...base,
          action: form.has("live") ? "statement" : "upload",
          filename: file.name,
          file: String(reader.result).split(",")[1],
          start,
          end,
        });
      reader.readAsDataURL(file);
    } else if (rule) send({ ...base, action: "rule", workflow, mode: field("mode"), rule: settings });
    else if (terms)
      send({
        ...base,
        action: "propose",
        record,
        start,
        terms: {
          markup: amount("markup"),
          management: amount("management"),
          limit: amount("limit"),
          support: field("support"),
          exclusions: field("exclude")
            .split(",")
            .map((x) => x.trim())
            .filter(Boolean),
          terminated: form.has("endTerms"),
        },
      });
    else send({ ...base, action: bill ? "bill" : "record", record, rule: settings, end: bill ? end : "" });
  }
  function input(label: string, name: string, type = "text", required = true) {
    return (
      <label>
        {label}
        <input
          type={type}
          required={required}
          name={name}
          step={type === "number" ? "0.01" : undefined}
          defaultValue={name === "currency" ? "DOP" : undefined}
        />
      </label>
    );
  }
  return (
    <details>
      <summary>
        {terms
          ? "Propose agreement"
          : upload
            ? "Register a source"
            : bill
              ? "Add invoice"
              : rule
                ? "Configure workflow"
                : "Record transaction"}
      </summary>
      <form onSubmit={submit}>
        {(terms || upload || rule || bill) && <label>Property and owner{selector(book)}</label>}
        {!terms && input("Account", "account")}
        {rule && (
          <>
            <label>
              Workflow
              <select value={workflow} onChange={(e) => set(e.target.value)}>
                {["bank", "expenses", "payments", "markups", "statements", "accounting"].map((x) => (
                  <option key={x}>{x}</option>
                ))}
              </select>
            </label>
            <label>
              Mode
              <select name="mode">
                {["manual", "observe", "assisted", "automatic"].map((x) => (
                  <option key={x}>{x}</option>
                ))}
              </select>
            </label>
          </>
        )}
        {(!rule || workflow === "payments") && (
          <>
            {input(
              bill ? "Due date" : rule || upload || terms ? "Start date" : "Transaction date",
              "start",
              "date",
            )}
            {(rule || upload) && input("End date", "end", "date")}
            {!upload && input("Currency", "currency")}
            {terms ? (
              <>
                {input("Markup %", "markup", "number")}
                {input("Management fee %", "management", "number")}
                {input("Owner approval above", "limit", "number")}
                {input("Excluded categories, separated by commas", "exclude", "text", false)}
                {input("Supporting communication", "support")}
                <label>
                  <input type="checkbox" name="endTerms" /> Terminate from this date
                </label>
              </>
            ) : upload ? (
              <>
                <label>
                  <input type="checkbox" name="live" /> Live bank statement · apply enabled matching rules
                  after review
                </label>
                <label>
                  Statement, document or conversation
                  <input
                    type="file"
                    required
                    name="file"
                    accept=".csv,.xlsx,.txt,.zip,.pdf,.jpg,.jpeg,.png,.webp"
                  />
                </label>
              </>
            ) : (
              <>
                {input(bill || rule ? "Supplier" : "Counterparty", "supplier")}
                {(bill || rule) && (
                  <>
                    {input("Beneficiary", "beneficiary")}
                    {input("Category", "category")}
                    {bill && input("Repeat monthly through (optional, due days 1–28)", "end", "date", false)}
                  </>
                )}
                {rule ? (
                  <>
                    {input("Per payment", "limit", "number")}
                    {input("Total limit", "cumulative", "number")}
                  </>
                ) : (
                  <>
                    {input(bill ? "Invoice number" : "Statement reference", "reference")}
                    {input(bill ? "Cost" : "Signed amount", "amount", "number")}
                    {!bill && (
                      <>
                        <label>
                          Kind
                          <select name="kind">
                            {[
                              "expense",
                              "income",
                              "booking",
                              "reimbursement",
                              "contribution",
                              "distribution",
                              "opening",
                              "transfer",
                              "card repayment",
                              "refund",
                            ].map((x) => (
                              <option key={x}>{x}</option>
                            ))}
                          </select>
                        </label>
                        {input("Booking deductions", "deduction", "number", false)}
                      </>
                    )}
                  </>
                )}
              </>
            )}
          </>
        )}
        <button>
          {upload ? "Preview file" : terms ? "Send for confirmation" : rule ? "Save version" : "Save"}
        </button>
      </form>
    </details>
  );
}
function Closing({ book, send }: { book: Book; send: Send }) {
  const [account, pick] = useState(""),
    [currency, choose] = useState("DOP"),
    [date, through] = useState("");
  const rows = book.items.filter((t) => t.account === account && t.currency === currency && t.booked <= date);
  // The queue belongs to the importing Admin. Posted bank lines also
  // include movements recorded by a previous Admin on the same account.
  const pending = rows.filter((t) => !t.posted);
  const posted = book.lines.filter(
    (line) => line.account === "bank/" + account && line.currency === currency && line.booked <= date,
  );
  return (
    <details>
      <summary>Verify balance and publish statements</summary>
      <form
        onSubmit={(ev) => {
          ev.preventDefault();
          const data = new FormData(ev.currentTarget);
          send({
            action: "close",
            account,
            end: date,
            note: String(data.get("note")),
            record: { currency, amount: minor(String(data.get("balance"))) },
          });
        }}
      >
        <label>
          Account
          <select value={account} required onChange={(e) => pick(e.target.value)}>
            <option value="">Choose account</option>
            {unique(book.items.map((t) => t.account)).map((x) => (
              <option key={x}>{x}</option>
            ))}
          </select>
        </label>
        <label>
          Currency
          <select value={currency} onChange={(e) => choose(e.target.value)}>
            {unique(["DOP", ...book.items.map((t) => t.currency)]).map((x) => (
              <option key={x}>{x}</option>
            ))}
          </select>
        </label>
        <label>
          Close through
          <input type="date" value={date} required onChange={(e) => through(e.target.value)} />
        </label>
        <label>
          Statement balance
          <input required type="number" step=".01" name="balance" />
        </label>
        <label>
          Statement reference
          <input required name="note" />
        </label>
        <p>
          Reconstructed balance{" "}
          {money(sum(posted, (t) => t.amount) + sum(pending, (t) => t.amount), currency)} · {pending.length}{" "}
          unposted in your queue
        </p>
        <p>Closing locks all entries through this date. Record later adjustments in an open period.</p>
        <button disabled={!rows.length || pending.length > 0}>Verify and publish</button>
      </form>
    </details>
  );
}

function Settlement({ book, send }: { book: Book; send: Send }) {
  const [ids, pick] = useState<string[]>([]),
    [bills, select] = useState<string[]>([]);
  const debit = book.items.filter((t) => !t.historical && !t.posted && t.kind === "expense" && t.amount < 0);
  const eligible = book.bills.filter(
    (b) => b.owner_approved && !b.simulated && ["validated", "settled"].includes(b.state),
  );
  const selected = debit.filter((t) => ids.includes(t.id));
  const invoices = eligible.filter((b) => bills.includes(b.id));
  const currencies = unique([...selected, ...invoices].map((x) => x.currency));
  const difference = sum(selected, (t) => -t.amount) - sum(invoices, (b) => b.cost);
  function toggle(values: string[], id: string) {
    return values.includes(id) ? values.filter((x) => x !== id) : [...values, id];
  }
  if (!eligible.length || !debit.length) return null;
  return (
    <details>
      <summary>Match external payments to invoices</summary>
      <form
        onSubmit={(ev) => {
          ev.preventDefault();
          send({
            action: "settle",
            ids: selected.map((t) => t.id),
            bills: invoices.map((b) => b.id),
            note: String(new FormData(ev.currentTarget).get("note")),
          });
        }}
      >
        <p>
          Select one supplier, account and currency. This records payment outside Reve and posts all selected
          items in the order shown.
        </p>
        <h3>Bank debits</h3>
        {debit.map((t) => (
          <label key={t.id}>
            <input type="checkbox" checked={ids.includes(t.id)} onChange={() => pick(toggle(ids, t.id))} />{" "}
            {t.reference} · {t.counterparty} · {money(t.amount, t.currency)}
          </label>
        ))}
        <h3>Invoices</h3>
        {eligible.map((b) => (
          <label key={b.id}>
            <input
              type="checkbox"
              checked={bills.includes(b.id)}
              onChange={() => select(toggle(bills, b.id))}
            />{" "}
            {b.invoice} · {b.supplier} · {money(b.cost, b.currency)}
          </label>
        ))}
        {currencies.length === 1 && <p>Difference {money(difference, currencies[0])}</p>}
        <label>
          External payment evidence
          <input required name="note" />
        </label>
        <button disabled={currencies.length !== 1 || difference !== 0 || !invoices.length}>
          Record settlement and post
        </button>
      </form>
    </details>
  );
}

function exportJournal(book: Book) {
  const header = ["date", "entry", "property", "currency", "account", "debit", "credit"];
  const rows = book.lines.map((l) => [
    l.booked,
    l.id,
    l.property_id,
    l.currency,
    l.account,
    Math.max(l.amount, 0) / 100,
    Math.max(-l.amount, 0) / 100,
  ]);
  const content = [header, ...rows]
    .map((row) => row.map((x) => '"' + String(x).replaceAll('"', '""') + '"').join(","))
    .join("\r\n");
  const a = document.createElement("a");
  a.download = "reve-journal.csv";
  a.href = URL.createObjectURL(new Blob([content], { type: "text/csv" }));
  a.click();
  URL.revokeObjectURL(a.href);
}
function SourceApproval({ source, book, send }: { source: Book["sources"][number]; book: Book; send: Send }) {
  const groups = Array.from(
    new Map(
      (source.historical ? (source.preview.rows ?? []) : []).map((row) => [
        JSON.stringify([row.counterparty, row.kind]),
        row,
      ]),
    ).values(),
  );
  const authors = unique((source.preview.messages ?? []).map((message) => message.Author));
  const members = book.members?.filter((m) => m.property_id === source.property_id) ?? [];
  if (source.approved_at) {
    return (
      <>
        {authors.map((author) => {
          const id = source.participants?.[author];
          const name = id === "external" ? "External participant" : members.find((m) => m.id === id)?.name;
          return (
            <p key={author}>
              {author} · {name ?? id ?? "Unmapped"}
            </p>
          );
        })}
      </>
    );
  }
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        const fields = new FormData(event.currentTarget);
        const participants = Object.fromEntries(
          authors.map((author, i) => [author, fields.get("person" + i)]),
        );
        const mappings = groups.flatMap(({ counterparty, kind }, i) => {
          const selected = String(fields.get("map" + i) || "");
          if (!selected) return [];
          const [property, owner] = selected.split(".");
          return [{ counterparty, kind, property, owner, category: fields.get("category" + i) }];
        });
        send({ action: "import", id: source.id, property: source.property_id, participants, mappings });
      }}
    >
      {groups.length > 0 && (
        <>
          <h3>Historical allocations</h3>
          <p>
            Approval posts every new row in each mapped group using its dated agreement. Leave split payments
            and uncertain groups for review.
          </p>
          {groups.map((row, i) => (
            <fieldset key={i}>
              <legend>
                {row.counterparty} · {row.kind}
              </legend>
              <label>
                Property and owner
                <select name={"map" + i} defaultValue="">
                  <option value="">Review individually</option>
                  {book.properties.map((p) => (
                    <option key={pair(p)} value={pair(p)}>
                      {p.name} · {p.owner_name}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                Category
                <input name={"category" + i} defaultValue={row.kind} />
              </label>
            </fieldset>
          ))}
        </>
      )}
      {authors.length > 0 && <p>Confirm each author for this property. The archive stays private.</p>}
      {authors.map((author, i) => (
        <label key={author}>
          {author}
          <select name={"person" + i} required defaultValue="">
            <option value="">Identify participant</option>
            <option value="external">External participant</option>
            {members.map((m) => (
              <option value={m.id} key={m.id}>
                {m.name} · {m.role === "manager" ? "Admin" : m.role}
              </option>
            ))}
          </select>
        </label>
      ))}
      <button>{source.historical ? "Approve historical source" : "Approve live matching"}</button>
    </form>
  );
}

function PropertyTimeline({ events }: { events: NonNullable<Book["timeline"]> }) {
  const [filter, setFilter] = useState("");
  const [query, setQuery] = useState("");
  const [count, show] = useState(25);
  const properties = new Map(events.map((e) => [e.property_id, e.property]));
  const rows = events.filter(
    (e) =>
      (!filter || e.property_id === filter) &&
      [e.reference, e.action, e.actor].some((v) => v.toLowerCase().includes(query.trim().toLowerCase())),
  );
  return (
    <section>
      <h2>Property timeline</h2>
      <label>
        Property
        <select value={filter} onChange={(e) => setFilter(e.target.value)}>
          <option value="">All properties</option>
          {Array.from(properties, ([id, name]) => (
            <option key={id} value={id}>
              {name}
            </option>
          ))}
        </select>
      </label>
      <label>
        Find a person, action or reference
        <input type="search" value={query} onChange={(e) => setQuery(e.target.value)} />
      </label>
      {rows.length === 0 && <p>No matching activity.</p>}
      {rows.slice(0, count).map((e, index) => (
        <details key={[e.reference, e.recorded_at, index].join("-")}>
          <summary>
            {new Date(e.recorded_at).toLocaleString()} · {e.property} · {e.action}
          </summary>
          <p>
            {e.actor} · {e.reference}
          </p>
        </details>
      ))}
      {rows.length > count && <button onClick={() => show(count + 25)}>Show earlier activity</button>}
    </section>
  );
}

export function Finance({ section, admin }: { section: string; admin: boolean }) {
  const api = useApi();
  const [book, load] = useState<Book>(),
    [error, fail] = useState(""),
    [busy, wait] = useState(false),
    [done, status] = useState(""),
    [batch, check] = useState<string[]>([]);
  const operation = useRef<ReturnType<typeof operationFor> | undefined>(undefined);
  const refresh = () => api<Book>("/finance").then(load);
  useEffect(() => {
    refresh().catch((e) => fail(e.message));
  }, []);
  async function send(c: Command) {
    if (busy) return;
    fail("");
    wait(true);
    status("");
    try {
      operation.current = operationFor(operation.current, c);
      await api("/finance", { method: "POST", body: { ...c, operation: operation.current.id } });
      await refresh();
      operation.current = undefined;
      status("Saved");
      check([]);
    } catch (e) {
      fail((e as Error).message);
    } finally {
      wait(false);
    }
  }
  const property = (id: string) => book?.properties.find((p) => p.id === id)?.name;
  return (
    <div className="finance" aria-busy={busy}>
      <h1>{section}</h1>
      {section === "Accounting" && <Link to="/workspace/bookings">Stay earnings</Link>}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      <p role="status">{busy ? "Saving…" : done}</p>
      {!book ? (
        !error && <p>Loading records…</p>
      ) : (
        <>
          {admin && !["Overview", "Accounting", "Reports"].includes(section) && (
            <EntryForm section={section} book={book} send={send} />
          )}
          {section === "Reconciliation" && <Settlement book={book} send={send} />}
          {section === "Reconciliation" && <Reconciliation book={book} send={send} />}
          {section === "Accounting" &&
            book.statements?.map((s) => (
              <details key={s.closing + s.property_id + s.owner_id}>
                <summary>
                  Published through {s.through} · {property(s.property_id)} ·{" "}
                  {money(s.opening + s.movement, s.currency)}
                </summary>
                <p>
                  Opening {money(s.opening, s.currency)} · Movement {money(s.movement, s.currency)} including
                  fees of {money(s.fees, s.currency)}
                </p>
              </details>
            ))}
          {section === "Accounting" && <Statement book={book} send={send} />}
          {section === "Overview" && (
            <>
              <h2>{book.items.filter((i) => !i.posted).length} transactions need review</h2>
              <a href="/workspace/finance/Reconciliation">Open reconciliation</a>
              <PropertyTimeline events={book.timeline ?? []} />
              <h2>Recent decisions</h2>
              {book.events.map((e) => (
                <p key={e.id}>
                  {e.recorded_at.slice(0, 16)} · {e.outcome} {e.version && "· Rule v" + e.version} · {e.event}
                </p>
              ))}
            </>
          )}
          {section === "Reports" && (
            <>
              <Closing book={book} send={send} />
              <button onClick={() => exportJournal(book)}>Export journal CSV</button>
              <Statement book={book} send={send} />
            </>
          )}
          {section === "Agreements" &&
            book.terms.map((t) => (
              <section key={t.id}>
                <h2>
                  {property(t.property_id)} · {t.effective}
                </h2>
                <p>
                  {t.terms.terminated
                    ? "Termination"
                    : t.terms.markup / 100 +
                      "% markup · " +
                      t.terms.management / 100 +
                      "% management fee · approval above " +
                      money(t.terms.limit, t.currency)}
                </p>
                <p>
                  {t.terms.support} · {t.confirmed_at ? "Confirmed" : "Awaiting confirmation"}
                </p>
                {!admin && !t.confirmed_at && (
                  <button onClick={() => send({ action: "confirm", id: t.id, property: t.property_id })}>
                    Confirm agreement
                  </button>
                )}
              </section>
            ))}
          {section === "Automation" &&
            book.rules.map((r) => (
              <p key={[r.property_id, r.workflow, r.account, r.version].join("/")}>
                {property(r.property_id)} · {r.account} · {r.workflow} v{r.version} · {r.mode}
              </p>
            ))}
          {section === "Bills and payments" && (
            <>
              {admin && (
                <>
                  <p>Payment execution is simulated. External payments use the bank reference.</p>
                  {batch.length > 0 && (
                    <button onClick={() => send({ action: "authorize", ids: batch })}>
                      Authorize {batch.length} selected
                    </button>
                  )}
                </>
              )}
              {book.bills.map((b) => (
                <section key={b.id}>
                  <h2>
                    {b.supplier} · {money(b.charge, b.currency)}
                  </h2>
                  <p>
                    {property(b.property_id)} · {b.invoice} · {b.category} · due {b.due}
                  </p>
                  <p>
                    Cost {money(b.cost, b.currency)} · {b.simulated ? "Mock · " : ""}
                    {b.state}
                  </p>
                  {!admin && !b.owner_approved && (
                    <button onClick={() => send({ action: "approve", id: b.id, property: b.property_id })}>
                      Approve charge
                    </button>
                  )}
                  {admin && b.state === "validated" && (
                    <label>
                      <input
                        type="checkbox"
                        checked={batch.includes(b.id)}
                        onChange={(e) =>
                          check(e.target.checked ? [...batch, b.id] : batch.filter((id) => id !== b.id))
                        }
                      />{" "}
                      Include in authorization
                    </label>
                  )}
                  {admin &&
                    ["scheduled", "validated", "awaiting owner", "needs review"].includes(b.state) && (
                      <form
                        onSubmit={(ev) => {
                          ev.preventDefault();
                          send({
                            action: "external",
                            id: b.id,
                            property: b.property_id,
                            note: String(new FormData(ev.currentTarget).get("ref")),
                          });
                        }}
                      >
                        <label>
                          Bank reference
                          <input name="ref" required />
                        </label>
                        <button>Record external payment</button>
                      </form>
                    )}
                </section>
              ))}
            </>
          )}
          {section === "Automation" && (
            <details>
              <summary>Bank simulator</summary>
              <p>
                Simulated rows stay outside real account balances. The first page contains a duplicate. The
                second includes a delayed refund.
              </p>
              <button onClick={() => send({ action: "simulate" })}>Sync next mock page</button>
              {book.mock?.map(({ record: r }) => (
                <p key={r.reference}>
                  {r.date} · {r.reference} · {money(r.amount, r.currency)}
                </p>
              ))}
            </details>
          )}
          {section === "Migration Center" && (
            <>
              <p>
                Private previews stay here until reviewed. Historical imports only post groups you map
                explicitly.
              </p>
              {book.sources.map((s) => (
                <details key={s.id}>
                  <summary>
                    {s.historical ? "Historical" : "Live"} · {s.filename} · {property(s.property_id)} ·{" "}
                    {s.approved_at ? "Reviewed" : "Preview"}
                  </summary>
                  <p>
                    {s.account} · {s.coverage_start} to {s.coverage_end}
                  </p>
                  <a href={api.media("/api/v1/finance?source=" + s.id)}>Download original</a>
                  {s.preview.rows?.map((r, i) => (
                    <p key={i}>
                      {r.date} · {r.counterparty} · {r.kind} · {r.reference} · {money(r.amount, r.currency)}{" "}
                      {book.items.some(
                        (t) =>
                          t.reference === r.reference && t.account === s.account && t.currency === r.currency,
                      ) && "· Existing reference"}
                    </p>
                  ))}
                  {s.preview.candidates?.map((v, i) => (
                    <p key={i}>Check terms · {v}</p>
                  ))}
                  <p>{s.preview.text}</p>
                  {s.preview.messages?.map((m, i) => (
                    <p key={i}>
                      {m.Timestamp} · {m.Author} · {m.Text}
                      {m.Attachment &&
                        !s.preview.attachments?.includes(m.Attachment) &&
                        " · File missing from archive"}
                    </p>
                  ))}
                  {s.preview.attachments?.map((filename) => (
                    <p key={filename}>
                      <a
                        href={
                          api.media("/api/v1/finance?source=" + s.id + "&attachment=" + encodeURIComponent(filename))
                        }
                        download={filename}
                      >
                        Download {filename}
                      </a>
                    </p>
                  ))}
                  <SourceApproval source={s} book={book} send={send} />
                </details>
              ))}
            </>
          )}
        </>
      )}
    </div>
  );
}

export { calculate };
