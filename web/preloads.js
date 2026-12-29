import { readFileSync } from "node:fs";
import { basename } from "node:path";
import properties from "./src/rentals/portfolio.json";
import { featured, initialPhoto, photoName } from "./src/rentals/portfolio";

// Emit route-specific HTTP Link hints alongside the SPA. Rollup deduplicates
// identical assets, so these references resolve to the same URLs React uses.
export function publicPreloads(gallery) {
  return {
    name: "public-preloads",
    generateBundle(_, bundle) {
      const asset = path => this.getFileName(this.emitFile({
        type: "asset", name: basename(path), source: readFileSync("src/rentals/" + path),
      }));
      const image = path => `</${asset(path)}>; rel=preload; as=image; fetchpriority=high`;
      const font = path => `</${asset(path)}>; rel=preload; as=font; type="font/woff2"; crossorigin`;
      const photo = (code, n) => image("portfolio/" + photoName(code, n));
      const sales = Object.values(bundle).find(item => item.type === "chunk" && item.facadeModuleId?.endsWith("/rentals/sales.tsx"));
      const bodyFont = font("hanken-grotesk-latin.woff2");
      const fonts = [font("marcellus-400-latin.woff2"), bodyFont];
      const common = [`</${sales.fileName}>; rel=modulepreload; crossorigin`, ...fonts];
      const first = featured[0];
      const home = first ? [...common, photo(first.code, first.photo)] : common;
      const routes = {
        "/": home, "/properties": home, "/contacto": fonts,
        "/living": [bodyFont], "/trips": [bodyFont], "/sign-in": [bodyFont],
        "/join": [bodyFont], "/accept-invitation": [bodyFont],
        "/stays": [
          bodyFont,
          image("hero-photo-mobile-640.avif") + '; media="(max-width: 640px)"',
          image("hero-photo-1280.avif") + '; media="(width > 640px)"',
        ],
      };
      for (const property of properties) {
        const number = initialPhoto(property);
        const mobile = gallery.get(photoName(property.code, number));
        const original = photo(property.code, number);
        const hints = mobile ? [...common,
          `</${this.getFileName(mobile)}>; rel=preload; as=image; fetchpriority=high; media="(max-width: 440px)"`,
          original + '; media="(width > 440px)"',
        ] : [...common, original];
        for (const code of [property.code, ...property.aliases]) routes["/properties/property/" + code] = hints;
      }
      this.emitFile({ type: "asset", fileName: "preloads.json", source: JSON.stringify(routes) });
    },
  };
}
