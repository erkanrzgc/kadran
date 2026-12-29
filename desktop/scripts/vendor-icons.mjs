/**
 * Arayüz simgelerini iki setin SABİT sürümünden alır:
 *
 *   node scripts/vendor-icons.mjs
 *
 * Sayfaların içi Reicon (lib/icons.ts), cam çerçeve Phosphor (lib/glass-icons.ts; kullanıcı
 * oradakileri korudu, K-186). İkisi de MIT; lisans metinleri scripts/*-LICENSE.txt'te durur
 * ve bildirim dosyasına girer (notices.mjs).
 */

import { createHash } from "node:crypto";
import { writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const VERSION = "1.2.7";
const SHA256 = "ea03f62e6d5950554b39c31f3d6a81441abbc073f481c26fbf4bf9de20f3c06b";
/** Arayüzdeki ad → çizim. Yer ve konu dolu; ince olanlar yön ve eylem işaretleri. */
const ICONS = {
  overview: "element-filled", layers: "layers-filled", database: "database-filled", deploy: "rocket-filled", globe: "global-filled",
  server: "server-filled", archive: "archive-filled", activity: "activity-filled", bell: "bell-filled", shield: "shield-check-filled", settings: "setting-filled",
  clock: "clock-filled", lock: "lock-filled", alert: "danger-filled", info: "info-circle-filled", play: "play-filled", stop: "stop-filled", palette: "palette2-filled", home: "home-filled",
  plus: "plus-filled", close: "x", check: "check-filled", chevron: "chevron-down-filled", back: "chevron-left-filled", next: "chevron-right-filled", more: "more-h-filled",
  search: "search4-filled", refresh: "refresh-filled", rollback: "undo-filled", external: "export3-filled", copy: "copy-filled",
  trash: "trash2-filled", edit: "edit2-filled", link: "link-filled", branch: "hierarchy-filled", list: "document-text-filled", machine: "plug2-filled", plug: "plug-filled",
  book: "book-open-filled", keyboard: "keyboard-filled", bug: "bug-filled", idea: "lightbulb-filled", help: "lifebuoy-filled",
  user: "user-circle-filled", cpu: "cpu-filled", memory: "ram-filled", disk: "hard-drive-filled", box: "box-filled", hash: "hashtag-filled",
};

const here = dirname(fileURLToPath(import.meta.url));
const res = await fetch(`https://cdn.jsdelivr.net/npm/@iconify-json/reicon@${VERSION}/icons.json`);
if (!res.ok) throw new Error(`icons.json: HTTP ${res.status}`);
const raw = Buffer.from(await res.arrayBuffer());
const sum = createHash("sha256").update(raw).digest("hex");
if (sum !== SHA256) throw new Error(`icons.json: sha256 ${sum}`);
const { icons, width, height } = JSON.parse(raw.toString("utf8"));
if (width !== 24 || height !== 24) throw new Error(`grid: ${width}x${height}`);

/** Kırpma alanı bütün ızgaraysa hiçbir şey kesmiyordur; atılır. */
const WHOLE_CLIP = /<defs><clipPath id="[A-Za-z0-9]+"><path fill="[a-zA-Z#0-9]+" d="M0 0h24v24H0z"\/><\/clipPath><\/defs>/;

/** Yalnız dolu yollar geçer, her biri kendi dolgu kuralıyla; tanınmayan bir öğe betiği durdurur. */
function draw(file) {
  const icon = icons[file];
  if (!icon || icon.width || icon.height) throw new Error(`${file}: missing or not on the 24 grid`);
  const whole = WHOLE_CLIP.test(icon.body);
  const tags = icon.body.replace(WHOLE_CLIP, "").match(/<[^>]+>/g).filter((tag) => !/^<\/?g( fill="(currentColor|none)")?>$/.test(tag) && !(whole && /^<g fill="currentColor" clip-path="url\(#[A-Za-z0-9]+\)">$/.test(tag)));
  return tags.map((tag) => {
    const found = /^<path(?: fill="currentColor")?( fill-rule="evenodd")? d="([A-Za-z0-9 .,-]+)"(?: clip-rule="evenodd")?\/>$/.exec(tag);
    if (!found) throw new Error(`${file}: ${tag}`);
    return `{ d: "${found[2]}", fillRule: "${found[1] ? "evenodd" : "nonzero"}" }`;
  });
}

const lines = Object.entries(ICONS).map(([name, file]) => `  ${name}: [${draw(file).join(", ")}],`);

await writeFile(join(here, "..", "src", "renderer", "lib", "icons.ts"), `/**
 * Arayüz simgeleri, 24'lük ızgarada. ELLE DÜZENLEME: scripts/vendor-icons.mjs üretir.
 * Kaynak: Reicon ${VERSION}, MIT.
 */
export const ICONS = {
${lines.join("\n")}
} as const;
`);
console.log(`${lines.length} simge`);

const PHOSPHOR = "2.1.1";
/** Cam çerçevedeki ad → [çizim, SHA-256]. */
const GLASS = {
  overview: ["squares-four-fill", "728b2dbfa447ec3fec54f0f8b3b52cec573c51da00c00a6d73f699027758340c"],
  layers: ["stack-fill", "549d53f6eaf6a1da0d66be403180199f1578f0651506bfc137ae036b1fc2a60b"],
  database: ["database-fill", "4d58652b0dd16a1c6de08174c3ec6617da5d90dd2fa4d5f0147bfa44722fa5ec"],
  deploy: ["rocket-launch-fill", "fed02fcf57da975870e6898085b8e469a695dafac38ddae2d92b169678c661a9"],
  globe: ["globe-hemisphere-west-fill", "ea3bc8e9cb32d330074de373a73e5b95dfca38ae46f601768e82246c01bd9e9a"],
  server: ["hard-drives-fill", "16f26a807a05ded561ff3322879e698b70d77f07df5dabda451825ddd8f5ba28"],
  archive: ["archive-fill", "a8df0d704e55ecc356f323f23e659c67ea271fe2036f30543d6f2534b7024339"],
  activity: ["pulse-fill", "19e97e53f5ef27fc826b29eeabb9204f2d439da24b53f389aac3c8ab03bf433f"],
  bell: ["bell-fill", "26437565edc7418a2c326a74078fb4519aa2316e84fcf1adefbdd1b2c89f4ac5"],
  shield: ["shield-check-fill", "16ebdabca38405206b1d36869ae74b0e9f69d34a23bc77d7cbe61dfa34bef1d7"],
  lock: ["lock-key-fill", "0a12a30d74b447649cd0e3855b9a5131629e8c2cd499f58106c7a398d8dff0ca"],
  plug: ["plugs-connected-fill", "0310a1554853763657b1d44f771c3a0f4322a2ff3ea1f0bf7cfefbc89dfc8c60"],
  help: ["lifebuoy-fill", "f40a18283b196c3bb5a6187f071b5d15d0db25ba541dee7e3994ffb46eacabb5"],
  settings: ["gear-six-fill", "dc303bf88571d9aa8d56c30d2630303aa7aba4ca21c21010be3549d6c17666ce"],
  search: ["magnifying-glass-bold", "b73e393b20bff0aaee96b9e325d0276fe1ab5fc81b5080633a95827bd14ebae6"],
  plus: ["plus-bold", "3d20a4b2e00657baeb922bed94f13fbfa288968b738991d047dd252cb64005d8"],
  close: ["x-bold", "d540487912a267d83c495954b24ca07981002fda05ee2ea0b492d8fc188d1c3e"],
};

const glass = await Promise.all(Object.entries(GLASS).map(async ([name, [file, expected]]) => {
  const got = await fetch(`https://cdn.jsdelivr.net/npm/@phosphor-icons/core@${PHOSPHOR}/assets/${file.slice(file.lastIndexOf("-") + 1)}/${file}.svg`);
  if (!got.ok) throw new Error(`${file}: HTTP ${got.status}`);
  const svg = Buffer.from(await got.arrayBuffer());
  const hash = createHash("sha256").update(svg).digest("hex");
  if (hash !== expected) throw new Error(`${file}: sha256 ${hash}`);
  const found = [...svg.toString("utf8").matchAll(/ d="([A-Za-z0-9 .,-]+)"/g)].map((m) => m[1]);
  if (found.length === 0) throw new Error(`${file}: no path`);
  return `  ${name}: "${found.join("")}",`;
}));

await writeFile(join(here, "..", "src", "renderer", "lib", "glass-icons.ts"), `/**
 * Cam çerçevenin simgeleri, 256'lık ızgarada tek yol. ELLE DÜZENLEME: scripts/vendor-icons.mjs üretir.
 * Kaynak: Phosphor Icons ${PHOSPHOR}, MIT.
 */
export const GLASS_ICONS = {
${glass.join("\n")}
} as const;
`);
console.log(`${glass.length} cam simgesi`);
