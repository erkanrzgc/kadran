/**
 * Duman testi yolculuğu (K-165): sahte sunucuya (test/fixtures/fake-sidecar.mjs)
 * karşı bir kullanıcının yaptıklarını yapar ve ekranı ölçer. Electron'daki
 * src/main/smoke.ts'ten taşındı; pencereye artık WebView2'nin hata ayıklama
 * portundan (CDP) ulaşılıyor (scripts/smoke.ts).
 *
 * Electron'dan farklar:
 * - Pencere camı denetimi yok: duman ikilisi yerel malzemesiz açılır.
 * - "Yerel tema" prefers-color-scheme ile değil, kökün color-scheme'iyle
 *   ölçülür: Wails WebView2'nin renk düzenini ayarlamıyor, arayüz yerel
 *   denetimleri color-scheme ile temaya bağlıyor (tokens.css).
 */

import { readFileSync, renameSync, writeFileSync } from "node:fs";

import { click, dismissToasts, evaluate, expect, fill, id, nextFrames, noHorizontalOverflow, openHealthy, openServer, type Page, pickProvider, prepared, press, q, screenshot, text, waitFor, withStubs } from "./page.ts";
import { settingsJourney } from "./settings-journey.ts";
import { applicationsJourney } from "./applications-journey.ts";
import { recordClicks, unclicked } from "./button-inventory.ts";
import { buttonsJourney } from "./buttons-journey.ts";
import { databaseJourney } from "./databases-journey.ts";
import { helpJourney } from "./help-journey.ts";
import { storeJourney } from "./store-journey.ts";
import { agentsJourney } from "./agents-journey.ts";
import { integrationsJourney } from "./integrations-journey.ts";
import { securityJourney } from "./security-journey.ts";
import { overviewJourney } from "./overview-journey.ts";
import { trafficJourney } from "./traffic-journey.ts";
import { searchJourney } from "./search-journey.ts";
import { railwayJourney } from "./railway-journey.ts";
import { vercelJourney } from "./vercel-journey.ts";
import { clipboardLocked, readClipboard, writeClipboard } from "./clipboard.ts";
import { consoleJourney } from "./console-journey.ts";

/** CLI'ın ortak listeye yazmasının taklidi: sahte sunucunun dosyasına yazar. */
/** Windows, o an okunan dosyanın üstüne taşımayı reddeder; gerçek araç da yeniden dener. */
async function replaceFile(from: string, to: string): Promise<void> {
  for (let left = 20; ; left--) {
    try {
      return renameSync(from, to);
    } catch (err) {
      if (left === 0) throw err;
      await new Promise((resolve) => setTimeout(resolve, 25));
    }
  }
}

async function writeSharedServers(change: (servers: unknown[]) => unknown[]): Promise<void> {
  const file = process.env.KADRAN_FAKE_SERVERS_FILE;
  if (!file) throw new Error("KADRAN_FAKE_SERVERS_FILE is not set");
  const body = JSON.parse(readFileSync(file, "utf8")) as { version: number; servers: unknown[] };
  // Gerçek araç gibi: yanına yaz, üstüne taşı. Yerinde yazınca okuyan yarım dosya görebiliyordu.
  writeFileSync(`${file}.new`, JSON.stringify({ ...body, servers: change(body.servers) }));
  await replaceFile(`${file}.new`, file);
}

/** Hiç uygulama satırı yokken okunamayan yer "0 uygulama" olmaz; yenilemek bilinen sorunu gizlemez, "her şey yolunda" yazmaz. */
async function emptyFleetRefresh(win: Page): Promise<void> {
  const needs = q('[data-testid="overview-needs"]');
  await evaluate(win, `(() => {
    const go = window.go.bridge.Bridge;
    const { AppsOverview, VercelProjects, RailwayServices } = go;
    const held = window.heldOverviews = [];
    window.freeOverview = () => { Object.assign(go, { AppsOverview, VercelProjects, RailwayServices }); held.forEach((done) => done()); };
    go.VercelProjects = async () => ({ projects: [], incomplete: false });
    go.RailwayServices = async () => ({ services: [], incomplete: false });
  })()`);
  try {
    await click(win, '[data-testid="rail-overview"]');
    await click(win, '[data-testid="overview-refresh"]');
    await waitFor(win, `${q('[data-testid="overview-apps"] strong')}?.textContent === "—" && ${q('[data-testid="overview-apps"]')}.textContent.includes("could not be read") && ${needs}?.textContent.includes("totp needs a sign-in")`, "unread places are not zero applications");
    await evaluate(win, `void (window.go.bridge.Bridge.AppsOverview = (() => { const read = window.go.bridge.Bridge.AppsOverview;
      return async (...args) => { await new Promise((done) => window.heldOverviews.push(done)); return read(...args); }; })())`);
    await click(win, '[data-testid="overview-refresh"]');
    await waitFor(win, `window.heldOverviews.length > 0 && ${q('[data-testid="overview-deployments"] strong')}?.textContent === "…"`, "a refresh in progress");
    expect(await evaluate<boolean>(win, `Boolean(${needs}?.textContent.includes("totp needs a sign-in"))`), "refreshing hides a known problem");
  } finally {
    await evaluate(win, "(() => { window.freeOverview(); delete window.freeOverview; delete window.heldOverviews; })()");
  }
  await click(win, '[data-testid="overview-refresh"]');
}

async function signInShot(win: Page, theme: string): Promise<void> {
  await openServer(win, "fake@test");
  // Son açılan sunucu sayfası hatırlanıyor.
  await waitFor(win, q('[data-testid="nav-status"]'), "server navigation");
  await click(win, '[data-testid="nav-status"]');
  await waitFor(win, q('[data-testid="sign-in-current"]'), "sign-in card " + theme);
  // Üstteki paneller yüklenince sayfa uzar: kart görünür kalana dek yeniden kaydırılır.
  await waitFor(win, `window.innerWidth > 800 && (() => {
    const card = ${q('[data-testid="sign-in"]')};
    const top = card.getBoundingClientRect().top;
    const settled = window.signInTop === top && top > 60 && top < 500;
    window.signInTop = top;
    if (!settled) card.scrollIntoView({ block: "center", behavior: "instant" });
    return settled;
  })()`, "sign-in card in view");
  await screenshot(win, "sign-in-" + theme);
  await click(win, '[data-testid="nav-settings"]');
  await waitFor(win, q('[data-testid="screen-settings"]'), "settings after the sign-in card");
}

/** Menüde tek satır seçili ve yalnız onun zemini aydınlık (K-183). */
async function activeRowLit(win: Page, scope: string, row = ".nav-item"): Promise<void> {
  await waitFor(
    win,
    `(() => {
      const rows = [...document.querySelectorAll(${JSON.stringify(`${scope} ${row}`)})];
      const on = rows.filter((row) => row.classList.contains("is-active"));
      const lit = (row) => getComputedStyle(row).backgroundColor !== "rgba(0, 0, 0, 0)";
      return on.length === 1 && lit(on[0]) && rows.every((row) => row === on[0] || row.matches(":hover") || !lit(row));
    })()`,
    `${scope}: not exactly one lit row, or it is not the selected one`,
  );
}

export async function checkWordmark(win: Page): Promise<void> {
  const mark = await evaluate<{ readable: boolean; letters: number; offCenter: number; offPanel: number }>(win, `(() => {
    const el = ${q('[data-testid="brand-logo"]')};
    const rail = ${q(".rail")};
    const stage = ${q(".main > .stage")};
    if (!(el instanceof SVGSVGElement) || !(rail instanceof HTMLElement) || !(stage instanceof HTMLElement)) return { readable: false, letters: 0, offCenter: 0, offPanel: 0 };
    const rect = el.getBoundingClientRect();
    const offCenter = Math.abs(rect.left + rect.width / 2 - (rail.getBoundingClientRect().left + rail.clientWidth / 2));
    const offPanel = Math.abs(rect.top - stage.getBoundingClientRect().top - 16);
    return { readable: rect.width >= 60 && rect.width < 200 && rect.height === 13.5 && !!el.getAttribute("aria-label"),
      letters: el.querySelectorAll("path").length, offCenter, offPanel };
  })()`);
  expect(mark.readable && mark.letters === 6, "wordmark is missing or incorrectly sized");
  expect(mark.offCenter <= 1, `wordmark is not centered in the sidebar: ${mark.offCenter}px off`);
  // KADRAN panelin üst kenarının 16 px altından başlar (kullanıcı, 6 Kasım).
  expect(mark.offPanel <= 2, `wordmark is not 16px below the panel top: ${mark.offPanel}px off`);
}

/**
 * Duman testinde yerel malzeme kapalı: cam çerçeve opak düşer. Kayıtlı eski cam
 * teması açığa döner; iki tema da ana sürece ulaşır, içerik iki temada da opak
 * panelde (K-163).
 */
async function themeJourney(win: Page): Promise<void> {
  const root = "document.documentElement";
  const shell = `getComputedStyle(${q(".shell")}).backgroundColor`;
  const sheet = `getComputedStyle(${q(".stage")}).backgroundColor`;
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="theme-glass"]')})`)), "the removed glass theme is still offered");
  await waitFor(win, `${root}.dataset.theme === "light" && ${shell} === "rgb(237, 237, 240)" && ${sheet} === "rgb(251, 252, 253)"`, "light is the default: solid frame, light panel");
  await waitFor(win, `getComputedStyle(document.documentElement).colorScheme === "light"`, "native light controls");
  const ink = await evaluate<number>(win, `(() => {
    const ctx = new OffscreenCanvas(1, 1).getContext("2d", { willReadFrequently: true });
    ctx.fillStyle = getComputedStyle(document.body).color;
    ctx.fillRect(0, 0, 1, 1);
    return ctx.getImageData(0, 0, 1, 1).data[0];
  })()`);
  expect(ink < 60, `light theme text is not dark: ${ink}`);
  await screenshot(win, "settings-light-1280x820");
  await signInShot(win, "light");

  await win.resize(760, 520);
  await waitFor(win, "Math.abs(window.innerWidth - 760) <= 1", "narrow database window");
  await databaseJourney(win, "light");
  await applicationsJourney(win, "light");
  await storeJourney(win, "light", "fake");
  await overviewJourney(win, "light");
  await integrationsJourney(win, "light");
  await agentsJourney(win, "light");
  await securityJourney(win, "light");
  await helpJourney(win, "light");
  await trafficJourney(win, "light");
  await vercelJourney(win, "light");
  await railwayJourney(win, "light");
  await win.resize(1280, 820);
  await click(win, '[data-testid="theme-dark"]');
  await waitFor(win, `${root}.dataset.theme === "dark" && ${shell} === "rgb(10, 10, 10)" && ${sheet} === "rgb(20, 20, 20)"`, "dark: solid frame, dark panel");
  await waitFor(win, `getComputedStyle(document.documentElement).colorScheme === "dark"`, "native dark controls");

  await evaluate(win, `window.dispatchEvent(new Event("blur"))`);
  await waitFor(win, `${root}.dataset.focused === "false"`, "window blur is tracked");
  await evaluate(win, `window.dispatchEvent(new Event("focus"))`);
  await waitFor(win, `${root}.dataset.focused === "true"`, "window focus is tracked");
}

/**
 * Düz üst çubuk: içerik altından başlar, sayfa ve sunucu adı çubukta tekrarlanmaz
 * (yalnız sekmede), pencere düğmeleri sağ köşede.
 */
async function checkTopBar(win: Page): Promise<void> {
  const box = await evaluate<{ bar: number; stage: number; right: number; buttons: number }>(win, `({ bar: ${q(".topbar")}.getBoundingClientRect().bottom, stage: ${q(".stage")}.getBoundingClientRect().top, right: ${q(".topbar")}.getBoundingClientRect().right, buttons: ${q(".win-btns")}.getBoundingClientRect().right })`);
  expect(box.stage >= box.bar, `content starts under the top bar: ${box.stage} < ${box.bar}`);
  expect(Math.abs(box.right - box.buttons) <= 1, `window buttons are not in the corner: ${box.buttons} vs ${box.right}`);
  const outside = await evaluate<string>(win, `(() => { const bar = ${q(".topbar")}.cloneNode(true); bar.querySelectorAll(".tabs").forEach((el) => el.remove()); return bar.textContent.trim(); })()`);
  expect(outside === "", `the top bar repeats a name: ${outside}`);
}

/** Sunucular: gerçek çağrılardan kartlar; okunamayan hiçbir şey "yok" sayılmaz. */
async function fleetJourney(win: Page): Promise<void> {
  const card = (target: string) => q(`[data-testid="card-${target}"]`);
  await waitFor(win, q('[data-testid="screen-overview"]'), "overview is the home screen");
  await click(win, '[data-testid="rail-servers"]');
  await waitFor(win, q('[data-testid="screen-servers"]'), "servers from the sidebar");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="rail-dashboard"]')})`)), "the removed dashboard is back in the sidebar");
  await checkTopBar(win);
  await waitFor(win, `${card("fake@test")}?.dataset.state === "ready"`, "ready card");
  await waitFor(win, `${card("fake@down")}?.dataset.state === "unreachable"`, "unreachable card");
  await waitFor(win, `${card("fake@totp")}?.dataset.state === "totp"`, "TOTP card");
  expect((await text(win, '[data-testid="login-fake@totp"]')).includes("Sign in"), "TOTP card lacks sign-in action");
  expect((await text(win, '[data-testid="fleet-summary"]')).includes("partial count"), "application total not marked partial");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="toast"]')})`)), "fleet polling raised a toast for an unreachable server");
  await waitFor(win, `${card("fake@root")}?.dataset.tone === "bad"`, "broken install is not green");
  await waitFor(win, `${card("fake@noalarms")}?.dataset.tone === "warn"`, "unreadable alarms are not healthy");
  expect((await text(win, '[data-testid="card-fake@noalarms"]')).includes("alarms unknown"), "card with unreadable alarms does not say so");
  const providers = await evaluate<string[]>(win, `[...document.querySelectorAll('[data-testid="server-groups"] > [data-provider]')].map((s) => s.dataset.provider)`);
  expect(providers[0] === "hetzner" && providers[1] === "hetzner" && providers.at(-1) === "", `provider order: ${providers.join(",")}`);
  expect((await text(win, '[data-testid="card-fake@test"]')).includes("6 applications"), "card does not show the real application count");
  // Canlı ölçerler (K-166): bağlı kartta üçü, değerler sahte sayaçların farkından
  // (CPU %35, bellek %57, disk %45); disk yüzdesi alt yazıda ikinci kez yok.
  const meter = (name: string) => q(`[data-testid="card-fake@test"] [data-meter="${name}"] .meter-value`);
  await waitFor(win, `${meter("cpu")}?.textContent === "35%"`, "card CPU meter after the second reading");
  expect((await text(win, '[data-testid="card-fake@test"] [data-meter="memory"] .meter-value')) === "57%", "card memory meter");
  expect((await text(win, '[data-testid="card-fake@test"] [data-meter="disk"] .meter-value')) === "45%", "card disk meter");
  expect(!(await text(win, '[data-testid="card-fake@test"] .kart-acik')).includes("disk"), "disk percent repeated under the meters");
  // Eski sunucu (yöntem yok): ölçer yok, bildirim de yok.
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="card-fake@noalarms"] [data-testid="meters"]')})`)), "old server shows meters");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="toast"]')})`)), "meter polling raised a toast");
  await activeRowLit(win, ".rail");
  await noHorizontalOverflow(win, "servers");
  await screenshot(win, "servers-1280x820");

  // Eski profil listesi açılışta ortak listeye taşındı (yukarıdaki kartlar onu
  // okudu); CLI'da eklenen sunucu pencere odağa gelince kart olarak çıkar,
  // silinen de kaybolur.
  await writeSharedServers((servers) => [...servers, { name: "from-cli", target: "fake@cli" }]);
  await evaluate(win, `window.dispatchEvent(new Event("focus"))`);
  await waitFor(win, card("fake@cli"), "server added from the CLI appears on focus");
  await writeSharedServers((servers) => servers.filter((s) => (s as { target: string }).target !== "fake@cli"));
  await evaluate(win, `window.dispatchEvent(new Event("focus"))`);
  await waitFor(win, `!${card("fake@cli")}`, "server removed from the CLI disappears on focus");

  await click(win, '[data-testid="rail-alarms"]');
  await waitFor(win, `${q('[data-testid="fleet-alarms"]')}?.textContent.includes("Auto-deploy needs attention")`, "merged alarms");
  await activeRowLit(win, ".rail");
  await waitFor(win, `${q('[data-testid="fleet-unread"]')}?.textContent.includes("noalarms")`, "server with unreadable alarms named");
  const badge = await text(win, '[data-testid="rail-alarms"] .nav-count');
  expect(Number(badge) >= 1, `alarm badge is not a count: ${badge}`);
  await waitFor(win, `${q('[data-testid="watch-kind-auto_deploy_failed"]')}?.dataset.state === "bad"`, "open alarm marked among the watched conditions");
  await screenshot(win, "alarms-watch-1280x820");
  await click(win, '[data-testid="watch-integrations"]');
  await waitFor(win, q('[data-testid="integration-telegram"]'), "alert delivery opens integrations");
  await click(win, '[data-testid="rail-apps"]');
  await waitFor(win, q('[data-testid="fleet-app-row"]'), "merged applications");
  await click(win, '[data-testid="rail-audit"]');
  await waitFor(win, q('[data-testid="fleet-audit-row"]'), "merged audit");
  await waitFor(win, `${q('[data-testid="ops-failed"]')}?.textContent.includes("badseq")`, "unreadable server named");
  const wrapped = await evaluate<number>(win, `[...document.querySelectorAll('[data-testid="fleet-audit-row"] .pill')].filter((p) => p.getBoundingClientRect().height > 26).length`);
  expect(wrapped === 0, `status pill wrapped in ${wrapped} rows`);
  await click(win, '[data-testid="rail-servers"]');
  await waitFor(win, q('[data-testid="screen-servers"]'), "servers screen");

  // Kart eylemleri gizli başlar, klavye odağında görünür.
  const actions2 = q('[data-testid="card-edit-fake@verifyfail"]');
  const parent = `${actions2}.parentElement`;
  expect(await evaluate<string>(win, `getComputedStyle(${parent}).opacity`) === "0", "card actions are visible at rest");
  await evaluate(win, `${actions2}.focus()`);
  await waitFor(win, `getComputedStyle(${parent}).opacity === "1"`, "card actions on keyboard focus");

  // Sağlayıcı etiketi diske gider ve kart yerini bulur.
  await click(win, '[data-testid="card-edit-fake@verifyfail"]');
  await waitFor(win, q('[data-testid="server-dialog"]'), "server settings");
  // Listede olmayan ad elle yazılır, düzenlemede geri gelir.
  await pickProvider(win, "__other__");
  await fill(win, '[data-testid="server-provider-name"]', " My Host ");
  await click(win, '[data-testid="connect"]');
  await waitFor(win, `${q('[data-provider="My Host"][data-testid="card-fake@verifyfail"]')}`, "typed provider after edit");
  await click(win, '[data-testid="card-edit-fake@verifyfail"]');
  await waitFor(win, `${q('[data-testid="server-provider-name"]')}?.value === "My Host"`, "typed provider kept");
  await pickProvider(win, "aws");
  await waitFor(win, `!${q('[data-testid="server-provider-name"]')}`, "name field hidden for a listed provider");
  await click(win, '[data-testid="connect"]');
  await waitFor(win, `${q('[data-provider="aws"][data-testid="card-fake@verifyfail"]')}`, "provider after edit");

  // Ulaşılamayan sunucu kaydedilmez; sebep kutunun içinde, bildirimde değil.
  await click(win, '[data-testid="server-add"]');
  // Seçici klavyeyle: ara, Escape yalnız listeyi kapatır, Enter seçer ve formu göndermez.
  await click(win, '[data-testid="server-provider"]');
  await fill(win, '[data-testid="provider-search"]', "hetz");
  await screenshot(win, "provider-search");
  await press(win, "provider-search", "Escape");
  await waitFor(win, `!${q('[data-testid="provider-search"]')} && ${q('[data-testid="server-dialog"]')} && ${q('[data-testid="server-provider"]')}?.dataset.value === ""`, "Escape closed more than the provider list");
  await waitFor(win, `document.activeElement === ${q('[data-testid="server-provider"]')}`, "focus returns to the provider button");
  await click(win, '[data-testid="server-provider"]');
  // Pencere arka plana geçince de odak kaybı olayı gelir ama odak yerindedir: liste kapanmaz.
  await evaluate(win, `${q('[data-testid="provider-search"]')}.dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: null }))`);
  await nextFrames(win);
  expect(await evaluate<boolean>(win, `Boolean(${q('[data-testid="provider-search"]')})`), "the provider list closed when only the window lost focus");
  // Pencere öndeyse blur() olayı kendi gönderir, arkadaysa göndermez: test ikisinde de aynı.
  await evaluate(win, `(() => { const el = ${q('[data-testid="provider-search"]')}; el.blur(); el.dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: null })); })()`);
  await waitFor(win, `!${q('[data-testid="provider-search"]')}`, "leaving the search closes the provider list");
  await click(win, '[data-testid="server-provider"]');
  await screenshot(win, "provider-list");
  await fill(win, '[data-testid="provider-search"]', "hetz");
  await press(win, "provider-search", "Enter");
  await waitFor(win, `${q('[data-testid="server-provider"]')}?.dataset.value === "hetzner"`, "Enter picks the found provider");
  await click(win, '[data-testid="connect-existing"]');
  await fill(win, '[data-testid="target-input"]', "fake@down");
  await click(win, '[data-testid="connect"]');
  await waitFor(win, `${q('[data-testid="server-error"]')}?.textContent.includes("Connection refused")`, "add failure shown in the dialog");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="toast"]')})`)), "add failure went to a toast behind the dialog");
  await click(win, '[data-testid="server-cancel"]');

  // TOTP isteyen sunucu yerinde: kaydedilir, kart giriş ister.
  await click(win, '[data-testid="server-add"]');
  await click(win, '[data-testid="connect-existing"]');
  await fill(win, '[data-testid="target-input"]', "fake@totp-new");
  await click(win, '[data-testid="connect"]');
  await waitFor(win, `${card("fake@totp-new")}`, "TOTP server added");
  await waitFor(win, `${card("fake@totp-new")}?.dataset.state === "totp"`, "added TOTP server asks for sign-in");

  // İki kilitli hedef: bilinmeyen toplam, boş tablo ve taslağın korunması.
  let saved: unknown[] = [];
  await writeSharedServers((servers) => {
    saved = servers;
    return servers.filter((s) => (s as { target: string }).target.startsWith("fake@totp"));
  });
  const input = '[data-testid="console-input"]';
  try {
    await evaluate(win, 'window.dispatchEvent(new Event("focus"))');
    await waitFor(win, `!${card("fake@test")} && ${card("fake@totp-new")}`, "only locked profiles");
    expect(!(await text(win, '[data-testid="fleet-summary"]')).includes("application"), "unknown count shown");
    await emptyFleetRefresh(win);
    await click(win, '[data-testid="rail-servers"]');
    await click(win, '[data-testid="login-fake@totp"]');
    await waitFor(win, `${q(input)}?.value === "login" && !${q(input)}.readOnly && ${q('[data-testid="console-prompt"]')}.textContent.includes("totp ›")`, "login prepared for totp");
    await fill(win, input, "status");
    await click(win, '[data-testid="rail-apps"]');
    await waitFor(win, q('[data-testid="fleet-apps-empty"] [data-testid="login-fake@totp-new"]'), "second login action");
    expect(await evaluate<boolean>(win, `document.querySelectorAll('.stage [data-testid^="login-"]').length === 2 && !document.querySelector(".stage table")`), "expected two sign-in buttons and no table");
    await click(win, '[data-testid="login-fake@totp-new"]');
    await waitFor(win, q('[data-testid="toast"]'), "draft protected");
    expect(await evaluate<boolean>(win, `${q(input)}.value === "status" && ${q('[data-testid="console-prompt"]')}.textContent.includes("totp ›")`), "draft or target changed");
    await dismissToasts(win);
    await fill(win, input, "");
    await click(win, '[data-testid="console-close"]');
    await click(win, '[data-testid="rail-audit"]');
    await waitFor(win, q('[data-testid="ops-failed"] [data-testid="login-fake@totp"]'), "audit retains login reason");
    await click(win, '[data-testid="rail-servers"]');
  } finally {
    await writeSharedServers(() => saved);
    await evaluate(win, 'window.dispatchEvent(new Event("focus"))');
  }
  await waitFor(win, card("fake@flaky2"), "profiles restored");

  // Açık sunucuya dönüş eski değeri "Sağlıklı" bırakmaz: sunucu düştüyse sekme kapanır.
  await openHealthy(win, "fake@flaky2");
  // Tek sunucu da sekmesiyle görünür; adı ve sağlığı sayfanın başında.
  expect((await evaluate<number>(win, `document.querySelectorAll(".topbar .tab").length`)) === 1, "one open server has no tab");
  expect((await text(win, ".server-head")).startsWith("flaky2"), "the server page does not name the server");
  // Artı düğmesi açık olmayan sunucuyu açar, açık olanı saymaz.
  await click(win, '[data-testid="switcher"]');
  await waitFor(win, `${q('[data-testid="switch-fake@test"]')} && !${q('[data-testid="switch-fake@flaky2"]')}`, "the menu lists the servers without a tab");
  await click(win, '[data-testid="switch-fake@test"]');
  await waitFor(win, `${q('[data-testid="tab-fake@test"]')}?.classList.contains("is-on")`, "the menu opens a server");
  await click(win, '[data-testid="tab-close-fake@test"]');
  await waitFor(win, `!${q('[data-testid="tab-fake@test"]')}`, "the tab closes");
  await click(win, '[data-testid="rail-servers"]');
  await openServer(win, "fake@flaky2");
  await waitFor(win, `!${q('[data-testid="tab-fake@flaky2"]')} && ${q('[data-testid="screen-servers"]')}`, "reopened dead server left the old values");
  await waitFor(win, q('[data-testid="toast"]'), "reason for the closed tab");
  await dismissToasts(win);
}

/**
 * GitHub bağlantısı (K-167), 760x520'de: bağlı değil -> kod ve Copy ->
 * bağlı (ALL uyarısı, özel rozeti) -> kesme onayı yazılmadan düğme kapalı ->
 * kesildi. Sahte sunucu durumları sırayla verir: bağlı değil, bekliyor, bağlı.
 */
/** Dockerfile'sız depo (K-209): alandan çıkınca depoya bakılır, tür önerilir, kullanıcı değiştirebilir. */
async function buildJourney(win: Page): Promise<void> {
  const note = id("app-build-note"), kind = id("app-buildKind");
  const leave = (repo: string) => evaluate(win, `void ${q(id("app-gitRepo"))}.dispatchEvent(new FocusEvent("focusout", { bubbles: true }))`).then(() => waitFor(win, `!${q(id("app-save"))}.disabled && !${q(note)}?.textContent.includes("Looking")`, `the check of ${repo}`));
  await leave("nodeapp");
  await waitFor(win, `${q(note)}?.textContent.includes("builds it as: Node.js")`, "the project type is named");
  expect(await evaluate<boolean>(win, `${q(id("app-buildStart"))}.placeholder === "npm start" && ${q(id("app-healthPath"))}.value === "/" && !${q(id("app-dockerfilePath"))}`), "the detected start command is not offered");
  await noHorizontalOverflow(win, "build choice at 760x520");
  await evaluate(win, `${q(id("app-build"))}.scrollIntoView({ block: "center" })`);
  await screenshot(win, "build-form-760x520");
  await evaluate(win, `(() => { const el = ${q(kind)}; Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value").set.call(el, "static"); el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
  await waitFor(win, `!${q(id("app-buildStart"))}`, "a static site has no start command");
  await evaluate(win, `(() => { const el = ${q(kind)}; Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value").set.call(el, ""); el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
  for (const [repo, want] of [["odd", "add a Dockerfile"], ["old", "older Kadran"], ["site", "its own Dockerfile"]] as const) {
    await fill(win, id("app-gitRepo"), repo);
    await leave(repo);
    await waitFor(win, `${q(note)}?.textContent.includes(${JSON.stringify(want)}) && ${q(id("app-dockerfilePath"))}`, `${repo}: ${want}`);
  }
  await fill(win, id("app-gitRepo"), "gone");
  await leave("gone").catch(() => {});
  await waitFor(win, `${q(id("app-build-error"))}?.textContent.includes("not found")`, "a missing repository is explained");
  // Enter ile kaydet: bakılmamış depo önce gösterilir, ikinci basış oluşturur.
  await fill(win, id("app-gitRepo"), "nodeapp");
  await click(win, id("app-save"));
  await waitFor(win, `${q(note)}?.textContent.includes("Node.js") && !${q(id("app-save"))}.disabled`, "the first press shows what will be built");
  await click(win, id("app-build-dockerfile"));
  await waitFor(win, `${q(id("app-dockerfilePath"))} && ${q(id("app-healthPath"))}.value === "/healthz"`, "the user can still choose a Dockerfile");
  await click(win, id("app-build-auto"));
  await waitFor(win, q(kind), "and go back");
}

/** Hazır imajdan uygulama (K-200): kaynak seçimi, root imajın durması, dal yerine imaj adı. */
async function imageJourney(win: Page): Promise<void> {
  await click(win, id("app-new"));
  await click(win, id("app-source-image"));
  expect(!(await evaluate<boolean>(win, `Boolean(${q(id("app-gitRepo"))})`)), "repository fields stay for an image");
  await fill(win, id("app-appId"), "site");
  await click(win, id("app-save"));
  await waitFor(win, q(id("form-validation")), "an image name is required");
  await fill(win, id("app-image"), "ghcr.io/team/rootful:1");
  await noHorizontalOverflow(win, "image form at 760x520");
  await click(win, id("app-save"));
  await waitFor(win, `${q(id("form-error"))}?.textContent.includes("runs as root")`, "a root image is explained");
  await fill(win, id("app-imageUser"), "1000");
  await screenshot(win, "image-form-760x520");
  await click(win, id("app-save"));
  await waitFor(win, `${q(id("operation-result"))}?.textContent.includes("/data")`, "folders without a disk are named");
  expect(!(await evaluate<boolean>(win, `Boolean(${q(id("auto-deploy"))})`)), "auto-deploy is offered for an image");
  await noHorizontalOverflow(win, "image application at 760x520");
  await click(win, id("app-deploy"));
  await waitFor(win, `${q(id("deploy-image"))}?.textContent === "ghcr.io/team/rootful:1"`, "the deploy dialog names the image");
  expect(!(await evaluate<boolean>(win, `Boolean(${q(id("deploy-ref"))})`)), "the deploy dialog asks for a branch");
  await click(win, id("operation-cancel"));
  await click(win, id("app-tab-configuration"));
  expect((await text(win, id("app-image-note"))).includes("next deployment"), "when a new image applies is not said");
  await click(win, id("apps-back"));
  await waitFor(win, `${q(id("app-card-site"))}?.textContent.includes("ghcr.io/team/rootful:1")`, "the card names the image");
  await click(win, id("app-new"));
  await click(win, id("app-source-image"));
  await click(win, id("app-source-repository"));
  await waitFor(win, q(id("app-gitRepo")), "back to a repository");
  await click(win, id("app-form-cancel"));
}

async function githubJourney(win: Page): Promise<void> {
  await click(win, '[data-testid="nav-github"]');
  await waitFor(win, q('[data-testid="github-not_connected"]'), "GitHub not connected");
  await noHorizontalOverflow(win, "github not connected at 760x520");
  // Kabul edilen taviz (Ruling 32): Copy adimi GERCEK Windows panosunu okur ve
  // yazar; once metni saklayip sonda geri yukler (gorsel/dosya icerigi
  // korunmaz).
  // Baglanmadan ONCE okunur: PowerShell'in acilmasi saniyeler surebiliyor, kod
  // ekrani ise sahte sunucunun ikinci yoklamasinda (~6 sn) kapaniyor.
  const locked = clipboardLocked();
  if (locked) console.log("SKIPPED: clipboard check, the screen is locked");
  const before = locked ? null : readClipboard();
  await click(win, '[data-testid="github-connect"]');
  await waitFor(win, `${q('[data-testid="github-code"] .tile-value')}?.textContent === "WDJB-MJHT"`, "GitHub user code");
  expect((await text(win, '[data-testid="github-open-device"]')).includes("github.com/login/device"), "device page button is missing");
  expect(Boolean(await evaluate<boolean>(win, `Boolean(${q('[data-testid="github-open-install"]')})`)), "install link button is missing");
  await waitFor(win, `${q('[data-testid="github-remaining"]')}?.textContent.includes("Code expires in 1")`, "GitHub code countdown");
  await noHorizontalOverflow(win, "github code at 760x520");
  await screenshot(win, "github-code-760x520");
  if (before !== null) try {
    await click(win, '[data-testid="github-copy"]');
    await waitFor(win, `${q('[data-testid="github-copy"]')}?.textContent === "Copied"`, "GitHub code copied");
    expect(readClipboard() === "WDJB-MJHT", "Copy did not put the code on the clipboard");
  } finally {
    writeClipboard(before);
  }
  // Yoklama 3 sn'de bir: ikinci yoklamada bağlı.
  await waitFor(win, q('[data-testid="github-connected"]'), "GitHub connected", 20_000);
  expect((await text(win, '[data-testid="github-account"]')).includes("octo"), "GitHub account is missing");
  expect(Boolean(await evaluate<boolean>(win, `Boolean(${q('[data-testid="github-all-warning"]')})`)), "the ALL repositories warning is missing");
  expect((await evaluate<number>(win, `document.querySelectorAll('[data-testid="github-private"]').length`)) === 1, "exactly one private badge expected");
  await noHorizontalOverflow(win, "github connected at 760x520");
  await screenshot(win, "github-connected-760x520");
  await click(win, '[data-testid="github-disconnect"]');
  await waitFor(win, q('[data-testid="github-disconnect-dialog"]'), "disconnect dialog");
  expect(await evaluate<boolean>(win, `${q('[data-testid="github-disconnect-submit"]')}.disabled`), "disconnect is enabled without the confirmation word");
  await fill(win, '[data-testid="github-disconnect-confirmation"]', "Disconnect");
  expect(await evaluate<boolean>(win, `${q('[data-testid="github-disconnect-submit"]')}.disabled`), "disconnect accepts a wrong-case confirmation");
  await noHorizontalOverflow(win, "github disconnect dialog at 760x520");
  await fill(win, '[data-testid="github-disconnect-confirmation"]', "disconnect");
  await click(win, '[data-testid="github-disconnect-submit"]');
  await waitFor(win, q('[data-testid="github-not_connected"]'), "GitHub disconnected");
  // Ikinci baglanma: sahte sunucu kayitli jetonu reddeder (gercek biçim:
  // NOT_CONNECTED + reconnect_required). Bildirim ve Connect dugmesi gorunmeli.
  await click(win, '[data-testid="github-connect"]');
  await waitFor(win, q('[data-testid="github-reconnect-rejected"]'), "GitHub reconnect notice after the connection dropped", 20_000);
  expect((await text(win, '[data-testid="github-reconnect-rejected"]')).includes("rejected the saved connection"), "reconnect notice does not say GitHub rejected the connection");
  expect(Boolean(await evaluate<boolean>(win, `Boolean(${q('[data-testid="github-connect"]')})`)), "Connect button is missing after the connection dropped");
  await noHorizontalOverflow(win, "github reconnect notice at 760x520");
}

async function managementJourney(win: Page): Promise<void> {
  await click(win, '[data-testid="nav-apps"]');
  await waitFor(win, q('[data-testid="app-card-hello"]'), "application cards");
  await activeRowLit(win, ".page-tabs", ".page-tab");
  await checkWordmark(win);
  const sheetFill = await evaluate<string>(win, `getComputedStyle(${q(".main > .stage")}).backgroundColor`);
  expect(sheetFill === "rgb(251, 252, 253)", `application cards are not on the opaque panel: ${sheetFill}`);
  await screenshot(win, "apps-1280x820");
  const panel = '[data-testid="auto-deploy"]';
  const toggle = '[data-testid="app-auto-deploy"]';
  for (const [app, label, command] of [
    ["legacy", "Unknown on this older server", ""],
    ["external", "Available only", ""],
    ["failed", "Build failed", "off"],
    ["draft", "Turn on", "on"],
    ["paused", "Turn on again", "on"],
  ] as const) {
    await waitFor(win, q(`[data-testid="app-card-${app}"]`), app);
    await click(win, `[data-testid="app-card-${app}"]`);
    await waitFor(win, `${q(panel)}?.textContent.includes("${label}")`, label);
    if (app === "failed") expect((await text(win, panel)).includes("bbbbbbbbbbbb") && (await text(win, panel)).includes("rate limit"), "missing attempt or check error");
    if (command) {
      if (command === "on") expect((await text(win, panel)).includes("Anyone who can push to main"), "missing push warning");
      await click(win, toggle);
      await prepared(win, `app auto-deploy ${command} ${app}`, "fake");
      if (app === "paused") {
        await click(win, '[data-testid="app-auto-deploy-disable"]');
        await prepared(win, "app auto-deploy off paused", "fake");
      }
    } else {
      expect(await evaluate<boolean>(win, `!${q(toggle)}`), "unsupported app offers a change");
    }
    await click(win, '[data-testid="apps-back"]');
  }
  await waitFor(win, q('[data-testid="app-card-hello"]'), "application cards after automatic deploys");
  await click(win, '[data-testid="app-card-hello"]');
  await waitFor(win, `${q('[data-testid="app-active-release"]')}?.textContent === "r2"`, "active release");
  // Konsoldaki komut uygulamanın dalını değiştirdi: Deploy penceresi yeni dalı, panel izlenen dalı yazar (K-182).
  await withStubs(win, `{ AppGet: (real) => async (...args) => { const data = await real(...args); data.app.spec.git_branch = "staging"; if (window.breakLatest) throw new Error("connection lost"); return data; } }`, async () => {
    await click(win, toggle);
    await waitFor(win, `${q('[data-testid="console-input"]')}?.value === "app auto-deploy off hello"`, "turning off is prepared");
    await evaluate(win, "void (window.breakLatest = true)");
    await press(win, "console-input", "Enter");
    // Okuma koptu: Deploy eski dalla açılmaz, Retry yeniden okur.
    await waitFor(win, `Boolean(${q('[data-testid="app-latest-retry"]')}) && ${q('[data-testid="app-deploy"]')}?.disabled === true`, "a lost read keeps Deploy closed and offers Retry");
    await evaluate(win, "void (window.breakLatest = false)");
    await click(win, '[data-testid="app-latest-retry"]');
    await waitFor(win, `window.calls.length > 0 && ${q('[data-testid="app-deploy"]')}?.disabled === false`, "application read again after the command");
    await click(win, '[data-testid="app-deploy"]');
    await waitFor(win, `${q('[data-testid="deploy-ref"]')}?.value === "staging"`, "Deploy offers the new branch");
    expect((await text(win, panel)).includes("On · main"), "the panel does not name the watched branch");
    await click(win, '[data-testid="operation-cancel"]');
    await click(win, '[data-testid="console-close"]');
  });
  await click(win, '[data-testid="app-tab-configuration"]');
  // Yayındaki uygulama: silme komutu yalnız konsola yazılır, pencere açılmaz (K-181).
  await click(win, '[data-testid="uninstall-keep"]');
  await waitFor(win, `${q('[data-testid="console-input"]')}?.value === "app delete -live -services hello"`, "removing a live app is prepared in the console");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="operation-dialog"]')})`)), "deleting a live app opened the plain confirmation");
  await fill(win, '[data-testid="console-input"]', "");
  await click(win, '[data-testid="console-close"]');

  await click(win, '[data-testid="app-deploy"]');
  expect(await evaluate<boolean>(win, `document.activeElement === ${q('[data-testid="operation-confirmation"]')}`), "confirmation dialog did not focus its input");
  expect(await evaluate<boolean>(win, `${q('[data-testid="operation-submit"]')}.disabled`), "deploy accepted without typed confirmation");
  await fill(win, '[data-testid="operation-confirmation"]', "hello");
  await fill(win, '[data-testid="deploy-ref"]', "fail");
  await click(win, '[data-testid="operation-submit"]');
  expect(await evaluate<boolean>(win, `${q('[data-testid="operation-submit"]')}.disabled`), "duplicate deploy remains enabled");
  await waitFor(win, `${q('[data-testid="operation-error"]')}?.textContent.includes("health gate failed")`, "deployment failure");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="operation-result"]')})`)), "failed deploy reported success");
  await fill(win, '[data-testid="deploy-ref"]', "main");
  await click(win, '[data-testid="operation-submit"]');
  await waitFor(win, `${q('[data-testid="operation-result"]')}?.textContent.includes("Deployment succeeded: r3")`, "deployment success");
  await waitFor(win, `${q('[data-testid="app-active-release"]')}?.textContent === "r3"`, "new active release");

  await click(win, '[data-testid="app-rollback"]');
  await fill(win, '[data-testid="operation-confirmation"]', "hello");
  await click(win, '[data-testid="operation-submit"]');
  await waitFor(win, `${q('[data-testid="operation-result"]')}?.textContent.includes("from r3 to r2")`, "rollback result");
  await waitFor(win, `${q('[data-testid="app-active-release"]')}?.textContent === "r2"`, "rollback active release");

  await click(win, '[data-testid="app-tab-logs"]');
  await waitFor(win, `${q('[data-testid="app-logs"]')}?.textContent.includes("Merhaba")`, "UTF-8 logs");
  expect(!(await evaluate<boolean>(win, `Boolean(document.querySelector('#unsafe-log'))`)), "log output was interpreted as HTML");
  await click(win, '[data-testid="app-tab-configuration"]');
  expect((await text(win, '[data-testid="app-existing-env"]')).includes("MODE"), "existing environment names are missing");
  expect(await evaluate<boolean>(win, `${q('[data-testid="app-envText"]')}.value === ""`), "redacted environment values were added as replacements");
  await fill(win, '[data-testid="app-domain"]', "changed.example.com");
  await click(win, '[data-testid="app-save"]');
  await waitFor(win, `${q('[data-testid="operation-result"]')}?.textContent.includes("Configuration saved")`, "domain-only configuration update");
  await waitFor(win, `${q('[data-testid="app-domain"]')}?.value === "changed.example.com"`, "domain-only refreshed configuration");
  expect((await text(win, '[data-testid="app-existing-env"]')).includes("OLD"), "domain update removed an existing environment name");
  await fill(win, '[data-testid="app-envText"]', "MODE=new\nEMPTY=");
  await fill(win, '[data-testid="app-envRemoveText"]', "OLD");
  await click(win, '[data-testid="app-save"]');
  await waitFor(win, `${q('[data-testid="operation-result"]')}?.textContent.includes("Configuration saved")`, "configuration update");
  await waitFor(win, `${q('[data-testid="app-domain"]')}?.value === "changed.example.com"`, "updated configuration");
  expect(!(await text(win, '[data-testid="app-existing-env"]')).includes("OLD"), "explicit environment removal was not applied");
  // Vynk'ten al (K-207): formda yalnız adlar, değer sayfaya hiç gelmez.
  await click(win, '[data-testid="vynk-open"]');
  await click(win, '[data-testid="vynk-close"]');
  await waitFor(win, `!${q('[data-testid="vynk-pick"]')}`, "the Vynk selection is dropped");
  await click(win, '[data-testid="vynk-open"]');
  await waitFor(win, q('[data-testid="vynk-key-SMOKE_TOKEN"]'), "the variable names from Vynk");
  await click(win, '[data-testid="vynk-key-SMOKE_URL"]');
  await waitFor(win, `${q('[data-testid="vynk-count"]')}?.textContent.startsWith("1 variable")`, "the chosen variable count");
  await fill(win, '[data-testid="app-envText"]', "SMOKE_TOKEN=x");
  await click(win, '[data-testid="app-save"]');
  await waitFor(win, `${q('[data-testid="form-validation"]')}?.textContent.includes("Keep only one")`, "the same name typed and chosen");
  await fill(win, '[data-testid="app-envText"]', "");
  await evaluate(win, `void ${q('[data-testid="vynk-pick"]')}.scrollIntoView({ block: "center" })`);
  await screenshot(win, "form-vynk-1280x820");
  await click(win, '[data-testid="app-save"]');
  await waitFor(win, `${q('[data-testid="app-existing-env"]')}?.textContent.includes("SMOKE_TOKEN")`, "the variable from Vynk reached the server");
  expect(!(await text(win, '[data-testid="app-existing-env"]')).includes("SMOKE_URL"), "an unchecked variable was sent");
  expect(!(await evaluate<boolean>(win, `document.documentElement.outerHTML.includes("smoke-vynk-value")`)), "a value from Vynk is in the page");

  await win.resize(760, 520);
  // Windows rounds a transparent window by one CSS pixel at fractional DPI.
  await waitFor(win, "Math.abs(window.innerWidth - 760) <= 1", "minimum window size");
  // Kenar çubuğunun göstergeleri boyut izleyicisiyle bir sonraki karede yeniden
  // ölçülür (K-163); gizli pencerede o kare genişlik değişiminden sonra gelir.
  await nextFrames(win);
  // Dar düzende ikinci menü panelin üstüne geçer; logo yine en üstteki panele
  // göre ölçülmeli.
  await checkWordmark(win);
  await noHorizontalOverflow(win, "configuration at 760x520");
  // Kimlik satırı uygulama sayfasında yok; sunucunun kötü sağlığı yine söylenmeli.
  expect(await evaluate<boolean>(win, `${q('.page-notice [data-testid="health"]')}?.textContent.includes("Attention required") ?? false`), "the server's health is missing on the application page");
  await evaluate(win, `${q('[data-testid="app-form"]')}.scrollIntoView({block:'start'})`);
  await screenshot(win, "configuration-760x520");
  await click(win, '[data-testid="app-tab-deployments"]');
  await noHorizontalOverflow(win, "releases at 760x520");
  await click(win, '[data-testid="release-r2"] summary');
  await noHorizontalOverflow(win, "release detail at 760x520");
  await evaluate(win, `${q('[data-testid="release-r2"]')}.scrollIntoView({block:'start'})`);
  await screenshot(win, "releases-760x520");

  await click(win, '[data-testid="apps-back"]');
  await waitFor(win, q('[data-testid="app-card-hello"]'), "application list after back");
  await click(win, '[data-testid="app-new"]');
  await fill(win, '[data-testid="app-appId"]', "INVALID");
  await click(win, '[data-testid="app-save"]');
  await waitFor(win, q('[data-testid="form-validation"]'), "application validation");
  await fill(win, '[data-testid="app-appId"]', "demo");
  await fill(win, '[data-testid="app-gitOwner"]', "team");
  await fill(win, '[data-testid="app-gitRepo"]', "nodeapp");
  await buildJourney(win);
  await click(win, '[data-testid="app-save"]');
  await waitFor(win, `${q('[data-testid="app-active-release"]')}?.textContent === "No active deployment"`, "created app has no deployment");
  await click(win, '[data-testid="app-tab-configuration"]');
  await click(win, '[data-testid="app-delete"]');
  await fill(win, '[data-testid="operation-confirmation"]', "demo");
  await noHorizontalOverflow(win, "confirmation at 760x520");
  await click(win, '[data-testid="operation-submit"]');
  await waitFor(win, q('[data-testid="app-card-hello"]'), "application list after deletion");
  await waitFor(win, `${q('[data-testid="app-deleted"]')}?.textContent.includes("demo")`, "confirmed deletion result");
  await click(win, id("app-deleted-clean"));
  await prepared(win, "leftovers remove demo", "fake");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="app-card-demo"]')})`)), "deleted definition still exists");

  await imageJourney(win);

  await click(win, '[data-testid="nav-alarms"]');
  await waitFor(win, `${q('[data-testid="alarm-row"]')}?.textContent.includes("Auto-deploy needs attention")`, "automatic deploy alarm");
  await noHorizontalOverflow(win, "alarms at 760x520");
  await click(win, '[data-testid="nav-backups"]');
  await waitFor(win, q('[data-testid="backup-row"]'), "backup list");
  expect((await text(win, '[data-testid="backups-scope"]')).includes("Application volumes"), "backup scope is missing");
  await click(win, '[data-testid="backup-create"]');
  await waitFor(win, `${q('[data-testid="backup-error"]')}?.textContent.includes("disk full")`, "backup failure");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="backup-result"]')})`)), "failed backup reported success");
  await click(win, '[data-testid="backup-create"]');
  await waitFor(win, q('[data-testid="backup-result"]'), "backup success");
  await waitFor(win, `document.querySelectorAll('[data-testid="backup-row"]').length === 2`, "backup refreshed list");
  await noHorizontalOverflow(win, "backups at 760x520");
  await evaluate(win, `void ${q('[data-testid="backup-restore"]')}.scrollIntoView({ block: "center" })`);
  await screenshot(win, "backup-restore");
  await click(win, '[data-testid="backup-row"]:last-child [data-testid="backup-restore"]');
  await waitFor(win, `${q('[data-testid="console-input"]')}?.value === "backup restore kadran-20261010T120000Z.db"`, "restore prepared");
  await fill(win, '[data-testid="console-input"]', "");
  // K-177: sunucu taze kod isterse hiçbir şey olmaz, komut konsola yazılır; seçenek kartı da öyle.
  const line = '[data-testid="console-input"]';
  await click(win, '[data-testid="backup-create"]');
  await waitFor(win, `${q(line)}?.value === "backup create"`, "fresh code hands the backup to the console");
  expect((await text(win, '[data-testid="operation-notice"]')).includes("backup create"), "fresh code notice is missing");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="backup-error"]')}) || Boolean(${q('[data-testid="backup-result"]')})`)), "fresh code shown as a failure or a success");
  await fill(win, line, "");
  await click(win, '[data-testid="nav-status"]');
  await waitFor(win, `${q('[data-testid="sign-in-7d"]')}?.disabled === false`, "sign-in card");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="sign-in-8h"]')})`)), "the current choice can be chosen again");
  await click(win, '[data-testid="sign-in-7d"]');
  await waitFor(win, `${q(line)}?.value === "session policy 7d"`, "sign-in choice prepared");
  await noHorizontalOverflow(win, "sign-in card at 760x520");
  await fill(win, line, "");
  await click(win, '[data-testid="console-close"]');

  await githubJourney(win);

  await openServer(win, "fake@slow");
  await waitFor(win, `${q('[data-testid="health"]')}?.textContent === "Healthy"`, "slow server connected");
  await click(win, '[data-testid="nav-apps"]');
  await waitFor(win, q('[data-testid="screen-apps"]'), "slow application read started");
  await openServer(win, "fake@test");
  await waitFor(win, q('[data-testid="app-card-hello"]'), "new server application list");
  await new Promise((r) => setTimeout(r, 1900));
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="app-card-old-only"]')})`)), "old-server response overwrote new application list");
  await noHorizontalOverflow(win, "apps at 760x520");
  const tabVisible = await evaluate<boolean>(win, `(() => { const s = ${q(".tabs")}.getBoundingClientRect(); const a = ${q(".tab.is-on")}.getBoundingClientRect(); return a.left >= s.left - 1 && a.right <= s.right + 1; })()`);
  expect(tabVisible, "the open tab is scrolled out of view");
  await click(win, '[data-testid="rail-servers"]');
  await waitFor(win, q('[data-testid="screen-servers"]'), "servers at 760x520");
  await noHorizontalOverflow(win, "servers at 760x520");
  await checkTopBar(win);
  await openServer(win, "fake@test");
  await waitFor(win, q('[data-testid="app-card-hello"]'), "back to the application list");

  await openServer(win, "fake@verifyfail");
  await click(win, '[data-testid="nav-status"]');
  await waitFor(win, `${q('[data-testid="health"]')}?.textContent === "Healthy"`, "initial successful verification");
  const verifiedAt = await text(win, '[data-testid="verification-time"]');
  expect(verifiedAt.includes("Last verified:"), "last verification time missing");
  await click(win, '[data-testid="verify"]');
  await waitFor(win, `${q('[data-testid="verification-time"]')}?.textContent.includes("out of date")`, "stale verification marker");
  expect((await text(win, '[data-testid="health"]')) === "Attention required", "failed verification retained healthy status");
  expect(!(await evaluate<boolean>(win, `Boolean(document.querySelector('.chains .badge.is-ok'))`)), "failed verification retained current green chain");
  // Başarısız doğrulama bildirim çıkarır ve bildirim 9 sn kalır. Hızlı koşucuda
  // (Windows CI) bu süre konsol yolculuğu başlayınca dolmamış oluyor ve bildirim
  // konsol düğmesinin üstünde duruyordu. Bildirimi şimdi doğrula ve kapat.
  await waitFor(win, `${q('[data-testid="toast"] .toast-text')}?.textContent.includes("verification connection lost")`, "reason for the failed verification");
  await dismissToasts(win);
  await waitFor(win, `!${q('[data-testid="toast"]')}`, "the verification toast is dismissed");
  // Executor'ı erişilebilir sunucu: uygulamalar en çok CPU kullanan üstte (ikinci okumadan sonra).
  const appOrder = `[...document.querySelectorAll('[data-testid="app-usage-row"]')].map((r) => r.dataset.app + "=" + r.querySelector('[data-testid="app-cpu"]').textContent).join(",")`;
  await waitFor(win, `${appOrder} === "worker=15%,hello=7.5%"`, "application usage order at 760x520");
  await noHorizontalOverflow(win, "status at 760x520");
  await evaluate(win, `${q('[data-testid="resources"]')}.scrollIntoView({block:'start'})`);
  await screenshot(win, "resources-760x520");
  await click(win, '[data-testid="nav-audit"]');
  await waitFor(win, q('[data-testid="audit-detail-1284"]'), "minimum audit");
  await click(win, '[data-testid="audit-detail-1284"]');
  await noHorizontalOverflow(win, "audit detail at 760x520");
  await screenshot(win, "audit-760x520");
  await click(win, '[data-testid="nav-settings"]');
  await noHorizontalOverflow(win, "settings at 760x520");
  await screenshot(win, "settings-760x520");
  await win.resize(1280, 820);
}

/**
 * Sunucu sayfasının canlı kaynak bölümü (K-166): özetin üstünde; ikinci
 * okumadan sonra hızlar "—" değil; executor'a ulaşılamıyorsa uygulamalar
 * "ölçülemedi" (tablonun sırası 760×520'de, executor'ı erişilebilir sunucuda);
 * grafiğin ipucu kutusu sağ kenarda karonun dışına taşmaz.
 */
async function resourceJourney(win: Page): Promise<void> {
  await waitFor(win, `${q('[data-testid="resources"]')}?.dataset.state === "live"`, "live resource panel");
  const above = await evaluate<boolean>(win, `Boolean(${q('[data-testid="resources"]')}.compareDocumentPosition(${q('[data-testid="server-summary"]')}) & Node.DOCUMENT_POSITION_FOLLOWING)`);
  expect(above, "resource panel is not above the server summary");
  await waitFor(win, `${q('[data-testid="res-cpu"] .tile-value')}?.textContent === "35%"`, "host CPU after the second reading");
  expect((await text(win, '[data-testid="res-cpu"] .res-sub')) === "wait 1.5% · steal 0.5%", "CPU wait and steal");
  expect((await text(win, '[data-testid="res-network"] .tile-value')) === "in 87.9 KiB/s", "network in rate");
  expect((await text(win, '[data-testid="res-memory"] .res-sub')) === "no swap", "swap line");
  expect((await text(win, '[data-testid="resource-details"]')).includes("0.42 · 0.31 · 0.25 on 2 cores"), "load row");
  await click(win, '[data-testid="history-month"]');
  await waitFor(win, `${q('[data-testid="history-month"]')}?.getAttribute("aria-checked") === "true" && ${q('[data-testid="history-cpu"]')}`, "the history of a month");
  await evaluate(win, `void ${q('[data-testid="history-cpu"]')}.scrollIntoView({ block: "center" })`);
  await screenshot(win, "resource-history");
  // fake@test'in executor'ı erişilemez: uygulamalar "ölçülemedi", "uygulama yok" DEĞİL (K-166).
  const appsNote = q('[data-testid="app-usage-placeholder"]');
  await waitFor(win, `${appsNote}?.textContent.includes("could not be measured")`, "unmeasured applications are not 'no applications'");
  expect(!(await text(win, '[data-testid="app-usage-placeholder"]')).includes("No running"), "unmeasured applications read as none");
  // Üçüncü okumada iki ardışık hız var: CPU çizgisi çizilir ve grafiğin sağında durur.
  // Tek nokta ("M…") hiçbir şey çizmez: en az bir doğru parçası ("L") şart.
  await waitFor(win, `${q('[data-testid="res-cpu"] .chart-line')}?.getAttribute("d")?.includes("L")`, "CPU line drawn");
  const line = await evaluate<{ end: number; width: number }>(win, `(() => { const s = ${q('[data-testid="res-cpu"] .chart-line')}.getBBox(); return { end: s.x + s.width, width: s.width }; })()`);
  expect(line.width > 0 && line.end > 239, `CPU line does not grow from the right edge: ${JSON.stringify(line)}`);
  // İpucu kutusu: imleç grafiğin sağ ucundayken karonun içinde kalmalı.
  const chart = q('[data-testid="res-disk"] .chart');
  await evaluate(win, `(() => { const el = ${chart}; const b = el.getBoundingClientRect(); el.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, clientX: b.right - 1, clientY: b.top + 10 })); })()`);
  await waitFor(win, q('[data-testid="res-disk"] .chart-tip'), "chart tooltip");
  const spill = await evaluate<number>(win, `${q('[data-testid="res-disk"] .chart-tip')}.getBoundingClientRect().right - ${q('[data-testid="res-disk"]')}.getBoundingClientRect().right`);
  expect(spill <= 1, `chart tooltip spills ${spill}px past its tile`);
  await evaluate(win, `${chart}.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }))`);
  await screenshot(win, "resources-1280x820");
}

async function rowSeqs(win: Page, tableId: string): Promise<string[]> {
  return evaluate<string[]>(win, `[...document.querySelectorAll('[data-testid="${tableId}"] [data-testid="audit-row"]')].map((r) => r.dataset.seq)`);
}

/**
 * journey, sahte sidecar'a (test/fixtures/fake-sidecar.mjs) karşı bir
 * kullanıcının yaptıklarını yapar ve ekranı ölçer. Konsol hataları (CSP
 * ihlalleri dahil) runSmokeTest'in dinleyicisinde toplanır; yolculuk üç
 * ekranı da gezer ve ikon animasyonlarını tetikler ki bir ihlal gizli
 * kalmasın.
 */
export async function journey(win: Page): Promise<void> {
  // Yazı tipi izni: liste boş dönerse izin işleyicisi bozuk demektir.
  const fonts = await evaluate<number>(win, "window.queryLocalFonts ? queryLocalFonts().then((l) => l.length) : -1");
  expect(fonts > 0, `font list is empty or missing (${fonts}); the local-fonts permission may be denied`);

  await recordClicks(win);
  await fleetJourney(win);
  await openServer(win, "fake@test");
  await waitFor(win, `${q('[data-testid="health"]')}?.textContent === "Attention required"`, "health pill");
  await resourceJourney(win);
  await waitFor(win, `${q('[data-testid="chain-executor"] .badge')}?.textContent === "UNVERIFIABLE"`, "executor chain");

  const daemonBadge = await evaluate<string>(win, `${q('[data-testid="chain-daemon"] .badge')}.className`);
  const execBadge = await evaluate<string>(win, `${q('[data-testid="chain-executor"] .badge')}.className`);
  expect((await text(win, '[data-testid="chain-daemon"] .badge')) === "VALID", "daemon chain is not VALID");
  expect(daemonBadge.includes("is-ok") && execBadge.includes("is-warn"), `chain tones wrong: ${daemonBadge} / ${execBadge}`);

  // İnceleme odağı 1: "son kayıtlar" en YENİYİ göstermeli.
  await waitFor(win, `document.querySelectorAll('[data-testid="audit-preview"] [data-testid="audit-row"]').length === 10`, "audit preview");
  const preview = await rowSeqs(win, "audit-preview");
  expect(preview[0] === "1284" && preview[9] === "1275", `preview shows ${preview.join(",")}`);

  await click(win, '[data-testid="nav-audit"]');
  await waitFor(win, `document.querySelectorAll('[data-testid="audit-full"] [data-testid="audit-row"]').length === 50`, "audit page");
  let full = await rowSeqs(win, "audit-full");
  expect(full[0] === "1284" && full[49] === "1235", `audit page shows ${full[0]}…${full[49]}`);
  await click(win, '[data-testid="load-older"]');
  await waitFor(win, `document.querySelectorAll('[data-testid="audit-full"] [data-testid="audit-row"]').length === 100`, "older page");
  full = await rowSeqs(win, "audit-full");
  expect(full[99] === "1185", `older page ends at ${full[99]}`);
  expect(Boolean(await evaluate<boolean>(win, `Boolean(${q('[data-testid="outcome-bar"] .outcome-seg')})`)), "outcome bar is empty");
  await click(win, '[data-testid="audit-detail-1284"]');
  await waitFor(win, q('[data-testid="audit-detail-row"]'), "audit record detail");

  await managementJourney(win);
  await consoleJourney(win);

  // Bozuk latest_seq HATA olmalı, "zincirde kayıt yok" değil.
  await openServer(win, "fake@badseq");
  await click(win, '[data-testid="nav-status"]');
  await waitFor(
    win,
    `${q('[data-testid="audit-preview"] [data-testid="audit-placeholder"]')}?.textContent === "Could not load audit records."`,
    "audit load error for a malformed latest_seq",
  );

  // Eski sunucu kaynak yöntemini tanımıyor: hata değil, "yükseltin" (K-166).
  await openServer(win, "fake@noalarms");
  await click(win, '[data-testid="nav-status"]');
  await waitFor(win, `${q('[data-testid="resources-unsupported"]')}?.textContent.includes("Upgrade")`, "old server asks for an upgrade");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="app-usage"]')})`)), "old server shows an application usage table");
  expect(!(await evaluate<boolean>(win, `[...document.querySelectorAll('[data-testid="toast"]')].some((el) => el.textContent.includes("Unimplemented"))`)), "old server raised a toast");

  // Eski sunucuda GitHub ekranı: "sunucuyu yükseltin", düğme yok, bildirim yok (K-167).
  await click(win, '[data-testid="nav-github"]');
  await waitFor(win, `${q('[data-testid="screen-github"]')}?.textContent.includes("Upgrade the server")`, "old server asks for an upgrade on the GitHub screen");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="github-connect"]')})`)), "old server offers to connect GitHub");
  expect(!(await evaluate<boolean>(win, `[...document.querySelectorAll('[data-testid="toast"]')].some((el) => el.textContent.includes("Unimplemented"))`)), "old server raised a GitHub toast");
  await noHorizontalOverflow(win, "github upgrade state");
  await click(win, '[data-testid="nav-status"]');

  // Bağlantı koptuktan sonra yenileme: ekran bayat işaretlenmeli.
  await openHealthy(win, "fake@flaky");
  await waitFor(win, q('[data-testid="screen-status"]'), "status screen for fake@flaky");
  await click(win, '[data-testid="refresh"]');
  const lost = '[data-testid="status-notice"]';
  await waitFor(win, `${q(lost)}?.textContent.includes("Connection lost")`, "stale notice");
  expect((await text(win, lost)).includes("out of date"), "stale notice does not say the values may be out of date");
  const pill = await text(win, '[data-testid="health"]');
  expect(pill === "Attention required", `health pill while stale: ${pill}`);
  await dismissToasts(win);

  // R6: Durum ekranı yenilenmese de filo yoklaması etkin sunucunun düştüğünü
  // görür ve rozet "Healthy" kalmaz (çıkış ya da kopma; canlı yenileme kapalı).
  await openHealthy(win, "fake@flaky3");
  await click(win, '[data-testid="nav-apps"]');
  await evaluate(win, `document.dispatchEvent(new Event("visibilitychange"))`);
  await waitFor(win, `${q('[data-testid="health"]')}?.textContent === "Attention required"`, "fleet failure left the pill Healthy");
  await dismissToasts(win);

  await click(win, '[data-testid="nav-settings"]');
  await waitFor(win, q('[data-testid="screen-settings"]'), "settings screen");
  await settingsJourney(win, "light");
  await themeJourney(win);
  await databaseJourney(win, "dark");
  await signInShot(win, "dark");
  await win.resize(760, 520);
  await waitFor(win, "Math.abs(window.innerWidth - 760) <= 1", "narrow Vercel window");
  await applicationsJourney(win, "dark");
  await storeJourney(win, "dark", "fake");
  await overviewJourney(win, "dark");
  await integrationsJourney(win, "dark");
  await agentsJourney(win, "dark");
  await securityJourney(win, "dark");
  await helpJourney(win, "dark");
  await vercelJourney(win, "dark");
  await railwayJourney(win, "dark");
  await trafficJourney(win, "dark");
  await win.resize(1280, 820);
  await waitFor(win, "window.innerWidth >= 1050", "wide window again");
  await click(win, '[data-testid="lang-tr"]');
  await waitFor(win, `${q('[data-testid="nav-settings"]')}?.textContent === "Ayarlar"`, "Turkish UI");
  // Türkçede yüzde işareti sayının önünde (K-166).
  await click(win, '[data-testid="rail-servers"]');
  await waitFor(win, `${q('[data-testid="card-fake@test"] [data-meter="cpu"] .meter-value')}?.textContent === "%35"`, "Turkish percent on the card meter");

  // İnceleme odağı 5: Türkçe arayüzde İngilizce sunucu hatası tam ve düz metin.
  // Önceki hata bildirimleri ekranda kalmış olabilir; TÜM bildirimler aranır.
  await evaluate(win, `void (window.realTimeout = window.setTimeout, window.toastTimers = [], window.setTimeout = (run, ms, ...rest) => { if (ms === 9000) window.toastTimers.push(run); return window.realTimeout.call(window, run, ms, ...rest); })`);
  await openServer(win, "fake@down");
  const downToast = `[...document.querySelectorAll('[data-testid="toast"] .toast-text')].find((el) => el.textContent.includes("Connection refused"))`;
  await waitFor(win, downToast, "error toast");
  const toast = await evaluate<string>(win, `${downToast}.textContent`);
  expect(toast.startsWith("Bağlanılamadı: could not connect: ssh: connect to host down"), `toast text: ${toast}`);
  expect(toast.includes("authorized_keys"), "toast text was cut");
  // Süresi dolan eski bildirim, o anda gelen yenisini götürmez.
  const armed = await evaluate<number>(win, "window.toastTimers.length");
  await openServer(win, "fake@down");
  await waitFor(win, `window.toastTimers.length > ${armed} && ${downToast}`, "a second error toast");
  await evaluate(win, `window.toastTimers[${armed - 1}]()`);
  await nextFrames(win);
  expect(await evaluate<boolean>(win, `Boolean(${downToast})`), "an expired toast took the newer one with it");
  await evaluate(win, "void (window.setTimeout = window.realTimeout, delete window.realTimeout, delete window.toastTimers)");
  await dismissToasts(win);
  await buttonsJourney(win);
  await searchJourney(win);
  const missed = await unclicked(win);
  expect(missed.length === 0, `buttons no step has pressed: ${missed.join(", ")}`);
}

