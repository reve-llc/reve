import i18n from "i18next";
import { initReactI18next, useTranslation } from "react-i18next";
import { useSyncExternalStore } from "react";
import languages from "./locales.json";
import type english from "./catalog/en.json";
import "./language.css";

export { languages };
export type Language = keyof typeof languages;
type Preference = Language | "system";
type Key = keyof typeof english.public | keyof typeof english.workspace | keyof typeof english.feedback;
type Sale = { name: string; headline?: string; description: string[]; amenities: string[] };
type Bundle = { public: Record<string,string>; workspace: Record<string,string>; feedback: Record<string,string>; sales: Record<string,Sale> };
const catalogs = import.meta.glob<Bundle>("./catalog/*.json", { import: "default" });
const storageKey = "reve.language";
const supported = (value: string): value is Language => Object.hasOwn(languages, value);

export function detect(tags: readonly string[]): Language {
  for (const tag of tags) {
    try {
      const locale = new Intl.Locale(tag);
      if (locale.language === "zh") return locale.maximize().script === "Hant" ? "zh-Hant" : "zh-Hans";
      if (supported(locale.language)) return locale.language;
    } catch { /* Ignore malformed browser preferences. */ }
  }
  return "en";
}

function read(): Preference {
  try {
    const stored = localStorage.getItem(storageKey);
    if (stored && supported(stored)) return stored;
  } catch { /* Storage may be disabled. */ }
  return "system";
}

let choice = read();
let generation = 0;
let sales: Bundle["sales"] = {};
export const locale = () => i18n.language as Language;
export const translatedSale = (code: number) => sales[code];
const subscribers = new Set<() => void>();
function subscribe(fn: () => void) {
  subscribers.add(fn);
  return () => { subscribers.delete(fn); };
}

async function activate(next: Preference) {
  const request = ++generation;
  const language = next === "system" ? detect(navigator.languages) : next;
  const bundle = await catalogs["./catalog/" + language + ".json"]();
  if (request !== generation) return;
  choice = next;
  sales = bundle.sales;
  for (const namespace of ["public", "workspace", "feedback"] as const) {
    i18n.addResourceBundle(language, namespace, bundle[namespace]);
  }
  document.documentElement.lang = language;
  document.documentElement.dir = i18n.dir(language);
  await i18n.changeLanguage(language);
  subscribers.forEach(fn => fn());
}

export async function initializeLanguage() {
  await i18n.use(initReactI18next).init({
    resources: {}, lng: "en", fallbackLng: false, load: "currentOnly",
    ns: ["public", "workspace", "feedback"], defaultNS: "public", fallbackNS: ["workspace", "feedback"],
    keySeparator: false, nsSeparator: false, interpolation: { escapeValue: false },
  });
  window.addEventListener("languagechange", () => { if (choice === "system") void activate(choice); });
  window.addEventListener("storage", e => { if (e.key === storageKey || !e.key) void activate(read()); });
  await activate(choice).catch(() => activate("en"));
}

// Only pass application copy or controlled status values here. User text
// (including notes, names and messages) is rendered directly by React.
export function tr(key: Key, values?: Record<string, string | number>) {
  return i18n.t(key, { ...values, defaultValue: key }) as string;
}

export function labelFor(value: string) {
  if (!value) return value;
  const words = value.replaceAll("_", " ");
  const key = words[0].toUpperCase() + words.slice(1);
  return i18n.exists(value) ? tr(value as Key) : i18n.exists(key) ? tr(key as Key) : value;
}

// ISO stay dates are calendar days in the property's time zone.
export function calendarDay(iso: string) {
  const date = new Date(iso + "T00:00:00Z");
  return Number.isNaN(date.valueOf()) ? iso : date.toLocaleDateString(locale(), { timeZone: "UTC", dateStyle: "medium" });
}

export function quantity(unit: "bedroom" | "bath" | "property" | "guest" | "night" | "half bath" | "parking space", count: number) {
  return i18n.t(unit + " count", { count, number: count.toLocaleString(locale()) });
}

export function LanguagePicker() {
  useTranslation();
  const preference = useSyncExternalStore(subscribe, () => choice);
  return <label className="language-picker">
    <svg viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.6">
      <circle cx="12" cy="12" r="9.5"/><ellipse cx="12" cy="12" rx="4.2" ry="9.5"/><path d="M2.5 12h19"/>
    </svg>
    <bdi>{languages[locale()]}</bdi>
    <select aria-label={tr("Language")} value={preference} onChange={async e => {
      const next = e.target.value as Preference;
      try {
        await activate(next);
        if (choice === next) localStorage.setItem(storageKey, next);
      } catch { /* Keep the current screen and session when storage is unavailable. */ }
    }}>
      <option value="system">{tr("Follow system language")}</option>
      {Object.entries(languages).map(([id, name]) => <option key={id} value={id} lang={id} dir="auto">{name}</option>)}
    </select>
  </label>;
}
