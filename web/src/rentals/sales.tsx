import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate, useOutletContext, useParams, useSearchParams } from "react-router-dom";
import mobilePhotos from "virtual:gallery-photos";
import cards from "virtual:portfolio-cards";
import properties from "./portfolio.json";
import { covers, featured, initialPhoto, photoName } from "./portfolio";
import { AgencyHeader, Contact } from "./agency";
import { Icon } from "./dusk";
import { ModelView } from "./model-view";
import { useWheelZoom } from "./wheel-zoom";

type Property = typeof properties[number];
// Only a published GLB named after the primary listing code enables the viewer.
const models = import.meta.glob<string>("./portfolio/*.glb", {
  eager: true, import: "default", query: "?url&no-inline",
});
const images = import.meta.glob<string>("./portfolio/*.webp", { eager: true, import: "default" });
const thumbnails = import.meta.glob<string>("./portfolio/*.webp", {
  eager: true, import: "default", query: "?w=192&quality=72",
});
const areas = [...new Set(properties.map(p => p.area))].sort();
const kinds = [...new Set(properties.map(p => p.kind))].sort();

const priority = [1009, 1018, 1021, 1017, 1003, 1014];
const collection = [
  ...priority.flatMap(code => properties.filter(p => p.code === code)),
  ...properties.filter(p => !priority.includes(p.code)),
];

function photo(p: Property, number = covers[p.code] ?? 1, sources = images) {
  return sources["./portfolio/" + photoName(p.code, number)] ?? sources["./portfolio/" + photoName(p.code, 1)];
}

function codes(p: Property) {
  return [p.code, ...p.aliases];
}

function price(p: Property) {
  if (!p.usd) return "Contact us for pricing";
  return (p.startingPrice ? "From " : "") + "US$" + p.usd.toLocaleString("en-US");
}

function lot(p: Property) {
  return p.land ? p.land.toLocaleString("en-US") + " m² lot" : null;
}

function Facts({ property: p }: { property: Property }) {
  return <div className="facts">
    {!!p.bedrooms && <span>{p.bedrooms} {p.bedrooms === 1 ? "bedroom" : "bedrooms"}</span>}
    {!!p.baths && <span>{p.baths} {p.baths === 1 ? "bath" : "baths"}</span>}
    {p.interior ? <span>{p.interior.toLocaleString("en-US")} m²</span>
      : p.land ? <span>{lot(p)}</span> : null}
  </div>;
}

function Arrow({ direction, label, move }: {
  direction: "left" | "right"; label: string; move: (step: number) => void;
}) {
  return <button type="button" className="circle" aria-label={label}
    onClick={() => move(direction === "left" ? -1 : 1)}><Icon name={direction} /></button>;
}

type SlideState = [number, React.Dispatch<React.SetStateAction<number>>];

function useCarousel(length: number, [index, setIndex]: SlideState, inViewer = false) {
  const strip = useRef<HTMLDivElement>(null);
  function move(step: number) {
    setIndex(current => (current + step + length) % length);
  }

  useEffect(() => {
    function navigate(event: KeyboardEvent) {
      if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
      if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
      if ((!inViewer && document.querySelector("dialog[open]")) ||
        (event.target instanceof Element && event.target.closest("input, select, textarea, [contenteditable]"))) return;
      event.preventDefault();
      move(event.key === "ArrowLeft" ? -1 : 1);
    }
    window.addEventListener("keydown", navigate);
    return () => window.removeEventListener("keydown", navigate);
  }, [length, setIndex, inViewer]);

  useLayoutEffect(() => {
    const row = strip.current;
    const selected = row?.querySelector<HTMLButtonElement>('[aria-pressed="true"]');
    if (!row || !selected) return;
    if (row.contains(document.activeElement)) selected.focus({ preventScroll: true });
    row.scrollLeft = selected.offsetLeft + (selected.offsetWidth - row.clientWidth) / 2;
  }, [index]);

  return { index, setIndex, move, strip };
}

type OpenPhoto = (property: Property, number: number) => void;

function Featured({ openPhoto }: { openPhoto: OpenPhoto }) {
  const slide = useOutletContext<SlideState>();
  const { index, setIndex, move, strip } = useCarousel(featured.length, slide);
  const { property, title, photo: number } = featured[index];
  const count = (n: number) => String(n).padStart(2, "0");

  return <div className="scene" onDoubleClick={event => {
    if (!(event.target as Element).closest("a, button")) openPhoto(property, number);
  }}>
    <img key={property.code} className="panorama" src={photo(property, number)} alt="" fetchPriority="high" />
    <AgencyHeader />
    <section className="feature" aria-label="Featured properties">
      <div className="featuretxt" aria-live="polite">
        <h1 lang="es">{title}</h1>
        <p>{property.area}, Las Terrenas &nbsp; · &nbsp; {price(property)}</p>
        <Facts property={property} />
        <Link className="primary" to={"/properties/property/" + property.code}>View property <Icon name="open" /></Link>
      </div>
      <div className="reel">
        <div className="slides" ref={strip}>
          {featured.map((item, i) => <button key={item.code} aria-label={"Show " + item.title}
            aria-pressed={i === index} onClick={() => setIndex(i)} onDoubleClick={() => openPhoto(item.property, item.photo)}>
            <img src={photo(item.property, item.photo, thumbnails)} fetchPriority="low" alt="" />
          </button>)}
        </div>
        <div className="transport">
          <Arrow direction="left" label="Previous property" move={move} />
          <span>{count(index + 1)} / {count(featured.length)}</span>
          <Arrow direction="right" label="Next property" move={move} />
        </div>
      </div>
    </section>
  </div>;
}

function GalleryPhoto({ property, number, move, fullScreen = false }: {
  property: Property; number: number; move: (step: number) => void; fullScreen?: boolean;
}) {
  const mobile = mobilePhotos[photoName(property.code, number)];
  const { image, style } = useWheelZoom("contain");
  const touch = useRef<React.Touch | null>(null);

  return <picture className="photo-frame">
    {!fullScreen && mobile && <source media="(max-width: 440px)" srcSet={mobile} />}
    <img ref={image} style={style} src={photo(property, number)} alt={property.name + " · Photo " + number}
      onTouchStart={event => { touch.current = event.touches.length === 1 ? event.touches[0] : null; }}
      onTouchEnd={event => {
        const start = touch.current;
        touch.current = null;
        if (!start) return;
        const end = event.changedTouches[0];
        const dx = end.clientX - start.clientX;
        if (Math.abs(dx) > 40 && Math.abs(dx) > Math.abs(end.clientY - start.clientY)) {
          if (event.cancelable) event.preventDefault();
          move(dx < 0 ? 1 : -1);
        }
      }} />
  </picture>;
}

function PhotoControls({ number, count, move }: { number: number; count: number; move: (step: number) => void }) {
  return <div className="row">
    <Arrow direction="left" label="Previous photo" move={move} />
    <span aria-live="polite">{number} / {count}</span>
    <Arrow direction="right" label="Next photo" move={move} />
  </div>;
}

function GalleryDialog({ label, close, children }: {
  label: string; close: string; children: React.ReactNode;
}) {
  const viewer = useRef<HTMLDialogElement>(null);
  const navigate = useNavigate();
  useLayoutEffect(() => {
    const dialog = viewer.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);

  return <dialog ref={viewer} className="photo-viewer" aria-label={label}
    onCancel={event => { event.preventDefault(); navigate(-1); }}>
    <button type="button" className="circle close" aria-label={close}
      onClick={() => navigate(-1)}><Icon name="close" /></button>
    {children}
  </dialog>;
}

function PhotoViewer({ property, slide }: { property: Property; slide: SlideState }) {
  const { index, move } = useCarousel(property.photoCount, slide, true);
  return <GalleryDialog label={property.name} close="Close photo viewer">
    <GalleryPhoto key={index} property={property} number={index + 1} move={move} fullScreen />
    <PhotoControls number={index + 1} count={property.photoCount} move={move} />
  </GalleryDialog>;
}

function Gallery({ property: p }: { property: Property }) {
  const slide = useState(initialPhoto(p) - 1);
  const { index, setIndex, move, strip } = useCarousel(p.photoCount, slide);
  const number = index + 1;
  const location = useLocation();
  const navigate = useNavigate();

  const model = models["./portfolio/" + p.code + ".glb"];
  const controls = <PhotoControls number={number} count={p.photoCount} move={move} />;
  return <div className="gallery" role="group" aria-label="Property photos">
    <button type="button" className="main-photo" aria-haspopup="dialog"
      aria-label={p.name + " · Photo " + number + " (open full screen)"}
      onClick={() => navigate(location, { state: { ...location.state, photoViewer: true } })}>
      <GalleryPhoto key={number} property={p} number={number} move={move} />
    </button>
    {model ? <div className="row media-controls">
      {controls}
      <button type="button" className="filter" aria-haspopup="dialog"
        onClick={() => navigate(location, { state: { ...location.state, modelViewer: p.code } })}>
        <Icon name="cube" />3D view
      </button>
    </div> : controls}
    <div ref={strip} className="strip">
      {Array.from({ length: p.photoCount }, (_, i) => <button key={i} aria-label={"Photo " + (i + 1)}
        aria-pressed={number === i + 1} onClick={() => setIndex(i)}>
        <img src={photo(p, i + 1, thumbnails)} fetchPriority="low" loading="lazy" alt="" />
      </button>)}
    </div>
    {location.state?.photoViewer && <PhotoViewer property={p} slide={slide} />}
    {model && location.state?.modelViewer === p.code &&
      <GalleryDialog label={"3D view of " + p.name} close="Close 3D view">
        <ModelView name={p.name} url={model} />
      </GalleryDialog>}
  </div>;
}

function PropertyDetails({ property: p }: { property?: Property }) {
  const { search, state } = useLocation();
  return <>
    <AgencyHeader />
    <main className="detail">
      <Link className="back" to={{ pathname: "/properties", search }} state={state}>
        <Icon name="left" />Back to properties
      </Link>
      {!p ? <h1>Listing not found</h1> : <div className="duo">
        <Gallery key={p.code} property={p} />
        <div>
          <h1 lang="es">{p.name}</h1>
          <p>{p.area}, Las Terrenas &nbsp; · &nbsp; #{codes(p).join(" / #")}</p>
          <h2>{price(p)}</h2>
          <Facts property={p} />
          <p>{[
            p.halfBaths && p.halfBaths + (p.halfBaths === 1 ? " half bath" : " half baths"),
            p.interior && lot(p),
            p.parking && p.parking + (p.parking === 1 ? " parking space" : " parking spaces"),
            p.furnished && "Furnished",
            p.underConstruction && "Under construction",
            p.maintenanceUSD && "Maintenance fee · US$" + p.maintenanceUSD,
          ].filter(Boolean).join(" · ")}</p>
          <Contact agent={p.agent} code={p.code} />
          <div lang="es">
            {p.description.map(line => <p key={line}>{line}</p>)}
            {!!p.amenities.length && <><h3>Amenidades</h3><ul>{p.amenities.map(item => <li key={item}>{item}</li>)}</ul></>}
          </div>
        </div>
      </div>}
    </main>
  </>;
}

function CollectionViewer({ property, number }: { property: Property; number: number }) {
  const slide = useState(number - 1);
  return <PhotoViewer property={property} slide={slide} />;
}

function SaleListings() {
  const [search, setSearch] = useSearchParams();
  const dialog = useRef<HTMLDialogElement>(null);
  const main = useRef<HTMLElement>(null);
  const area = search.get("area");
  const kind = search.get("kind");
  const bedrooms = Number(search.get("beds"));
  const limit = Number(search.get("max"));
  const code = search.get("code")?.trim().replace(/^#/, "");
  const sort = search.get("sort");
  const filters = [area, kind, bedrooms, limit, code].filter(Boolean).length;
  const sorted = sort === "low" || sort === "high";
  const showFeatured = !sorted && !filters && featured.length > 0;
  const Heading = showFeatured ? "h2" : "h1";
  const matches = collection.filter(p =>
    (!area || p.area === area) && (!kind || p.kind === kind) &&
    (!bedrooms || (p.bedrooms ?? 0) >= bedrooms) && (!limit || (p.usd && p.usd <= limit)) &&
    (!code || codes(p).some(value => String(value) === code)));
  if (sorted) matches.sort((a, b) => {
    if (!a.usd || !b.usd) return Number(!a.usd) - Number(!b.usd);
    return sort === "low" ? a.usd - b.usd : b.usd - a.usd;
  });

  function apply(next: URLSearchParams) {
    setSearch(next, { state: { results: true } });
  }
  const location = useLocation();
  const { state } = location;
  const navigate = useNavigate();
  const selected = matches.find(p => p.code === state?.photoViewer?.code);
  const pendingClick = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(pendingClick.current), [location.key]);

  function openPhoto(property: Property, number: number) {
    window.clearTimeout(pendingClick.current);
    navigate(location, { state: { ...state, photoViewer: { code: property.code, number } } });
  }

  function clickPhoto(event: React.MouseEvent, property: Property) {
    // Only defer plain mouse clicks on photos. Keep taps and modified links native.
    if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey ||
      (event.nativeEvent as PointerEvent).pointerType === "touch") return;
    event.preventDefault();
    window.clearTimeout(pendingClick.current);
    if (event.detail === 2) {
      openPhoto(property, covers[property.code] ?? 1);
      return;
    }
    pendingClick.current = window.setTimeout(() => {
      navigate({ pathname: "/properties/property/" + property.code, search: location.search }, { state: { card: property.code } });
    }, 350);
  }

  useLayoutEffect(() => {
    const card = state?.card && document.getElementById("listing-" + state.card);
    if (card) card.focus();
    else if (state?.results) main.current?.scrollIntoView();
    else window.scrollTo(0, 0);
  }, [search, state?.card, state?.results]);

  return <>
    {showFeatured ? <Featured openPhoto={openPhoto} /> : <AgencyHeader />}
    {selected && <CollectionViewer property={selected} number={state.photoViewer.number} />}
    <main ref={main}>
      <div className="intro">
        <div>
          <Heading>Properties for sale</Heading>
          <p role="status">Las Terrenas &nbsp; · &nbsp; {matches.length} {matches.length === 1 ? "property" : "properties"}</p>
        </div>
        <div className="tools">
          {!!filters && <button className="clear" onClick={() => apply(new URLSearchParams())}>Clear filters</button>}
          <label className="sort"><Icon name="sort" />
            <select aria-label="Sort properties" value={sorted ? sort : ""} onChange={event => {
              const next = new URLSearchParams(search);
              if (event.target.value) next.set("sort", event.target.value);
              else next.delete("sort");
              apply(next);
            }}>
              <option value="">Featured</option>
              <option value="low">Lowest price</option>
              <option value="high">Highest price</option>
            </select>
          </label>
          <button className="filter" onClick={() => {
            dialog.current?.querySelector("form")?.reset();
            dialog.current?.showModal();
          }}><Icon name="filter" />Filters{filters ? " (" + filters + ")" : ""}</button>
        </div>
      </div>
      <dialog ref={dialog} aria-labelledby="filter-title">
        <form key={search.toString()} onSubmit={event => {
          event.preventDefault();
          const next = new URLSearchParams();
          if (sorted) next.set("sort", sort);
          for (const [key, value] of new FormData(event.currentTarget)) {
            if (typeof value === "string" && value.trim()) next.set(key, value.trim());
          }
          dialog.current?.close();
          apply(next);
        }}>
          <div className="row">
            <h2 id="filter-title">Filter properties</h2>
            <button type="button" className="circle" aria-label="Close" onClick={() => dialog.current?.close()}><Icon name="close" /></button>
          </div>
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
          <div className="row">
            <button className="clear" type="button" onClick={event => {
              for (const field of event.currentTarget.form?.elements ?? []) {
                if (field instanceof HTMLInputElement || field instanceof HTMLSelectElement) field.value = "";
              }
            }}>Clear filters</button>
            <button className="primary">Find properties <Icon name="right" /></button>
          </div>
        </form>
      </dialog>
      <div className="grid">
        {matches.map(p => <article key={p.code}>
          <Link id={"listing-" + p.code} state={{ card: p.code }} to={{ pathname: "/properties/property/" + p.code, search: search.toString() }}>
            <div className="image" onClick={event => clickPhoto(event, p)}>
              <picture>
                <source type="image/avif" srcSet={cards[p.code]}
                  sizes="(max-width: 650px) 90vw, (max-width: 900px) 46vw, (max-width: 1600px) 30vw, 464px" />
                <img className={p.kind === "Land" ? "site-plan" : undefined} src={photo(p)} alt="" loading="lazy" />
              </picture>
            </div>
            <div className="caption">
              <div className="loc">{p.area} <span>#{p.code}</span></div>
              <h2 lang="es">{p.name}</h2>
              <Facts property={p} />
              <div className="price">{price(p)}</div>
            </div>
          </Link>
        </article>)}
      </div>
      {!matches.length && <div className="empty">
        <h2>No properties match these filters.</h2>
        <button className="primary" onClick={() => apply(new URLSearchParams())}>Show all properties <Icon name="right" /></button>
      </div>}
    </main>
  </>;
}

export function Sales() {
  const { id } = useParams();
  const property = properties.find(item => codes(item).some(code => String(code) === id));
  useEffect(() => {
    if (id) window.scrollTo(0, 0);
    const previous = document.title;
    document.title = (id ? property?.name ?? "Listing not found" : "Properties for sale in Las Terrenas") + " · Rêve Tropical";
    return () => { document.title = previous; };
  }, [id, property]);
  return id ? <PropertyDetails property={property} /> : <SaleListings />;
}
