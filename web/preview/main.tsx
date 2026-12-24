import { createRoot } from "react-dom/client";
import { useState } from "react";
import "../src/style.css";
import { Reconciliation, Statement, calculate, type Book } from "../src/finance";

const properties = [
  { id: "mare", name: "Casa Maré", owner: "ines", owner_name: "Inês" },
  { id: "villa", name: "Villa Jacaranda", owner: "elena", owner_name: "Elena" },
];
const items = [
  "Ferretería Central",
  "Electricity provider",
  "Caribbean Stays",
  "Las Palmas Laundry",
  "Pool service",
  "Garden supplies",
  "Owner contribution",
].map((counterparty, i) => ({
  id: String(i),
  reference: "DEC-" + (248 - i),
  counterparty,
  booked: "2026-12-" + (22 - i),
  account: i === 2 ? "Travel USD" : "Shared DOP",
  currency: i === 2 ? "USD" : "DOP",
  kind: i === 2 ? "booking" : i === 6 ? "contribution" : "expense",
  amount: [-1000000, -820000, 194000, -455000, -225000, -380000, 1250000][i],
  deduction: i === 2 ? 6000 : 0,
  posted: i === 6,
  review: [
    "Allocation needed",
    "Missing evidence",
    "Fee discrepancy",
    "Matched",
    "Missing evidence",
    "Allocation needed",
    "Posted",
  ][i],
}));
const parts = properties.map((p, i) => ({
  property: p.id,
  owner: p.owner,
  category: "Supplies",
  evidence: "HC-018" + i,
  percent: i ? 4000 : 6000,
  amount: 0,
}));
const sample: Book = {
  properties,
  items,
  terms: properties.flatMap((p, i) =>
    ["USD", "DOP"].map((currency) => ({
      id: "AM-" + i + currency,
      property_id: p.id,
      owner_id: p.owner,
      currency,
      effective: "2026-01-01",
      confirmed_at: "2026-01-01",
      terms: { markup: i ? 2000 : 1000, management: 500, limit: 1500000, support: "Annual agreement" },
    })),
  ),
  entries: [
    {
      id: "initial",
      kind: "contribution",
      property_id: "mare",
      name: "Casa Maré",
      item: "6",
      reference: "DEC-242",
      category: "Contribution",
      booked: items[6].booked,
      bank: 1250000,
      owner_delta: 1250000,
      currency: "DOP",
      fee: 0,
      rate: 0,
      evidence: "Deposit",
      agreement: "AM-0DOP",
      discussion: [],
    },
  ],
  rules: [
    {
      property_id: "mare",
      account: "Shared DOP",
      workflow: "expenses",
      mode: "assisted",
      version: 1,
      settings: { counterparty: items[0].counterparty.toUpperCase(), parts },
    },
  ],
  events: [],
  bills: [],
  sources: [],
  evidence: [
    {
      id: "Laundry receipt",
      property_id: "villa",
      currency: "DOP",
      amount: 4550,
      status: "approved",
      description: "Laundry · 18 Dec",
      category: "Cleaning",
    },
  ],
  lines: [],
};

function Preview() {
  const [book, set] = useState(sample),
    [page, open] = useState("Reconciliation"),
    [status, note] = useState("");
  const send: Parameters<typeof Reconciliation>[0]["send"] = (c) => {
    const t = book.items.find((i) => i.id === c.id);
    const parts = c.parts || [];
    if (c.action === "rule") {
      set({
        ...book,
        rules: [
          {
            property_id: parts[0].property,
            account: String(c.account),
            workflow: "expenses",
            mode: "assisted",
            version: 2,
            settings: { counterparty: (c.record as { counterparty: string }).counterparty.toUpperCase(), parts },
          },
          ...book.rules,
        ],
      });
      note("Distribution saved for this preview.");
      return;
    }
    if (c.action === "discuss") {
      set({
        ...book,
        entries: book.entries.map((e) =>
          e.id === c.id ? { ...e, discussion: [...e.discussion, c.note || ""] } : e,
        ),
      });
      return;
    }
    if (!t) return;
    const posted = c.action !== "evidence";
    const entries = calculate(book, t, parts).map((r, i) => ({
      id: t.id + "." + i,
      property_id: parts[i].property,
      name: properties.find((p) => p.id === parts[i].property)!.name,
      reference: t.reference,
      category: parts[i].category,
      evidence: parts[i].evidence,
      agreement: r.contract!.id,
      bank: r.bank,
      kind: t.kind,
      booked: t.booked,
      currency: t.currency,
      owner_delta: r.delta,
      fee: r.fee,
      rate: r.rate,
      item: t.id,
      discussion: [],
    }));
    set({
      ...book,
      entries: [...entries, ...book.entries.filter((e) => e.item !== t.id)],
      items: book.items.map((i) =>
        i === t ? { ...i, posted, review: posted ? "Posted" : "Missing evidence" } : i,
      ),
    });
    note(t.reference + (posted ? " posted. Open Accounting to review the charges." : " flagged for evidence."));
  };
  return (
    <div className="workspace">
      <header className="topbar">
        <strong className="wordmark">Reve</strong>
        <span>Sample data · December 2026</span>
        <button className="secondary" onClick={() => location.reload()}>
          Reset
        </button>
      </header>
      <aside className="sidebar">
        <p>Admin workspace</p>
        <nav>
          {["Reconciliation", "Accounting"].map((x) => (
            <a
              key={x}
              href={"#" + x}
              aria-current={page === x ? "page" : undefined}
              onClick={() => {
                open(x);
                note("");
              }}
            >
              {x}
            </a>
          ))}
          <a href="./phone/index.html">Phone workflows</a>
        </nav>
      </aside>
      <main className="workspace-content">
        <div className="finance">
          <h1>{page}</h1>
          <p role="status">{status}</p>
          {page === "Reconciliation" ? (
            <Reconciliation initialMonth="2026-12" book={book} send={send} />
          ) : (
            <Statement book={book} send={send} />
          )}
        </div>
      </main>
    </div>
  );
}
createRoot(document.getElementById("root")!).render(<Preview />);
