import { Link, NavLink } from "react-router-dom";
import "./dusk.css";

const paths = {
  right: "M3 12h18m-7-7 7 7-7 7",
  left: "M21 12H3m7-7-7 7 7 7",
  open: "M5 19 19 5M6 5h13v13",
  filter: "M3 7h5m4 0h9M3 17h10m4 0h4M8 4v6h4V4zm5 10v6h4v-6z",
  close: "M5 5l14 14M19 5 5 19",
  phone: "M4 3h4l2 5-3 2q2 5 7 7l2-3 5 2v4q0 2-3 1A19 19 0 0 1 3 6q0-3 1-3Z",
  expand: "M3 9V3h6m6 0h6v6m0 6v6h-6m-6 0H3v-6",
  sort: "M7 4v16m-4-4 4 4 4-4M17 20V4m-4 4 4-4 4 4",
};

export function Icon({ name }: { name: keyof typeof paths }) {
  return <svg aria-hidden="true" viewBox="0 0 24 24"><path d={paths[name]} /></svg>;
}

export function SalesHeader({ tel, phone }: { tel: string; phone: string }) {
  return <header>
    <Link className="brand" to="/">
      <svg className="mark" viewBox="0 0 48 48" aria-hidden="true">
        <path d="M3 41h42M8 45h32M4 37a20 20 0 1 1 40 0ZM19 37Q18 25 25 15M23 37Q20 25 25 15M25 15Q18 7 12 19q8-6 13-4Q14 14 13 26q6-8 12-11 0-11 11-8-7 1-11 8 8-7 14 3-7-4-14-3 9 1 8 11-3-7-8-11M5 31q9-3 14 0m4 0q12-4 21 0M7 34h11m5 0h18" />
      </svg>
      Rêve Tropical
    </Link>
    <nav aria-label="Main">
      <NavLink to="/properties">For sale</NavLink>
      <NavLink to="/contacto">Contact</NavLink>
    </nav>
    <a className="call" href={"tel:" + tel}><Icon name="phone" />{phone}</a>
  </header>;
}
