import { BookingAlerts } from "./booking-alerts";
import {Stock} from "./stock";
import { actorFor, destination, Directory, Settings, WorkspaceNav } from "./workspace";
import { useApi, Actor, type Access } from "./api";
import { ScheduleNotifications } from "./reservation-operations";
import {Inspections} from "./inspections";
import {Finance,sections} from "./finance";
import { ChatAction, ChatDetails, ChatInbox } from "./chat";
import { NotificationInbox, OpenNotification, PropertyNotificationPreferences } from "./notifications";
import { JobWorkView, workStateLabel } from "./job-work";
import { lazy, Suspense, type ComponentType, useEffect, useState, type FormEvent } from "react";
import { createRoot } from "react-dom/client";
import { BrowserRouter, Link, Navigate, Outlet, Route, Routes, useLocation, useNavigate, useParams } from "react-router-dom";
import { api, APIError, setWorkspaceProfile, type Job, type Property, type User } from "./api";
import { RecordView } from "./records";
import { NewSpendingRequest, SpendingDetails, SpendingList } from "./spending";
import { ApprovalRules } from "./approval-rules";
import { IncomeDetails, NewIncomeReceipt, PropertyActivity } from "./property-activity";
import { OwnerBrowser } from "./booking-browser";
import { GuestInbox } from "./guest-inbox";
import { ReservationCalendar } from "./reservations";
import { AssignJob, JobProfiles, PropertySchedule } from "./job-profiles";
import { ChecklistTemplates, JobPlanDetails, PropertyChecklistPage, ScheduleJobPage, scheduleDate } from "./scheduling";
import { Agency, AgencyFooter } from "./rentals/agency";
import { RentalDetails, RentalListings, RentalsHeader, type Section } from "./rentals/site";
import googleButton from "./google-sign-in.png?no-inline";
import { DeviceAccounts, Join } from "./device-invitations";
import "./style.css";

function lazyPage(label: string, load: () => Promise<ComponentType>) {
  const Page = lazy<ComponentType>(() => load().then(
    component => ({ default: component }),
    () => ({ default: () => <p role="alert">{label} could not load. <a href={window.location.href}>Reload this page</a></p> }),
  ));
  return function WorkspacePage() {
    return <Suspense fallback={<p role="status">Loading {label}…</p>}><Page /></Suspense>;
  };
}

const Sales = lazyPage("Properties", () => import("./rentals/sales").then(m => m.Sales));
const GuestTrips = lazyPage("My trips", () => import("./rentals/trips").then(m => m.GuestTrips));
const BookingAccounts = lazyPage("Booking accounts", () => import("./booking-accounts").then(m => m.BookingAccounts));
const BookingAccounting = lazyPage("Booking accounting", () => import("./booking-accounting").then(m => m.BookingAccounting));
const GuestCases = lazyPage("Guest cases", () => import("./guest-cases").then(m => m.GuestCases));
const StayWorkspace = lazyPage("Stay earnings", () => import("./stay-workspace").then(m => m.StayWorkspace));
const CaseRecords = lazyPage("Case records", () => import("./case-records").then(m => m.CaseRecords));
const GuestReviews = lazyPage("Guest reviews", () => import("./guest-reviews").then(m => m.GuestReviews));

function notice(error: unknown) {
  return error instanceof Error ? error.message : "Something went wrong. Try again.";
}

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
        <h1>{accept ? "Accept invitation" : "Sign in to Reve"}</h1>
        {accept && <p>Enter the code you received. If you already use Reve, enter your current password.</p>}
        {location.state?.accepted && <p role="status">Invitation accepted. Sign in with the invited email address.</p>}
        {googleStatus === "cancelled" && <p role="status">Google sign-in was cancelled.</p>}
        {googleStatus === "rejected" && <p className="error" role="alert">Google sign-in failed. Use the Google account for your invited email address, or sign in with your Reve password.</p>}
        {confirmingGoogle && <p role="status">Enter your Reve email and password once to link this Google account.</p>}
        <form onSubmit={submit}>
          {accept ? <>
            <label>Invitation code<input name="token" autoComplete="one-time-code" autoCapitalize="none" spellCheck={false} required /></label>
            <label>Name <span className="muted">(new accounts)</span><input name="name" autoComplete="name" maxLength={160} /></label>
          </> : <label>Email address<input type="email" name="email" autoComplete="username" required /></label>}
          <label>Password<input name="password" type="password" autoComplete={accept ? "new-password" : "current-password"} required /></label>
          {error && <p role="alert" className="error">{error}</p>}
          <button disabled={busy}>{busy ? "Please wait…" : accept ? "Accept invitation" : confirmingGoogle ? "Link Google account" : "Sign in"}</button>
        </form>
        {googleEnabled && !confirmingGoogle && <button className="google-sign-in" type="button" disabled={busy} onClick={startGoogleSignIn}>
          <img src={googleButton} width="180" height="40" alt="Sign in with Google" />
        </button>}
        {confirmingGoogle && <Link to="/sign-in" state={{ from: returnTo }} replace onClick={() => setError("")}>Sign in without linking Google</Link>}
        <p className="auth-link"><Link to={accept ? "/sign-in" : "/join"}>{accept ? "Back to sign in" : "Accept an invitation"}</Link></p>
      </main>
    </div>
  );
}

function Properties() {
  return <><h1>Properties</h1>
    <RecordView<Property[]> path="/workspace/properties">{(properties) => (
      properties.length ? <ul className="records">
        {properties.map((property) => <li key={property.id}>
          <Link to={property.id}><strong>{property.name}</strong></Link>
        </li>)}
      </ul> : <p className="muted">Your assigned properties will appear here.</p>
    )}</RecordView>
  </>;
}

function JobsList({ propertyId }: { propertyId?: string }) {
  const path = propertyId ? "/jobs?propertyId=" + encodeURIComponent(propertyId) : "/workspace/jobs";
  return <RecordView<Job[]> path={path}>{(jobs) => (
    jobs.length ? <ul className="records">
      {jobs.map((job) => <li key={job.id}>
        <Link to={"/workspace/jobs/" + job.id}>
          <strong>{job.title}</strong>
          <span className="muted">{propertyId ? job.workerName : job.propertyName}</span>
          {job.unassigned && !propertyId && <span>Unassigned</span>}
          {job.kind === "task" && <span>Task</span>}
          {job.automatic && <span>Automatic</span>}
          {job.workState && job.workState !== "in_progress" && <span>{workStateLabel[job.workState]}</span>}
          {job.entryGate && <span>{job.entryGate.state === "blocked" ? "Entry blocked" : "Entry released"}</span>}
          {!!job.openClaims && <span>{job.openClaims} open {job.openClaims === 1 ? "claim" : "claims"}</span>}
          {job.schedule && <span>{scheduleDate(job.schedule.scheduledAt ?? job.schedule.dueAt)}</span>}
        </Link>
      </li>)}
    </ul> : <p className="muted">No assigned jobs yet.</p>
  )}</RecordView>;
}

function PropertyDetails({ role }: { role: User["role"] }) {
  const { id } = useParams();
  return <>
    <Link className="back" to="/workspace/properties">Properties</Link>
    <RecordView<Property> key={id} path={"/properties/" + encodeURIComponent(id ?? "")}>{(property) => <>
      <h1>{property.name}</h1>
      {role !== "worker" && <div className="page-actions">
        <ChatAction context={{ scope: "property", propertyId: property.id }} label="Property chat" />
        <Link to={`/workspace/properties/${property.id}/reservations`}>Reservation calendar</Link>
        <Link to={"/workspace/bookings?propertyId=" + property.id}>Stay earnings</Link>
      </div>}
      {role === "owner" && <div className="page-actions">
        <Link to={`/workspace/properties/${property.id}/notification-preferences`}>Notification preferences</Link>
      </div>}
      {role === "manager" && <div className="page-actions">
        <Link to={`/workspace/income/new/${property.id}`}>Record received income</Link>
        <Link to={`/workspace/jobs/schedule/${property.id}`}>Schedule a job</Link>
        <Link to={`/workspace/properties/${property.id}/schedule`}>Automatic jobs and stays</Link>
        <Link to="/workspace/properties/booking-accounts">Booking accounts</Link>
        <Link to={`/workspace/jobs/checklist-instructions/${property.id}`}>Property checklist instructions</Link>
      </div>}
      <section className="details"><h2>Access instructions</h2><p>{property.accessInstructions}</p></section>
      {role !== "worker" && <PropertyActivity property={property} />}
      <section><h2>Jobs</h2><JobsList propertyId={property.id} /></section>
    </>}</RecordView>
  </>;
}

function JobDetails({ role }: { role: User["role"] }) {
  const { id } = useParams();
  return <>
    <Link className="back" to="/workspace/jobs">Jobs</Link>
    <RecordView<Job> key={id} path={"/jobs/" + encodeURIComponent(id ?? "")}>{(job) => <>
      <h1>{job.title}</h1>
      {role !== "owner" && (job.checkinMode || job.checkoutAccessMethod) && <Stock job={job.id}/>}
      {role === "worker" && job.checklist ? <>
        <p>{job.propertyName}</p>
        <JobWorkView job={job} role={role} />
        <details><summary>Job details and chat</summary><JobContext job={job} role={role} /></details>
      </> : <>
        <JobContext job={job} role={role} />
        <JobWorkView job={job} role={role} />
      </>}
    </>}</RecordView>
  </>;
}

function JobContext({ job, role }: { job: Job; role: User["role"] }) {
  return <>
    <div className="page-actions">
      {role !== "owner" && <ChatAction label="Job chat" context={{ scope: "job",
        reference: { kind: job.workState === "completed" ? "service" : "job", id: job.id } }} />}
      {role !== "worker" && <ChatAction label={role === "manager" ? "Discuss with owner" : "Discuss job"}
        context={{ scope: "property", reference: { kind: job.workState === "completed" ? "service" : "job", id: job.id } }} />}
    </div>
    <dl className="details">
      <div><dt>Property</dt><dd><Link to={"/workspace/properties/" + job.propertyId}>{job.propertyName}</Link></dd></div>
      <div><dt>Assigned worker</dt><dd>{job.workerName}</dd></div>
      <div><dt>Access instructions</dt><dd>{job.accessInstructions}</dd></div>
    </dl>
    {job.unassigned && role === "manager" && <AssignJob job={job} />}
    <JobPlanDetails job={job} />
    {role !== "worker" && <p><Link to={"/workspace/bookings?jobId=" + job.id}>Find linked stays</Link></p>}
    {job.sourceClaimJobId && <p><Link to={`/workspace/jobs/${job.sourceClaimJobId}#claim-${job.sourceClaimId}`}>View source claim</Link></p>}
    {([
      ["Linked cleaning jobs", job.linkedCleaningJobs],
      ["Linked check-in jobs", job.linkedCheckinJobs],
    ] as const).map(([heading, jobs]) => !!jobs?.length && <section key={heading} className="details">
      <h2>{heading}</h2>
      <ul>{jobs.map((linked) =>
        <li key={linked.id}><Link to={`/workspace/jobs/${linked.id}`}>{linked.title}</Link></li>
      )}</ul>
    </section>)}
  </>;
}

function InviteForm({ properties }: { properties: Property[] }) {
  const [email, setEmail] = useState(false);
  if (!properties.length) return <p className="muted">You need an assigned property before you can create an invitation.</p>;
  return <>
    <label className="invite-form">Invite by<select value={email ? "email" : "device"} onChange={e => setEmail(e.target.value === "email")}>
      <option value="device">QR code or link</option><option value="email">Email</option>
    </select></label>
    {email ? <EmailInviteForm properties={properties} /> : <DeviceAccounts properties={properties} />}
  </>;
}

function EmailInviteForm({ properties }: { properties: Property[] }) {
  const api = useApi();
  const [sent, setSent] = useState<{ token: string; expiresAt: string }>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = Object.fromEntries(new FormData(event.currentTarget));
    setBusy(true);
    setError("");
    setSent(undefined);
    setCopied(false);
    try {
      setSent(await api("/invitations", { method: "POST", body: fields }));
    } catch (error) {
      setError(notice(error));
    } finally {
      setBusy(false);
    }
  }

  return <>
    <form className="details invite-form" onSubmit={submit}>
      <label>Email address<input type="email" name="email" required /></label>
      <label>Workspace<select name="role"><option value="worker">Worker</option><option value="owner">Owner</option><option value="inspector">Inspector</option></select></label>
      <label>Property<select name="propertyId">{properties.map((property) => <option key={property.id} value={property.id}>{property.name}</option>)}</select></label>
      {error && <p role="alert" className="error">{error}</p>}
      <button disabled={busy}>{busy ? "Creating…" : "Create invitation"}</button>
    </form>
    {sent && <section className="details">
      <h2>Invitation created</h2>
      <p>Share this code privately with the invited person. It can be used once and expires {new Date(sent.expiresAt).toLocaleString()}.</p>
      <label>Invitation code<input readOnly value={sent.token} onFocus={(event) => event.currentTarget.select()} /></label>
      <button className="secondary" type="button" onClick={async () => {
        try {
          await navigator.clipboard.writeText(sent.token);
          setCopied(true);
        } catch {
          const code = document.querySelector<HTMLInputElement>("input[readonly]");
          code?.focus();
        }
      }}>Copy code</button>
      {copied && <p role="status">Invitation code copied.</p>}
    </section>}
  </>;
}

function Workspace({ user, onSignOut }: { user: User; onSignOut: () => void }) {
  const location = useLocation();
  return <RecordView<Access> key={location.pathname} path="/workspace">{access =>
    <WorkspacePage initial={access} session={user} onSignOut={onSignOut} />
  }</RecordView>;
}

function WorkspacePage({initial,session,onSignOut}:{initial:Access;session:User;onSignOut:()=>void}) {
  const [access,update] = useState(initial);
  const location = useLocation();
  const [sessionError,setSessionError] = useState("");
  const [signingOut,setSigningOut] = useState(false);
  const home = destination(access.favorites[0] ?? "all");
  const actor = actorFor(access,location.pathname,location.search);
  const has = (role:User["role"])=>access.profiles.some(p=>p.role===role);
  const user = {...session,...actor};
  const id = location.pathname.split("/")[3];
  return (
    <div className="workspace">
      <header className="topbar">
        <Link to={home} className="wordmark">Reve</Link>
        <div className="account"><Link to="/">Rentals</Link><span>{user.name}</span><button
          className="secondary"
          disabled={signingOut}
          onClick={async () => {
            setSessionError("");
            setSigningOut(true);
            try {
              await api("/session", { method: "DELETE" });
              onSignOut();
            } catch (error) {
              if (error instanceof APIError && error.status === 401) onSignOut();
              else setSessionError(notice(error));
            } finally {
              setSigningOut(false);
            }
          }}
        >{signingOut ? "Signing out…" : "Sign out"}</button></div>
      </header>
      <WorkspaceNav favorites={access.favorites} />
      <main className="workspace-content">
        {sessionError && <p className="error" role="alert">{sessionError}</p>}
        {!actor ? <p role="alert">This section is unavailable. {access.sections.length ? <Link to="/workspace/all">View available sections</Link> : "No property access is assigned."}</p> :
        <Actor.Provider key={actor.id} value={actor.id}>
        {access.sections.includes("stock") && location.pathname !== "/workspace/stock" && <Stock opening access={access}/>}
        {access.profiles.filter(p=>p.role!=="owner").map(p=>
          <Actor.Provider key={p.id} value={p.id}><ScheduleNotifications role={p.role}/>{p.role === "manager" && p.properties.length > 0 && <BookingAlerts/>}</Actor.Provider>)}
        <Routes>
          <Route index element={<Navigate replace to={home} />} />
          <Route path="all" element={<Directory access={access} />} />
          <Route path="settings" element={<Settings access={access} update={update} />} />
          <Route path="inspections" element={<Inspections profiles={access.profiles}/>} />
          {has("inspector") && <Route path="findings" element={<Inspections profiles={access.profiles} findings/>} />}
          {user.role==="inspector" && <Route path="chat" element={<Inspections profiles={access.profiles} />} />}
          {user.role==="inspector" ? <Route path="*" element={<Navigate replace to={home}/>} /> : <>
          {sections.filter(name=>user.role==="manager"||user.role==="owner"&&["Accounting","Agreements","Bills and payments"].includes(name)).map(name=><Route key={name} path={"finance/"+name} element={<Finance key={name} section={name} admin={user.role==="manager"}/>} />)}
          {user.role !== "worker" && <>
            <Route path="bookings/:id?" element={<StayWorkspace />} />
            <Route path="properties" element={<Properties />} />
            <Route path="properties/:id" element={<>
              {user.role==="manager"&&access.profiles.some(p=>p.role==="owner"&&p.properties.includes(id))&&<Link to="notification-preferences">Notification preferences</Link>}
              <PropertyDetails role={user.role} /></>} />
            <Route path="properties/:id/reservations" element={<ReservationCalendar />} />
          </>}
          <Route path="jobs" element={<><h1>Jobs</h1>
            {user.role === "manager" && <div className="page-actions"><Link to="/workspace/jobs/profiles">Job profiles</Link><Link to="/workspace/jobs/checklists">Checklist templates</Link></div>}
            <JobsList />
          </>} />
          {user.role === "manager" && <>
            <Route path="income/new/:id" element={<NewIncomeReceipt />} />
            <Route path="jobs/profiles" element={<JobProfiles />} />
            <Route path="properties/:id/schedule" element={<PropertySchedule />} />
            <Route path="booking-accounting" element={<BookingAccounting />} />
            <Route path="guest-cases/:id?" element={<GuestCases />} />
            <Route path="guest-cases/:id/records" element={<CaseRecords />} />
            <Route path="guest-inbox/:id?" element={<GuestInbox />} />
            <Route path="guest-reviews/:id?" element={<GuestReviews />} />
            <Route path="properties/booking-accounts" element={<BookingAccounts key={location.key} />} />
            <Route path="jobs/checklists" element={<ChecklistTemplates />} />
            <Route path="jobs/checklist-instructions/:id" element={<PropertyChecklistPage />} />
            <Route path="jobs/schedule/:id" element={<ScheduleJobPage />} />
          </>}
          <Route path="stock" element={<Stock access={access}/>}/>
          <Route path="claims" element={<><h1>Claims</h1><p>Choose a job to open supplies and claims.</p><RecordView<Job[]> path="/jobs">{jobs=><ul className="records">{jobs.map(j=><li key={j.id}><Link to={"/workspace/jobs/"+j.id+"#supplies"}>{j.title} · {j.propertyName}</Link></li>)}</ul>}</RecordView></>} />
          <Route path="jobs/:id" element={<>
            {access.profiles.some(p=>p.role==="manager"&&p.jobs.includes(id))&&user.role==="worker"&&<Link to="?review">Review job and claims</Link>}
            {access.profiles.some(p=>p.role==="worker"&&p.jobs.includes(id))&&user.role==="manager"&&<Link to=".">Continue assigned work</Link>}
            <JobDetails role={user.role} /></>} />
          <Route path="chat" element={<ChatInbox />} />
          <Route path="chat/:id" element={<ChatDetails viewerId={user.id} />} />
          {user.role !== "worker" && <>
            <Route path="income/:id" element={<IncomeDetails role={user.role} />} />
            <Route path="spending" element={<SpendingList role={user.role} canCreate={has("manager")} />} />
            <Route path="spending/:id" element={<SpendingDetails role={user.role} />} />
          </>}
          {user.role === "manager" && <Route path="spending/new" element={<NewSpendingRequest />} />}
          {user.role === "owner" && <>
            <Route path="properties/booking-browser/:id" element={<OwnerBrowser />} />
            <Route path="spending/approval-rules" element={<ApprovalRules />} />
            <Route path="notifications" element={<NotificationInbox />} />
            <Route path="notifications/:id" element={<OpenNotification />} />
            <Route path="properties/:id/notification-preferences" element={<PropertyNotificationPreferences />} />
          </>}
          {user.role === "manager" && <Route path="invitations" element={<>
            <h1>Invitations</h1>
            <RecordView<Property[]> path="/properties">{(properties) => <InviteForm properties={properties} />}</RecordView>
          </>} />}
          <Route path="*" element={<h1>Page not found</h1>} />
          </>}
        </Routes>
        </Actor.Provider>}
      </main>
    </div>
  );
}

function App() {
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
  const sessionStatus = !state.ready ? <main className="notice"><p role="status">Loading Reve…</p></main>
    : state.error ? <main className="notice"><p role="alert" className="error">{state.error}</p>
      <button onClick={() => setAttempt(attempt + 1)}>Try again</button></main> : null;
  const signedIn = state.user !== null;
  return <Routes>
    <Route path="/" element={<Navigate replace to={location.hash === "#pilot" ? "/stays#pilot" : "/properties" + location.search} />} />
    <Route element={<div className="rentals-site"><RentalsHeader signedIn={signedIn} /><Outlet /><AgencyFooter /></div>}>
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
    <Route path="*" element={<><RentalsHeader signedIn={signedIn} /><main className="notice"><h1>Page not found</h1></main></>} />
  </Routes>;
}

createRoot(document.getElementById("root")!).render(<BrowserRouter><App /></BrowserRouter>);
