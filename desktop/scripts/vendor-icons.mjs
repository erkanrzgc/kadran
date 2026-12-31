/**
 * Arayüz simgelerini Phosphor'un SABİT sürümünden alır:
 *
 *   node scripts/vendor-icons.mjs
 *
 * Sayfaların içi ince çizim (lib/icons.ts), cam çerçeve dolu çizim (lib/glass-icons.ts):
 * kullanıcı çerçevedekileri korudu (K-186), sayfadaki dolu simgeleri "şişkin" buldu (K-191).
 * MIT; lisans metni scripts/phosphor-LICENSE.txt'te durur ve bildirim dosyasına girer (notices.mjs).
 */

import { createHash } from "node:crypto";
import { writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { gunzipSync } from "node:zlib";

const VERSION = "2.1.1";
/** npm paketinin (.tgz) özeti: içindeki bütün çizimleri birden sabitler. */
const SHA256 = "313332be6190b724da24107addd781799b48bf76b13963f24501112ffe1baadd";

/** Arayüzdeki ad → ince çizim. */
const PAGE = {
  overview: "squares-four", layers: "stack", database: "database", deploy: "rocket-launch", globe: "globe",
  server: "hard-drives", archive: "archive", activity: "pulse", bell: "bell", shield: "shield-check", settings: "gear-six",
  clock: "clock", lock: "lock-key", alert: "warning", info: "info", play: "play", stop: "stop", palette: "palette", home: "house",
  plus: "plus", close: "x", check: "check", chevron: "caret-down", back: "caret-left", next: "caret-right", more: "dots-three",
  search: "magnifying-glass", refresh: "arrows-clockwise", rollback: "arrow-counter-clockwise", external: "arrow-square-out", copy: "copy",
  trash: "trash", edit: "pencil-simple", link: "link", branch: "git-branch", list: "list-bullets", machine: "desktop-tower", plug: "plugs", robot: "robot",
  book: "book-open", keyboard: "keyboard", bug: "bug", idea: "lightbulb", help: "lifebuoy",
  user: "user", cpu: "cpu", memory: "memory", disk: "hard-drive", box: "package", hash: "hash",
};
/** Cam çerçevedeki ad → dolu ya da kalın çizim. */
const GLASS = {
  overview: "squares-four-fill", layers: "stack-fill", database: "database-fill", deploy: "rocket-launch-fill", globe: "globe-hemisphere-west-fill",
  server: "hard-drives-fill", archive: "archive-fill", activity: "pulse-fill", bell: "bell-fill", shield: "shield-check-fill", lock: "lock-key-fill",
  plug: "plugs-connected-fill", robot: "robot-fill", help: "lifebuoy-fill", settings: "gear-six-fill", search: "magnifying-glass-bold", plus: "plus-bold", close: "x-bold",
};

const res = await fetch(`https://registry.npmjs.org/@phosphor-icons/core/-/core-${VERSION}.tgz`);
if (!res.ok) throw new Error(`core-${VERSION}.tgz: HTTP ${res.status}`);
const packed = Buffer.from(await res.arrayBuffer());
const sum = createHash("sha256").update(packed).digest("hex");
if (sum !== SHA256) throw new Error(`core-${VERSION}.tgz: sha256 ${sum}`);

/** Tar: 512 baytlık başlık (ad 0-99, sekizlik boy 124-135), ardından 512'ye tamamlanan içerik. */
function unpack(tar) {
  const files = new Map();
  for (let at = 0; at + 512 <= tar.length && tar[at] !== 0;) {
    const word = (from, to) => tar.toString("utf8", at + from, at + to).replace(/\0.*$/s, "").trim();
    const size = parseInt(word(124, 136), 8);
    files.set(word(0, 100), tar.subarray(at + 512, at + 512 + size));
    at += 512 + Math.ceil(size / 512) * 512;
  }
  return files;
}
const files = unpack(gunzipSync(packed));

/** Çizimin yolları tek yol olur; tanınmayan bir öğe betiği durdurur. */
function draw(file) {
  const weight = /-(fill|bold)$/.exec(file)?.[1] ?? "regular";
  const svg = files.get(`package/assets/${weight}/${file}.svg`)?.toString("utf8");
  if (!svg) throw new Error(`${file}: missing`);
  const [, body] = /^<svg [^>]*viewBox="0 0 256 256"[^>]*>(.*)<\/svg>\s*$/s.exec(svg) ?? [];
  const paths = body?.match(/<[^>]+>/g)?.map((tag) => /^<path d="([A-Za-z0-9 .,-]+)"\/>$/.exec(tag)?.[1]);
  if (!paths?.length || paths.includes(undefined)) throw new Error(`${file}: ${svg.slice(0, 200)}`);
  return paths.join("");
}

const here = dirname(fileURLToPath(import.meta.url));
async function write(name, about, constant, set) {
  const lines = Object.entries(set).map(([key, file]) => `  ${key}: "${draw(file)}",`);
  await writeFile(join(here, "..", "src", "renderer", "lib", name), `/**
 * ${about}, 256'lık ızgarada tek yol. ELLE DÜZENLEME: scripts/vendor-icons.mjs üretir.
 * Kaynak: Phosphor Icons ${VERSION}, MIT.
 */
export const ${constant} = {
${lines.join("\n")}
} as const;
`);
  console.log(`${name}: ${lines.length} simge`);
}
await write("icons.ts", "Sayfa içi simgeler", "ICONS", PAGE);
await write("glass-icons.ts", "Cam çerçevenin simgeleri", "GLASS_ICONS", GLASS);
