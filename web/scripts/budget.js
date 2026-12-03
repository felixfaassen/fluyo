// The page-load budget: the gzipped JS and CSS that index.html loads (all of it: the app is one
// bundle) stays at or under BUDGET bytes. Run after `npm run build`.
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

const BUDGET = 100_000;
const dist = fileURLToPath(new URL("../../internal/web/dist", import.meta.url));
const html = readFileSync(join(dist, "index.html"), "utf8");
const assets = [...html.matchAll(/(?:src|href)="\/(assets\/[^"]+\.(?:js|css))"/g)].map((m) => m[1]);
if (!assets.length) {
  console.error("budget: index.html loads no assets; did the build run?");
  process.exit(1);
}
let total = 0;
for (const a of assets) {
  const size = gzipSync(readFileSync(join(dist, a)), { level: 9 }).length;
  total += size;
  console.log(`${a}: ${size} bytes gzipped`);
}
console.log(`Inbox page load: ${total} bytes gzipped JS and CSS (budget ${BUDGET})`);
if (total > BUDGET) {
  console.error(`::error::page-load budget exceeded: ${total} bytes gzipped, budget ${BUDGET}`);
  process.exit(1);
}
