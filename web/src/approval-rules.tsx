import { useRef, useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { useApi, type ApprovalRule, type Property } from "./api";
import { RecordView } from "./records";

export function ApprovalRules() {
  return <>
    <Link className="back" to="/workspace/spending">Back to spending</Link>
    <h1>Automatic approvals</h1>
    <RecordView<Property[]> path="/properties">{(properties) => <PropertyRules properties={properties} />}</RecordView>
  </>;
}

function PropertyRules({ properties }: { properties: Property[] }) {
  const [propertyId, setPropertyId] = useState(properties[0]?.id);
  if (!propertyId) return <p className="muted">No properties available.</p>;
  const path = `/properties/${propertyId}/approval-rules`;
  return <>
    <div className="task-form">
      <label>Property<select value={propertyId} onChange={(event) => setPropertyId(event.target.value)}>
        {properties.map((property) => <option key={property.id} value={property.id}>{property.name}</option>)}
      </select></label>
    </div>
    <RecordView<ApprovalRule[]> key={propertyId} path={path}>{(rules) => <RuleEditor path={path} initial={rules} />}</RecordView>
  </>;
}

function RuleEditor({ path, initial }: { path: string; initial: ApprovalRule[] }) {
  const api = useApi();
  const [rules, setRules] = useState(initial);
  const [editing, setEditing] = useState<ApprovalRule>();
  const [byCategory, setByCategory] = useState(false);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  const inFlight = useRef(false);
  const form = useRef<HTMLFormElement>(null);

  function edit(rule?: ApprovalRule) {
    setEditing(rule);
    setByCategory(Boolean(rule?.category));
    form.current?.reset();
    setError("");
    setStatus("");
  }

  async function update(action: () => Promise<void>, success: string) {
    if (inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    setStatus("");
    setError("");
    try {
      await action();
      setStatus(success);
    } catch (error) {
      setError(error instanceof Error ? error.message : "Could not update the rule.");
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const body = {
      currency: editing?.currency ?? String(fields.get("currency")).trim(),
      category: editing?.category ?? (byCategory ? String(fields.get("category")).trim() : ""),
      limit: String(fields.get("limit")).trim(),
    };
    if (byCategory && !body.category) {
      setError("Enter a category.");
      return;
    }
    void update(async () => {
      const saved = await api<ApprovalRule>(path, { method: "PUT", body });
      setRules((current) => [...current.filter((rule) => rule.id !== saved.id), saved].sort((a, b) =>
        a.currency.localeCompare(b.currency) || (a.category ?? "").localeCompare(b.category ?? "")));
      edit();
    }, "Rule saved.");
  }

  function remove(rule: ApprovalRule) {
    void update(async () => {
      await api<void>(path + "/" + rule.id, { method: "DELETE" });
      setRules((current) => current.filter((item) => item.id !== rule.id));
      if (editing?.id === rule.id) edit();
    }, "Rule removed.");
  }

  return <>
    {rules.length > 0 && <ul className="work-history">{rules.map((rule) => <li key={rule.id}>
      <strong>{rule.category ? `${rule.category} category` : "General limit"}</strong>
      <p>Below {rule.limit} {rule.currency}</p>
      <div className="work-actions">
        <button type="button" className="secondary" disabled={busy} onClick={() => edit(rule)}>Edit rule</button>
        <button type="button" className="secondary" disabled={busy} onClick={() => remove(rule)}>Remove rule</button>
      </div>
    </li>)}</ul>}
    <p className="muted">A category rule takes precedence over the general limit in the same currency. Requests below the selected limit are approved automatically.</p>
    <form key={editing?.id} ref={form} className="task-form" onSubmit={save}>
      <label>Rule type<select value={byCategory ? "category" : "general"} disabled={busy || Boolean(editing)}
        onChange={(event) => setByCategory(event.target.value === "category")}>
        <option value="general">General limit</option>
        <option value="category">Category rule</option>
      </select></label>
      <label>Currency code<input name="currency" required maxLength={3} autoCapitalize="characters"
        defaultValue={editing?.currency ?? "DOP"} readOnly={Boolean(editing)} disabled={busy} /></label>
      {byCategory && <label>Category<input name="category" required maxLength={80}
        defaultValue={editing?.category} readOnly={Boolean(editing)} disabled={busy} /></label>}
      <label>Limit<input name="limit" required inputMode="decimal" maxLength={19} defaultValue={editing?.limit} disabled={busy} /></label>
      <div className="work-actions">
        <button disabled={busy}>Save rule</button>
        {editing && <button type="button" className="secondary" disabled={busy} onClick={() => edit()}>Cancel editing</button>}
      </div>
    </form>
    {error && <p className="error" role="alert">{error}</p>}
    {status && <p role="status">{status}</p>}
  </>;
}
