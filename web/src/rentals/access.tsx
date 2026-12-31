import { tr, labelFor, locale } from "../i18n";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { api } from "../api";
import { path, problem } from "./direct";

type Recovery = { id: string; code?: string; until?: string };

export function TripAccess({ tripId }: { tripId: string }) {
  const [result, setResult] = useState<Recovery>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function change(action: "issue" | "revoke") {
    if (busy || !window.confirm(action === "issue"
      ? tr("Create a new code for this trip? Any previous code will stop working.")
      : tr("Revoke the recovery code? You will still have access in this browser."))) return;
    setBusy(true);
    setResult(undefined);
    setError("");
    try {
      setResult(await api<Recovery>(path + "/" + tripId + "/recovery", { method: "POST", body: { action } }));
    } catch (e) {
      setError(problem(e));
    } finally {
      setBusy(false);
    }
  }
  return <details onToggle={e => { if (!e.currentTarget.open) setResult(undefined); }}>
    <summary>{tr("Save a recovery code")}</summary>
    <p>{tr("Keep this trip if you lose access to this browser. Anyone with the code can move this trip and its messages to another browser. Store it privately.")}</p>
    <div className="work-actions">
      <button disabled={busy} onClick={() => void change("issue")}>{tr("Create recovery code")}</button>
      <button className="secondary" disabled={busy} onClick={() => void change("revoke")}>{tr("Revoke code")}</button>
    </div>
    {result && (result.code && result.until ? <div className="direct-form">
      <label>{tr("Single-use recovery code")}
        <input readOnly autoComplete="off" spellCheck={false} value={result.code} onFocus={e => e.currentTarget.select()} />
      </label>
      <p role="status">{tr("Copy all 43 characters now. The code expires")} {new Date(result.until).toLocaleString(locale())} {tr("and cannot be displayed again.")}</p>
      <button className="secondary" onClick={() => setResult(undefined)}>{tr("Hide code")}</button>
    </div> : <p role="status">{tr("Recovery code revoked. Your trip is unchanged.")}</p>)}
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
  </details>;
}

export function RecoverTrip() {
  const navigate = useNavigate();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return <details>
    <summary>{tr("Recover a trip")}</summary>
    <form className="direct-form" autoComplete="off" onSubmit={async e => {
      e.preventDefault();
      const form = e.currentTarget;
      if (busy) return;
      const code = String(new FormData(form).get("code")).trim();
      setBusy(true);
      setError("");
      form.reset();
      try {
        await api("/direct/session", { method: "POST" });
        const result = await api<Recovery>("/direct/recover", { method: "POST", body: { code } });
        navigate("/trips/" + result.id);
      } catch (e) {
        setError(problem(e));
      } finally {
        setBusy(false);
      }
    }}>
      <p>{tr("Move one Direct Reve trip and its messages to this browser. The previous browser will lose access to this trip. Use a private device.")}</p>
      <label>{tr("Recovery code")}<input name="code" type="password" required autoComplete="off" autoCapitalize="none" spellCheck={false} maxLength={80} /></label>
      <button disabled={busy}>{tr("Move trip here")}</button>
      {error && <p role="alert" className="error">{labelFor(error)}</p>}
      <p>{tr("Used codes cannot be reused. If a transfer was interrupted, reload My trips here first. Without a code, use the original browser.")}</p>
    </form>
  </details>;
}
