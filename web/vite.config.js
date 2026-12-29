import { galleryPhotos } from "./gallery";
import { portfolioCards } from "./cards";
import { publicPreloads } from "./preloads";
import { defineConfig } from "vite";
import { imagetools } from "vite-imagetools";

const gallery = galleryPhotos();

export default defineConfig({
  plugins: [gallery.plugin, portfolioCards(), imagetools({ include: /\/portfolio\/[^?]+\.webp\?w=/ })],
  server: {
    proxy: { "/api": "http://127.0.0.1:8080" },
  },
  build: { rollupOptions: { plugins: [publicPreloads(gallery.references)] } },
});
