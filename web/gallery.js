import sharp from "sharp";
import { readdir, readFile } from "node:fs/promises";

// The gallery and the HTTP preload must select the same file. Keep Rollup's
// references until bundle output so both use the final fingerprinted URLs.
export function galleryPhotos() {
  const id = "virtual:gallery-photos";
  const references = new Map();
  const plugin = {
    name: "gallery-photos",
    resolveId(source) {
      if (source === id) return "\0" + id;
    },
    async load(source) {
      if (source !== "\0" + id) return;
      if (this.meta.watchMode) return "export default {}";
      const directory = "src/rentals/portfolio/";
      for (const name of await readdir(directory)) {
        if (!name.endsWith(".webp")) continue;
        const original = await readFile(directory + name);
        const photo = sharp(original);
        const { width } = await photo.metadata();
        if (width <= 800) continue;
        const data = await photo.resize(800).webp({ quality: 80 }).toBuffer();
        if (data.length >= original.length) continue;
        const ref = this.emitFile({ type: "asset", name: "mobile-" + name, source: data });
        references.set(name, ref);
      }
      const entries = [...references].map(([name, ref]) => `${JSON.stringify(name)}:import.meta.ROLLUP_FILE_URL_${ref}`);
      return "export default {" + entries.join(",") + "}";
    },
  };
  return { plugin, references };
}
