import { initializeLanguage, labelFor, locale, tr } from "./i18n";
import { useTranslation } from "react-i18next";
import { useEffect, useState, type FormEvent } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Link, Navigate, Route, Routes, useLocation, useMatch, useNavigate } from "react-router-dom";
import { api, APIError, notice, setWorkspaceProfile, type Access, type User } from "./api";
import { RecordView } from "./records";
import { lazyComponent, lazyPage } from "./lazy-page";
import { Agency, SalesLayout } from "./rentals/agency";
import { RentalDetails, RentalListings, RentalsHeader, type Section } from "./rentals/site";
import googleButton from "./google-sign-in.png?no-inline";
import "./style.css";

const loadWorkspace = () => import("./workspace-routes").then(m => m.WorkspacePage);
const WorkspacePage = lazyPage("workspace", loadWorkspace);
const Join = lazyPage("Accept an invitation", () => import("./device-invitations").then(m => m.Join));
const Sales = lazyComponent("Properties", () => import("./rentals/sales").then(m => m.Sales));
const GuestTrips = lazyPage("My trips", () => import("./rentals/trips").then(m => m.GuestTrips));

function workspaceReturnPath(candidate: string | null) {
  if (candidate?.startsWith("/workspace")) {
    const target = new URL(candidate, window.location.origin);
    if (target.origin === window.location.origin && (target.pathname === "/workspace" || target.pathname.startsWith("/workspace/"))) {
      return target.pathname + target.search + target.hash;
    }
  }
  return "/workspace";
}

function AuthPage({ accept = false, onSignIn }: { accept?: boolean; onSignIn: (user: User) => void }) {
  const navigation = useNavigate();
  const location = useLocation();
  const query = new URLSearchParams(location.search);
  const googleStatus = accept ? null : query.get("google");
  const confirmingGoogle = googleStatus === "confirm";
  const returnTo = workspaceReturnPath(location.state?.from ?? query.get("returnTo"));
  const [googleEnabled, setGoogleEnabled] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (accept) return;
    const abort = new AbortController();
    api<{ enabled: boolean }>("/session/google", { signal: abort.signal }).then(
      ({ enabled }) => setGoogleEnabled(enabled),
      () => {},
    );
    return () => abort.abort();
  }, [accept]);

  async function startGoogleSignIn() {
    setBusy(true);
    setError("");
    try {
      const { url } = await api<{ url: string }>("/session/google", { method: "POST", body: { returnTo } });
      window.location.assign(url);
    } catch (error) {
      setError(notice(error));
    } finally {
      setBusy(false);
    }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = Object.fromEntries(new FormData(event.currentTarget));
    setBusy(true);
    setError("");
    try {
      if (accept) {
        await api("/invitations/accept", { method: "POST", body: fields });
        navigation("/sign-in", { state: { accepted: true }, replace: true });
      } else {
        const path = confirmingGoogle ? "/session/google/link" : "/session";
        const session = await api<{ user: User }>(path, { method: "POST", body: fields });
        onSignIn(session.user);
      }
    } catch (error) {
      setError(notice(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="auth-page">
      <RentalsHeader />
      <main className="auth-content">
        <h1>{accept ? tr("Accept invitation") : tr("Sign in to Reve")}</h1>
        {accept && <p>{tr("Enter the code you received. If you already use Reve, enter your current password.")}</p>}
        {location.state?.accepted && <p role="status">{tr("Invitation accepted. Sign in with the invited email address.")}</p>}
        {googleStatus === "cancelled" && <p role="status">{tr("Google sign-in was cancelled.")}</p>}
        {googleStatus === "rejected" && <p className="error" role="alert">{tr("Google sign-in failed. Use the Google account for your invited email address, or sign in with your Reve password.")}</p>}
        {confirmingGoogle && <p role="status">{tr("Enter your Reve email and password once to link this Google account.")}</p>}
        <form onSubmit={submit}>
          {accept ? <>
            <label>{tr("Invitation code")}<input name="token" autoComplete="one-time-code" autoCapitalize="none" spellCheck={false} required /></label>
            <label>{tr("Name")} <span className="muted">{tr("(new accounts)")}</span><input name="name" autoComplete="name" maxLength={160} /></label>
          </> : <label>{tr("Email address")}<input type="email" name="email" autoComplete="username" required /></label>}
          <label>{tr("Password")}<input name="password" type="password" autoComplete={accept ? "new-password" : "current-password"} required /></label>
          {error && <p role="alert" className="error">{labelFor(error)}</p>}
          <button disabled={busy}>{busy ? tr("Please wait…") : accept ? tr("Accept invitation") : confirmingGoogle ? tr("Link Google account") : tr("Sign in")}</button>
        </form>
        {confirmingGoogle && <Link to="/sign-in" state={{ from: returnTo }} replace onClick={() => setError("")}>{tr("Sign in without linking Google")}</Link>}
        <p className="auth-link"><Link to={accept ? "/sign-in" : "/join"}>{accept ? tr("Back to sign in") : tr("Accept an invitation")}</Link></p>
        {googleEnabled && !confirmingGoogle && <button className="google-sign-in" type="button" disabled={busy} onClick={startGoogleSignIn}>
          {locale() !== "en" ? tr("Sign in with Google") : <img src={googleButton} width="180" height="40" alt={tr("Sign in with Google")} />}
        </button>}
      </main>
    </div>
  );
}

function Workspace({ user, onSignOut }: { user: User; onSignOut: () => void }) {
  const location = useLocation();
  // Fetch the code in parallel with the access check on workspace entry.
  useEffect(() => { void loadWorkspace().catch(() => {}); }, []);
  // Keep the same access request through the index redirect. Other sections
  // still remount the access check, including after history navigation.
  const accessKey = useMatch("/workspace") ? location.key : location.state?.workspaceEntry ?? location.pathname;
  return <RecordView<Access> key={accessKey} path="/workspace">{access =>
    <WorkspacePage initial={access} session={user} onSignOut={onSignOut} />
  }</RecordView>;
}

function App() {
  useTranslation();
  const [state, setState] = useState<{ user: User | null; ready: boolean; error?: string }>({ user: null, ready: false });
  const [attempt, setAttempt] = useState(0);
  const location = useLocation();
  const navigate = useNavigate();

  useEffect(() => {
    const abort = new AbortController();
    api<{ user: User }>("/session", { signal: abort.signal }).then(
      ({ user }) => {
        setWorkspaceProfile(user);
        setState({ user, ready: true });
      },
      (error) => {
        if (abort.signal.aborted) return;
        if (error instanceof APIError && error.status === 401) setState({ user: null, ready: true });
        else setState({ user: null, ready: true, error: notice(error) });
      },
    );
    return () => abort.abort();
  }, [attempt]);

  const onSignIn = (user: User) => {
    setWorkspaceProfile(user);
    setState({ user, ready: true });
  };
  const sessionStatus = !state.ready ? <main className="notice"><p role="status">{tr("Loading Reve…")}</p></main>
    : state.error ? <main className="notice"><p role="alert" className="error">{labelFor(state.error)}</p>
      <button onClick={() => setAttempt(attempt + 1)}>{tr("Try again")}</button></main> : null;
  const signedIn = state.ready ? state.user !== null : null;
  return <Routes>
    <Route path="/" element={<Navigate replace to={location.hash === "#pilot" ? "/stays#pilot" : "/properties" + location.search} />} />
    <Route element={<SalesLayout signedIn={signedIn} />}>
      <Route path="/properties" element={<Sales />} />
      <Route path="/properties/property/:id" element={<Sales />} />
      <Route path="/contacto" element={<Agency />} />
    </Route>
    {(["stays", "living"] as const satisfies readonly Section[]).map(section => <Route key={section} path={section}>
      <Route index element={<RentalListings key={section} section={section} signedIn={signedIn} />} />
      <Route path="property/:id" element={<RentalDetails section={section} signedIn={signedIn} />} />
    </Route>)}
    <Route path="/trips/:id?" element={<div className="rentals-site"><RentalsHeader signedIn={signedIn} pilot /><GuestTrips /></div>} />
    <Route path="/sign-in" element={sessionStatus ?? (signedIn
      ? <Navigate replace to={workspaceReturnPath(location.state?.from ?? new URLSearchParams(location.search).get("returnTo"))} />
      : <AuthPage key="sign-in" onSignIn={onSignIn} />)} />
    <Route path="/join" element={sessionStatus ?? (signedIn
      ? <Navigate replace to="/workspace" />
      : <Join onSignIn={onSignIn} />)} />
    <Route path="/accept-invitation" element={sessionStatus ?? (signedIn
      ? <Navigate replace to="/workspace" />
      : <AuthPage key="accept" accept onSignIn={onSignIn} />)} />
    <Route path="/workspace/*" element={sessionStatus ?? (state.user
      ? <Workspace user={state.user} onSignOut={() => {
        setWorkspaceProfile(null);
        setState({ user: null, ready: true });
        navigate("/", { replace: true });
      }} />
      : <Navigate replace to="/sign-in" state={{ from: location.pathname + location.search + location.hash }} />)} />
    <Route path="*" element={<><RentalsHeader signedIn={signedIn} /><main className="notice"><h1>{tr("Page not found")}</h1></main></>} />
  </Routes>;
}

void initializeLanguage().then(() => {
  createRoot(document.getElementById("root")!).render(<BrowserRouter><App /></BrowserRouter>);
});
