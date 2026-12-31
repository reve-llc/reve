import { LanguagePicker, locale, tr } from "../i18n";
import { Suspense, useEffect, useState, type FormEvent } from "react";
import { Link, NavLink, Outlet, useLocation } from "react-router-dom";
import { Icon } from "./dusk";
import { useWheelZoom } from "./wheel-zoom";
import streets from "./plaza-colonial.svg";

const office = { name: "Rêve Tropical", tel: "+18299032404", phone: "+1 829 903 2404", email: "admin@reve-tropical.com" };
const andrea = { name: "Andrea Soto", tel: "+18295807264", phone: "+1 829 580 7264", email: "andrea@reve-tropical.com" };

const whatsapp = "https://wa.me/" + andrea.tel.slice(1);
const plaza = encodeURIComponent("Plaza Colonial, Las Terrenas, Dominican Republic");
const directions = "https://www.google.com/maps/dir/?api=1&destination=" + plaza;

export function AgencyHeader({ contact = false }: { contact?: boolean }) {
  const { search } = useLocation();
  return <header>
    <Link className="brand" to="/">
      <svg className="mark" viewBox="0 0 48 48" aria-hidden="true">
        <path d="M3 41h42M8 45h32M4 37a20 20 0 1 1 40 0ZM19 37Q18 25 25 15M23 37Q20 25 25 15M25 15Q18 7 12 19q8-6 13-4Q14 14 13 26q6-8 12-11 0-11 11-8-7 1-11 8 8-7 14 3-7-4-14-3 9 1 8 11-3-7-8-11M5 31q9-3 14 0m4 0q12-4 21 0M7 34h11m5 0h18" />
      </svg>
      Rêve Tropical
    </Link>
    <nav aria-label={tr("Main")}>
      <NavLink to={{ pathname: "/properties", search }}>{tr("For sale")}</NavLink>
      <NavLink to={{ pathname: "/contacto", search }}>{tr("Contact")}</NavLink>
    </nav>
    <a className="call" href={"tel:" + office.tel}><Icon name="phone" />{contact ? tr("Call the office") : <bdi dir="ltr">{office.phone}</bdi>}</a>
    <LanguagePicker />
  </header>;
}

export function Contact({ agent, code }: { agent: string; code?: number }) {
  const person = agent === "andrea" ? andrea : office;
  const subject = code ? tr("Property code") + " #" + code : "";
  return <section className="agent">
    <h3>{person.name}</h3>
    <a href={"tel:" + person.tel} dir="ltr">{person.phone}</a>
    <a href={"mailto:" + person.email + (subject ? "?subject=" + encodeURIComponent(subject) : "")}>{person.email}</a>
    {person === andrea && <a target="_blank" rel="noreferrer" href={whatsapp + (code ? "?text=" + encodeURIComponent(tr("Hello Andrea, I’m interested in property") + " #" + code) : "")}>
      WhatsApp
      <Icon name="open" />
    </a>}
  </section>;
}

function AgencyLinks({ sales = false }: { sales?: boolean }) {
  const { search, pathname } = useLocation();
  return <>
    {pathname.replace(/\/$/, "") === "/contacto" ? <Link to={{ pathname: "/properties", search }}>{tr("Back to properties")} <Icon name="right" /></Link> : <>
      <Link to={{ pathname: "/contacto", search: sales ? search : "" }}>Rêve Tropical · Las Terrenas{sales && <Icon name="open" />}</Link>
      <a href={"tel:" + office.tel} dir="ltr">{office.phone}</a>
      <a href={"mailto:" + office.email}>{office.email}</a>
    </>}
    <a target="_blank" rel="noreferrer" href="https://www.instagram.com/revetropical_lt/">Instagram</a>
    <a target="_blank" rel="noreferrer" href="https://www.facebook.com/reve.las.terrenas/">Facebook</a>
  </>;
}

export function AgencyFooter() {
  return <footer className="agency-footer"><div className="rentals-width"><AgencyLinks /></div></footer>;
}

export function WorkspaceLink({ signedIn, className }: { signedIn: boolean | null; className?: string }) {
  return <Link className={className} to={signedIn ? "/workspace" : "/sign-in"} style={{ visibility: signedIn === null ? "hidden" : undefined }}>
    <span className="label-options">
      <span aria-hidden={!signedIn}>{tr("My workspace")}</span>
      <span aria-hidden={signedIn !== false}>{tr("Sign in")}</span>
    </span>
  </Link>;
}

export function SalesLayout({ signedIn }: { signedIn: boolean | null }) {
  // Keep the selected property across details, Contact and browser history navigation.
  const featuredSlide = useState(0);
  return <div className="dusk">
    <Suspense fallback={<p role="status">{tr("Loading Properties…")}</p>}>
      <Outlet context={featuredSlide} />
      <footer>
        <AgencyLinks sales />
        <WorkspaceLink signedIn={signedIn} />
      </footer>
    </Suspense>
  </div>;
}

function InquiryForm() {
  const [state, setState] = useState<"ready" | "sending" | "sent" | "failed" | "limited">("ready");
  const [draft, setDraft] = useState("");
  const emailLink = (body: string) => "mailto:" + office.email + "?subject=" + encodeURIComponent(tr("Website inquiry")) + "&body=" + encodeURIComponent(body);
  const [enabled, setEnabled] = useState<boolean | null>(null);
  function validateMessage(field: HTMLTextAreaElement | null) {
    if (field) field.setCustomValidity(field.value.trim() ? "" : tr("Enter a message."));
  }
  useEffect(() => {
    const controller = new AbortController();
    fetch("/api/v1/contact", { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]) })
      .then(response => response.json())
      .then(config => setEnabled(config.enabled === true))
      .catch(() => setEnabled(false));
    return () => controller.abort();
  }, []);
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (state === "sending" || enabled === null) return;
    const data = new FormData(event.currentTarget);
    const name = String(data.get("name")).trim();
    const email = String(data.get("email")).trim();
    const message = String(data.get("message")).trim();
    const text = message + "\n\n" + name + "\n" + email;
    if (!enabled) {
      window.location.href = emailLink(text);
      return;
    }
    setDraft(text);
    setState("sending");
    try {
      const response = await fetch("/api/v1/contact", {
        method: "POST", signal: AbortSignal.timeout(15000), headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name, email, message }),
      });
      setState(response.status === 204 ? "sent" : response.status === 429 ? "limited" : "failed");
    } catch {
      setState("failed");
    }
  }
  const sending = state === "sending";
  return <section className="inquiry">
    <h2>{tr("Write to the office")}</h2>
    {state !== "sent" && <p className="label-options" aria-live="polite">
      <span aria-hidden={enabled !== true}>{tr("Send your question here and we’ll reply by email.")}</span>
      <span aria-hidden={enabled !== false}>{tr("Review and send your message in your email app.")}</span>
    </p>}
    {state === "sent" ? <>
      <p role="status">{tr("Your message is on its way to the Las Terrenas office. We’ll reply by email.")}</p>
      <button className="filter" onClick={() => setState("ready")}>{tr("Write another message")}</button>
    </> : <form onSubmit={submit} onChange={() => { if (!sending) setState("ready"); }}>
      <div className="sender">
        <label>{tr("Your name")}<input name="name" autoComplete="name" required pattern=".*\S.*" maxLength={100} readOnly={sending} /></label>
        <label>{tr("Email address")}<input type="email" name="email" autoComplete="email" required maxLength={254} readOnly={sending} /></label>
      </div>
      <label>{tr("Message")}<textarea name="message" rows={5} required maxLength={2000} readOnly={sending}
        placeholder={tr("If you’re asking about a property, include its name or code.")}
        ref={validateMessage} onChange={e => validateMessage(e.target)} /></label>
      <button className="filter" disabled={sending || enabled === null}>
        <span className="label-options">
          <span aria-hidden={enabled !== false}>{tr("Continue in email")}</span>
          <span aria-hidden={enabled !== null}>{tr("Checking…")}</span>
          <span aria-hidden={enabled !== true}>{sending ? tr("Sending…") : tr("Send message")}</span>
        </span>
        <Icon name="right" />
      </button>
      {(state === "failed" || state === "limited") && <p role="alert">
        {state === "limited" ? tr("Please wait a few minutes before trying again.") : tr("We couldn’t confirm delivery.")}{" "}
        <a href={emailLink(draft)}>{tr("Open your message in email")}</a> {tr("to send it directly.")}
      </p>}
    </form>}
  </section>;
}

function ContactDetails({ person }: { person: typeof office }) {
  return <div className="contact-details">
    <a href={"tel:" + person.tel}><Icon name="phone" /><bdi dir="ltr">{person.phone}</bdi></a>
    <a href={"mailto:" + person.email}><Icon name="mail" />{person.email}</a>
  </div>;
}

function OfficeMap() {
  const { image, style, translate, zoomed, toggle } = useWheelZoom("cover");
  return <div className="office-map">
    <a href={"https://www.google.com/maps/search/?api=1&query=" + plaza} target="_blank" rel="noreferrer" aria-label={tr("Open Plaza Colonial in Google Maps")}>
      <img ref={image} style={style} src={streets} alt="" />
      <span style={{ translate }}>Plaza Colonial <Icon name="open" /></span>
    </a>
    <button type="button" className="circle" aria-label={zoomed ? tr("Zoom out") : tr("Zoom in")} onClick={toggle}>
      <Icon name={zoomed ? "minus" : "plus"} />
    </button>
    <a className="credit" href="https://www.openstreetmap.org/copyright" target="_blank" rel="noreferrer">{tr("© OpenStreetMap contributors")}</a>
  </div>;
}

export function Agency() {
  useEffect(() => {
    window.scrollTo(0, 0);
    const previous = document.title;
    document.title = tr("Contact Rêve Tropical") + " · Las Terrenas";
    return () => { document.title = previous; };
  }, [locale()]);
  return <>
    <AgencyHeader contact />
    <main className="office">
      <h1>{tr("Contact Rêve Tropical")}</h1>
      <div className="duo">
        <div>
          <section>
            <h2>{tr("Property sales & viewings")}</h2>
            <p>{tr("Our sales agent")} <strong>Andrea Soto</strong> {tr("can answer questions about a listing, arrange a viewing or help you sell your home.")}</p>
            <a className="primary" target="_blank" rel="noreferrer" href={whatsapp}>{tr("Message Andrea on WhatsApp")} <Icon name="open" /></a>
            <ContactDetails person={andrea} />
          </section>
          <section>
            <h2>{tr("Rentals & property management")}</h2>
            <p>{tr("Contact the office about vacation rentals, long-term leases, maintenance, cleaning or pool care.")}</p>
            <ContactDetails person={office} />
          </section>
        </div>
        <InquiryForm />
      </div>
      <div className="duo visit">
        <section>
          <h2>{tr("Visit our Las Terrenas office")}</h2>
          <p>{tr("Monday to Friday, 8 am to 7 pm local time")}</p>
          <a className="address" href={directions} target="_blank" rel="noreferrer">
            Plaza Colonial, Local A2<br />Las Terrenas, Samaná, {tr("Dominican Republic")}
            <span>{tr("Get directions")} <Icon name="open" /></span>
          </a>
        </section>
        <OfficeMap />
      </div>
      <section className="about">
        <h2>{tr("About Rêve Tropical")}</h2>
        <p>{tr("Genesis Reyes founded Rêve Tropical in Las Terrenas in 2021. We guide buyers and sellers from the first viewing through signing and manage homes and condominiums for owners.")}</p>
        <p>{tr("We speak Spanish, English, French, German, Italian and Creole.")}</p>
      </section>
    </main>
  </>;
}
