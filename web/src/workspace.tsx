import { LanguagePicker, labelFor, tr } from "./i18n";
import { Link, NavLink } from "react-router-dom";
import { useState } from "react";
import { api, type Access, type Profile, type Role } from "./api";

export const sections = [
  "Overview",
  "Accounting",
  "Reconciliation",
  "Bills and payments",
  "Agreements",
  "Reports",
  "Automation",
  "Migration Center",
];

const labels: Record<string, string> = {
  jobs: "Jobs",
  claims: "Claims",
  stock: "Supplies",
  chat: "Chat",
  properties: "Properties",
  inspections: "Inspections",
  findings: "Findings",
  spending: "Spending",
  finance: "Finance",
  notifications: "Notifications",
  invitations: "Invitations",
  profiles: "Job profiles",
  templates: "Checklist templates",
  bookings: "Stay earnings",
  "guest-inbox": "Guest inbox",
  "guest-reviews": "Guest reviews",
  "guest-cases": "Guest cases",
  "booking-accounting": "Booking accounting",
  all: "All",
  settings: "Settings",
};
const paths: Record<string, string> = {
  profiles: "jobs/profiles",
  templates: "jobs/checklists",
  finance: "finance/Accounting",
};
export const destination = (section: string) =>
  "/workspace/" + (paths[section] ?? section);

export function actorFor(access: Access, pathname: string, search: string) {
  const [, , section, id, action] = pathname.split("/");
  const params = new URLSearchParams(search);
  const find = (role: Role) => access.profiles.find((p) => p.role === role);
  const manager = find("manager"),
    owner = find("owner"),
    worker = find("worker"),
    inspector = find("inspector");
  const match = (
    key: "jobs" | "properties" | "conversations" | "spending" | "income",
    ...order: (Profile | undefined)[]
  ) => order.find((p) => p?.[key].includes(id));
  switch (section) {
    case "findings":
    case "inspections":
      return manager ?? inspector ?? worker ?? owner;
    case "notifications":
      return owner;
    case "stock":
      return manager ?? worker;
    case "claims":
      return worker;
    case "jobs":
      if (
        id &&
        [
          "profiles",
          "schedule",
          "checklists",
          "checklist-instructions",
        ].includes(id)
      )
        return manager;
      if (params.has("review") && manager?.jobs.includes(id)) return manager;
      return id
        ? match("jobs", worker, manager, owner)
        : (manager ?? worker ?? owner);
    case "properties":
      if (id === "booking-browser" || action === "notification-preferences")
        return owner;
      if (id === "booking-accounts" || action === "schedule") return manager;
      return id ? match("properties", manager, owner) : (manager ?? owner);
    case "spending":
      if (id === "new") return manager;
      if (id === "approval-rules") return owner;
      return id ? match("spending", owner, manager) : (owner ?? manager);
    case "chat":
      return id
        ? match("conversations", worker, manager, owner)
        : (manager ?? worker ?? owner ?? inspector);
    case "income":
      return id === "new" ? manager : match("income", manager, owner);
    case "finance":
    case "bookings":
      if (
        params.has("statement") ||
        (owner?.jobs.includes(params.get("jobId") ?? "") && !manager?.jobs.includes(params.get("jobId") ?? "")) ||
        (owner?.properties.includes(params.get("propertyId") ?? "") &&
          !manager?.properties.includes(params.get("propertyId") ?? ""))
      )
        return owner;
      return manager ?? owner;
    case "all":
    case "settings":
    case undefined:
    case "":
      return access.profiles[0];
    default:
      return manager;
  }
}

export function WorkspaceNav({ favorites }: { favorites: string[] }) {
  return (
    <nav className="workspace-nav" aria-label={tr("Workspace")}>
      {[...favorites, "all", "settings"].map((s) => (
        <NavLink key={s} to={destination(s)} aria-label={labelFor(labels[s])}>
          {labelFor({
            properties: "Homes",
            inspections: "Checks",
            notifications: "Alerts",
            profiles: "Rules",
            templates: "Lists",
            invitations: "Invite",
            bookings: "Stays",
            "booking-accounting": "Payouts",
            "guest-reviews": "Reviews",
            "guest-inbox": "Inbox",
            "guest-cases": "Cases",
          }[s] ?? labels[s])}
        </NavLink>
      ))}
    </nav>
  );
}

export function Directory({ access }: { access: Access }) {
  const admin = access.profiles.some((p) => p.role === "manager");
  const owner = access.profiles.some((p) => p.role === "owner");
  return (
    <>
      <h1>{tr("All sections")}</h1>
      <nav className="directory" aria-label={tr("All sections")}>
        {access.sections.map((s) => (
          <Link key={s} to={destination(s)}>
            {labelFor(labels[s])}
          </Link>
        ))}
      </nav>
      {access.sections.includes("finance") && (
        <section>
          <h2>{tr("Finance")}</h2>
          <nav className="directory" aria-label={tr("Financial tools")}>
            {sections
              .filter(
                (s) =>
                  admin ||
                  ["Accounting", "Agreements", "Bills and payments"].includes(
                    s,
                  ),
              )
              .map((s) => (
                <Link key={s} to={"/workspace/finance/" + s}>
                  {labelFor(s)}
                </Link>
              ))}
            {admin &&
              owner &&
              ["Accounting", "Agreements", "Bills and payments"].map((s) => (
                <Link key={s} to={"/workspace/finance/" + s + "?statement"}>
                  {tr("My")} {labelFor(s)}
                </Link>
              ))}
            {admin && owner && (
              <Link to="/workspace/bookings?statement">{tr("My stay earnings")}</Link>
            )}
          </nav>
        </section>
      )}
    </>
  );
}

export function Settings({
  access,
  update,
}: {
  access: Access;
  update: (access: Access) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const pins = access.favorites;
  async function save(favorites: string[]) {
    setBusy(true);
    try {
      update(
        await api<Access>("/workspace/favorites", {
          method: "PUT",
          body: { favorites },
        }),
      );
      setMessage("Favorites saved to your account.");
    } catch (error) {
      setMessage((error as Error).message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <h1>{tr("Settings")}</h1>
      <h2>{tr("Language")}</h2>
      <LanguagePicker />
      <h2>{tr("Favorites ·")} {pins.length} {tr("of 3")}</h2>
      <p>{tr("Choose up to three shortcuts. All and Settings stay in place.")}</p>
      <p role="status">{labelFor(message)}</p>
      <ul className="favorite-list">
        {[...pins, ...access.sections.filter((s) => !pins.includes(s))].map(
          (s) => {
            const i = pins.indexOf(s);
            return (
              <li key={s}>
                <strong>{labelFor(labels[s])}</strong>
                {i > 0 && (
                  <button
                    className="secondary"
                    disabled={busy}
                    aria-label={tr("Move") + " " + labelFor(labels[s]) + " " + tr("up")}
                    onClick={() => {
                      const next = [...pins];
                      next.splice(i, 1);
                      next.splice(i - 1, 0, s);
                      void save(next);
                    }}
                  >
                    {tr("Move up")}
                  </button>
                )}
                {i >= 0 ? (
                  <button
                    disabled={busy}
                    aria-label={tr("Remove") + " " + labelFor(labels[s])}
                    onClick={() => void save(pins.filter((p) => p !== s))}
                  >
                    {tr("Remove")}
                  </button>
                ) : (
                  pins.length < 3 && (
                    <button
                      disabled={busy}
                      aria-label={tr("Add") + " " + labelFor(labels[s])}
                      onClick={() => void save([...pins, s])}
                    >
                      {tr("Add")}
                    </button>
                  )
                )}
              </li>
            );
          },
        )}
      </ul>
    </>
  );
}
