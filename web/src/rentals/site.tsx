import { LanguagePicker, labelFor, locale, quantity, tr } from "../i18n";
import { useEffect, useRef, useState } from "react";
import { Link, NavLink, useLocation, useParams, useSearchParams } from "react-router-dom";
import { StartTrip, total, useQuotes } from "./direct";
import { localHome, usePublicHomes } from "./published";
type Listing = ReturnType<typeof usePublicHomes>["homes"][number];
import heroDesktop from "./hero-photo-1280.avif";
import heroMobile from "./hero-photo-mobile-640.avif";
import { AgencyFooter, WorkspaceLink } from "./agency";
import "../rentals.css";

const sections = {
  stays: { label: "Stays", heading: "Find your island stay", price: "nightly", unit: "night" },
  living: { label: "Long stays", heading: "Find a place to settle in", price: "monthly", unit: "month" },
} as const;

export type Section = keyof typeof sections;

const currency = () => new Intl.NumberFormat(locale(), { style: "currency", currency: "USD", maximumFractionDigits: 0 });
const androidDownload = "https://github.com/reve-llc/reve/releases/download/android-pilot-v0.1.0/Reve-Rentals-0.1.0.apk";

export function RentalsHeader({ signedIn, pilot = false }: { signedIn?: boolean | null; pilot?: boolean }) {
  return <header className="rentals-header">
    <div className="rentals-width rentals-navigation">
      <Link to="/" className="rentals-logo" aria-label={`Rêve Tropical · ${tr("Home")}`}>rêve tropical</Link>
      <nav aria-label={tr("Main")}>
        <NavLink to="/properties">{tr("For sale")}</NavLink>
        {pilot && <>
          {Object.entries(sections).map(([id, section]) => <NavLink key={id} to={`/${id}`}>{labelFor(section.label)}</NavLink>)}
          <NavLink to="/trips">{tr("My trips")}</NavLink>
        </>}
        <NavLink to="/contacto">{tr("Contact")}</NavLink>
        {pilot && <Link to="/stays#pilot">{tr("Pilot")}</Link>}
      </nav>
      <LanguagePicker />
      {signedIn !== undefined && <WorkspaceLink className="rentals-sign-in" signedIn={signedIn} />}
    </div>
  </header>;
}

function PilotAccess({ signedIn }: { signedIn: boolean }) {
  const { hash } = useLocation();
  const section = useRef<HTMLElement>(null);

  useEffect(() => {
    if (hash === "#pilot") section.current?.scrollIntoView();
  }, [hash]);

  return <section ref={section} id="pilot" className="rentals-pilot" aria-labelledby="rentals-pilot-heading">
    <div>
      <h2 id="rentals-pilot-heading">{tr("Reve operations pilot")}</h2>
      <p>{tr("Try property operations at Casa Maré and Villa Jacaranda with an invited account.")}</p>
      <div className="rentals-pilot-actions">
        <Link className="rentals-pilot-primary" to={signedIn ? "/workspace" : "/sign-in"}>
          {signedIn ? tr("Open workspace") : tr("Sign in to workspace")}
        </Link>
        {!signedIn && <Link to="/accept-invitation">{tr("Accept an invitation")}</Link>}
      </div>
    </div>
    <dl className="rentals-pilot-roles">
      <div><dt>{tr("Managers")}</dt><dd>{tr("Schedule check-in, check-out, and cleaning. Review evidence, supply claims, and spending.")}</dd></div>
      <div><dt>{tr("Owners")}</dt><dd>{tr("Follow property activity, view service and income alerts, and decide spending requests.")}</dd></div>
      <div><dt>{tr("Workers")}</dt><dd>{tr("Record arrivals and departures, complete checklists, and submit photos and supply claims.")}</dd></div>
    </dl>
    <div className="rentals-pilot-download">
      <a href={androidDownload}>{tr("Download the Android pilot app")}</a>
      <p>{tr("APK for Android 8.0 or later. Sign in with the same account you use on the web.")}</p>
    </div>
  </section>;
}

function nightCount(start: string, end: string) {
  return (Date.parse(end) - Date.parse(start)) / 86_400_000;
}

function arrivalToday() {
  return new Intl.DateTimeFormat("en-CA", {
    timeZone: "America/Santo_Domingo", year: "numeric", month: "2-digit", day: "2-digit",
  }).format(new Date());
}

function priceLabel(listing: Listing, section: Section) {
  const { price, unit } = sections[section];
  const amount = listing.prices[price];
  if (listing.currency && amount !== undefined) return amount.toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + " " + listing.currency + " / " + tr("night");
  return amount === undefined ? "" : `${currency().format(amount)} USD${unit ? ` / ${labelFor(unit)}` : ""}`;
}

function Filters({ section, destinations }: { section: Section; destinations: string[] }) {
  const [search, setSearch] = useSearchParams();
  const [error, setError] = useState("");
  const today = arrivalToday();
  return <form className="rentals-filter" onChange={() => setError("")} onSubmit={event => {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const start = String(data.get("start") ?? "");
    const end = String(data.get("end") ?? "");
    if ((start || end) && (!start || !end || nightCount(start, end) <= 0)) {
      setError("Choose a check-out date after check-in.");
      return;
    }
    const next = new URLSearchParams();
    for (const [key, value] of data) {
      if (typeof value === "string" && value) next.set(key, value);
    }
    setSearch(next);
  }}>
    <label>{tr("Destination")}<select name="location" defaultValue={search.get("location") ?? ""}>
      <option value="">{tr("All destinations")}</option>
      {destinations.map(destination => <option key={destination}>{destination}</option>)}
    </select></label>
    {section === "stays" && <>
      <label>{tr("Check-in")}<input type="date" name="start" min={today} defaultValue={search.get("start") ?? ""} /></label>
      <label>{tr("Check-out")}<input type="date" name="end" min={today} defaultValue={search.get("end") ?? ""} /></label>
      <label>{tr("Guests")}<select name="guests" defaultValue={search.get("guests") ?? ""}>
        <option value="">{tr("Any group size")}</option>
        {[1, 2, 3, 4, 5, 6, 7, 8, 9, 10].map(count => <option key={count} value={count}>{count.toLocaleString(locale())}</option>)}
      </select></label>
    </>}
    <button type="submit">{section === "stays" ? tr("Find your stay") : tr("Find properties")}</button>
    {error && <p role="alert" className="error">{labelFor(error)}</p>}
  </form>;
}

export function RentalListings({ section, signedIn }: { section: Section; signedIn: boolean | null }) {
  const [search] = useSearchParams();
  const { quotes, loading, error } = useQuotes(section, search);
  const location = search.get("location");
  const guests = Number(search.get("guests")) || 0;
  const { homes: listings, loading: pending, error: problem } = usePublicHomes(section);
  const showFooter = !pending && !loading && (section !== "stays" || signedIn !== null);
  const destinations = pending && location ? [location] : [...new Set(listings.map(listing => listing.location))].sort();
  const listingsToShow = listings.filter(listing => listing.prices[sections[section].price] !== undefined &&
    (!quotes || quotes[listing.id]) && (!location || listing.location === location) && (section !== "stays" || listing.guests >= guests));
  return <div className="rentals-site">
    <RentalsHeader signedIn={signedIn} pilot />
    <main>
      {section === "stays" ? <div className="rentals-hero">
        <picture>
          <source media="(max-width: 640px)" srcSet={heroMobile} />
          <img src={heroDesktop} alt="" fetchPriority="high" width="1280" height="720" />
        </picture>
        <div className="rentals-width rentals-hero-copy"><h1>{tr("Make room for island time.")}</h1></div>
      </div> : <div className="rentals-width rentals-collection-title"><h1>{labelFor(sections[section].heading)}</h1></div>}
      <div className="rentals-width rentals-content">
        <Filters key={`${section}:${search}`} section={section} destinations={destinations} />
        <section className="rentals-collection" aria-labelledby="rentals-collection-heading">
          <div className="rentals-collection-intro">
            <h2 id="rentals-collection-heading">{section === "stays" ? tr("Vacation rentals") : labelFor(sections[section].label)}</h2>
            <p>{tr("Rentals in the Dominican Republic.")} {section === "stays" && tr("Choose dates within 60 days for direct stays.")}</p>
          </div>
          {loading || pending ? <p role="status">{tr("Checking availability…")}</p> : error || problem ? <p role="alert">{labelFor(error || problem || "")}</p> : listingsToShow.length ? <div className="rentals-grid">
            {listingsToShow.map(localHome).map(listing => <article key={listing.id}>
              <Link aria-label={tr("View {{name}}", { name: listing.name })} to={{ pathname: `/${section}/property/${listing.id}`, search: search.toString() }}>
                <img src={listing.image} alt="" loading="lazy" width="720" height="480" />
                <div className="rentals-listing-copy">
                  <p className="rentals-place">{listing.location} · {listing.id.startsWith("live-") ? "Direct Reve" : tr("Demo")}</p>
                  <h3>{listing.name}</h3>
                  {listing.guests > 0 && <p>{quantity("guest", listing.guests)}{listing.bedrooms > 0 && <> · {quantity("bedroom", listing.bedrooms)} · {quantity("bath", listing.baths)}</>}</p>}
                  <p className="rentals-price">{quotes ? total(quotes[listing.id]) : priceLabel(listing, section)}</p>
                </div>
              </Link>
            </article>)}
          </div> : <p className="rentals-empty">{tr("No listings match these filters. Try another destination or group size.")}</p>}
        </section>
        {showFooter && section === "stays" && signedIn !== null && <PilotAccess signedIn={signedIn} />}
      </div>
    </main>
    {showFooter && <AgencyFooter />}
  </div>;
}

export function RentalDetails({ section, signedIn }: { section: Section; signedIn: boolean | null }) {
  const { id } = useParams();
  const [search] = useSearchParams();
  const { homes: listings, loading: pending, error: problem } = usePublicHomes(section);
  const [original, showOriginal] = useState<string>();
  const source = listings.find(item => item.id === id && item.prices[sections[section].price] !== undefined);
  const listing = source && (original === source.id ? source : localHome(source));
  const start = search.get("start") ?? "";
  const end = search.get("end") ?? "";
  const nights = nightCount(start, end);
  const { quotes, loading, error } = useQuotes(section, search);
  const quote = listing && quotes?.[listing.id];
  return <div className="rentals-site">
    <RentalsHeader signedIn={signedIn} pilot />
    <main className="rentals-width rentals-detail">
      <Link className="back" to={{ pathname: `/${section}`, search: search.toString() }}>{tr("Back to")} {labelFor(sections[section].label)}</Link>
      {pending || loading ? <p role="status">{pending ? tr("Loading listing…") : tr("Checking availability…")}</p> : problem ? <p role="alert">{labelFor(problem)}</p> : listing ? <>
        <h1>{listing.name}</h1>
        <p className="rentals-place">{listing.location} · {listing.id.startsWith("live-") ? "Direct Reve" : tr("Demo")}</p>
        <div className="rentals-detail-grid">
          <div>{(listing.photos??[listing.image]).map((src,i)=><img key={src} src={src} alt={listing.name+" "+tr("· Photo")+" "+(i+1).toLocaleString(locale())} width="720" height="480" />)}</div>
          <div>
            <p className="rentals-price">{quote ? quantity("night", nights) + " · " + total(quote) : priceLabel(listing, section)}</p>
            {source && (original === source.id || listing.name !== source.name ||
              listing.description !== source.description || listing.policies !== source.policies ||
              listing.amenities.join(",") !== source.amenities.join(",")) &&
              <button className="secondary" type="button" onClick={() => showOriginal(original === source.id ? undefined : source.id)}>
                {original === source.id ? tr("View translation") : tr("View original")}
              </button>}
            <p dir="auto">{listing.description}</p>
            {listing.policies && <><h2>{tr("Guest policies")}</h2><p>{listing.policies}</p></>}
            {listing.guests > 0 && <p>{quantity("guest", listing.guests)}{listing.bedrooms > 0 && <> · {quantity("bedroom", listing.bedrooms)} · {quantity("bath", listing.baths)}</>}</p>}
            <h2>{tr("Property features")}</h2>
            <ul>{listing.amenities.map(amenity => <li key={amenity}>{amenity}</li>)}</ul>
            {section !== "stays" ? <p className="rentals-place">{tr("Demo listing. Rates and dates are for illustration.")}</p> :
              quote ? <StartTrip listing={listing.id} search={search} quote={quote} /> :
              <p>{error ? labelFor(error) : start ? tr("Direct requests are unavailable for these dates.") : tr("Check availability for a stay.")}{" "}
                <Link to={"/stays?location=" + encodeURIComponent(listing.location)}>{tr("Choose dates")}</Link></p>}
          </div>
        </div>
      </> : <h1>{tr("Listing not found")}</h1>}
    </main>
    {!pending && !loading && <AgencyFooter />}
  </div>;
}
