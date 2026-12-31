import { labelFor, languages, locale, tr } from "./i18n";
import { useState } from "react";
import { useApi } from "./api";
import type { Connection, Property } from "./booking-accounts";
import { RecordView } from "./records";
import { useSave } from "./scheduling";
import { listings } from "./rentals/catalog";

type Fields = Record<string, string>;
type Translations = Record<string, Record<string, { text: string; source: string }>>;
type Content = { fields: Fields; photos: string[]; translations?: Translations };
const translatedFields = ["title", "description", "amenities", "policies"];

function TranslationFields({ content, edit }: { content: Content; edit: (next: Content) => void }) {
  const [language, select] = useState("es");
  const translations = content.translations ?? {};
  const fields = translations[language] ?? {};
  function change(key: string, text: string) {
    const next = { ...fields };
    if (text) next[key] = { text, source: content.fields[key] ?? "" };
    else delete next[key];
    edit({ ...content, translations: { ...translations, [language]: next } });
  }
  function status(lang: string, key: string) {
    const value = translations[lang]?.[key];
    return !value?.text.trim() ? "Missing" : value.source !== content.fields[key] ? "Outdated" : "Current";
  }
  const keys = translatedFields.filter(key => content.fields[key] || fields[key]);
  return <details>
    <summary>{tr("Translations")}</summary>
    <label>{tr("Listing language")}
      <select value={language} onChange={event => select(event.target.value)}>
        {Object.entries(languages).map(([id, name]) => {
          const states = translatedFields.filter(key => content.fields[key]).map(key => status(id, key));
          return <option value={id} key={id}>{name} · {states.includes("Outdated") ? tr("Outdated") : states.includes("Missing") ? tr("Missing") : tr("Current")}</option>;
        })}
      </select>
    </label>
    {keys.map(key => <div key={key}>
      <p dir="auto">{content.fields[key]}</p>
      <label>{labelFor(names[key])} · {labelFor(status(language, key))}
        <textarea rows={3} lang={language} dir="auto" value={fields[key]?.text ?? ""}
          onChange={event => change(key, event.target.value)} />
      </label>
      {status(language, key) === "Outdated" && content.fields[key] &&
        <button type="button" className="secondary" onClick={() => change(key, fields[key].text)}>{tr("Mark as reviewed")}</button>}
    </div>)}
  </details>;
}
type Editor = {
  content: Content;
  revision: number;
  shared?: Content;
  allowed: string[];
  source: Fields;
  baseline?: Fields;
  problems: Fields;
  warning?: string;
  verified: string;
  requested: string;
  operation: string;
  receipt: string;
  listingId: string;
  externalUnitId: string;
  unitId: string;
  future: number;
};
type Target = { id: string; label: string; account?: Connection };
const names: Fields = {
  title: "Public title",
  description: "Description",
  location: "Public location",
  capacity: "Guest capacity",
  amenities: "Amenities, separated by commas",
  policies: "Guest policies",
  nightly: "Nightly price",
  currency: "Currency",
  ratePlan: "Channel rate plan",
};
const actions: Fields = {
  create: "Create draft",
  publish: "Publish",
  edit: "Apply edits",
  pause: "Pause sales",
  resume: "Resume sales",
  unlist: "Unlist",
};

export function PropertyListings({
  properties,
  connections,
  channels,
  homes,
  refresh,
}: {
  properties: Property[];
  connections: Connection[];
  channels: Fields;
  homes: Fields;
  refresh: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [id, select] = useState(properties[0]?.id);
  const [target, choose] = useState("shared");
  const [locked, lock] = useState(false);
  const property = properties.find((p) => p.id === id);
  if (!property) return null;
  const options: Target[] = [
    { id: "shared", label: "Shared property draft" },
    { id: "native", label: "Direct Reve · production stays" },
    { id: "direct", label: "Direct Reve · simulated stays" },
  ];
  for (const c of connections) {
    if (!c.hostGuide) continue;
    const label = channels[c.account.channel] + " · " + c.account.externalId + " · " + labelFor(c.mode);
    for (const item of c.listings.filter((l) => l.state === "confirmed" && l.propertyId === id)) {
      options.push({
        id: item.mappingId,
        label: label + " · " + item.listingId + " / " + item.externalUnitId + " · " + item.unitName,
        account: c,
      });
    }
    for (const unit of property.units.filter((u) => u.production === (c.mode === "production") && !c.listings.some((l) => l.unitId === u.id))) {
      options.push({ id: "new." + c.id + "." + unit.id, label: label + " · " + labelFor("Create for") + " " + unit.name, account: c });
    }
  }
  const selected = options.find((o) => o.id === target);
  const path = "/booking/listings?" + new URLSearchParams({ propertyId: id, target });
  return (
    <details
      id="property-listings"
      onToggle={(e) => {
        if (e.currentTarget.open) setOpen(true);
      }}
    >
      <summary>{tr("Property listings")}</summary>
      <div className="task-form listing-editor">
        <label>
          {tr("Listing property")}
          <select
            value={id}
            disabled={locked}
            onChange={(e) => {
              select(e.target.value);
              choose("shared");
            }}
          >
            {properties.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
        <label>
          {tr("Publication channel")}
          <select value={target} disabled={locked} onChange={(e) => choose(e.target.value)}>
            {options.map((o) => (
              <option key={o.id} value={o.id}>
                {o.account ? o.label : labelFor(o.label)}
              </option>
            ))}
          </select>
        </label>
        {open &&
          (selected ? (
            <RecordView<Editor> key={path} path={path}>
              {(initial) => <ListingDraft {...{ initial, property, path, lock, refresh }} target={selected} home={homes[id]} />}
            </RecordView>
          ) : (
            <p role="alert">{tr("The mapping changed. Select the confirmed listing.")}</p>
          ))}
      </div>
    </details>
  );
}

function ListingDraft({
  initial,
  property,
  path,
  target,
  home,
  lock,
  refresh,
}: {
  initial: Editor;
  property: Property;
  path: string;
  target: Target;
  home?: string;
  lock: (locked: boolean) => void;
  refresh: () => void;
}) {
  const api = useApi();
  const [view, setView] = useState(initial);
  const [content, set] = useState(initial.content);
  const [unit, setUnit] = useState(initial.unitId);
  const [dirty, setDirty] = useState(false);
  const [notice, tell] = useState("");
  const [choices, resolve] = useState<Fields>({});
  const [action, choose] = useState("");
  const { save, saving, error } = useSave();
  const shared = target.id === "shared",
    native = target.id === "native",
    direct = target.id === "direct" || native,
    create = target.id.startsWith("new.");
  const room = ["booking.com", "expedia", "agoda"].includes(target.account?.account.channel ?? "");
  const pilot = native ? undefined : listings.find((l) => l.id === home);
  const sample: Content = {
    fields: {
      title: property.name,
      currency: "USD",
      ...(pilot && {
        description: pilot.description,
        location: pilot.location,
        capacity: String(pilot.guests),
        nightly: String(pilot.prices.nightly),
        amenities: pilot.amenities.join(", "),
        policies: "Demo stay only. No payment is taken.",
      }),
    },
    photos: pilot ? [pilot.id] : [],
  };
  const preview = view.shared ?? sample;
  const units = property.units.filter((u) => u.production === native);
  const conflicts = Object.keys(view.source).filter((k) => view.source[k] !== view.baseline?.[k]);
  function edit(value: Content) {
    tell("");
    choose("");
    set(value);
    setDirty(true);
    lock(true);
  }
  function field(name: string, value: string) {
    edit({ ...content, fields: { ...content.fields, [name]: value } });
  }
  function run(body?: Record<string, unknown>) {
    tell("");
    lock(true);
    void save(async () => {
      try {
        const result = await api<Editor>(path, body ? { method: "POST", body: { ...body, revision: view.revision } } : {});
        setView(result);
        choose("");
        resolve({});
        if (dirty && body?.action !== "save") {
          tell("Latest revision loaded. Compare your unsaved fields before saving.");
          return;
        }
        set(result.content);
        setUnit(result.unitId);
        setDirty(false);
        lock(false);
        tell(
          !body
            ? "Latest status loaded."
            : body.action === "save"
              ? "Draft saved."
              : result.requested
                ? "Check the outcome before taking another action."
                : "Status recorded.",
        );
        if ((direct && !view.listingId && result.listingId) || (create && result.verified === "draft")) refresh();
      } catch (e) {
        lock(dirty);
        throw e;
      }
    });
  }
  function upload(file: File) {
    lock(true);
    void save(async () => {
      try {
        const result = await api<{ id: string }>("/booking/listings/photos?propertyId=" + property.id, { method: "POST", body: file });
        edit({ ...content, photos: [...content.photos, result.id] });
      } catch (e) {
        lock(dirty);
        throw e;
      }
    });
  }
  const possible = create
    ? ["create"]
    : view.verified === "published"
      ? ["edit", "pause", "unlist"]
      : view.verified === "paused"
        ? ["resume", "edit", "unlist"]
        : view.verified === "unlisted"
          ? ["publish"]
          : direct
            ? ["publish"]
            : view.verified === "draft"
              ? ["publish", "edit", "unlist"]
              : ["publish", "pause", "unlist"];
  const pending = view.requested;
  // Readback must compare the immutable preparation even if another tab
  // started it while this tab still had unsaved changes.
  const shown = pending ? view.content : content;
  return (
    <>
      <h3>
        {property.name} · {target.account ? target.label : labelFor(target.label)}
      </h3>
      <p>
        {tr("Draft revision")} {view.revision}
        {dirty ? " " + tr("· Unsaved changes") : ""}
      </p>
      {!shared && (
        <>
          <p>
            <strong>{tr("Verified ·")} {labelFor(view.verified)}</strong>
            <br />
            {tr("Requested ·")} {pending ? labelFor(actions[pending]) + " " + tr("· awaiting readback") : tr("None")}
          </p>
          {view.listingId && (
            <p>
              {tr("Listing")} {view.listingId} / {view.externalUnitId} · {view.future} {tr("upcoming or active stays")}
            </p>
          )}
          {view.receipt && <p>{tr("Last check ·")} {view.receipt}</p>}
          {native && <p>{tr("Direct Reve requests reserve the selected production unit across channels. Use an approved unit and upload a public property photo. Payments are simulated.")}</p>}
          {native && view.problems.unitId && <p>{labelFor(view.problems.unitId)}</p>}
          {view.warning && <p>{labelFor(view.warning)}</p>}
          {!direct && <p>{tr("No listing write grant. Use the manual checklist with the authorized host. No browser automation runs.")}</p>}
        </>
      )}
      {error && (
        <p className="error" role="alert">
          {labelFor(error)}
        </p>
      )}
      {notice && <p role="status">{labelFor(notice)}</p>}
      <button className="secondary" disabled={saving} onClick={() => run()}>
        {tr("Refresh listing")}
      </button>
      {dirty && (
        <details>
          <summary>{tr("Compare latest saved draft")}</summary>
          {Object.entries(view.content.fields).map(([k, value]) => (
            <p key={k}>
              {labelFor(names[k])} · {value}
              <button disabled={saving || !!pending} className="secondary" onClick={() => field(k, value)}>
                {tr("Use saved")} {labelFor(names[k])}
              </button>
            </p>
          ))}
          <p>{view.content.photos.length} {tr("saved photos")}</p>
          <button disabled={saving || !!pending} onClick={() => edit({ ...content, photos: view.content.photos })}>
            {tr("Use saved photos")}
          </button>
        </details>
      )}
      {!pending && (
        <details>
          <summary>{tr("Preview")} {view.shared ? tr("shared draft") : tr("property details")}</summary>
          {Object.entries(preview.fields).map(([key, value]) => (
            <p key={key}>
              {labelFor(names[key])} · {value}
              {content.fields[key] && content.fields[key] !== value && <> {tr("· Current value ·")} {content.fields[key]}</>}
              <button className="secondary" disabled={saving} onClick={() => field(key, value)}>
                {tr("Use")} {labelFor(names[key])}
              </button>
            </p>
          ))}
          <p>{preview.photos.length} {tr("photo candidates. Check the usage rights before publishing.")}</p>
          {preview.photos.map((photo, i) => (
            <img
              key={photo}
              width={128}
              alt={tr("Preview photo") + " " + (i + 1)}
              src={photo === home ? pilot?.image : api.media("/api/v1/booking/listings/photos/" + photo)}
            />
          ))}
          <button
            disabled={saving}
            onClick={() =>
              edit({
                ...content,
                fields: { ...preview.fields, ...Object.fromEntries(Object.entries(content.fields).filter(([, v]) => v)) },
                photos: content.photos.length ? content.photos : preview.photos,
              })
            }
          >
            {tr("Fill empty fields")}
          </button>
        </details>
      )}
      <fieldset disabled={saving || !!pending}>
        <legend>{pending ? tr("Compare with the saved revision") : tr("Listing details")}</legend>
        <p>{tr("Use only public details and licensed images. Omit private addresses, access instructions and guest data.")}</p>
        {direct &&
          !view.listingId &&
          (units.length ? (
            <label>
              {tr("Direct booking unit")}
              <select
                value={unit}
                onChange={(e) => {
                  setUnit(e.target.value);
                  edit(content);
                }}
              >
                <option value="">{tr("Choose an existing unit")}</option>
                {units.map((u) => (
                  <option key={u.id} value={u.id}>
                    {u.name}
                  </option>
                ))}
              </select>
            </label>
          ) : (
            <p>{native ? tr("Confirm an existing production unit before opening Direct sales.") : tr("Publication will create a whole-property demo unit.")}</p>
          ))}
        {Object.entries(names)
          .filter(([k]) => k !== "ratePlan" || (room && !create))
          .map(([k, label]) => {
            const props = { value: shown.fields[k] ?? "", onChange: (e: { target: { value: string } }) => field(k, e.target.value) };
            return (
              <div key={k}>
                <label>
                  {labelFor(label)}
                  {k === "currency" ? (
                    <select {...props}>
                      <option value="">{tr("Choose currency")}</option>
                      <option>USD</option>
                      <option>DOP</option>
                    </select>
                  ) : ["description", "amenities", "policies"].includes(k) ? (
                    <textarea {...props} rows={3} />
                  ) : (
                    <input {...props} />
                  )}
                </label>
                {!dirty && view.revision > 0 && view.problems[k] && <span className="error">{labelFor(view.problems[k])}</span>}
                {view.source[k] !== undefined && (
                  <div>
                    {tr("Channel ·")} {view.source[k] || tr("Empty")}
                    {conflicts.includes(k) ? (
                      <label>
                        {tr("Changed on the channel")}
                        <select
                          value={choices[k] ?? ""}
                          onChange={(e) => {
                            resolve({ ...choices, [k]: e.target.value });
                            field(k, e.target.value === "channel" ? view.source[k] : (content.fields[k] ?? ""));
                          }}
                        >
                          <option value="">{tr("Resolve before saving")}</option>
                          <option value="local">{tr("Keep my draft")}</option>
                          <option value="channel">{tr("Use channel value")}</option>
                        </select>
                      </label>
                    ) : (
                      <button className="secondary" onClick={() => field(k, view.source[k])}>
                        {tr("Use channel")} {labelFor(label)}
                      </button>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        {direct && <TranslationFields content={shown} edit={edit} />}
        <strong>{tr("Photos · first image appears in search")}</strong>
        {shown.photos.map((id, i) => (
          <div key={id}>
            <img
              width={128}
              alt={tr("Listing photo") + " " + (i + 1)}
              src={id === home ? pilot?.image : api.media("/api/v1/booking/listings/photos/" + id)}
            />
            {i > 0 && (
              <button className="secondary" onClick={() => edit({ ...content, photos: [id, ...content.photos.filter((x) => x !== id)] })}>
                {tr("Make cover")}
              </button>
            )}
            <button className="secondary" onClick={() => edit({ ...content, photos: content.photos.filter((x) => x !== id) })}>
              {tr("Remove photo")} {i + 1}
            </button>
          </div>
        ))}
        {!dirty && view.revision > 0 && view.problems.photos && <span className="error">{labelFor(view.problems.photos)}</span>}
        {content.photos.length < 8 && (
          <label>
            {tr("Add listing photo · JPEG or PNG up to 3 MiB")}
            <input
              type="file"
              accept="image/png,image/jpeg"
              onChange={(e) => {
                const f = e.target.files?.[0];
                if (f) upload(f);
                e.target.value = "";
              }}
            />
          </label>
        )}
        <button
          disabled={conflicts.some((k) => !choices[k])}
          onClick={() => run({ action: "save", content, unitId: unit, observed: view.source, choices })}
        >
          {tr("Save draft")}
        </button>
      </fieldset>
      {dirty && (
        <button
          disabled={saving}
          className="secondary"
          onClick={() => {
            set(view.content);
            setUnit(view.unitId);
            setDirty(false);
            lock(false);
            resolve({});
          }}
        >
          {tr("Discard unsaved edits")}
        </button>
      )}
      {!shared && !dirty && !pending && (
        <fieldset disabled={saving}>
          <legend>{native ? tr("Direct Reve sales") : direct ? tr("Direct demo sales") : tr("Manual channel actions")}</legend>
          <p>{tr("Pausing or unlisting stops new sales after confirmation. Keep the account connected to manage stays and guest messages.")}</p>
          {possible.map((a) => (
            <button
              className="secondary"
              key={a}
              disabled={
                !view.allowed.includes(a) ||
                (["publish", "edit", "create"].includes(a) &&
                  (!!Object.keys(view.problems).length || !!conflicts.length || (direct && !!units.length && !unit)))
              }
              onClick={() => choose(a)}
            >
              {labelFor(actions[a])}
              {!view.allowed.includes(a) ? " " + tr("· unavailable") : ""}
            </button>
          ))}
          {action && (
            <form
              key={action}
              onSubmit={(e) => {
                e.preventDefault();
                run({ action, checked: true });
              }}
            >
              <p>
                {labelFor(actions[action])} · {target.account ? target.label : labelFor(target.label)}
              </p>
              <label className="notification-choice">
                <input type="checkbox" required />{tr("I checked the current listing, dates, permissions, public content and photo rights.")}
                {create && " " + tr("I searched this account and found no existing listing for this unit.")}
              </label>
              <button>{direct ? tr("Confirm") + " " + (locale() === "en" ? actions[action].toLowerCase() : labelFor(actions[action])) : tr("Start manual action")}</button>
            </form>
          )}
        </fieldset>
      )}
      {pending && <Readback key={view.operation} {...{ view, run, saving, target }} />}
    </>
  );
}

function Readback({
  view,
  run,
  saving,
  target,
}: {
  view: Editor;
  run: (body: Record<string, unknown>) => void;
  saving: boolean;
  target: Target;
}) {
  const [outcome, select] = useState("");
  const content = ["edit", "publish", "create"].includes(view.requested);
  const found = outcome === "verify";
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        const data = new FormData(e.currentTarget);
        run({
          action: outcome,
          checked: true,
          operation: view.operation,
          state: data.get("state"),
          receipt: data.get("receipt"),
          listingId: data.get("listing") ?? "",
          externalUnitId: data.get("room") ?? "",
          observed: { title: data.get("title") ?? "", nightly: data.get("nightly") ?? "" },
        });
      }}
    >
      <fieldset disabled={saving}>
        <legend>{tr("Check the original action")}</legend>
        <p>{tr("Operation")} {view.operation}</p>
        <ol>
          <li>{tr("Open the matching account. Check the exact property, unit and latest content. Change only reviewed fields.")}</li>
          <li>{tr("Perform the authorized action once. If the response is missing, look up this listing before any retry.")}</li>
          <li>{tr("Reopen the result and compare the sales status, photos, prices and policies. Leave this check open if uncertain.")}</li>
        </ol>
        {target.account?.mode === "production" && (
          <a href={target.account.setup.dashboard} target="_blank" rel="noreferrer">
            {tr("Open host dashboard")}
          </a>
        )}
        <label>
          {tr("Lookup result")}
          <select required value={outcome} onChange={(e) => select(e.target.value)}>
            <option value="">{tr("Choose a confirmed result")}</option>
            <option value="verify">{tr("Verified change")}</option>
            <option value="unchanged">{view.requested === "create" ? tr("Verified no listing exists") : tr("Verified no change")}</option>
          </select>
        </label>
        {(found || view.requested !== "create") && (
          <>
            <label>
              {tr("Read back listing ID")}
              <input name="listing" required />
            </label>
            <label>
              {tr("Read back unit ID")}
              <input name="room" required />
            </label>
          </>
        )}
        {content && found && (
          <>
            <label>
              {tr("Read back title")}
              <input name="title" required />
            </label>
            {view.requested !== "create" && (
              <label>
                {tr("Read back nightly price")}
                <input name="nightly" required />
              </label>
            )}
          </>
        )}
        <label>
          {tr("Observed status")}
          <select name="state" required defaultValue="">
            <option value="">{tr("Choose status")}</option>
            {["unknown", "draft", "published", "paused", "unlisted"].map((s) => (
              <option key={s} value={s}>{labelFor(s)}</option>
            ))}
          </select>
        </label>
        <label>
          {tr("Status reference")}
          <input name="receipt" required maxLength={160} />
        </label>
        <label className="notification-choice">
          <input type="checkbox" required />{tr("I checked the original operation and compared every affected field.")}
        </label>
        <button>{tr("Record readback")}</button>
      </fieldset>
    </form>
  );
}
