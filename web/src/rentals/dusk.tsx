import "./dusk.css";

const paths = {
  cube: "m12 2 9 5v10l-9 5-9-5V7zM3 7l9 5 9-5m-9 5v10",
  plus: "M4 12h16M12 4v16",
  minus: "M4 12h16",
  right: "M3 12h18m-7-7 7 7-7 7",
  left: "M21 12H3m7-7-7 7 7 7",
  open: "M5 19 19 5M6 5h13v13",
  filter: "M3 7h5m4 0h9M3 17h10m4 0h4M8 4v6h4V4zm5 10v6h4v-6z",
  close: "M5 5l14 14M19 5 5 19",
  phone: "M4 3h4l2 5-3 2q2 5 7 7l2-3 5 2v4q0 2-3 1A19 19 0 0 1 3 6q0-3 1-3Z",
  mail: "M3 5h18v14H3zM3 6l9 7 9-7",
  sort: "M7 4v16m-4-4 4 4 4-4M17 20V4m-4 4 4-4 4 4",
};

export function Icon({ name }: { name: keyof typeof paths }) {
  return <svg aria-hidden="true" viewBox="0 0 24 24"><path d={paths[name]} /></svg>;
}
