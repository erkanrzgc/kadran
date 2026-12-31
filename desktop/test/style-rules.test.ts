/**
 * Görsel dilin ölçülebilir kuralları (docs/decisions.md K-161). Stil dosyaları
 * metin olarak okunur: görünümün tamamını kanıtlamaz, ama geri kaymaları yakalar.
 */

import { test } from "node:test";
import assert from "node:assert/strict";
import { readdir, readFile } from "node:fs/promises";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { PROVIDERS } from "../src/renderer/lib/providers.ts";
import { SETTINGS_SECTIONS } from "../src/renderer/lib/search.ts";

const here = dirname(fileURLToPath(import.meta.url));
const rendererDir = join(here, "..", "src", "renderer");
const stylesDir = join(rendererDir, "styles");

async function styles(): Promise<Map<string, string>> {
  const out = new Map<string, string>();
  for (const name of await readdir(stylesDir)) out.set(name, await readFile(join(stylesDir, name), "utf8"));
  return out;
}
const read = async (name: string): Promise<string> => (await styles()).get(name) ?? "";

test("K-191: kart 10, denetim 6 px; kenar çubuğu 200 px", async () => {
  const tokens = await read("tokens.css");
  assert.match(tokens, /--radius-card:\s*10px/);
  assert.match(tokens, /--radius:\s*8px/);
  assert.match(tokens, /--radius-sm:\s*6px/);
  const controls = await read("controls.css");
  for (const selector of [".btn", ".field", ".sel", ".seg"]) assert.match(block(controls, selector), /border-radius: var\(--radius-sm\)/, selector);
  const layout = await read("layout.css");
  // Coolify'da 224; kısa menü yazılarına geniş geldi (kullanıcı, 6 Kasım).
  assert.match(layout, /\.rail \{[^}]*width: 200px/);
});

test("üst çubuk düz: zemin, gölge, yüzme yok; düğmeler sağ köşede", async () => {
  const layout = await read("layout.css");
  const bar = layout.slice(layout.indexOf(".topbar {"), layout.indexOf("}", layout.indexOf(".topbar {")));
  // İnce şerit, Windows 11 başlığı kadar (kullanıcı, 6 Kasım); panel hemen altından başlar.
  assert.match(bar, /height: 32px/);
  assert.doesNotMatch(bar, /position: absolute|background|box-shadow|border-radius|filter/);
  // KADRAN panelin üst kenarının 16 px altından başlar: şerit (32) + 16 (kullanıcı, 6 Kasım).
  const brand = layout.slice(layout.indexOf(".rail-brand {"), layout.indexOf("}", layout.indexOf(".rail-brand {")));
  assert.match(brand, /padding: 48px 16px 0;/);
  // Sürüm logonun altında (kullanıcı, 29 Aralık).
  assert.match(brand, /flex-direction: column; align-items: center;/);
  assert.doesNotMatch(layout, /\.is-mac \.rail-brand/);
  assert.match(layout, /\.topbar-right \{[^}]*margin-left: auto/);
  assert.doesNotMatch(layout, /\.lens|--bar-/);
  assert.doesNotMatch(await read("tokens.css"), /--bar-/);
});

test("menü: zemini yok; seçili satır düz ışıkla belli olur, kayma ve kabartı yok (K-183)", async () => {
  const layout = await read("layout.css");
  assert.doesNotMatch(block(layout, ".rail"), /background/);
  const row = block(layout, ".nav-item");
  assert.match(row, /border-radius: var\(--radius-sm\);/);
  // Yazı ve zemin birlikte solar; yer değiştiren ya da büyüyen bir şey yok.
  assert.match(await read("tokens.css"), /--fade: 150ms cubic-bezier\(0\.4, 0, 0\.2, 1\);/);
  assert.doesNotMatch(layout, /scale\(/);
  assert.match(layout, /\.nav-item\.is-active \{[^}]*background-color: var\(--flat-on\);/);
  // Seçili satır fare üstündeyken sönmez: üstüne gelme kuralı onu dışarıda bırakır.
  assert.match(layout, /\.nav-item:not\(:disabled\):not\(\.is-active\):hover \{[^}]*background-color: var\(--flat\);/);
  assert.doesNotMatch(layout, /7317ff|5a12c7|6b16ed|120e1a/);
});

test("seçim her yerde aynı ışık: sekme, konsol düğmesi, ayar bölümü, arama satırı (K-183)", async () => {
  for (const [file, selector] of [
    ["layout.css", ".tab.is-on"], ["layout.css", ".bar-btn.is-on"], 
    ["screens.css", ".settings-link.is-on"], ["search.css", '.search-option[aria-selected="true"]'],
  ] as const) assert.match(block(await read(file), selector), /background: var\(--flat-on\);/, selector);
  const layout = await read("layout.css");
  const light = /:is\(([^)]+)\) \{\s*transition: color var\(--fade\), background-color var\(--fade\);\s*\}/.exec(layout)?.[1]?.split(", ") ?? [];
  for (const selector of [".nav-item", ".page-tab", ".settings-link", ".tab", ".bar-btn", ".menu-item", ".search-option", ".sites-row"])
    assert.ok(light.includes(selector), selector);
  // Simge yazıyla birlikte aydınlanır.
  assert.match(layout, /:is\(\.nav-item, \.page-tab, \.settings-link\) > svg \{ color: var\(--icon\); transition: color var\(--fade\); \}/);
  for (const [name, css] of await styles()) {
    assert.doesNotMatch(css, /--pill/, name);
    // Üstüne gelme her yerde aynı sürede: ayrı süre yazılmaz.
    assert.doesNotMatch(css, /(color|filter|opacity) 1\d\dms/, name);
  }
  // Üstüne gelince seçili sekme sönmez.
  const page = await read("page.css");
  assert.match(page, /\.page-tab:hover:not\(:disabled\):not\(\.is-active\) \{/);
  // Seçili sekme kenar çubuğuyla aynı yumuşak dolgu; çizgi ve kenarlık yok (kullanıcı, 29 Aralık).
  assert.match(block(page, ".page-tab.is-active"), /background: var\(--flat-on\);/);
  assert.match(block(page, ".page-tab"), /border: 0;/);
  assert.doesNotMatch(page, /\.page-tab[^{]*::after/);
});

const THEME_BLOCKS = [':root[data-theme="dark"]', ':root[data-theme="light"]'];

function block(tokens: string, selector: string): string {
  const start = tokens.indexOf(`${selector} {`);
  assert.ok(start >= 0, selector);
  return tokens.slice(start, tokens.indexOf("}", start));
}

test("iki tema da aynı renk adlarını tanımlıyor; bileşende sabit beyaz ya da siyah yok", async () => {
  const tokens = await read("tokens.css");
  const named = (css: string): string[] => [...css.matchAll(/(--[a-z-]+):/g)].map((m) => m[1]!);
  for (const selector of THEME_BLOCKS) {
    const own = named(block(tokens, selector));
    for (const name of ["--frame", "--frame-solid", "--sheet", "--sheet-edge", "--sheet-shadow", "--ov", "--fg", "--fg-dim", "--fg-faint", "--line", "--flat", "--menu", "--card-bg", "--inner", "--icon", "--flat-on", "--text-shadow"]) {
      assert.ok(own.includes(name), `${selector}: ${name}`);
    }
  }
  assert.match(block(tokens, ':root[data-theme="light"]'), /color-scheme: light/);
  for (const [name, css] of await styles()) {
    if (name === "tokens.css") continue;
    assert.doesNotMatch(css, /rgba\(255, 255, 255|rgba\(0, 0, 0|#1b1b1f|#16161a|#f2f2f2/, name);
  }
});

test("cam yoksa çerçeve opak: malzemesiz sistemde ve odak gidince yedek Acrylic'te; Windows camı açık kalır", async () => {
  const tokens = await read("tokens.css");
  assert.match(tokens, /:root \{[^}]*--shell: var\(--frame\);/);
  assert.match(tokens, /:root\[data-material="none"\] \{ --shell: var\(--frame-solid\); \}/);
  assert.match(tokens, /:root\[data-material="acrylic"\]\[data-focused="false"\] \{ --shell: var\(--frame-solid\); \}/);
  assert.doesNotMatch(tokens, /data-material="accent"/);
});

test("mor yalnız ana düğmede, açık anahtarda ve seçili uygulamada", async () => {
  for (const [name, css] of await styles()) {
    if (name === "tokens.css") continue;
    for (const hit of css.matchAll(/var\(--accent-[a-z]+\)/g)) {
      const before = css.slice(0, hit.index);
      const rule = before.slice(before.lastIndexOf("}") + 1);
      // Agents sayfasındaki ikisini kullanıcı görüntüsüyle onayladı (30 Aralık, K-208).
      assert.ok([".btn-primary", '.switch[aria-checked="true"]', '.agents-app[aria-pressed="true"]'].some((one) => rule.includes(one)), `${name}: izinsiz yerde mor`);
    }
  }
});

test("pencere modu, ton ve ayrı cam teması kalmadı", async () => {
  for (const [name, css] of await styles()) {
    assert.doesNotMatch(css, /data-mode|data-tone|--panel|--glow|--tint|data-theme="glass"/, name);
  }
});

test("cam yalnız çerçevede: kenar çubuğu çizgisiz, içerik opak panelde (K-163)", async () => {
  const layout = await read("layout.css");
  const rail = layout.slice(layout.indexOf(".rail {"), layout.indexOf("}", layout.indexOf(".rail {")));
  assert.doesNotMatch(rail, /border-right/);
  // Boşluk panelin dışında; üst çubuk tam genişlik kalır, kapat düğmesi pencerenin köşesinde.
  assert.match(layout, /\.main > \.stage \{ margin: 0 var\(--frame-gap\) var\(--frame-gap\) 0; \}/);
  const main = layout.slice(layout.indexOf(".main {"), layout.indexOf("}", layout.indexOf(".main {")));
  assert.doesNotMatch(main, /padding/);
  assert.match(
    layout,
    /\.main > \.stage \{ background: var\(--sheet\); border: 1px solid var\(--sheet-edge\); border-radius: var\(--sheet-radius\); box-shadow: var\(--sheet-shadow\); \}/,
  );
  // Üst şerit yapışkandır ve altından geçen içeriği örter.
  assert.match(block(await read("page.css"), ".page-head"), /position: sticky; top: 0; z-index: 5;[^}]*background: var\(--sheet\)/);
  const tokens = await read("tokens.css");
  assert.match(tokens, /--sheet-radius:\s*16px/);
  assert.match(tokens, /--frame-gap:\s*8px/);
  for (const selector of THEME_BLOCKS) {
    const css = block(tokens, selector);
    // Panel ve opak çerçeve saydamlık taşımaz: içerik masaüstünün üstünde okunur kalır.
    assert.match(css, /--sheet: #[0-9a-f]{6};/, selector);
    assert.match(css, /--frame-solid: #[0-9a-f]{6};/, selector);
  }
  // Kullanıcının seçtiği örtüler (6 Kasım): açıkta Windows camının beyaz tonu yeter, koyuda hafif örtü.
  assert.match(block(tokens, ':root[data-theme="light"]'), /--frame: rgb\(244 244 247 \/ 0%\);/);
  assert.match(block(tokens, ':root[data-theme="dark"]'), /--frame: rgb\(22 22 24 \/ 20%\);/);
});

test("düğmeler zıplamaz: üstüne gelince ve basınca yer değiştirmez, yalnız renk geçer", async () => {
  const controls = await read("controls.css");
  const btnRules = [...controls.matchAll(/\.btn[^{]*\{[^}]*\}/g)].map((m) => m[0]);
  assert.ok(btnRules.length > 0);
  for (const rule of btnRules) assert.doesNotMatch(rule, /transform|translate/, rule.slice(0, 60));
});

test("tema geçişinde animasyon yok: renkler tek seferde döner", async () => {
  // Menü satırı ve düğme renkleri 120 ms'de, paneller anında dönüyordu: ekran parça parça değişiyordu.
  assert.match(await read("base.css"), /:root\.theme-switching \*, :root\.theme-switching \*::before, :root\.theme-switching \*::after \{ transition: none !important; \}/);
  const provider = await readFile(join(rendererDir, "appearance", "AppearanceProvider.tsx"), "utf8");
  assert.match(provider, /saveDelay\(/);
  // Panel camdan geç dönüyordu: renkler tıklandığı an sayfaya verilir, kayıt (cam) hemen
  // gider, arayüzün yeniden çizimi en sona kalır.
  const update = provider.slice(provider.indexOf("const update = useCallback"));
  const flip = update.indexOf("switchTheme(");
  const saved = update.indexOf("save(next)", flip);
  const render = update.indexOf("startTransition(", flip);
  assert.ok(flip >= 0, "tema değişince renkler update içinde, hemen verilir");
  assert.ok(saved > flip, "kayıt (cam) renklerden sonra, hemen");
  assert.ok(render > saved, "arayüzün yeniden çizimi en sonda");
});

test("saydamlık kapalıysa çerçeve opak", async () => {
  assert.match(await read("base.css"), /\.shell \{[^}]*background: var\(--shell\)/);
  const tokens = await read("tokens.css");
  assert.match(tokens, /@media \(prefers-reduced-transparency: reduce\) \{\s*:root \{ --shell: var\(--frame-solid\); \}/);
  // Seçiciler eşit güçte: kural ancak varsayılan çerçeveden SONRA gelirse kazanır.
  assert.ok(tokens.indexOf("@media (prefers-reduced-transparency") > tokens.indexOf("--shell: var(--frame);"));
});

test("yüzen yüzey opak: menü, kutu, bildirim", async () => {
  const tokens = await read("tokens.css");
  // Saydamlık payı ("/ %") olmayan renk: menü camın üstünde de okunur.
  for (const selector of THEME_BLOCKS) assert.match(block(tokens, selector), /--menu:\s*(#[0-9a-f]{6}|(oklch|rgb)\([^/)]*\));/i, selector);
  assert.match(await read("layout.css"), /\.server-menu \{[^}]*background: var\(--menu\)/);
  assert.match(await read("management.css"), /\.operation-dialog \{[^}]*background: var\(--menu\)/);
  assert.match(await read("controls.css"), /\.toast \{[^}]*background: var\(--menu\)/);
});

test("sürükleme bölgesi düğmeleri ve açılan menüyü yutmaz", async () => {
  const layout = await read("layout.css");
  assert.match(layout, /\.rail-brand, \.topbar \{ --wails-draggable: drag; \}/);
  assert.match(layout, /button, input, select, a, summary, \.server-menu, \.operation-dialog, \.toast \{ --wails-draggable: no-drag; \}/);
});

test("Geist iki alt kümeyle gömülü: ş, ğ, İ dosyada", async () => {
  const fonts = await read("fonts.css");
  assert.match(fonts, /"Geist Bundled"/);
  assert.match(fonts, /"Geist Mono Bundled"/);
  assert.match(fonts, /geist-latin-ext-wght-normal\.woff2/);
  assert.match(fonts, /U\+0100-02BA/);
  const files = await readdir(join(rendererDir, "fonts"));
  for (const f of ["geist-latin-wght-normal.woff2", "geist-latin-ext-wght-normal.woff2", "geist-mono-latin-wght-normal.woff2", "geist-mono-latin-ext-wght-normal.woff2"]) assert.ok(files.includes(f), f);
});

test("Taksimat logosunda altı harf, iki çizgisiz Λ ve onaylı aralıklar korunur", async () => {
  const brand = await readFile(join(rendererDir, "components", "BrandWordmark.tsx"), "utf8");
  assert.match(brand, /<svg\b/);
  assert.match(brand, /fill="currentColor"/);
  assert.match(brand, /aria-label=\{label\}/);
  assert.match(brand, /data-testid="brand-logo"/);
  assert.doesNotMatch(brand, /<text|clipPath|pattern/);
  const svg = await readFile(join(here, "../assets/taksimat.svg"), "utf8");
  assert.deepEqual(svg.match(/<path [^>]+>/g), brand.match(/<path [^>]+>/g));
  for (const [min, id, pitch, bar] of [[200, "coarse", 12, 9.6], [480, "fine", 6, 3.6]]) {
    assert.ok(svg.includes(`(min-width: ${min}px) { #letters { fill: url(#${id})`));
    assert.ok(svg.includes(`id="${id}" patternUnits="userSpaceOnUse" width="${pitch}" height="100"><rect width="${bar}"`));
  }
  const letters = [...brand.matchAll(/<path transform="translate\((\d+) 0\)" d="([^"]+)"/g)];
  assert.equal(letters.length, 6);
  const lambda = "M0 100L42 0L75.6 0L117.6 100L80.8 100L58.8 47.62L36.8 100Z";
  for (const i of [1, 4]) assert.equal(letters[i]![2], lambda);
  const starts = letters.map(letter => Number(letter[1]));
  const steps = [18, 20, 18, 18, 20];
  assert.deepEqual(steps.map((width, i) => (starts[i + 1]! - starts[i]!) / 6 - width), [3, 4, 4, 3, 4]);
  assert.match(await read("layout.css"), /\.marka \{[^}]*height: 13\.5px/);
});

test("kenar çubuğunda kısayol ipucu ve kullanıcı adı yok; sürüm logonun altında, Help en altta", async () => {
  const rail = await readFile(join(rendererDir, "components", "Rail.tsx"), "utf8");
  assert.doesNotMatch(rail, /kbd|Ctrl|⌘|userName|soon/);
  const brand = rail.slice(rail.indexOf('className="rail-brand"'), rail.indexOf("<button"));
  assert.match(brand, /<BrandWordmark [\s\S]*data-testid="rail-version"/);
  assert.match(rail, /testId="nav-settings" \/>\s*<NavButton icon="help"[^\n]*testId="rail-help" \/>\s*<\/nav>\s*<\/aside>/);
});

test("uygulama Overview'da açılır; her menü satırının bir ekranı var", async () => {
  const app = await readFile(join(rendererDir, "App.tsx"), "utf8");
  assert.match(app, /useState<FleetView>\("overview"\)/);
  const rail = await readFile(join(rendererDir, "components", "Rail.tsx"), "utf8");
  const views = [...rail.matchAll(/\{\.\.\.item\("(\w+)"\)\}/g)].map((m) => m[1]);
  assert.deepEqual(views, ["overview", "apps", "databases", "deployments", "domains", "servers", "backups", "integrations", "agents", "traffic", "security", "alarms", "audit", "settings", "help"]);
  // Settings son dal: koşulsuz else.
  for (const view of views.filter((v) => v !== "settings")) assert.ok(app.includes(`view === "${view}" ? (`), view);
});

test("yazı: harf aralığı form öğelerine geçer, eş aralıklı yazıda sıfır (K-186)", async () => {
  const base = await read("base.css");
  // Sayfa yazısı aralıksız ve kendi katmanında: ClearType kalınlığı ve renkli saçak yok (K-191).
  assert.doesNotMatch(block(base, "\nbody"), /letter-spacing/);
  assert.match(block(base, "\n#root"), /will-change: transform;/);
  assert.match(base, /button, input, select, textarea \{ letter-spacing: inherit; \}/);
  for (const [name, css] of await styles())
    for (const [rule] of css.matchAll(/\{[^{}]*font-family: var\(--font-mono\)[^{}]*\}/g)) assert.match(rule, /letter-spacing: 0;/, `${name}: ${rule}`);
});

test("metin karakteri simge yok", async () => {
  const apps = await readFile(join(rendererDir, "screens", "AppsScreen.tsx"), "utf8");
  assert.doesNotMatch(apps, /◇/);
});

test("K-174, K-191: renkler, çizgisiz seçim ve içe çizilen anlık halka", async () => {
  const tokens = await read("tokens.css");
  for (const color of ["0a0a0a","141414","18191B","ECEDEF","A4A9B2","99CEFF","7317ff","EFF1F4","E6EAF0","20242B","525D6B","145CA8"])
    assert.ok(tokens.includes("#" + color), color);
  assert.doesNotMatch(tokens, /--depth/);
  // Koyu temanın grileri ve çizgileri nötr: mor ton yok (kullanıcı, 28 Aralık).
  for (const [, r, g, b] of block(tokens, THEME_BLOCKS[0]!).matchAll(/rgb\((\d+) (\d+) (\d+)/g))
    assert.ok(Math.max(+r!, +g!, +b!) - Math.min(+r!, +g!, +b!) <= 4, `rgb(${r} ${g} ${b})`);
  const focus = await read("focus.css");
  assert.match(focus, /outline-offset: -3px/);
  assert.match(focus, /box-shadow 140ms/);
  assert.doesNotMatch(focus, /transition: (all|outline)/);
});

test("kart ve düğmenin kenarı gölge olarak çizilir: yer kaplamaz (K-174, K-191)", async () => {
  const tokens = await read("tokens.css");
  for (const selector of THEME_BLOCKS) {
    for (const name of ["--card-shadow", "--raise", "--raise-shadow", "--groove"]) assert.ok(block(tokens, selector).includes(`${name}:`), `${selector}: ${name}`);
  }
  const screens = await read("screens.css");
  for (const sel of [".kart", ".panel", ".empty-card"]) {
    assert.match(block(screens, sel), /box-shadow: var\(--card-shadow\)/, sel);
    assert.doesNotMatch(block(screens, sel), /border: 1px/, sel);
  }
  assert.match(block(await read("controls.css"), ".btn-ghost"), /background: var\(--raise\); box-shadow: var\(--raise-shadow\)/);
});

test("yüzen konsol: cam yalnız kartında, saydamlık istemeyen sistemde opak, sayfayı itmez (K-184)", async () => {
  for (const [name, css] of await styles()) if (name !== "console.css") assert.doesNotMatch(css, /backdrop-filter/, name);
  const css = await read("console.css");
  assert.match(block(css, ".console"), /position: absolute;[^}]*background: var\(--console-glass\); backdrop-filter: blur/);
  assert.equal(css.match(/backdrop-filter/g)?.length, 2);
  assert.match(css, /@media \(prefers-reduced-transparency: reduce\) \{ \.console \{ background: var\(--menu\); backdrop-filter: none; \} \}/);
  const tokens = await read("tokens.css");
  for (const selector of THEME_BLOCKS) {
    // Yazı bulanık sayfanın üstünde okunur kalsın: cam en az %80 koyulukta.
    const alpha = /--console-glass: rgb\(\d+ \d+ \d+ \/ (\d+)%\)/.exec(block(tokens, selector))?.[1];
    assert.ok(Number(alpha) >= 80, `${selector}: ${alpha}`);
  }
  // Panelin altındaki boşluk iki yerde yazılı.
  const panel = await readFile(join(rendererDir, "lib", "consoleLayout.ts"), "utf8");
  const float = /const FLOAT_PX = (\d+);/.exec(panel)![1];
  assert.match(block(css, ".console"), new RegExp(`bottom: ${float}px;`));
});

test("odak: birincil düğmede beyaz halka, kabarık düğme gölgesini korur, konsol satırı kilitliyken de belli", async () => {
  const focus = await read("focus.css");
  assert.match(focus, /\.btn-primary:focus-visible \{ outline-color: #ffffff; \}/);
  assert.match(focus, /box-shadow: inset 0 0 0 5px [^;]+, var\(--lift, 0 0 transparent\);/);
  assert.match(block(await read("controls.css"), ".btn-ghost"), /--lift: var\(--raise-shadow\)/);
  assert.match(await read("console.css"), /\.console-prompt:focus-within \{ box-shadow: 0 0 0 1px color-mix\(in srgb, var\(--focus\) 55%, transparent\)/);
});

test("sağlayıcı simgesi rozetinde en az 4,5:1 okunur", async () => {
  const lum = (hex: string): number => {
    const [r, g, b] = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
    return 0.2126 * r! + 0.7152 * g! + 0.0722 * b!;
  };
  const contrast = (a: string, b: string): number => (Math.max(lum(a), lum(b)) + 0.05) / (Math.min(lum(a), lum(b)) + 0.05);
  for (const [id, { color, ink }] of PROVIDERS) assert.ok(contrast(color, ink ?? "#ffffff") >= 4.5, `${id}: ${contrast(color, ink ?? "#ffffff")}`);
  const palette = await read("tokens.css");
  const tile = (name: string) => new RegExp("--db-" + name + ": (#[0-9a-f]{6})").exec(palette)![1]!;
  for (const engine of ["postgres", "redis"]) assert.ok(contrast(tile(engine), tile("ink")) >= 4.5, engine);
  const neutral = /\.rozet \{[^}]*background: (#[0-9a-f]{6})/.exec(await read("screens.css"))?.[1];
  assert.ok(neutral && contrast(neutral, "#ffffff") >= 4.5, `nötr: ${neutral}`);
});

test("ayarlar tek formda; her bölüm kendi dosyasında ve menüde", async () => {
  const s = await readFile(join(rendererDir, "screens/SettingsScreen.tsx"), "utf8");
  assert.match(s, /<form /);
  assert.match(s, /SETTINGS_SECTIONS\.map\(/);
  const listed = SETTINGS_SECTIONS.map(({ key }) => key);
  for (const key of listed) assert.match(s, new RegExp(`section === "${key}" \\? <\\w+Settings`), key);
  assert.doesNotMatch(s, /className="(panel|well)"/);
});

test("sunucular sayfasında tek kat kart ve kart içinde sağlayıcı", async () => {
  const page = await readFile(join(rendererDir, "screens/ServersScreen.tsx"), "utf8");
  assert.doesNotMatch(page, /className="(panel|well)"/);
  assert.match(page, /<PageHead[\s\S]*server-add[\s\S]*<\/PageHead>/);
  const cards = await readFile(join(rendererDir, "components/ServerCards.tsx"), "utf8");
  assert.match(cards, /<article [^>]*data-provider=[\s\S]*className="sag-ad"/);
  assert.match(await read("screens.css"), /repeat\(auto-fill, minmax\(min\(100%, 280px\), 1fr\)\)/);
});

test("yazı en az 12 px; kart tek yüzey, kart ızgarası kutusuz (K-191)", async () => {
  for (const [name, css] of await styles()) {
    for (const m of css.matchAll(/font-size:\s*([\d.]+)px/g)) assert.ok(Number(m[1]) >= 12, name);
  }
  const screens = await read("screens.css");
  assert.doesNotMatch(block(screens, ".panel"), /padding/);
  assert.match(screens, /\n\.panel > :is\(\.well, \.table-card\) \{ border-radius: 0; box-shadow: none; border-top: 1px solid var\(--line-soft\); \}/);
  assert.match(screens, /\.panel:has\(> \.well > :is\(\.resource-grid, \.db-grid\)\) \{ padding: 0; background: transparent; box-shadow: none; \}/);
});

test("K-191: düğme düz, durum nokta ve yazı; kod yazısı yalnız kod alanında", async () => {
  const tokens = await read("tokens.css");
  for (const theme of THEME_BLOCKS) for (const name of ["--raise", "--raise-hover", "--tile-shadow"]) assert.doesNotMatch(new RegExp(`\\n  ${name}: [^;]*;`).exec(block(tokens, theme))?.[0] ?? "gradient", /gradient|\d+px/, `${theme}: ${name}`);
  const controls = await read("controls.css");
  assert.match(controls, /\n\.pill, \.badge, \.ov-badge \{[^}]*\}/);
  assert.doesNotMatch(block(controls, ".pill, .badge, .ov-badge"), /border|background|[^-]height: \d/);
  assert.doesNotMatch(block(controls, ".btn-primary"), /gradient|shadow: [^n]/);
  assert.doesNotMatch(block(await read("base.css"), "\n.mono"), /font-family/);
});

test("duman testi karttan konsola geçişi ve kısmi sayımı sınar", async () => {
  const journey = await readFile(join(here, "smoke/journey.ts"), "utf8");
  assert.match(journey, /login-fake@totp/);
  assert.match(journey, /partial count/);
  assert.doesNotMatch(journey, /server-groups"\] > div|data-provider="aws"\] \[/);
});

test("sunucu menüsü durum ve denetim adlarını kullanır", async () => {
  const en = JSON.parse(await readFile(join(rendererDir, "i18n/en.json"), "utf8"));
  assert.equal(en["sub.status"], "Status");
  assert.equal(en["sub.audit"], "Audit");
});

test("kart eylemlerine klavyeyle geçince halka beklemez", async () => {
  assert.match(await read("screens.css"), /\.kart:focus-within \.eylem \{[^}]*transition: none/);
});

test("K-183: kartların içeriği kendi yüzeyinde (çift çerçeve)", async () => {
  let seen = 0;
  for (const dir of ["components", "screens"]) {
    for (const name of (await readdir(join(rendererDir, dir))).filter((n) => n.endsWith(".tsx"))) {
      const source = await readFile(join(rendererDir, dir, name), "utf8");
      // sites-detail bir sayfa bölümüdür, ızgaradaki kart değil.
      for (const card of source.split(/<article className="kart(?! sites-detail)[ "]|className="resource-card"/).slice(1)) {
        seen += 1;
        assert.match(card.split(/<\/article>|<\/button> : null/)[0]!, /className="kart-ic[ "]/, name);
      }
    }
  }
  assert.ok(seen >= 7, `yalnız ${seen} kart bulundu`);
});

test("gizli metin pencereyi kaydıramaz: sayfa kendi konum kabı (K-186)", async () => {
  assert.match(block(await read("layout.css"), "\n.stage"), /position: relative;[^}]*overflow: auto;/);
});

test("K-184: odaklanan düğme üst şeridin ve yüzen konsolun altında kalmaz", async () => {
  assert.match(await read("console.css"), /\.main > \.stage \{ scroll-padding-top: var\(--head-height\); scroll-padding-bottom: var\(--console-space, 0px\)/);
});
