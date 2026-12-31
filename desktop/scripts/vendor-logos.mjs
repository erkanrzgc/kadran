/**
 * Dış servislerin çok renkli logolarını SVG Logos setinin SABİT sürümünden alır:
 *
 *   node scripts/vendor-logos.mjs
 *
 * CC0-1.0; bildirim dosyasında adı geçer (notices.mjs). Tek renkli sağlayıcı
 * logoları ayrı: scripts/vendor-brands.mjs.
 */

import { createHash } from "node:crypto";
import { mkdir, writeFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const VERSION = "1.2.21";
const SHA256 = "802b86d7f2c1643e54062df9d1e27c8449771fefea8105f4308e823b4fcdaffe";
/** Dosya adı → setteki ad. */
const LOGOS = { gmail: "google-gmail", slack: "slack-icon", discord: "discord-icon", telegram: "telegram", cloudflare: "cloudflare-icon", gitlab: "gitlab-icon" };

const res = await fetch(`https://cdn.jsdelivr.net/npm/@iconify-json/logos@${VERSION}/icons.json`);
if (!res.ok) throw new Error(`icons.json: HTTP ${res.status}`);
const raw = Buffer.from(await res.arrayBuffer());
const sum = createHash("sha256").update(raw).digest("hex");
if (sum !== SHA256) throw new Error(`icons.json: sha256 ${sum}`);
const set = JSON.parse(raw.toString("utf8"));

const out = join(dirname(fileURLToPath(import.meta.url)), "..", "public", "logos");
await mkdir(out, { recursive: true });
for (const [name, file] of Object.entries(LOGOS)) {
  const icon = set.icons[file];
  if (!icon) throw new Error(`${file}: missing`);
  // <img> içinde betik koşmaz; yine de beklenmeyen bir öğe betiği durdurur.
  if (/<(script|foreignObject|image|use|a)\b|\son\w+=|https?:/i.test(icon.body)) throw new Error(`${file}: unexpected element`);
  const [width, height] = [icon.width ?? set.width, icon.height ?? set.height];
  await writeFile(join(out, `${name}.svg`), `<svg xmlns="http://www.w3.org/2000/svg" viewBox="${icon.left ?? 0} ${icon.top ?? 0} ${width} ${height}">${icon.body}</svg>\n`);
}
console.log(`${Object.keys(LOGOS).length} logo`);
