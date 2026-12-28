/**
 * Arayüz simgelerini Phosphor'un SABİT sürümünden alır ve tek dosyaya yazar:
 *
 *   node scripts/vendor-icons.mjs
 *
 * Çizimler MIT (Phosphor Icons); lisans metni scripts/phosphor-LICENSE.txt'te
 * durur ve bildirim dosyasına girer (notices.mjs).
 */

import { createHash } from "node:crypto";
import { readFile, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const VERSION = "2.1.1";
/** Arayüzdeki ad → çizim. Yer ve konu dolu (fill), eylem kalın çizgi (bold). */
const ICONS = {
  overview: "squares-four-fill", layers: "stack-fill", database: "database-fill", deploy: "rocket-launch-fill", globe: "globe-hemisphere-west-fill",
  server: "hard-drives-fill", archive: "archive-fill", activity: "pulse-fill", bell: "bell-fill", shield: "shield-check-fill", settings: "gear-six-fill",
  clock: "clock-fill", lock: "lock-key-fill", alert: "warning-fill", info: "info-fill", play: "play-fill", stop: "stop-fill", palette: "palette-fill", home: "house-fill",
  plus: "plus-bold", close: "x-bold", check: "check-bold", chevron: "caret-down-bold", back: "caret-left-bold", next: "caret-right-bold", more: "dots-three-bold",
  search: "magnifying-glass-bold", refresh: "arrows-clockwise-bold", rollback: "arrow-u-up-left-bold", external: "arrow-square-out-bold", copy: "copy-bold",
  trash: "trash-bold", edit: "pencil-simple-bold", link: "link-bold", branch: "git-branch-bold", list: "list-bullets-bold", machine: "plugs-connected-bold",
};

const here = dirname(fileURLToPath(import.meta.url));
const lock = JSON.parse(await readFile(join(here, "vendor-icons.sha256.json"), "utf8"));
const files = [...Object.values(ICONS)].sort();
if (Object.keys(lock).sort().join() !== files.join()) throw new Error("vendor-icons.sha256.json does not match ICONS");

const paths = await Promise.all(Object.entries(ICONS).map(async ([name, file]) => {
  const res = await fetch(`https://cdn.jsdelivr.net/npm/@phosphor-icons/core@${VERSION}/assets/${file.slice(file.lastIndexOf("-") + 1)}/${file}.svg`);
  if (!res.ok) throw new Error(`${file}: HTTP ${res.status}`);
  const raw = Buffer.from(await res.arrayBuffer());
  const sum = createHash("sha256").update(raw).digest("hex");
  if (sum !== lock[file]) throw new Error(`${file}: sha256 ${sum}`);
  const found = [...raw.toString("utf8").matchAll(/ d="([A-Za-z0-9 .,-]+)"/g)].map((m) => m[1]);
  if (found.length === 0) throw new Error(`${file}: no path`);
  return `  ${name}: "${found.join("")}",`;
}));

await writeFile(join(here, "..", "src", "renderer", "lib", "icons.ts"), `/**
 * Arayüz simgeleri, 256'lık ızgarada tek yol. ELLE DÜZENLEME: scripts/vendor-icons.mjs üretir.
 * Kaynak: Phosphor Icons ${VERSION}, MIT.
 */
export const ICONS = {
${paths.join("\n")}
} as const;
`);
console.log(`${paths.length} simge`);
