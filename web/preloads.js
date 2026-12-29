import { readFileSync } from "node:fs";
import { basename } from "node:path";
import properties from "./src/rentals/portfolio.json";
import { featured, initialPhoto } from "./src/rentals/portfolio";

// Emit route-specific HTTP Link hints alongside the SPA. Rollup deduplicates
// identical assets, so these references resolve to the same URLs React uses.
export function publicPreloads() {
  return {
    name: "public-preloads",
    generateBundle(_, bundle) {
      const asset = path => this.getFileName(this.emitFile({
        type: "asset", name: basename(path), source: readFileSync("src/rentals/" + path),
      }));
      const image = path => `</${asset(path)}>; rel=preload; as=image; fetchpriority=high`;
      const font = path => `</${asset(path)}>; rel=preload; as=font; type="font/woff2"; crossorigin`;
      const photo = (code, n) => image("portfolio/" + code + "-" + String(n).padStart(2, "0") + ".webp");
      const sales = Object.values(bundle).find(item => item.type === "chunk" && item.facadeModuleId?.endsWith("/rentals/sales.tsx"));
      const fonts = [font("marcellus-400-latin.woff2"), font("hanken-grotesk-latin.woff2")];
      const common = [`</${sales.fileName}>; rel=modulepreload; crossorigin`, ...fonts];
      const first = featured[0];
      const home = first ? [...common, photo(first.code, first.photo)] : common;
      const routes = {
        "/": home, "/properties": home, "/contacto": fonts,
        "/stays": [
          image("hero-photo-mobile-640.avif") + '; media="(max-width: 640px)"',
          image("hero-photo-1280.avif") + '; media="(width > 640px)"',
        ],
      };
      for (const property of properties) {
        const hints = [...common, photo(property.code, initialPhoto(property))];
        for (const code of [property.code, ...property.aliases]) routes["/properties/property/" + code] = hints;
      }
      this.emitFile({ type: "asset", fileName: "preloads.json", source: JSON.stringify(routes) });
    },
  };
}
