import { readdir, readFile, writeFile } from "node:fs/promises";
import { brotliCompressSync, gzipSync } from "node:zlib";

// Compress once per build. Keep the originals for clients without compression.
for (const name of await readdir("dist/assets")) {
  if (!/\.(js|css)$/.test(name)) continue;
  const path = "dist/assets/" + name;
  const data = await readFile(path);
  await writeFile(path + ".br", brotliCompressSync(data));
  await writeFile(path + ".gz", gzipSync(data, { level: 9 }));
}
