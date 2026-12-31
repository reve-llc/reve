import { useLayoutEffect, useRef, useState } from "react";
import { labelFor, locale, quantity, tr } from "../i18n";
import { Icon } from "./dusk";
import properties from "./portfolio.json";

// Combine the JSON variants so optional plan facts can be unknown on any listing.
type Listing = typeof properties[number];
export type Property = { [K in keyof Listing]: Listing[K] };
const areas = [...new Set(properties.map(p => p.area))].sort();

function group(kind: string) {
  if (kind === "House" || kind === "Villa") return "Houses & villas";
  if (kind === "Apartment" || kind === "Penthouse") return "Apartments & penthouses";
  return kind;
}

const kinds = [...new Set(properties.map(p => group(p.kind)))].sort();
const residential = (kind: string) => kind !== "Land" && kind !== "Commercial";

export function codes(p: Property) {
  return [p.code, ...p.aliases];
}

export function byCode(value: string) {
  const code = value.trim().replace(/^#/, "");
  return properties.find(p => codes(p).some(n => String(n) === code));
}

export function readFilters(search: URLSearchParams) {
  const kind = group(search.get("kind") ?? "");
  return {
    kind, area: search.get("area") ?? "",
    beds: residential(kind) ? Number(search.get("beds")) || 0 : 0,
    max: Number(search.get("max")) || 0,
  };
}

type Filters = ReturnType<typeof readFilters>;

export function summary({ kind, area, beds, max }: Filters) {
  return [
    labelFor(kind), area,
    beds && tr("{{count}}+ beds", { count: beds.toLocaleString(locale()) }),
    max && tr("Up to US${{price}}", { price: max.toLocaleString(locale()) }),
  ].filter(Boolean).join(" · ");
}

// Use one plan for both constraints and for the displayed price and dimensions.
export function matchingPlan(p: Property, { beds, max }: Filters): Property | undefined {
  const fits = (plan: { bedrooms: number | null; usd: number | null }) =>
    (!beds || (plan.bedrooms ?? 0) >= beds) && (!max || (plan.usd && plan.usd <= max));
  if (fits(p)) return p;
  const plan = p.additionalPlans?.find(fits);
  if (plan) return { ...p, baths: null, halfBaths: null, parking: null, ...plan };
}

export function results(collection: Property[], filters: Filters) {
  const matches: Property[] = [];
  for (const p of collection) {
    if (filters.area && filters.area !== p.area) continue;
    if (filters.kind && filters.kind !== group(p.kind)) continue;
    const plan = matchingPlan(p, filters);
    if (plan) matches.push(plan);
  }
  return matches;
}

// Accept plain digits, the displayed local grouping, or the original US grouping.
function parseBudget(value: string) {
  const digits = value.replace(/[٠-٩]/g, d => String(d.charCodeAt(0) - 0x660));
  const amount = Number(digits.replace(/\D/g, ""));
  if (!Number.isSafeInteger(amount) || amount <= 0) return NaN;
  if (/^\d+$/.test(digits) || /^\d{1,3}(,\d{3})+$/.test(digits)) return amount;
  return value === amount.toLocaleString(locale()) ? amount : NaN;
}

export function FilterDialog({ initial, close, apply, openListing }: {
  initial: Filters; close: () => void; apply: (params: URLSearchParams) => void; openListing: (property: Property) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [kind, setKind] = useState(initial.kind);
  const [area, setArea] = useState(initial.area);
  const [beds, setBeds] = useState(initial.beds);
  const [budget, setBudget] = useState(initial.max ? initial.max.toLocaleString(locale()) : "");
  const [mode, setMode] = useState<"filters" | "lookup" | "missing">("filters");
  const lookup = mode !== "filters";
  const max = budget ? parseBudget(budget) : 0;
  const valid = Number.isFinite(max);
  const filters = { kind, area, beds, max: valid ? max : 0 };
  const count = results(properties, filters).length;

  useLayoutEffect(() => {
    const element = dialog.current!;
    element.showModal();
    return () => element.close();
  }, []);

  function options(field: "kind" | "area" | "beds", values: (string | number)[]) {
    return values.map(value => {
      const next = { ...filters, [field]: value };
      if (!residential(next.kind)) next.beds = 0;
      const n = results(properties, next).length;
      const label = typeof value === "number" ? value.toLocaleString(locale()) + "+"
        : field === "kind" ? labelFor(value) : value;
      return <option key={value} value={value} disabled={!n && filters[field] !== value}>
        {label} ({n.toLocaleString(locale())})
      </option>;
    });
  }

  return <dialog className="sale-search" ref={dialog} aria-labelledby="filter-title" onCancel={close}>
    <div className="row">
      <h2 id="filter-title">{lookup ? tr("Find by code") : tr("Filter properties")}</h2>
      <button type="button" className="circle" aria-label={tr("Close")} onClick={close}><Icon name="close" /></button>
    </div>
    {lookup ? <form key="lookup" onSubmit={event => {
      event.preventDefault();
      const p = byCode(String(new FormData(event.currentTarget).get("code")));
      if (p) openListing(p);
      else setMode("missing");
    }}>
      <label>{tr("Property code")}<input name="code" inputMode="numeric" required autoFocus placeholder={tr("e.g. 1009")}
        onChange={() => setMode("lookup")} /></label>
      {mode === "missing" && <p role="alert">{tr("No property found. Check the code and try again.")}</p>}
      <div className="row">
        <button type="button" className="clear" onClick={() => setMode("filters")}>{tr("Back to filters")}</button>
        <button className="primary">{tr("View property")} <Icon name="right" /></button>
      </div>
    </form> : <form key="filters" onSubmit={event => {
      event.preventDefault();
      if (!valid || !count) return;
      const params = new URLSearchParams();
      for (const [key, value] of Object.entries(filters)) {
        if (value) params.set(key, String(value));
      }
      apply(params);
    }}>
      <label>{tr("Property type")}<select name="kind" value={kind} onChange={event => {
        const kind = event.target.value;
        setKind(kind);
        if (!residential(kind)) setBeds(0);
      }}>
        <option value="">{tr("All types")}</option>
        {options("kind", kinds)}
      </select></label>
      <label>{tr("Neighborhood")}<select name="area" value={area} onChange={e => setArea(e.target.value)}>
        <option value="">{tr("All neighborhoods")}</option>
        {options("area", areas)}
      </select></label>
      <div className="limits">
        {residential(kind) && <label>{tr("Min. bedrooms")}<select name="beds" value={beds}
          onChange={e => setBeds(Number(e.target.value))}>
          <option value="0">{tr("Any")}</option>
          {options("beds", [1, 2, 3, 4, 5])}
        </select></label>}
        <label>{tr("Max price (USD)")}<input name="max" inputMode="numeric" placeholder={tr("Any price")}
          value={budget} aria-invalid={!valid} onChange={e => setBudget(e.target.value)} /></label>
      </div>
      {!valid && <p role="alert">{tr("Enter a positive whole amount in USD.")}</p>}
      <div className="row">
        <button type="button" className="clear" onClick={() => {
          setKind("");
          setArea("");
          setBeds(0);
          setBudget("");
        }}>{tr("Clear filters")}</button>
        <button className="primary" disabled={!valid || !count} aria-live="polite">
          {!valid ? tr("Check price") : count ? tr("Show {{name}}", { name: quantity("property", count) }) : tr("No matches")}
        </button>
      </div>
      <button type="button" className="lookup" onClick={() => setMode("lookup")}>
        {tr("Find by code")} <Icon name="right" />
      </button>
    </form>}
  </dialog>;
}
