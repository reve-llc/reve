import { tr, labelFor, locale } from "./i18n";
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
      <h1>{tr("Sign in with an invitation")}</h1>
      <p>{tr("This invitation works once. To sign in on Android, paste the link or scan the QR code inside Reve.")}</p>
      <form onSubmit={submit}>
        <label>{tr("Invitation link or code")}<input value={code} onChange={e => setCode(e.target.value)}
          autoComplete="off" spellCheck={false} autoCapitalize="none" required /></label>
        {error && <p className="error" role="alert">{labelFor(error)}</p>}
        <button disabled={busy}>{busy ? tr("Signing in…") : tr("Sign in on this browser")}</button>
      </form>
      <p className="auth-link"><Link to="/accept-invitation">{tr("Use an email invitation")}</Link></p>
      <p className="auth-link"><Link to="/sign-in">{tr("Back to sign in")}</Link></p>
    </main>
  </div>;
}

function Share({ sent, property, done }: { sent: Invitation; property: string; done: () => void }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const link = prefix + sent.token;
  const [feedback, setFeedback] = useState("");
  return <section className="details invite-form">
    <h2>{sent.account.name}</h2>
    <p>{property} · {labelFor(sent.account.role)}</p>
    <QRCodeCanvas ref={canvas} value={link} size={240} marginSize={4} title={tr("One-time Reve sign-in QR code")} />
    <p>{tr("In Reve, choose")} <strong>{tr("Accept an invitation")}</strong>{tr(", then")} <strong>{tr("Scan QR code")}</strong>.</p>
    <p>{tr("Share privately. The first person to use this link or QR code gets access. It expires")} {new Date(sent.expiresAt).toLocaleString(locale())}.</p>
    <label>{tr("Invitation link")}<input readOnly value={link} onFocus={e => e.target.select()} /></label>
    <div className="invite-actions">
      <button type="button" onClick={async () => {
        try {
          await navigator.clipboard.writeText(link);
          setFeedback("Link copied.");
        } catch { setFeedback("Select the link above and copy it."); }
      }}>{tr("Copy link")}</button>
      <button type="button" className="secondary" onClick={() => {
        if (!canvas.current) return;
        const download = document.createElement("a");
        download.href = canvas.current.toDataURL();
        download.download = "reve-invitation.png";
        download.click();
      }}>{tr("Save QR code")}</button>
      <button type="button" className="secondary" onClick={done}>{tr("Done")}</button>
    </div>
    <p role="status">{labelFor(feedback)}</p>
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

  function confirmation(device: Device, action: string) {
    return `${action} · ${device.name} · ${propertyName(device)}?\n${tr("This signs out the device and cancels any existing invitation.")}`;
  }

  async function issue(device?: Device, body?: object) {
    if (device && !window.confirm(confirmation(device, tr("New invitation")))) return;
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
    if (!window.confirm(confirmation(device, tr("Revoke")))) return;
    setError("");
    setNotice("");
    setBusy(true);
    try {
      await api(`/device-accounts/${device.id}/access`, { method: "DELETE" });
      setDevices(current => current.map(d => d.id === device.id ? { ...d, status: "inactive" } : d));
      setNotice(device.name);
    } catch (error) { setError(message(error)); }
    finally { setBusy(false); }
  }

  if (sent) return <Share sent={sent} property={propertyName(sent.account)} done={() => setSent(undefined)} />;
  return <>
    <form className="details invite-form" onSubmit={e => {
      e.preventDefault();
      void issue(undefined, Object.fromEntries(new FormData(e.currentTarget)));
    }}>
      <p>{tr("Create an account for one person. They can sign in without an email or password.")}</p>
      <label>{tr("Name")}<input name="name" required maxLength={160} autoComplete="off" /></label>
      <label>{tr("Workspace")}<select name="role"><option value="worker">{tr("Worker")}</option><option value="owner">{tr("Owner")}</option><option value="inspector">{tr("Inspector")}</option></select></label>
      <label>{tr("Property")}<select name="propertyId">{properties.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
      <button disabled={busy}>{tr("Create account")}</button>
    </form>
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
    {notice && <p role="status">{tr("Access revoked for {{name}}.", { name: notice })}</p>}
    {!!devices.length && <h2>{tr("Invitation accounts")}</h2>}
    {devices.map(d => <section className="details invite-form" key={d.id}>
      <h3>{d.name}</h3>
      <p>{propertyName(d)} · {labelFor(d.role)} · {labelFor(d.status)}</p>
      <div className="invite-actions">
        <button disabled={busy} onClick={() => issue(d)}>{tr("New invitation")}</button>
        {["pending", "active"].includes(d.status) &&
          <button className="secondary" disabled={busy} onClick={() => revoke(d)}>{tr("Revoke")}</button>}
      </div>
    </section>)}
  </>;
}
