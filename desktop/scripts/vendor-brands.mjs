/**
 * Marka logolarını simple-icons'ın SABİT sürümünden alır ve tek dosyaya yazar:
 *
 *   node scripts/vendor-brands.mjs
 *
 * Çizimler CC0-1.0 (simple-icons); markalar sahiplerinindir. Yalnız bir
 * sunucunun nerede durduğunu ya da hangi hizmete bağlandığını göstermek için
 * kullanılır.
 *
 * AWS, Azure, IBM Cloud ve Oracle bilerek yok: simple-icons marka kuralları
 * yüzünden çıkardı. Eski sürümden alınmaz; onlar nötr sunucu simgesiyle görünür.
 */

import { readFile, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { createHash } from "node:crypto";

const VERSION = "16.42.0";
const NAMES = [
  "akamai", "alibabacloud", "contabo", "digitalocean", "docker", "exoscale", "github", "gitlab", "gmail", "googlecloud", "hetzner", "hostinger", "infomaniak",
  "ionos", "netcup", "ovh", "postgresql", "railway", "redis", "scaleway", "telegram", "upcloud", "vercel", "vultr",
];
/** Hetzner'in çiziminde dolu kare var; zemini kart rozeti çizdiği için yalnız harf kalır. */
const TRIM = { hetzner: ["M0 0v24h24V0H0zm4.602 4.025", "M4.602 4.025"] };

const here = dirname(fileURLToPath(import.meta.url));
const lockPath = join(here, "vendor-brands.sha256.json");
const outPath = join(here, "..", "src", "renderer", "lib", "brands.ts");

const lock = JSON.parse(await readFile(lockPath, "utf8"));
if (Object.keys(lock).sort().join() !== [...NAMES].sort().join()) throw new Error("vendor-brands.sha256.json does not match NAMES");

const paths = await Promise.all(NAMES.map(async (name) => {
  const res = await fetch(`https://cdn.jsdelivr.net/npm/simple-icons@${VERSION}/icons/${name}.svg`);
  if (!res.ok) throw new Error(`${name}: HTTP ${res.status}`);
  const raw = Buffer.from(await res.arrayBuffer());
  const sum = createHash("sha256").update(raw).digest("hex");
  if (sum !== lock[name]) throw new Error(`${name}: sha256 ${sum}`);
  const found = [...raw.toString("utf8").matchAll(/ d="([A-Za-z0-9 .,-]+)"/g)];
  if (found.length !== 1) throw new Error(`${name}: expected one path`);
  const [from, to] = TRIM[name] ?? ["", ""];
  if (!found[0][1].startsWith(from)) throw new Error(`${name}: drawing changed`);
  return [name, to + found[0][1].slice(from.length)];
}));

await writeFile(outPath, `/**
 * Marka logoları, 24'lük ızgarada tek yol. ELLE DÜZENLEME: scripts/vendor-brands.mjs üretir.
 * Kaynak: simple-icons ${VERSION}, CC0-1.0. Markalar sahiplerinindir.
 */
export const BRANDS = {
${paths.map(([name, d]) => `  ${name}: "${d}",`).join("\n")}
} as const;

export type BrandName = keyof typeof BRANDS;
`);
