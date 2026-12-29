import { useEffect, useState } from "react";
import { Link, NavLink, Outlet, useLocation } from "react-router-dom";
import { Icon } from "./dusk";
import coast from "./portfolio/1011-02.webp";

const office = { name: "Rêve Tropical", tel: "+18299032404", phone: "+1 829 903 2404", email: "admin@reve-tropical.com" };
const andrea = { name: "Andrea Soto", tel: "+18295807264", phone: "+1 829 580 7264", email: "andrea@reve-tropical.com" };

export function AgencyHeader() {
  const { search } = useLocation();
  return <header>
    <Link className="brand" to="/">
      <svg className="mark" viewBox="0 0 48 48" aria-hidden="true">
        <path d="M3 41h42M8 45h32M4 37a20 20 0 1 1 40 0ZM19 37Q18 25 25 15M23 37Q20 25 25 15M25 15Q18 7 12 19q8-6 13-4Q14 14 13 26q6-8 12-11 0-11 11-8-7 1-11 8 8-7 14 3-7-4-14-3 9 1 8 11-3-7-8-11M5 31q9-3 14 0m4 0q12-4 21 0M7 34h11m5 0h18" />
      </svg>
      Rêve Tropical
    </Link>
    <nav aria-label="Main">
      <NavLink to={{ pathname: "/properties", search }}>For sale</NavLink>
      <NavLink to={{ pathname: "/contacto", search }}>Contact</NavLink>
    </nav>
    <a className="call" href={"tel:" + office.tel}><Icon name="phone" />{office.phone}</a>
  </header>;
}

export function Contact({ agent, code }: { agent: string; code?: number }) {
  const person = agent === "andrea" ? andrea : office;
  const subject = code ? "Propiedad #" + code : "";
  return <section className="agent">
    <h3>{person.name}</h3>
    <a href={"tel:" + person.tel}>{person.phone}</a>
    <a href={"mailto:" + person.email + (subject ? "?subject=" + encodeURIComponent(subject) : "")}>{person.email}</a>
    {person === andrea && <a target="_blank" rel="noreferrer" href={"https://wa.me/" + person.tel.slice(1) + (code ? "?text=" + encodeURIComponent("Hola Andrea, me interesa la propiedad #" + code) : "")}>
      WhatsApp
      <Icon name="open" />
    </a>}
  </section>;
}

function AgencyLinks({ sales = false }: { sales?: boolean }) {
  const { search } = useLocation();
  return <>
    <Link to={{ pathname: "/contacto", search: sales ? search : "" }}>Rêve Tropical · Las Terrenas{sales && <Icon name="open" />}</Link>
    <a href={"tel:" + office.tel}>{office.phone}</a>
    <a href={"mailto:" + office.email}>{office.email}</a>
    <a target="_blank" rel="noreferrer" href="https://www.instagram.com/revetropical_lt/">Instagram</a>
    <a target="_blank" rel="noreferrer" href="https://www.facebook.com/share/r/18hS6ezqAB/">Facebook</a>
  </>;
}

export function AgencyFooter() {
  return <footer className="agency-footer"><div className="rentals-width"><AgencyLinks /></div></footer>;
}

export function SalesLayout({ signedIn }: { signedIn: boolean }) {
  // Keep the selected property across details, Contact and browser history navigation.
  const featuredSlide = useState(0);
  return <div className="dusk">
    <Outlet context={featuredSlide} />
    <footer>
      <AgencyLinks sales />
      <Link to={signedIn ? "/workspace" : "/sign-in"}>{signedIn ? "My workspace" : "Sign in"}</Link>
    </footer>
  </div>;
}

export function Agency() {
  const { search } = useLocation();
  useEffect(() => {
    window.scrollTo(0, 0);
    const previous = document.title;
    document.title = "Contact Rêve Tropical · Las Terrenas";
    return () => { document.title = previous; };
  }, []);
  return <>
    <AgencyHeader />
    <main className="office">
      <Link className="back" to={{ pathname: "/properties", search }}><Icon name="left" />Back to properties</Link>
      <h1>Contact Rêve Tropical</h1>
      <div className="duo">
        <div>
          <h2>Las Terrenas office</h2>
          <p>Plaza Colonial, Local A2<br />Las Terrenas, Samaná, Dominican Republic</p>
          <p>Monday to Friday, 8 am to 7 pm</p>
          <Contact agent="office" />
          <Contact agent="andrea" />
        </div>
        <div>
          <img src={coast} alt="Coastline seen from Monte Buena Vista" />
          <p>Genesis Reyes founded Rêve Tropical in Las Terrenas in 2021. Our team helps buyers and sellers from the first viewing through signing. We also manage vacation rentals, long-term leases, condominium maintenance, cleaning and pool care.</p>
          <p>We speak Spanish, German, English, Creole, French and Italian.</p>
        </div>
      </div>
    </main>
  </>;
}
