import { defineConfig } from "vite";
import { imagetools } from "vite-imagetools";

export default defineConfig({
  plugins: [imagetools({ include: /\/portfolio\/[^?]+\.webp\?w=/ })],
  server: {
    proxy: { "/api": "http://127.0.0.1:8080" },
  },
});
