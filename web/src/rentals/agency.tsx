import { useEffect } from "react";
import { Link } from "react-router-dom";
import { Icon, SalesHeader } from "./dusk";
import coast from "./portfolio/1011-02.webp";

const office = { name: "Rêve Tropical", tel: "+18299032404", phone: "+1 829 903 2404", email: "admin@reve-tropical.com" };
const andrea = { name: "Andrea Soto", tel: "+18295807264", phone: "+1 829 580 7264", email: "andrea@reve-tropical.com" };

export function AgencyHeader() {
  return <SalesHeader tel={office.tel} phone={office.phone} />;
}

export function Contact({ agent, code }: { agent: string; code?: number }) {
  const person = agent === "andrea" ? andrea : office;
  const subject = code ? "Propiedad #" + code : "";
  return <section className="agent">
    <h3>{person.name}</h3>
    <a href={"tel:" + person.tel}>{person.phone}</a>
    <a href={"mailto:" + person.email + (subject ? "?subject=" + encodeURIComponent(subject) : "")}>{person.email}</a>
    {person === andrea && <a href={"https://wa.me/" + person.tel.slice(1) + (code ? "?text=" + encodeURIComponent("Hola Andrea, me interesa la propiedad #" + code) : "")}>
      WhatsApp
      <Icon name="open" />
    </a>}
  </section>;
}

export function AgencyFooter({ signedIn }: { signedIn?: boolean }) {
  const links = <>
    <Link to="/contacto">Rêve Tropical · Las Terrenas{signedIn !== undefined && <Icon name="open" />}</Link>
    <a href={"tel:" + office.tel}>{office.phone}</a>
    <a href={"mailto:" + office.email}>{office.email}</a>
    <a href="https://www.instagram.com/revetropical_lt/">Instagram</a>
    <a href="https://www.facebook.com/share/r/18hS6ezqAB/">Facebook</a>
  </>;
  if (signedIn === undefined) {
    return <footer className="agency-footer"><div className="rentals-width">{links}</div></footer>;
  }
  return <footer>
    {links}
    <Link to={signedIn ? "/workspace" : "/sign-in"}>{signedIn ? "My workspace" : "Sign in"}</Link>
  </footer>;
}

export function Agency() {
  useEffect(() => {
    window.scrollTo(0, 0);
    const previous = document.title;
    document.title = "Contact Rêve Tropical · Las Terrenas";
    return () => { document.title = previous; };
  }, []);
  return <>
    <AgencyHeader />
    <main className="office">
      <Link className="back" to="/properties"><Icon name="left" />Back to properties</Link>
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
