const fs = require("fs"),
  z = require("zlib"),
  raw = z.gunzipSync(fs.readFileSync("./source/geo.dat")),
  layout = require("./source/layout.json");
let off = 0;
const data = layout.map(([name, n, l], id) => {
  let begin = off,
    arr = new Int16Array(raw.buffer.slice(off, off + 6 * n)),
    axis = [0, 1, 2].map((i) => arr.subarray(i * n, (i + 1) * n)),
    xyz = (i) => axis.map((a) => a[i] / 2350);
  off += 25 * n + (n < 65536 ? 2 : 4) * l;
  return { name, n, l, id, begin, bytes: off - begin, axis, xyz };
});
if (off !== raw.length) throw Error([off, raw.length]);
module.exports = { raw, data, layout };
