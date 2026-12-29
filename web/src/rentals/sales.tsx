import { useEffect, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router-dom";
import properties from "./portfolio.json";
import { Contact } from "./agency";

type Property = typeof properties[number];
const images = import.meta.glob<string>("./portfolio/*.webp", { eager: true, import: "default" });
const areas = [...new Set(properties.map(p => p.area))].sort();
const kinds = [...new Set(properties.map(p => p.kind))].sort();

function photo(p: Property, index: number) {
  return images[`./portfolio/${p.code}-${String(index + 1).padStart(2, "0")}.webp`];
}

function codes(p: Property) {
  return [p.code, ...p.aliases];
}

function price(p: Property) {
  if (!p.usd) return "Contact us for pricing";
  const amount = p.usd.toLocaleString("en-US");
  return p.startingPrice ? "From US$" + amount : "$" + amount + " USD";
}

function facts(p: Property) {
  return [
    p.bedrooms && p.bedrooms + (p.bedrooms === 1 ? " bedroom" : " bedrooms"),
    p.baths && p.baths + (p.baths === 1 ? " bath" : " baths"),
    p.halfBaths && p.halfBaths + (p.halfBaths === 1 ? " half bath" : " half baths"),
    p.interior && p.interior.toLocaleString("en-US") + " m²",
    p.land && p.land.toLocaleString("en-US") + " m² lot",
  ].filter(Boolean).join(" · ");
}

function Gallery({ property: p }: { property: Property }) {
  const [index, setIndex] = useState(0);
  function move(step: number) {
    setIndex(current => (current + step + p.photoCount) % p.photoCount);
  }
  return <div className="sale-gallery" role="group" aria-label="Property photos" onKeyDown={event => {
    if (event.key === "ArrowLeft") move(-1);
    if (event.key === "ArrowRight") move(1);
  }}>
    <a href={photo(p, index)} target="_blank" rel="noreferrer">
      <img src={photo(p, index)} alt={p.name + " · Photo " + (index + 1) + " (open full size)"} />
    </a>
    <div>
      <button type="button" className="secondary" onClick={() => move(-1)}>Previous</button>
      <span aria-live="polite">{index + 1} / {p.photoCount}</span>
      <button type="button" className="secondary" onClick={() => move(1)}>Next</button>
    </div>
  </div>;
}

function PropertyDetails({ property: p }: { property?: Property }) {
  const [search] = useSearchParams();
  return <main className="rentals-width rentals-detail sale-detail">
    <Link className="back" to={{ pathname: "/properties", search: search.toString() }}>Back to properties</Link>
    {!p ? <h1>Listing not found</h1> : <>
      <p className="rentals-place">{p.area}, Las Terrenas · #{codes(p).join(" / #")}</p>
      <h1 lang="es">{p.name}</h1>
      <div className="rentals-detail-grid">
        <Gallery key={p.code} property={p} />
        <div>
          <p className="rentals-price">{price(p)}</p>
          <p>{facts(p)}</p>
          {p.parking && <p>{p.parking} parking {p.parking === 1 ? "space" : "spaces"}</p>}
          {p.furnished && <p>Furnished</p>}
          {p.underConstruction && <p>Under construction</p>}
          {p.maintenanceUSD && <p>Maintenance fee · ${p.maintenanceUSD} USD</p>}
          <Contact agent={p.agent} code={p.code} />
          <div lang="es">
            {p.description.map(line => <p key={line}>{line}</p>)}
            {!!p.amenities.length && <><h2>Amenidades</h2><ul>{p.amenities.map(item => <li key={item}>{item}</li>)}</ul></>}
          </div>
        </div>
      </div>
    </>}
  </main>;
}

function SaleListings() {
  const [search, setSearch] = useSearchParams();
  const area = search.get("area");
  const kind = search.get("kind");
  const bedrooms = Number(search.get("beds"));
  const limit = Number(search.get("max"));
  const code = search.get("code")?.trim().replace(/^#/, "");
  const matches = properties.filter(p =>
    (!area || p.area === area) && (!kind || p.kind === kind) &&
    (!bedrooms || (p.bedrooms ?? 0) >= bedrooms) && (!limit || (p.usd && p.usd <= limit)) &&
    (!code || codes(p).some(value => String(value) === code)));
  return <main>
    <div className="rentals-width rentals-collection-title">
      <p className="rentals-place">Las Terrenas · Samaná, Dominican Republic</p>
      <h1>Properties for sale</h1>
    </div>
    <div className="rentals-width rentals-content">
      <form key={search.toString()} className="rentals-filter" onSubmit={event => {
        event.preventDefault();
        const next = new URLSearchParams();
        for (const [key, value] of new FormData(event.currentTarget)) {
          if (typeof value === "string" && value.trim()) next.set(key, value.trim());
        }
        setSearch(next);
      }}>
        <label>Neighborhood<select name="area" defaultValue={area ?? ""}>
          <option value="">All neighborhoods</option>
          {areas.map(value => <option key={value}>{value}</option>)}
        </select></label>
        <label>Property type<select name="kind" defaultValue={kind ?? ""}>
          <option value="">All types</option>
          {kinds.map(value => <option key={value}>{value}</option>)}
        </select></label>
        <label>Bedrooms<select name="beds" defaultValue={search.get("beds") ?? ""}>
          <option value="">Any</option>
          {[1, 2, 3, 4, 5].map(value => <option key={value} value={value}>{value}+</option>)}
        </select></label>
        <label>Max price (USD)<input name="max" type="number" min="1" placeholder="Any price" defaultValue={search.get("max") ?? ""} /></label>
        <label>Property code<input name="code" inputMode="numeric" placeholder="Any code" defaultValue={code ?? ""} /></label>
        <button>Find properties</button>
      </form>
      <div className="sale-results">
        <p role="status">{matches.length} {matches.length === 1 ? "property" : "properties"}</p>
        {search.size > 0 && <Link to="/properties">Clear filters</Link>}
      </div>
      <div className="rentals-grid">
        {matches.map(p => <article key={p.code}>
          <Link to={{ pathname: "/properties/property/" + p.code, search: search.toString() }}>
            <img src={photo(p, 0)} alt="" loading="lazy" width="720" height="480" />
            <div className="rentals-listing-copy">
              <p className="rentals-place">{p.area} · #{codes(p).join(" / #")}</p>
              <h2 lang="es">{p.name}</h2>
              <p>{facts(p)}</p>
              <p className="rentals-price">{price(p)}</p>
            </div>
          </Link>
        </article>)}
      </div>
      {!matches.length && <p>No properties match your filters. Try a different neighborhood or price.</p>}
    </div>
  </main>;
}

export function Sales() {
  const { id } = useParams();
  const property = properties.find(item => codes(item).some(code => String(code) === id));
  useEffect(() => {
    window.scrollTo(0, 0);
    const previous = document.title;
    document.title = (id ? property?.name ?? "Listing not found" : "Properties for sale in Las Terrenas") + " · Rêve Tropical";
    return () => { document.title = previous; };
  }, [id, property]);
  return id ? <PropertyDetails property={property} /> : <SaleListings />;
}
