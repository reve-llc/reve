import { useEffect } from "react";
import { Link } from "react-router-dom";

const office = { name: "Rêve Tropical", tel: "+18299032404", phone: "+1 829 903 2404", email: "admin@reve-tropical.com" };
const andrea = { name: "Andrea Soto", tel: "+18295807264", phone: "+1 829 580 7264", email: "andrea@reve-tropical.com" };

export function Contact({ agent, code }: { agent: string; code?: number }) {
  const person = agent === "andrea" ? andrea : office;
  const subject = code ? "Propiedad #" + code : "";
  return <div className="sale-contact">
    <h2>{person.name}</h2>
    <a href={"tel:" + person.tel}>{person.phone}</a>
    <a href={"mailto:" + person.email + (subject ? "?subject=" + encodeURIComponent(subject) : "")}>{person.email}</a>
    {person === andrea && <a href={"https://wa.me/" + person.tel.slice(1) + (code ? "?text=" + encodeURIComponent("Hola Andrea, me interesa la propiedad #" + code) : "")}>
      WhatsApp
    </a>}
  </div>;
}

export function AgencyFooter() {
  return <footer className="agency-footer">
    <div className="rentals-width">
      <Link to="/contacto">Rêve Tropical · Las Terrenas</Link>
      <a href={"tel:" + office.tel}>{office.phone}</a>
      <a href={"mailto:" + office.email}>{office.email}</a>
      <a href="https://www.instagram.com/revetropical_lt/">Instagram</a>
      <a href="https://www.facebook.com/share/r/18hS6ezqAB/">Facebook</a>
    </div>
  </footer>;
}

export function Agency() {
  useEffect(() => {
    window.scrollTo(0, 0);
    const previous = document.title;
    document.title = "Contact Rêve Tropical · Las Terrenas";
    return () => { document.title = previous; };
  }, []);
  return <main className="rentals-width rentals-detail agency">
    <h1>Contact Rêve Tropical</h1>
    <div className="rentals-detail-grid">
      <div>
        <h2>Las Terrenas office</h2>
        <p>Plaza Colonial, Local A2<br />Las Terrenas, Samaná, Dominican Republic</p>
        <p>Monday to Friday, 8 am to 7 pm</p>
        <h2>About the agency</h2>
        <p>Genesis Reyes founded Rêve Tropical in Las Terrenas in 2021. Our team helps buyers and sellers from the first viewing through signing. We also manage vacation rentals, long-term leases, condominium maintenance, cleaning and pool care.</p>
        <p>We speak Spanish, German, English, Creole, French and Italian.</p>
        <Link className="back" to="/properties">Browse properties for sale</Link>
      </div>
      <div>
        <Contact agent="office" />
        <Contact agent="andrea" />
      </div>
    </div>
  </main>;
}
