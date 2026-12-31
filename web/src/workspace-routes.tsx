import { LanguagePicker, labelFor, locale, tr } from "./i18n";
import { BookingAlerts } from "./booking-alerts";
import {Stock} from "./stock";
import { actorFor, destination, Directory, sections, Settings, WorkspaceNav } from "./workspace";
import { useApi, Actor, type Access } from "./api";
import { ScheduleNotifications } from "./reservation-operations";
import { ChatAction, ChatDetails, ChatInbox } from "./chat";
import { NotificationInbox, OpenNotification, PropertyNotificationPreferences } from "./notifications";
import { JobWorkView, workStateLabel } from "./job-work";
import { useEffect, useLayoutEffect, useState, type FormEvent, type ReactNode } from "react";
import { Link, Navigate, Route, Routes, useLocation, useMatch, useParams } from "react-router-dom";
import { api, APIError, notice, type Job, type Property, type User } from "./api";
import { lazyPage } from "./lazy-page";
import { RecordView } from "./records";
import { NewSpendingRequest, SpendingDetails, SpendingList } from "./spending";
import { IncomeDetails, NewIncomeReceipt, PropertyActivity } from "./property-activity";
import { AssignJob, JobProfiles, PropertySchedule } from "./job-profiles";
import { ChecklistTemplates, JobPlanDetails, PropertyChecklistPage, ScheduleJobPage, scheduleDate } from "./scheduling";

const Finance = lazyPage("finance", () => import("./finance").then(m => m.Finance));
const DeviceAccounts = lazyPage("Invitation accounts", () => import("./device-invitations").then(m => m.DeviceAccounts));
const GuestInbox = lazyPage("guest inbox", () => import("./guest-inbox").then(m => m.GuestInbox));
const OwnerBrowser = lazyPage("Browser authorization", () => import("./booking-browser").then(m => m.OwnerBrowser));
const ReservationCalendar = lazyPage("reservation calendar", () => import("./reservations").then(m => m.ReservationCalendar));
const Inspections = lazyPage("inspections", () => import("./inspections").then(m => m.Inspections));
const ApprovalRules = lazyPage("Rules", () => import("./approval-rules").then(m => m.ApprovalRules));
const BookingAccounts = lazyPage("Booking accounts", () => import("./booking-accounts").then(m => m.BookingAccounts));
const BookingAccounting = lazyPage("Booking accounting", () => import("./booking-accounting").then(m => m.BookingAccounting));
const GuestCases = lazyPage("Guest cases", () => import("./guest-cases").then(m => m.GuestCases));
const StayWorkspace = lazyPage("Stay earnings", () => import("./stay-workspace").then(m => m.StayWorkspace));
const CaseRecords = lazyPage("Case records", () => import("./case-records").then(m => m.CaseRecords));
const GuestReviews = lazyPage("Guest reviews", () => import("./guest-reviews").then(m => m.GuestReviews));

function Properties() {
  return <><h1>{tr("Properties")}</h1>
    <RecordView<Property[]> path="/workspace/properties">{(properties) => (
      properties.length ? <ul className="records">
        {properties.map((property) => <li key={property.id}>
          <Link to={property.id}><strong>{property.name}</strong></Link>
        </li>)}
      </ul> : <p className="muted">{tr("Your assigned properties will appear here.")}</p>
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
          {job.unassigned && !propertyId && <span>{tr("Unassigned")}</span>}
          {job.kind === "task" && <span>{tr("Task")}</span>}
          {job.automatic && <span>{tr("Automatic")}</span>}
          {job.workState && job.workState !== "in_progress" && <span>{labelFor(workStateLabel[job.workState])}</span>}
          {job.entryGate && <span>{job.entryGate.state === "blocked" ? tr("Entry blocked") : tr("Entry released")}</span>}
          {!!job.openClaims && <span>{job.openClaims} {tr("open")} {job.openClaims === 1 ? tr("claim") : tr("claims")}</span>}
          {job.schedule && <span>{scheduleDate(job.schedule.scheduledAt ?? job.schedule.dueAt)}</span>}
        </Link>
      </li>)}
    </ul> : <p className="muted">{tr("No assigned jobs yet.")}</p>
  )}</RecordView>;
}

function PropertyDetails({ role }: { role: User["role"] }) {
  const { id } = useParams();
  return <>
    <Link className="back" to="/workspace/properties">{tr("Properties")}</Link>
    <RecordView<Property> key={id} path={"/properties/" + encodeURIComponent(id ?? "")}>{(property) => <>
      <h1>{property.name}</h1>
      {role !== "worker" && <div className="page-actions">
        <ChatAction context={{ scope: "property", propertyId: property.id }} label={tr("Property chat")} />
        <Link to={`/workspace/properties/${property.id}/reservations`}>{tr("Reservation calendar")}</Link>
        <Link to={"/workspace/bookings?propertyId=" + property.id}>{tr("Stay earnings")}</Link>
      </div>}
      {role === "owner" && <div className="page-actions">
        <Link to={`/workspace/properties/${property.id}/notification-preferences`}>{tr("Notification preferences")}</Link>
      </div>}
      {role === "manager" && <div className="page-actions">
        <Link to={`/workspace/income/new/${property.id}`}>{tr("Record received income")}</Link>
        <Link to={`/workspace/jobs/schedule/${property.id}`}>{tr("Schedule a job")}</Link>
        <Link to={`/workspace/properties/${property.id}/schedule`}>{tr("Automatic jobs and stays")}</Link>
        <Link to="/workspace/properties/booking-accounts">{tr("Booking accounts")}</Link>
        <Link to={`/workspace/jobs/checklist-instructions/${property.id}`}>{tr("Property checklist instructions")}</Link>
      </div>}
      <section className="details"><h2>{tr("Access instructions")}</h2><p>{property.accessInstructions}</p></section>
      {role !== "worker" && <PropertyActivity property={property} />}
      <section><h2>{tr("Jobs")}</h2><JobsList propertyId={property.id} /></section>
    </>}</RecordView>
  </>;
}

function JobDetails({ role }: { role: User["role"] }) {
  const { id } = useParams();
  return <>
    <Link className="back" to="/workspace/jobs">{tr("Jobs")}</Link>
    <RecordView<Job> key={id} path={"/jobs/" + encodeURIComponent(id ?? "")}>{(job) => <>
      <h1>{job.title}</h1>
      {role !== "owner" && (job.checkinMode || job.checkoutAccessMethod) && <Stock job={job.id}/>}
      {role === "worker" && job.checklist ? <>
        <p>{job.propertyName}</p>
        <JobWorkView job={job} role={role} />
        <details><summary>{tr("Job details and chat")}</summary><JobContext job={job} role={role} /></details>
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
      {role !== "owner" && <ChatAction label={tr("Job chat")} context={{ scope: "job",
        reference: { kind: job.workState === "completed" ? "service" : "job", id: job.id } }} />}
      {role !== "worker" && <ChatAction label={role === "manager" ? tr("Discuss with owner") : tr("Discuss job")}
        context={{ scope: "property", reference: { kind: job.workState === "completed" ? "service" : "job", id: job.id } }} />}
    </div>
    <dl className="details">
      <div><dt>{tr("Property")}</dt><dd><Link to={"/workspace/properties/" + job.propertyId}>{job.propertyName}</Link></dd></div>
      <div><dt>{tr("Assigned worker")}</dt><dd>{job.workerName}</dd></div>
      <div><dt>{tr("Access instructions")}</dt><dd>{job.accessInstructions}</dd></div>
    </dl>
    {job.unassigned && role === "manager" && <AssignJob job={job} />}
    <JobPlanDetails job={job} />
    {role !== "worker" && <p><Link to={"/workspace/bookings?jobId=" + job.id}>{tr("Find linked stays")}</Link></p>}
    {job.sourceClaimJobId && <p><Link to={`/workspace/jobs/${job.sourceClaimJobId}#claim-${job.sourceClaimId}`}>{tr("View source claim")}</Link></p>}
    {([
      ["Linked cleaning jobs", job.linkedCleaningJobs],
      ["Linked check-in jobs", job.linkedCheckinJobs],
    ] as const).map(([heading, jobs]) => !!jobs?.length && <section key={heading} className="details">
      <h2>{labelFor(heading)}</h2>
      <ul>{jobs.map((linked) =>
        <li key={linked.id}><Link to={`/workspace/jobs/${linked.id}`}>{linked.title}</Link></li>
      )}</ul>
    </section>)}
  </>;
}

function InviteForm({ properties }: { properties: Property[] }) {
  const [email, setEmail] = useState(false);
  if (!properties.length) return <p className="muted">{tr("You need an assigned property before you can create an invitation.")}</p>;
  return <>
    <label className="invite-form">{tr("Invite by")}<select value={email ? "email" : "device"} onChange={e => setEmail(e.target.value === "email")}>
      <option value="device">{tr("QR code or link")}</option><option value="email">{tr("Email")}</option>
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
      <label>{tr("Email address")}<input type="email" name="email" required /></label>
      <label>{tr("Workspace")}<select name="role"><option value="worker">{tr("Worker")}</option><option value="owner">{tr("Owner")}</option><option value="inspector">{tr("Inspector")}</option></select></label>
      <label>{tr("Property")}<select name="propertyId">{properties.map((property) => <option key={property.id} value={property.id}>{property.name}</option>)}</select></label>
      {error && <p role="alert" className="error">{labelFor(error)}</p>}
      <button disabled={busy}>{busy ? tr("Creating…") : tr("Create invitation")}</button>
    </form>
    {sent && <section className="details">
      <h2>{tr("Invitation created")}</h2>
      <p>{tr("Share this code privately with the invited person. It can be used once and expires")} {new Date(sent.expiresAt).toLocaleString(locale())}.</p>
      <label>{tr("Invitation code")}<input readOnly value={sent.token} onFocus={(event) => event.currentTarget.select()} /></label>
      <button className="secondary" type="button" onClick={async () => {
        try {
          await navigator.clipboard.writeText(sent.token);
          setCopied(true);
        } catch {
          const code = document.querySelector<HTMLInputElement>("input[readonly]");
          code?.focus();
        }
      }}>{tr("Copy code")}</button>
      {copied && <p role="status">{tr("Invitation code copied.")}</p>}
    </section>}
  </>;
}

// Mount the route and all notices in parallel. Reveal them together so a
// late notice won't push a heading or action out from under the pointer.
function PendingNotice({ track }: { track: React.Dispatch<React.SetStateAction<number>> }) {
  useLayoutEffect(() => {
    track(count => count + 1);
    return () => track(count => count - 1);
  }, [track]);
  return null;
}

function WorkspaceContent({ access, children }: { access: Access; children: ReactNode }) {
  const { pathname, hash } = useLocation();
  const [pending, track] = useState(0);
  const [expired, setExpired] = useState(false);
  // A stalled background check must not block access to the workspace.
  useEffect(() => {
    const timer = window.setTimeout(() => setExpired(true), 1500);
    return () => window.clearTimeout(timer);
  }, []);
  const loading = <PendingNotice track={track} />;
  const checking = pending > 0 && !expired;
  // A route's own scroll request has no effect while its container is hidden.
  useLayoutEffect(() => {
    if (!checking && hash) document.getElementById(hash.slice(1))?.scrollIntoView();
  }, [checking, hash]);
  return <>
    {checking && <p role="status">{tr("Loading workspace…")}</p>}
    <div hidden={checking}>
      {access.sections.includes("stock") && pathname !== "/workspace/stock" && <Stock opening access={access} loading={loading} />}
      {access.profiles.filter(p => p.role !== "owner").map(p =>
        <Actor.Provider key={p.id} value={p.id}>
          <ScheduleNotifications role={p.role} loading={loading} />
          {p.role === "manager" && p.properties.length > 0 && <BookingAlerts loading={loading} />}
        </Actor.Provider>)}
      {children}
    </div>
  </>;
}

export function WorkspacePage({initial,session,onSignOut}:{initial:Access;session:User;onSignOut:()=>void}) {
  const [access,update] = useState(initial);
  const location = useLocation();
  const [sessionError,setSessionError] = useState("");
  const [signingOut,setSigningOut] = useState(false);
  const home = destination(access.favorites[0] ?? "all");
  // Redirect before mounting workday checks, alerts and notifications.
  if (useMatch("/workspace") && access.profiles.length > 0) {
    return <Navigate replace to={home} state={{ workspaceEntry: location.key }} />;
  }
  const actor = actorFor(access,location.pathname,location.search);
  const has = (role:User["role"])=>access.profiles.some(p=>p.role===role);
  const user = {...session,...actor};
  const id = location.pathname.split("/")[3];
  return (
    <div className="workspace">
      <header className="topbar">
        <Link to={home} className="wordmark">Reve</Link>
        <div className="account"><LanguagePicker /><Link to="/">{tr("Rentals")}</Link><span>{user.name}</span><button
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
        >{signingOut ? tr("Signing out…") : tr("Sign out")}</button></div>
      </header>
      <WorkspaceNav favorites={access.favorites} />
      <main className="workspace-content">
        {sessionError && <p className="error" role="alert">{labelFor(sessionError)}</p>}
        {!actor ? <p role="alert">{tr("This section is unavailable.")} {access.sections.length ? <Link to="/workspace/all">{tr("View available sections")}</Link> : tr("No property access is assigned.")}</p> :
        <Actor.Provider key={actor.id} value={actor.id}>
        <WorkspaceContent access={access}>
        <Routes>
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
              {user.role==="manager"&&access.profiles.some(p=>p.role==="owner"&&p.properties.includes(id))&&<Link to="notification-preferences">{tr("Notification preferences")}</Link>}
              <PropertyDetails role={user.role} /></>} />
            <Route path="properties/:id/reservations" element={<ReservationCalendar />} />
          </>}
          <Route path="jobs" element={<><h1>{tr("Jobs")}</h1>
            {user.role === "manager" && <div className="page-actions"><Link to="/workspace/jobs/profiles">{tr("Job profiles")}</Link><Link to="/workspace/jobs/checklists">{tr("Checklist templates")}</Link></div>}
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
          <Route path="claims" element={<><h1>{tr("Claims")}</h1><p>{tr("Choose a job to open supplies and claims.")}</p><RecordView<Job[]> path="/jobs">{jobs=><ul className="records">{jobs.map(j=><li key={j.id}><Link to={"/workspace/jobs/"+j.id+"#supplies"}>{j.title} · {j.propertyName}</Link></li>)}</ul>}</RecordView></>} />
          <Route path="jobs/:id" element={<>
            {access.profiles.some(p=>p.role==="manager"&&p.jobs.includes(id))&&user.role==="worker"&&<Link to="?review">{tr("Review job and claims")}</Link>}
            {access.profiles.some(p=>p.role==="worker"&&p.jobs.includes(id))&&user.role==="manager"&&<Link to=".">{tr("Continue assigned work")}</Link>}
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
            <h1>{tr("Invitations")}</h1>
            <RecordView<Property[]> path="/properties">{(properties) => <InviteForm properties={properties} />}</RecordView>
          </>} />}
          <Route path="*" element={<h1>{tr("Page not found")}</h1>} />
          </>}
        </Routes>
        </WorkspaceContent>
        </Actor.Provider>}
      </main>
    </div>
  );
}
