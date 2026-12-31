import { click, evaluate, expect, fill, noHorizontalOverflow, prepared, q, screenshot, text, waitFor, type Page } from "./page.ts";

const id = (name: string) => `[data-testid="${name}"]`;
const row = (place: string, name = "hello") => id("fleet-app-row") + `[data-place="${place}"][data-name="${name}"]`;
const test = "server:fake@test";
const locked = "server:fake@totp";
const detail = q(id("sites-detail"));

// Ağ ve tarayıcı açma yok. Yalnız bu yolculuk boyunca Wails çağrılarını kaydet.
// Liste, geçmiş, günlük ve platform okumaları duman ikilisinden gelir.
export async function installSites(win: Page) {
  await evaluate(win, `(() => {
    const go = window.go.bridge.Bridge;
    const calls = window.siteCalls = [];
    const original = {};
    const stub = (name, fn) => {
      original[name] = go[name];
      go[name] = async (...args) => { calls.push([name, ...args]); return fn(...args); };
    };
    window.restoreSites = () => { Object.assign(go, original); delete window.siteCalls; delete window.restoreSites; };
    stub("AppsOverview", async target => {
      const result = await original.AppsOverview(target);
      if (target === "fake@test") Object.assign(result.apps[0], { domain: "hello.example.org" }, window.siteChange);
      return result;
    });
    stub("FleetSnapshot", target => {
      if (window.siteChange && target === "fake@test") return {};
      if (target !== "fake@totp") return original.FleetSnapshot(target);
      const seen = new Date(Date.now() - 7260000).toISOString();
      return { apps: { seen, rows: [{ name: "hello", domain: "old.example.org", branch: "old",
        repository: "saved", replicas: 2, releaseCount: 0 }] },
        databases: { seen, rows: [{ id: "hello", engine: "redis", state: "running", memory: "4194304", last: { name: "20261226T223000Z", size: "4096" } }] },
        alarms: { seen, rows: [{ kind: "disk_low", target: "hello", severity: "ALARM_SEVERITY_CRITICAL", since_unix: "1766900000" }] } };
    });
    stub("CheckSite", () => window.sitesDown ? { state: "no_answer", durationMs: 5000 }
      : { state: "open", durationMs: 24, points: "server", certificateExpires: new Date(Date.now() + 60.5 * 86400000).toISOString() });
    stub("SiteIcon", (place, ref, name, domain) => {
      if (!domain.startsWith("icon-")) throw new Error("the site has no usable icon");
      return "data:image/svg+xml," + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 8 8"><rect width="8" height="8" fill="#0c0c0c"/></svg>');
    });
    for (const name of ["OpenVercel", "OpenRailway"]) stub(name, () => null);
    stub("OpenApp", () => { if (window.noBrowser) throw new Error("no browser"); });
    stub("AppDeploy", () => ({ cancelled: true }));
    stub("AppRollback", () => ({ app_id: "hello", from_release_id: "r2", to_release_id: "r1", recreated: false }));
    for (const name of ["AppLogs", "BackupsList", "Traffic"]) stub(name, (...args) => original[name](...args));
    stub("AppGet", async (...args) => {
      const value = await original.AppGet(...args);
      if (window.holdSite && args[0] === "fake@root" && args[1] === "hello") {
        value.releases[0].commit_sha = "f".repeat(40);
        await new Promise(resolve => { window.releaseSite = resolve; });
      }
      return value;
    });
  })()`);
}

async function called(win: Page, ...args: (string | number)[]) {
  await waitFor(win, `window.siteCalls.some(c => JSON.stringify(c) === ${JSON.stringify(JSON.stringify(args))})`, args.join(" "));
}

async function choose(win: Page, place: string, name = "hello") {
  await waitFor(win, q(row(place, name)), "row " + place);
  await click(win, row(place, name));
  await waitFor(win, `${detail}?.dataset.place === "${place}" && ${detail}.dataset.name === "${name}"`, "selected " + place);
}

async function lateHistory(win: Page) {
  await choose(win, test);
  await evaluate(win, "window.holdSite = true");
  await choose(win, "server:fake@root");
  await waitFor(win, "window.releaseSite", "delayed history");
  await choose(win, test);
  const history = q(id("sites-history"));
  await waitFor(win, `${history}?.textContent.includes("bbbbbbb")`, "current server history");
  await evaluate(win, "(() => { window.releaseSite(); delete window.releaseSite; delete window.holdSite; })()");
  await evaluate(win, "new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve(true))))");
  expect(await evaluate<boolean>(win, `!${history}.textContent.includes("fffffff") && ${detail}.dataset.place === "${test}"`),
    "delayed reply replaced the current application");
}

/** Onay kutusu açıkken uygulama değişirse eski bilgiye verilmiş onay geçersizdir. */
async function staleConfirmation(win: Page) {
  const reread = (change: object | null) =>
    evaluate(win, `void (window.siteCalls.length = 0, window.siteChange = ${JSON.stringify(change)}, ${q(id("sites-refresh"))}.click())`);
  const restored = async () => {
    await reread(null);
    await waitFor(win, `${q(id("sites-rollback"))}?.disabled === false && ${detail}.querySelector(".sites-source")?.textContent.includes("main")`, "the application as before");
  };
  const newer = { time: "2026-10-12T12:00:00Z", state: "built", commit: "ccccccc" };
  const changes: [string, object][] = [["rollback", { state: "inactive", live: null }], ["rollback", { live: newer }], ["deploy", { branch: "release" }], ["deploy", { state: "failed" }]];
  for (const [kind, change] of changes) {
    await click(win, id("sites-" + kind));
    await waitFor(win, q(id("operation-dialog")), kind + " dialog");
    await reread(change);
    await waitFor(win, `!${q(id("operation-dialog"))} && ${q(id("sites-changed"))}`, `an old ${kind} confirmation closes: ${JSON.stringify(change)}`);
    // Açık günlük, canlı sürüm değişince yeniden okunur.
    if ("live" in change) await called(win, "AppLogs", "fake@test", "hello", 100);
    await restored();
  }
  // Eski adresin açılamadı uyarısı yeni adreste kalmaz.
  await evaluate(win, "window.noBrowser = true");
  await click(win, id("sites-open"));
  await waitFor(win, q(id("sites-open-failed")), "the browser did not open");
  await evaluate(win, "delete window.noBrowser");
  await reread({ domain: "new.example.org" });
  await waitFor(win, `${detail}.textContent.includes("new.example.org") && !${q(id("sites-open-failed"))}`, "the warning goes with its address");
  await restored();
}

/** Uygulama kendi sitesinin ikonunu taşır; ikonu olmayan site adının harfini. */
async function icons(win: Page) {
  // Yanıt siteye göre saklanır: önceki yolculukların sormadığı bir adres gerekir.
  const domain = `icon-${await evaluate<number>(win, "Date.now()")}.example.org`;
  await choose(win, test);
  await evaluate(win, `void (window.siteCalls.length = 0, window.siteChange = { domain: "${domain}" }, ${q(id("sites-refresh"))}.click())`);
  const shown = (selector: string) => `document.querySelector('${selector} .app-icon')`;
  for (const place of [row(test, "hello"), id("sites-detail")])
    await waitFor(win, `${shown(place)}?.dataset.icon === "site" && ${shown(place)}.dataset.plate === "full" && ${shown(place)}.querySelector("img").naturalWidth > 0`, `the site's own icon in ${place}`);
  await called(win, "SiteIcon", "server", "fake@test", "hello", domain);
  expect(await evaluate<boolean>(win, `window.siteCalls.filter(c => c[0] === "SiteIcon" && c[4] === "${domain}").length === 1`), "one site is asked twice for its icon");
  await evaluate(win, `void (window.siteChange = null, ${q(id("sites-refresh"))}.click())`);
  await waitFor(win, `${detail}.textContent.includes("hello.example.org") && ${shown(id("sites-detail"))}.dataset.icon === "letter" && ${shown(id("sites-detail"))}.textContent === "H"`, "a letter for a site without an icon");
}

/** Dağıtım komutları (K-201) ve klasörler (K-203): düğmeler komutu konsola yazar, kendileri çalıştırmaz. */
async function jobsAndFolders(win: Page) {
  const commands = q(id("deploy-commands"));
  await waitFor(win, `${commands}?.textContent.includes("npm run migrate") && ${commands}.textContent.includes("No command")`, "saved deploy command");
  await click(win, id("jobs-remove-pre"));
  await prepared(win, "app update -pre-deploy= hello", "fake");
  await click(win, id("jobs-edit-pre"));
  await waitFor(win, `${q(id("jobs-input"))}?.value === "npm run migrate"`, "the saved command in the dialog");
  await click(win, id("jobs-cancel"));
  await waitFor(win, `!${q(id("jobs-input"))}`, "the dialog closes");
  await click(win, id("jobs-edit-post"));
  await waitFor(win, `${q(id("jobs-prepare"))}?.disabled`, "an empty command cannot be saved");
  await fill(win, id("jobs-input"), "curl -s localhost && echo 'ok'");
  await click(win, id("jobs-prepare"));
  await prepared(win, `app update -post-deploy "curl -s localhost && echo 'ok'" hello`, "fake");
  await click(win, id("folders-list"));
  await prepared(win, "app files hello /app/data", "fake");
}

/** Dal önizlemeleri (K-202): ayar kutusu, listede dalı ve önizlemenin kendi sayfası. */
async function branchPreviews(win: Page) {
  const panel = q(id("app-previews"));
  await choose(win, test);
  await click(win, id("previews-edit"));
  await waitFor(win, `${q(id("previews-pattern"))}?.value === "*"`, "every branch by default");
  await fill(win, id("previews-pattern"), "off");
  await waitFor(win, `${q(id("previews-prepare"))}.disabled`, "a pattern that would turn previews off");
  await fill(win, id("previews-pattern"), "feature/*");
  await fill(win, id("previews-domain"), "https://preview.example.com/");
  await screenshot(win, "previews-dialog");
  await click(win, id("previews-cancel"));
  await waitFor(win, `!${q(id("previews-pattern"))}`, "the closed previews dialog");
  await click(win, id("previews-edit"));
  await fill(win, id("previews-pattern"), "feature/*");
  await fill(win, id("previews-domain"), "https://preview.example.com/");
  await click(win, id("previews-prepare"));
  await prepared(win, "app update -previews 'feature/*' -preview-domain preview.example.com hello", "fake");
  await evaluate(win, `void (() => { const go = window.go.bridge.Bridge; const real = window.realPreviews = { AppGet: go.AppGet, AppsOverview: go.AppsOverview };
    go.AppGet = async (target, name) => {
      const value = await real.AppGet(target, "hello");
      if (target !== "fake@test") return value;
      if (name === "hello") value.app.spec.previews = { branches: "feature/*", domain: "preview.example.com", env_keys: ["MODE"] };
      if (name === "hello-pre1") { Object.assign(value.app.spec, { app_id: name, git_branch: "feature/new-menu", preview_of: "hello", preview_branch: "feature/new-menu" }); value.releases.forEach(r => { r.app_id = name; }); }
      return value;
    };
    go.AppsOverview = async (target) => {
      const value = await real.AppsOverview(target);
      if (target === "fake@test") value.apps.push({ ...value.apps[0], name: "hello-pre1", domain: "hello-feature-new-menu.preview.example.com", branch: "feature/new-menu", previewOf: "hello", previewBranch: "feature/new-menu", sleepAfter: 30 });
      return value;
    }; })()`);
  try {
    await click(win, id("sites-refresh"));
    await waitFor(win, `${panel}?.querySelector('${id("preview-row")}')?.textContent.includes("feature/new-menu") && ${panel}.textContent.includes("Not given to previews: EMPTY")`, "the open preview and the missing variable");
    await evaluate(win, `void ${panel}.scrollIntoView({ block: "center" })`);
    await noHorizontalOverflow(win, "previews");
    await screenshot(win, "previews");
    await click(win, id("previews-off"));
    await prepared(win, "app update -previews off hello", "fake");
    await click(win, id("preview-open"));
    await waitFor(win, `${detail}?.dataset.name === "hello-pre1" && ${q(id("preview-of"))}?.textContent.includes("feature/new-menu") && ${q(id("sites-history"))}?.textContent.includes("bbbbbbb")`, "the preview's own page");
    expect(await evaluate<boolean>(win, `!${q(id("auto-deploy"))} && !${q(id("app-previews"))} && !${q(id("sites-settings"))}`), "a preview offers settings the server refuses");
    await evaluate(win, `void ${detail}.scrollIntoView()`);
    await screenshot(win, "preview-app");
  } finally {
    await evaluate(win, "void (Object.assign(window.go.bridge.Bridge, window.realPreviews), delete window.realPreviews)");
  }
  await click(win, id("sites-refresh"));
  await choose(win, test);
}

/** Bakım modu ve hata sayfası (K-220): anahtar ve metinler konsola yazılır, görünüm yazarken değişir. */
async function pages(win: Page) {
  await evaluate(win, `void ${q(id("app-pages"))}.scrollIntoView({ block: "center" })`);
  await screenshot(win, "app-pages");
  await click(win, id("maintenance-switch"));
  await prepared(win, "app update -maintenance hello", "fake");
  await click(win, id("pages-edit-maintenance"));
  expect((await text(win, id("pages-preview"))).includes("Down for maintenance"), "Kadran's own words are missing in the preview");
  await fill(win, id("pages-title-input"), "Back at 18:00");
  await waitFor(win, `${q(id("pages-preview"))}?.textContent.includes("Back at 18:00")`, "the preview follows the title");
  await screenshot(win, "app-pages-dialog");
  await click(win, id("pages-prepare"));
  await prepared(win, "app update -maintenance-title 'Back at 18:00' -maintenance-text= hello", "fake");
  await click(win, id("pages-edit-error"));
  await fill(win, id("pages-text-input"), "no title");
  expect(await evaluate<boolean>(win, `${q(id("pages-prepare"))}.disabled`), "a page without a title can be saved");
  await click(win, id("pages-cancel"));
}

/** Uyuyan uygulama (K-204): "Uyuyor" yazar ve denetim ona istek atmaz; istek onu uyandırırdı. */
async function sleeping(win: Page) {
  const note = q(id("sites-note"));
  await choose(win, test);
  await evaluate(win, `void (window.siteChange = { sleepAfter: 30, asleep: true }, ${q(id("sites-refresh"))}.click())`);
  await waitFor(win, `${note}?.textContent === "Sleeping" && ${q(row(test))}.textContent.includes("Sleeping")`, "a sleeping app");
  await evaluate(win, `void (window.siteCalls.length = 0, window.siteChange = { sleepAfter: 30 }, ${q(id("sites-refresh"))}.click())`);
  await waitFor(win, `${note}?.textContent.includes("so it can sleep")`, "an app that can sleep");
  // Yeni denetim turu en geç 100 ms sonra başlar.
  await evaluate(win, "new Promise(done => setTimeout(() => done(true), 400))");
  expect(await evaluate<boolean>(win, '!window.siteCalls.some(c => (c[0] === "CheckSite" || c[0] === "SiteIcon") && c.includes("fake@test"))'), "a site check keeps the app awake");
  const choice = id("sleep-after");
  await evaluate(win, `void ${q(id("app-sleep"))}.scrollIntoView({ block: "center" })`);
  await screenshot(win, "app-sleep");
  await evaluate(win, `(() => { const el = ${q(choice)}; el.value = "30"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
  await prepared(win, "app update -sleep-after 30m hello", "fake");
  const limit = id("rate-limit");
  await evaluate(win, `void ${q(id("app-limit"))}.scrollIntoView({ block: "center" })`);
  await screenshot(win, "app-limit");
  await evaluate(win, `(() => { const el = ${q(limit)}; el.value = "120"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
  await prepared(win, "app update -rate-limit 120 hello", "fake");
  await pages(win);
  await click(win, id("uninstall-keep"));
  await prepared(win, "app delete -live -services hello", "fake");
  await click(win, id("uninstall-delete"));
  await prepared(win, "app delete -live -services -skip-backup hello", "fake");
  await click(win, id("cleanup-check"));
  await prepared(win, "prune -dry-run hello", "fake");
  await click(win, id("cleanup-run"));
  await prepared(win, "prune hello", "fake");
  await evaluate(win, `void (window.siteChange = null, ${q(id("sites-refresh"))}.click())`);
  await waitFor(win, `${q(id("sites-status"))}?.textContent.includes("24 ms")`, "an ordinary app is checked again");
}

/** Canlı tarifi eski olan mağaza uygulaması güncellemeyi önerir; kendi deposundan kurulan önermez. */
async function storeUpdate(win: Page) {
  expect(await evaluate<boolean>(win, `!${q(id("store-update"))}`), "an app from its own repository offers a store update");
  await evaluate(win, `void (() => { const go = window.go.bridge.Bridge; const real = go.AppGet; go.AppGet = async (...args) => {
    const value = await real(...args);
    if (args[1] === "hello") Object.assign(value.app.spec, { git_owner: "erkanrzgc", git_repo: "kadran", git_branch: "catalog", dockerfile_path: "n8n/Dockerfile" });
    return value; }; window.realAppGet = real; })()`);
  try {
    await click(win, id("sites-refresh"));
    await waitFor(win, q(id("store-update")), "store update");
    await screenshot(win, "store-update");
    await click(win, id("store-upgrade"));
    await prepared(win, "app upgrade hello", "fake");
  } finally {
    await evaluate(win, "void (window.go.bridge.Bridge.AppGet = window.realAppGet, delete window.realAppGet)");
  }
  await click(win, id("sites-refresh"));
  await waitFor(win, `${q(id("deploy-commands"))} && !${q(id("store-update"))}`, "the app from its own repository again");
}

async function serverActions(win: Page, theme: string) {
  await choose(win, test);
  await waitFor(win, `${q(id("sites-status"))}?.textContent.includes("24 ms")`, "site answer time");
  await called(win, "CheckSite", "fake@test", "hello", "hello.example.org");
  await called(win, "AppGet", "fake@test", "hello");
  await waitFor(win, `${q(id("sites-live"))}?.textContent.includes("bbbbbbb") &&
    ${q(id("sites-last"))}?.textContent.includes("eeeeeee") && ${detail}.textContent.includes("Postgres")`, "live versus failed");
  await noHorizontalOverflow(win, "Applications " + theme);
  await screenshot(win, "applications-" + theme);
  await waitFor(win, `${q(row(test))}?.textContent.includes("Auto on") && ${q(id("auto-deploy"))}?.textContent.includes("On · main")`, "automatic deploy status");
  await choose(win, test, "draft");
  await waitFor(win, `${q(id("auto-deploy"))}?.textContent.includes("Anyone who can push to main")`, "push warning on Applications");
  await click(win, id("app-auto-deploy"));
  await prepared(win, "app auto-deploy on draft", "fake");
  await choose(win, test);
  await waitFor(win, `${q(id("auto-deploy"))}?.textContent.includes("On · main")`, "back to running application");
  await click(win, id("app-auto-deploy"));
  await prepared(win, "app auto-deploy off hello", "fake");
  await jobsAndFolders(win);
  await storeUpdate(win);
  await sleeping(win);
  await branchPreviews(win);
  await click(win, id("sites-open"));
  await called(win, "OpenApp", "fake@test", "hello", "hello.example.org");
  await click(win, id("sites-logs"));
  await called(win, "AppLogs", "fake@test", "hello", 100);
  await waitFor(win, `${q(id("app-logs"))}?.textContent.includes("Serving traffic")`, "application logs");
  await click(win, id("logs-refresh"));
  await waitFor(win, 'window.siteCalls.filter(c => c[0] === "AppLogs").length === 2', "refresh logs");
  await click(win, id("sites-deploy"));
  await waitFor(win, q(id("operation-cancel")), "cancel deployment");
  // Liste arkada yenilenirken açık onay kutusu ve yazılan ad kaybolmaz; geçmiş yeniden okunur.
  await fill(win, id("operation-confirmation"), "hel");
  await evaluate(win, `void (window.siteCalls.length = 0, ${q(id("sites-refresh"))}.click())`);
  await called(win, "AppsOverview", "fake@test");
  await called(win, "AppGet", "fake@test", "hello");
  await waitFor(win, `${q(id("sites-live"))}?.textContent.includes("bbbbbbb")`, "history after a refresh");
  expect(await evaluate<boolean>(win, `${q(id("operation-confirmation"))}?.value === "hel"`), "a refresh closed the open dialog");
  await click(win, id("operation-cancel"));
  expect(await evaluate<boolean>(win, '!window.siteCalls.some(c => c[0] === "AppDeploy")'), "cancel sent deployment");
  await staleConfirmation(win);
  for (const kind of ["deploy", "rollback"]) {
    await click(win, id("sites-" + kind));
    await waitFor(win, q(id("operation-confirmation")), kind + " dialog");
    await fill(win, id("operation-confirmation"), "hello");
    await click(win, id("operation-submit"));
    const deploy = kind === "deploy";
    await called(win, deploy ? "AppDeploy" : "AppRollback", "fake@test", "hello", deploy ? "main" : "hello");
    await waitFor(win, `${q(id("sites-result"))}?.textContent.includes("${deploy ? "Cancelled" : "Rollback completed"}")`, kind);
    await choose(win, test);
  }
  await click(win, id("sites-settings"));
  await waitFor(win, `${q(id("app-tab-configuration"))}?.getAttribute("aria-current") === "page" && ${q(id("tab-fake@test"))}?.classList.contains("is-on")`, "Settings opens the settings of that application");
  expect((await evaluate<string>(win, "document.querySelector('main').textContent")).includes("hello"), "another application opened");
  // İstek bir kez geçerli: aynı sayfa sonra listeyle açılır. Uygulama açıkken bölümler yolun üstünde.
  await click(win, id("crumb-server"));
  await waitFor(win, `${q(id("nav-status"))}?.getAttribute("aria-current") === "page"`, "the path leads back to the server");
  await click(win, id("nav-apps"));
  await waitFor(win, `${q(id("app-card-hello"))} && !${q(id("app-tab-configuration"))}`, "the server's list on the next visit");
}

/** Saklanan liste silinince sayfalardaki kopyası da gider. */
async function forgotten(win: Page) {
  await click(win, id("nav-settings"));
  await click(win, id("settings-security"));
  await waitFor(win, `${q(id("stored-clear"))} && !${q(id("stored-clear"))}.disabled`, "stored list settings");
  await click(win, id("stored-clear"));
  await waitFor(win, `${q(id("toast"))}?.textContent.includes("stored list is deleted")`, "stored list cleared");
  await click(win, id("rail-apps"));
  await waitFor(win, `${q(row(test))} && !${q(row(locked))}`, "a deleted list left its rows on the page");
  await click(win, id("rail-alarms"));
  await waitFor(win, q(id("screen-fleet-alarms")), "alarms page");
  expect(await evaluate<boolean>(win, `!${q(id("fleet-alarm-stored"))}`), "a deleted list left its alarms on the page");
  await click(win, id("rail-apps"));
  await click(win, id("sites-refresh"));
  await waitFor(win, q(row(locked)), "stored rows after the next read");
}

async function login(win: Page, button: string) {
  const input = id("console-input");
  await click(win, id(button));
  await waitFor(win, `${q(input)}?.value === "login" && ${q(id("console-prompt"))}?.textContent.includes("totp ›")`, "sign in " + button);
  await fill(win, input, "");
  await click(win, id("console-close"));
}

async function stored(win: Page, theme: string) {
  await click(win, id("rail-apps"));
  await waitFor(win, q(id("login-fake@totp")), "sign-in notice");
  await login(win, "login-fake@totp");
  await choose(win, locked);
  expect(await evaluate<boolean>(win, `!${q(id("auto-deploy"))}`), "stored application offers automatic deploys");
  await waitFor(win, `${detail}.textContent.includes("Seen 2 hours ago") && ${detail}.textContent.includes("Redis")`, "stored data");
  for (const kind of ["deploy", "rollback", "logs", "settings"]) await login(win, "sites-" + kind);
  expect(await evaluate<boolean>(win, `!window.siteCalls.some(([method, target]) => target === "fake@totp" &&
    ["AppGet","AppDeploy","AppRollback","AppLogs"].includes(method))`), "locked actions contacted server");
  await evaluate(win, "window.sitesDown = true");
  await click(win, id("sites-refresh"));
  await waitFor(win, q(id("sites-offline")), "refresh and all sites offline");
  await evaluate(win, "window.sitesDown = false");
  await win.resize(760, 520);
  await waitFor(win, "Math.abs(innerWidth - 760) <= 1", "narrow applications");
  // Pencere daralır daralmaz arayüz hâlâ geniş olabilir; o anda seçilen satır ayrı sayfada açılmaz.
  await waitFor(win, `Boolean(${q(id("sites-back"))}) || !${detail}`, "the narrow layout");
  if (await evaluate<boolean>(win, `Boolean(${q(id("sites-back"))})`)) await click(win, id("sites-back"));
  await noHorizontalOverflow(win, "Applications list narrow");
  await choose(win, test);
  await noHorizontalOverflow(win, "Applications details narrow");
  await screenshot(win, "applications-narrow-" + theme);
  await click(win, id("sites-back"));
  await waitFor(win, `document.activeElement === ${q(row(test))} && !${detail}`, "back to selected application");
  await win.resize(1280, 820);
  await waitFor(win, "innerWidth >= 1050", "wide applications");
}

async function filters(win: Page) {
  const select = q(id("sites-place"));
  await evaluate(win, `(() => { ${select}.value = "${test}"; ${select}.dispatchEvent(new Event("change", { bubbles: true })); })()`);
  await waitFor(win, 'document.querySelectorAll(".sites-row").length === 2', "place filter");
  await evaluate(win, `(() => {
    const first = document.querySelector(".sites-row");
    first.focus();
    first.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
  })()`);
  await waitFor(win, `document.activeElement === document.querySelectorAll(".sites-row")[1] &&
    ${detail}?.dataset.name === document.activeElement.dataset.name`, "keyboard selection");
  await fill(win, id("sites-search"), "hello.example.org");
  await waitFor(win, `document.querySelectorAll(".sites-row").length === 1 && ${q(row(test))}`, "address filter");
  await fill(win, id("sites-search"), "no-such-site-xyz");
  await waitFor(win, q(id("sites-servers")), "no results");
  await click(win, id("sites-servers"));
  await waitFor(win, q(id("screen-servers")), "servers button");
}

async function platforms(win: Page) {
  for (const vercel of [true, false]) {
    await click(win, id("rail-apps"));
    await choose(win, vercel ? "vercel" : "railway", vercel ? "demo.site" : "web");
    expect(await evaluate<boolean>(win, `!${q(id("auto-deploy"))}`), "platform offers automatic deploys");
    await click(win, id("sites-open"));
    await called(win, vercel ? "OpenVercel" : "OpenRailway", vercel ? "demo.site" : "shop/production/web");
    await click(win, id("sites-platform"));
    await waitFor(win, q(id(vercel ? "vc-refresh" : "rw-refresh")), "platform page");
  }
}

export async function applicationsJourney(win: Page, theme: string) {
  const narrow = await evaluate<boolean>(win, "innerWidth < 1050");
  if (narrow) {
    await win.resize(1280, 820);
    await waitFor(win, "innerWidth >= 1050", "wide applications");
  }
  await installSites(win);
  try {
    await click(win, id("rail-apps"));
    // Liste açılışta okundu; sahte köprüyle yeniden okunsun.
    await waitFor(win, q(id("sites-refresh")), "applications page");
    await click(win, id("sites-refresh"));
    await lateHistory(win);
    await icons(win);
    await serverActions(win, theme);
    await stored(win, theme);
    await forgotten(win);
    await filters(win);
    await platforms(win);
    await click(win, id("nav-settings"));
    await waitFor(win, q(id("screen-settings")), "settings after applications");
  } finally {
    await evaluate(win, "(() => { window.releaseSite?.(); delete window.releaseSite; delete window.holdSite; window.restoreSites(); delete window.sitesDown; })()");
    if (narrow) {
      await win.resize(760, 520);
      await waitFor(win, "Math.abs(innerWidth - 760) <= 1", "restore narrow window");
    }
  }
}
