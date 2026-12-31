import { tr, labelFor, locale } from "./i18n";
import { useState } from "react";
import { useApi } from "./api";
import { RecordView } from "./records";
import { useSave } from "./scheduling";

type Offer = { version: string; amount: number; currency: string; basis: string };
type Choice = {
  method: string; health: string; revoked: boolean; restriction: string;
  capabilities: { operation: string; available: boolean; requiredGrant: string; limitation?: string }[] | null;
};
type Route = {
  method: string; mode: string; dailyLimit: number; direction: string;
  effective: string; reason: string; pending: boolean;
};
type Provider = {
  name: string; onboarding: string; evidence: string;
  operations: Record<string, { approval: string; next: string; evidence: string }>;
};
type Policy = {
  native?: boolean; provider?: Provider;
  revision: number; simulator: boolean; offer: Offer; accepted: Offer | null;
  choices: Choice[]; routes: Record<string, Route>;
  proposals: { id: string; outcome: string; reason: string; request: { body: string }; method: string }[];
  history: { at: string; action: string; actor: string; detail: { method?: string; operation?: string;
    mode?: string; outcome?: string; health?: string; revoked?: boolean } & Partial<Offer> }[];
};
const labels: Record<string, string> = {
  api: "Official API", delegated_api: "Delegated API", calendar: "Calendar", email: "Email",
  native: "Direct Reve", browser: "Owner browser", channel_manager: "Mock channel manager", simulator: "Simulator",
};
export function methodLabel(method: string) {
  return labelFor(labels[method] ?? method);
}

const modes: Record<string, string> = {
  manual: "Manual · Admin decides", observation: "Observation · record only",
  assisted: "Assisted · require approval", automatic: "Automatic · apply daily limit",
};
const price = (offer: Offer) => offer.currency + " " + (offer.amount / 100).toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + " " + offer.basis;
type Change = (input: object, notice: string) => void;

export function BookingPolicy({ connection, properties }: {
  connection: string; properties: { id: string; name: string }[];
}) {
  const [property, setProperty] = useState(properties[0]?.id);
  const [refresh, setRefresh] = useState(0);
  if (!properties.length) return <p>{tr("Confirm a mapping to choose routes and automation for a property.")}</p>;
  const path = "/booking/accounts/" + connection + "/policy?propertyId=" + property;
  return <section>
    <h2>{tr("Routing and costs")}</h2>
    <div className="task-form">
      <label>{tr("Policy property")}<select value={property} onChange={e => setProperty(e.target.value)}>
        {properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
      </select></label>
      <button className="secondary" onClick={() => setRefresh(n => n + 1)}>{tr("Refresh policy")}</button>
    </div>
    <RecordView<Policy> path={path} key={path + refresh}>
      {initial => <Controls initial={initial} path={path} />}
    </RecordView>
  </section>;
}

function ProviderAccess({ provider, operation, choices }: {
  provider: Provider; operation: string; choices: Choice[];
}) {
  const requirement = provider.operations[operation];
  return <>
    <h3>{provider.name} {tr("· Live access blocked")}</h3>
    <p>{labelFor(provider.onboarding)} <a href={provider.evidence} target="_blank" rel="noreferrer">{tr("Check provider access")}</a></p>
    <p><strong>{tr("Still required")}</strong> · {labelFor(requirement.approval)}</p>
    <p>{labelFor(requirement.next)} <a href={requirement.evidence} target="_blank" rel="noreferrer">{tr("Provider guidance")}</a></p>
    <details><summary>{tr("Pilot permissions for")} {operation}</summary>
      <p>{tr("Pilot grants apply only to synthetic records. No live account, fee or payment is enabled.")}</p>
      {choices.map(c => {
        const cap = c.capabilities?.find(item => item.operation === operation);
        return <p key={c.method}><strong>{methodLabel(c.method)}</strong> · {cap?.available ? tr("Granted") :
          labelFor(cap?.limitation ?? "Unsupported in pilot")} · {cap?.requiredGrant ?? operation}
          {!cap?.available && <><br/>{labelFor(c.restriction)}</>}
        </p>;
      })}
    </details>
  </>;
}

function Controls({ initial, path }: { initial: Policy; path: string }) {
  const api = useApi();
  const [policy, setPolicy] = useState(initial);
  const [notice, setNotice] = useState("");
  const [operation, setOperation] = useState("message.send");
  const { save, saving, error } = useSave();
  const route = policy.routes[operation];
  const { offer, accepted } = policy;
  const paid = policy.choices.some(c => c.method === "channel_manager" && c.health === "healthy");
  const change: Change = (input, success) => {
    setNotice("");
    void save(async () => {
      const next = await api<Policy>(path, { method: "POST", body: { ...input, revision: policy.revision } });
      setPolicy(next);
      setNotice(success);
    });
  };
  return <>
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
    {notice && <p role="status">{labelFor(notice)}</p>}
    <p>{tr("Routine reads use free methods unless you choose a specific route. If a chosen method loses access, the action stops. No real payments are made.")}</p>
    <details><summary>{tr("Compare methods and permissions")}</summary>
      {policy.choices.map(c => <div key={c.method}>
        <h3>{methodLabel(c.method)} · {c.revoked ? tr("revoked") : labelFor(c.health)}</h3>
        <p>{c.method === "channel_manager" ? price(offer) : tr("No pilot fee")}. {labelFor(c.restriction)}</p>
        {c.capabilities?.map(cap => <p key={cap.operation}>{cap.operation} · {cap.available ? policy.native ? tr("Granted") : tr("Pilot grant") : labelFor(cap.limitation ?? "")}</p>)}
      </div>)}
    </details>
    {!policy.native && <>
    <details><summary>{tr("Optional mock channel manager ·")} {price(offer)}</summary>
      <p>{tr("Simulated reservation and availability reads and guest replies only. Approval covers this connection and selected property. Choose a route separately. The mock plan never bills an account.")}</p>
      <p>{tr("Current terms ·")} {offer.version} · {price(offer)}</p>
      {accepted && <p>{tr("Approved ·")} {accepted.version} · {price(accepted)}</p>}
      {accepted && !paid && <p role="alert">{tr("The terms changed. Paid routes are paused until you approve the new price.")}</p>}
      {!paid && <form className="task-form" onSubmit={e => {
        e.preventDefault();
        change({ action: "accept", offer }, "Mock terms approved for this property and connection.");
      }}>
        <label><input type="checkbox" required /> {tr("I approve")} {price(offer)} {tr("for this mock plan.")}</label>
        <button disabled={saving}>{tr("Approve mock terms")}</button>
      </form>}
      {accepted && <button disabled={saving} className="secondary" onClick={() =>
        change({ action: "revoke" }, "Mock payment approval revoked.")}>{tr("Revoke approval")}</button>}
    </details>
    <p>{tr("The free simulator keeps booking actions and test messages inside Reve.")}</p>
    <button disabled={saving} className="secondary" onClick={() => change(
      { action: policy.simulator ? "disable_simulator" : "enable_simulator" }, "Simulator access updated.",
    )}>{policy.simulator ? tr("Disable") : tr("Enable")} {tr("booking simulator")}</button>
    </>}
    <h3>{tr("Operations")}</h3>
    <div className="task-form"><label>{tr("Operation")}<select disabled={saving} value={operation} onChange={e => setOperation(e.target.value)}>
      {Object.entries(policy.routes).map(([op, r]) => <option key={op} value={op}>{op} · {labelFor(labels[r.effective] ?? "Unavailable")}</option>)}
    </select></label></div>
    <p>{route.direction === "read" ? tr("Read") : tr("Write")} · {labelFor(labels[route.effective] ?? route.reason)}</p>
    {policy.provider && <ProviderAccess provider={policy.provider} operation={operation} choices={policy.choices} />}
    {!(["event.acknowledge", "connection.connect", "connection.disconnect"].includes(operation)) &&
      <Rule key={operation + policy.revision} {...{ operation, route, choices: policy.choices, saving, change }} />}
    {!policy.native && operation === "message.send" && <Replies {...{ policy, saving, change }} />}
    <details><summary>{tr("Recent routing history")}</summary>
      {!policy.history.length && <p>{tr("No changes yet.")}</p>}
      {policy.history.map(({ action, at, detail: d, actor }, index) => <p key={index}>
        {new Date(at).toLocaleString(locale())} · {labelFor(action.replaceAll("_", " "))}<br/>
        {[d.method && methodLabel(d.method), d.operation, d.mode && labelFor(d.mode), d.outcome && labelFor(d.outcome),
          d.revoked ? tr("revoked") : d.health && labelFor(d.health),
          d.version && d.currency && d.amount && d.basis && d.version + " · " + price(d as Offer)].filter(Boolean).join(" · ")}
        <br/>{action === "access" ? tr("Connection Admin") : tr("Admin")} {actor}
      </p>)}
    </details>
  </>;
}

function Rule({ operation, route, choices, saving, change }: {
  operation: string; route: Route; choices: Choice[]; saving: boolean; change: Change;
}) {
  const [mode, setMode] = useState(route.mode);
  return <form className="task-form" onSubmit={e => {
    e.preventDefault();
    const fields = new FormData(e.currentTarget);
    change({ action: "rule", rule: { operation, mode, method: fields.get("method"),
      dailyLimit: Number(fields.get("dailyLimit") ?? 0) } }, "Routing rule saved.");
  }}>
    <label>{tr("Method")}<select name="method" defaultValue={route.method}>
      <option value="">{route.direction === "read" ? tr("Automatic · free only") : tr("No writes")}</option>
      {choices.map(c => <option key={c.method} value={c.method}
        disabled={!c.capabilities?.some(cap => cap.operation === operation && cap.available)}>{methodLabel(c.method)}</option>)}
    </select></label>
    {route.direction === "write" && <>
      <label>{tr("Decision mode")}<select value={mode} onChange={e => setMode(e.target.value)}>
        {Object.entries(modes).map(([key, name]) => <option key={key} value={key}>{labelFor(name)}</option>)}
      </select></label>
      {mode === "automatic" && <label>{tr("Maximum actions per UTC day")}<input type="number" name="dailyLimit" required min={1} max={10000} defaultValue={route.dailyLimit || 1}/></label>}
    </>}
    <button disabled={saving || route.pending}>{tr("Save routing rule")}</button>
  </form>;
}

function Replies({ policy, saving, change }: { policy: Policy; saving: boolean; change: Change }) {
  const [id, setID] = useState(() => crypto.randomUUID());
  return <details><summary>{tr("Test a guest reply")}</summary>
    <p>{tr("Use synthetic text only. This uses the saved rule. Browser replies go to the paired pilot thread. A queued reply still needs confirmation.")}</p>
    <form className="task-form" onSubmit={e => {
      e.preventDefault();
      const fields = new FormData(e.currentTarget);
      change({ action: "propose", body: String(fields.get("body")).trim(), ambiguous: fields.has("ambiguous"), id }, "Review the decision below.");
    }}>
      <label>{tr("Sample reply")}<input name="body" maxLength={160} required defaultValue="Welcome to your stay."/></label>
      <label><input type="checkbox" name="ambiguous" /> {tr("Simulate an uncertain recipient")}</label>
      {policy.proposals.some(p => p.id === id)
        ? <button type="button" className="secondary" onClick={() => setID(crypto.randomUUID())}>{tr("Prepare another test")}</button>
        : <button disabled={saving}>{tr("Apply saved rule")}</button>}
    </form>
    {policy.proposals.map(p => <div key={p.id}>
      <p><strong>{labelFor(p.outcome)}</strong> · {labelFor(labels[p.method] ?? "No route")}<br/>{p.request.body} {labelFor(p.reason)}</p>
      {(p.outcome === "manual" || p.outcome === "approval") && <div className="work-actions">
        <button disabled={saving} onClick={() => change({ action: p.outcome === "manual" ? "decide" : "approve", id: p.id }, "Decision recorded.")}>
          {p.outcome === "manual" ? tr("Send test reply") : tr("Approve test reply")}</button>
        <button disabled={saving} className="secondary" onClick={() => change({ action: "decline", id: p.id }, "Reply declined.")}>{tr("Decline")}</button>
      </div>}
      {p.outcome === "pending" && <button className="secondary" disabled={saving} onClick={() =>
        change({ action: "reconcile", id: p.id }, "Checked the original delivery. No reply was resent.")}>{tr("Check delivery")}</button>}
    </div>)}
  </details>;
}
