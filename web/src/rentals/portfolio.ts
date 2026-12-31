import properties from "./portfolio.json";

// The collection and the featured strip can show different views of a property.
export const covers: Record<number, number> = {
  1002: 2, 1003: 16, 1004: 11, 1009: 5, 1014: 6, 1015: 2, 1016: 7, 1019: 2, 1021: 20, 1022: 3,
};
export const featured = [
  { code: 1009, photo: 7, title: "Coco Topia" },
  { code: 1018, photo: 1, title: "Villa Jambo" },
  { code: 1021, photo: 24, title: "Penthouse en Cosón" },
  { code: 1017, photo: 1, title: "Villa Zaïa" },
  { code: 1014, photo: 8, title: "Villa en La Ballena" },
].flatMap(slide => {
  const property = properties.find(p => p.code === slide.code);
  return property ? [{ ...slide, property }] : [];
});

export function initialPhoto(p: { code: number; photoCount: number }) {
  const number = featured.find(item => item.code === p.code)?.photo ?? covers[p.code] ?? 1;
  return number <= p.photoCount ? number : 1;
}

export function photoName(code: number, number: number) {
  return code + "-" + String(number).padStart(2, "0") + ".webp";
}
