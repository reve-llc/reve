import { useApi } from "./api";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { QRCodeCanvas } from "qrcode.react";
import { api, type Property, type User } from "./api";
import { RentalsHeader } from "./rentals/site";

type Device = Pick<User, "id" | "name" | "role"> & {
  propertyId: string;
  status: "pending" | "active" | "expired" | "inactive";
};
type Invitation = { account: Device; token: string; expiresAt: string };
const prefix = window.location.origin + "/join#";

function message(error: unknown) {
  return error instanceof Error ? error.message : "Could not complete this request. Try again.";
}

export function Join({ onSignIn }: { onSignIn: (user: User) => void }) {
  const { hash } = useLocation();
  const navigate = useNavigate();
  const [code, setCode] = useState(hash.slice(1));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    if (hash) {
      setCode(hash.slice(1));
      navigate("/join", { replace: true });
    }
  }, [hash, navigate]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    const value = code.trim();
    const token = value.startsWith(prefix) ? value.slice(prefix.length) : value;
    if (!/^[A-Za-z0-9_-]{43}$/.test(token)) {
      setError("Use a Reve invitation for this workspace.");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const result = await api<{ user: User }>("/session/invitation", { method: "POST", body: { token } });
      onSignIn(result.user);
    } catch (error) {
      setError(message(error));
    } finally {
      setBusy(false);
    }
  }

  return <div className="auth-page">
    <RentalsHeader />
    <main className="auth-content">
      <h1>Sign in with an invitation</h1>
      <p>This invitation works once. To sign in on Android, paste the link or scan the QR code inside Reve.</p>
      <form onSubmit={submit}>
        <label>Invitation link or code<input value={code} onChange={e => setCode(e.target.value)}
          autoComplete="off" spellCheck={false} autoCapitalize="none" required /></label>
        {error && <p className="error" role="alert">{error}</p>}
        <button disabled={busy}>{busy ? "Signing in…" : "Sign in on this browser"}</button>
      </form>
      <p className="auth-link"><Link to="/accept-invitation">Use an email invitation</Link></p>
      <p className="auth-link"><Link to="/sign-in">Back to sign in</Link></p>
    </main>
  </div>;
}

function Share({ sent, property, done }: { sent: Invitation; property: string; done: () => void }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const link = prefix + sent.token;
  const [feedback, setFeedback] = useState("");
  return <section className="details invite-form">
    <h2>{sent.account.name}</h2>
    <p>{property} · {sent.account.role}</p>
    <QRCodeCanvas ref={canvas} value={link} size={240} marginSize={4} title="One-time Reve sign-in QR code" />
    <p>In Reve, choose <strong>Accept an invitation</strong>, then <strong>Scan QR code</strong>.</p>
    <p>Share privately. The first person to use this link or QR code gets access. It expires {new Date(sent.expiresAt).toLocaleString()}.</p>
    <label>Invitation link<input readOnly value={link} onFocus={e => e.target.select()} /></label>
    <div className="invite-actions">
      <button type="button" onClick={async () => {
        try {
          await navigator.clipboard.writeText(link);
          setFeedback("Link copied.");
        } catch { setFeedback("Select the link above and copy it."); }
      }}>Copy link</button>
      <button type="button" className="secondary" onClick={() => {
        if (!canvas.current) return;
        const download = document.createElement("a");
        download.href = canvas.current.toDataURL();
        download.download = "reve-invitation.png";
        download.click();
      }}>Save QR code</button>
      <button type="button" className="secondary" onClick={done}>Done</button>
    </div>
    <p role="status">{feedback}</p>
  </section>;
}

export function DeviceAccounts({ properties }: { properties: Property[] }) {
  const api = useApi();
  const [sent, setSent] = useState<Invitation>();
  const [devices, setDevices] = useState<Device[]>([]);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const propertyName = (device: Device) => properties.find(p => p.id === device.propertyId)?.name ?? "";

  useEffect(() => {
    const abort = new AbortController();
    api<Device[]>("/device-accounts", { signal: abort.signal }).then(setDevices, e => {
      if (!abort.signal.aborted) setError(message(e));
    }).finally(() => { if (!abort.signal.aborted) setBusy(false); });
    return () => abort.abort();
  }, []);

  async function issue(device?: Device, body?: object) {
    if (device && !window.confirm(`Invite ${device.name} again at ${propertyName(device)}? This signs out their device and cancels the old invitation.`)) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const result = await api<Invitation>(device ? `/device-accounts/${device.id}/invitation` : "/device-accounts", { method: "POST", body });
      setSent(result);
      setDevices(current => [result.account, ...current.filter(d => d.id !== result.account.id)]);
      window.scrollTo(0, 0);
    } catch (error) { setError(message(error)); }
    finally { setBusy(false); }
  }

  async function revoke(device: Device) {
    if (!window.confirm(`Revoke access for ${device.name} at ${propertyName(device)}? This signs out their device and cancels any invitation.`)) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      await api(`/device-accounts/${device.id}/access`, { method: "DELETE" });
      setDevices(current => current.map(d => d.id === device.id ? { ...d, status: "inactive" } : d));
      setNotice(`Access revoked for ${device.name}.`);
    } catch (error) { setError(message(error)); }
    finally { setBusy(false); }
  }

  if (sent) return <Share sent={sent} property={propertyName(sent.account)} done={() => setSent(undefined)} />;
  return <>
    <form className="details invite-form" onSubmit={e => {
      e.preventDefault();
      void issue(undefined, Object.fromEntries(new FormData(e.currentTarget)));
    }}>
      <p>Create an account for one person. They can sign in without an email or password.</p>
      <label>Name<input name="name" required maxLength={160} autoComplete="off" /></label>
      <label>Workspace<select name="role"><option value="worker">Worker</option><option value="owner">Owner</option><option value="inspector">Inspector</option></select></label>
      <label>Property<select name="propertyId">{properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
      <button disabled={busy}>Create account</button>
    </form>
    {error && <p className="error" role="alert">{error}</p>}
    {notice && <p role="status">{notice}</p>}
    {!!devices.length && <h2>Invitation accounts</h2>}
    {devices.map(d => <section className="details invite-form" key={d.id}>
      <h3>{d.name}</h3>
      <p>{propertyName(d)} · {d.role} · {d.status}</p>
      <div className="invite-actions">
        <button disabled={busy} onClick={() => issue(d)}>New invitation</button>
        {["pending", "active"].includes(d.status) &&
          <button className="secondary" disabled={busy} onClick={() => revoke(d)}>Revoke</button>}
      </div>
    </section>)}
  </>;
}
