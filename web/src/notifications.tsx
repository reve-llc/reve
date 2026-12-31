import { tr, labelFor } from "./i18n";
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useApi, type Notification, type NotificationPreferences, type Property } from "./api";
import { RecordView } from "./records";
import { scheduleDate, serviceName } from "./scheduling";

export function NotificationInbox() {
  return <>
    <h1>{tr("Notifications")}</h1>
    <RecordView<Notification[]> path="/notifications">{(items) => items.length
      ? <ul className="records">{items.map((item) => <li key={item.id}>
        <Link to={item.id}>
          <strong>{labelFor(item.title)}</strong>
          <span>{item.propertyName} · {scheduleDate(item.createdAt)}</span>
          {!item.readAt && <span>{tr("Unread")}</span>}
        </Link>
      </li>)}</ul>
      : <p className="muted">{tr("No notifications yet.")}</p>}
    </RecordView>
  </>;
}

export function OpenNotification() {
  const api = useApi();
  const { id } = useParams();
  const navigate = useNavigate();
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    const path = "/notifications/" + encodeURIComponent(id ?? "");
    setError("");
    void (async () => {
      try {
        const item = await api<Notification>(path, { signal: controller.signal });
        await api<void>(path + "/read", { method: "PUT", signal: controller.signal });
        if (!controller.signal.aborted) {
          const target = item.kind === "chat_message" ? "chat" : item.kind === "income_received" ? "income" : "jobs";
          const recordId = item.kind === "chat_message" ? item.conversationId : item.recordId;
          if (!recordId) throw new Error("This notification is unavailable.");
          navigate("/workspace/" + target + "/" + encodeURIComponent(recordId), { replace: true });
        }
      } catch (failure) {
        if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : "Could not open the notification.");
      }
    })();
    return () => controller.abort();
  }, [id, attempt, navigate]);

  return <>
    <Link className="back" to="/workspace/notifications">{tr("Back to notifications")}</Link>
    {error ? <>
      <p className="error" role="alert">{labelFor(error)}</p>
      <button className="secondary" onClick={() => setAttempt((value) => value + 1)}>{tr("Try again")}</button>
    </> : <p role="status">{tr("Opening notification…")}</p>}
  </>;
}

const serviceModes = {
  none: "No services",
  all: "All services",
  selected: "Selected service types",
} as const;

export function PropertyNotificationPreferences() {
  const { id } = useParams();
  const propertyPath = "/properties/" + encodeURIComponent(id ?? "");
  const path = propertyPath + "/notification-preferences";
  return <>
    <Link className="back" to={"/workspace" + propertyPath}>{tr("Back to property")}</Link>
    <h1>{tr("Notification preferences")}</h1>
    <RecordView<Property> key={id} path={propertyPath}>{(property) => <>
      <h2>{property.name}</h2>
      <RecordView<NotificationPreferences> path={path}>{(preferences) =>
        <PreferenceForm path={path} initial={preferences} />}
      </RecordView>
    </>}</RecordView>
  </>;
}

function PreferenceForm({ path, initial }: { path: string; initial: NotificationPreferences }) {
  const api = useApi();
  const [incomeEnabled, setIncomeEnabled] = useState(initial.incomeEnabled);
  const [serviceMode, setServiceMode] = useState(initial.serviceMode);
  const [serviceTypes, setServiceTypes] = useState(initial.serviceTypes);
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  const inFlight = useRef(false);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    setStatus("");
    setError("");
    try {
      await api<NotificationPreferences>(path, { method: "PUT", body: {
        incomeEnabled, serviceMode, serviceTypes: serviceMode === "selected" ? serviceTypes : [],
      } });
      setStatus("Notification preferences saved.");
    } catch (failure) {
      setError(failure instanceof Error ? failure.message : "Could not save notification preferences.");
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }

  return <form className="task-form" onSubmit={(event) => void save(event)}>
    <label className="notification-choice">
      <input type="checkbox" checked={incomeEnabled} disabled={busy}
        onChange={(event) => setIncomeEnabled(event.target.checked)} />
      {tr("Income received")}
    </label>
    <label>{tr("Completed services")}
      <select value={serviceMode} disabled={busy}
        onChange={(event) => setServiceMode(event.target.value as NotificationPreferences["serviceMode"])}>
        {Object.entries(serviceModes).map(([value, title]) => <option key={value} value={value}>{labelFor(title)}</option>)}
      </select>
    </label>
    {serviceMode === "selected" && <fieldset>
      <legend>{tr("Service types")}</legend>
      {initial.availableServiceTypes.map((service) => <label className="notification-choice" key={service}>
        <input type="checkbox" checked={serviceTypes.includes(service)} disabled={busy}
          onChange={(event) => setServiceTypes((current) =>
            event.target.checked ? [...current, service] : current.filter((choice) => choice !== service)
          )} />
        {serviceName(service)}
      </label>)}
    </fieldset>}
    <div className="page-actions">
      <button disabled={busy || (serviceMode === "selected" && !serviceTypes.length)}>{tr("Save preferences")}</button>
    </div>
    {status && <p role="status">{labelFor(status)}</p>}
    {error && <p className="error" role="alert">{labelFor(error)}</p>}
  </form>;
}
