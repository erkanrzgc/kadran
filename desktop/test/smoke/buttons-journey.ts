import { BRANDS } from "../../src/renderer/lib/brands.ts";
import { click, clickCalls, evaluate, expect, fill, id, openServer, pickProvider, prepared, q, screenshot, text, waitFor, withStubs, type Page } from "./page.ts";

const current = (name: string) => `${q(id(name))}?.getAttribute("aria-current") === "page"`;
const checked = (name: string) => `${q(id(name))}?.getAttribute("aria-checked") === "true"`;
const flag = (win: Page, name: string, value: boolean) => evaluate(win, `void (window.${name} = ${value})`);
const count = (win: Page, method: string) => evaluate<number>(win, `window.calls.filter((c) => c[0] === "${method}").length`);

/**
 * Pencere yeniden görünmüş gibi: filo o an okunur, bir dakikalık yoklama beklenmez.
 * O sırada süren bir okuma varsa istek ona katılır ve eski cevabı alır; bu yüzden saniyede bir yinelenir.
 */
const readUntil = (win: Page, expr: string, label: string) =>
  waitFor(win, `(${expr}) || (Date.now() - (window.askedAt ?? 0) > 1000 && (window.askedAt = Date.now(), document.dispatchEvent(new Event("visibilitychange")), false))`, label);

/** Sunucunun kendi sayfaları: Refresh gerçekten yeniden okur, bağlantılar doğru yere gider. */
async function serverPages(win: Page) {
  await withStubs(win, `{ AlarmsList: null, AppsList: null, AuditList: null, BackupsList: null, UpdateServer: null, AppCreate: null, CopyText: () => () => null,
    Status: (real) => (...args) => { if (window.locked && args[0] === "fake@test") throw new Error("sign in first: kadran login fake"); return real(...args); },
    AppGet: (real) => (...args) => { if (window.failApp) throw new Error("lost the connection"); return real(...args); } }`, async () => {
    await openServer(win, "fake@test");
    await waitFor(win, `/^Applications[1-9]/.test(${q(id("nav-apps"))}?.textContent) && ${q(id("nav-alarms"))}.textContent === "Alarms2"`, "counts in the server tabs");
    await click(win, id("nav-status"));
    await waitFor(win, `${q(id("server-side"))}?.textContent.includes("Version") && ${q(`${id("server-side")} [data-meter="memory"][aria-valuenow]`)}`, "load and details beside the status page");
    // Sağ sütun sekmeleri yinelemez (K-191); yol sunucu listesine döner.
    expect(await evaluate<boolean>(win, `${q(id("server-side"))}.querySelectorAll("button, a").length === 0`), "the side column repeats the tabs");
    await click(win, id("crumb-servers"));
    await waitFor(win, q(id("screen-servers")), "the path leads to the server list");
    await openServer(win, "fake@test");
    await click(win, id("nav-status"));
    expect(await evaluate<boolean>(win, `${q(`${id("nav-github")} path`)}.getAttribute("d") === ${JSON.stringify(BRANDS.github)}`), "the GitHub page has no GitHub logo in the tabs");
    // Sayfa açıkken oturum bitti: ölçerlerin yerinde giriş düğmesi, girince ölçerler geri gelir.
    await flag(win, "locked", true);
    await readUntil(win, q(id("server-login")), "sign-in button when the session ends");
    await click(win, id("server-login"));
    await waitFor(win, `${q(id("console-input"))}?.value === "login"`, "sign in from the server page");
    await fill(win, id("console-input"), "");
    await click(win, id("console-close"));
    await flag(win, "locked", false);
    await readUntil(win, q(`${id("server-side")} [data-meter="memory"]`), "details after the sign-in");
    await click(win, id("nav-status"));
    await waitFor(win, `${q(id("server-edit"))}?.disabled === false`, "status page");
    await click(win, id("server-edit"));
    await waitFor(win, `${q(id("server-name"))}?.value === "fake"`, "edit opens this server");
    await click(win, id("server-cancel"));
    await waitFor(win, `!${q(id("server-dialog"))}`, "Cancel closes the server dialog");
    expect((await count(win, "UpdateServer")) === 0, "Cancel saved the server");
    for (const [button, line] of [["show", "leftovers list"], ["clean", "leftovers remove -all"], ["keep", "uninstall -keep-data"], ["delete", "uninstall -delete-data"]] as const) {
      await click(win, id(`removal-${button}`));
      await prepared(win, line, "fake");
    }
    await evaluate(win, `void ${q(id("server-removal"))}.scrollIntoView({ block: "center" })`);
    await screenshot(win, "server-removal");
    await click(win, id("see-all"));
    await waitFor(win, current("nav-audit"), "See all opens the audit page");
    await clickCalls(win, id("audit-refresh"), "AuditList", "fake@test");
    const records = `document.querySelectorAll('${id("audit-full")} ${id("audit-row")}').length`;
    await click(win, id("range-200"));
    await waitFor(win, `${checked("range-200")} && ${records} === 200`, "the last 200 records");
    const copy = `${id("audit-full")} [data-testid^="audit-copy-"]`;
    await waitFor(win, q(copy), "an audit record with a key");
    await click(win, copy);
    await waitFor(win, `window.calls.some((c) => c[0] === "CopyText" && c[1].startsWith("SHA256:")) && ${q(copy)}.textContent.includes("Copied")`, "the whole key fingerprint is copied");

    await click(win, id("nav-alarms"));
    await waitFor(win, q(id("alarm-row")), "alarms page");
    await clickCalls(win, id("alarms-refresh"), "AlarmsList", "fake@test");
    await click(win, id("nav-backups"));
    await waitFor(win, q(id("backup-row")), "backups page");
    await clickCalls(win, id("backup-refresh"), "BackupsList", "fake@test");

    await click(win, id("nav-apps"));
    await waitFor(win, q(id("app-card-hello")), "applications of the server");
    await clickCalls(win, id("apps-refresh"), "AppsList", "fake@test");
    await waitFor(win, q(id("app-card-hello")), "applications after refresh");
    await click(win, id("app-card-hello"));
    await waitFor(win, q(id("app-active-release")), "application page");
    await clickCalls(win, id("app-detail-refresh"), "AppGet", "fake@test", "hello");
    await flag(win, "failApp", true);
    await click(win, id("app-detail-refresh"));
    await waitFor(win, `${q(id("app-detail-error"))}?.textContent.includes("lost the connection")`, "read failure");
    await flag(win, "failApp", false);
    await click(win, id("app-detail-retry"));
    await waitFor(win, `!${q(id("app-detail-error"))} && ${q(id("app-active-release"))}`, "Try again reads the application");

    // Karttaki artı, formu o sunucuda açar; Cancel hiçbir şey oluşturmaz.
    await click(win, id("rail-servers"));
    await click(win, id("card-new-fake@test"));
    await waitFor(win, `${q(id("app-form"))} && ${q(id("tab-fake@test"))}?.classList.contains("is-on")`, "New application from the card");
    await fill(win, id("app-appId"), "never");
    await click(win, id("app-form-cancel"));
    await waitFor(win, `!${q(id("app-form"))}`, "Cancel closes the form");
    expect((await count(win, "AppCreate")) === 0, "Cancel created an application");
  });
}

/** Birleşik listelerin satırları ve sekmeler. */
async function lists(win: Page) {
  await click(win, id("rail-alarms"));
  await waitFor(win, q(id("fleet-alarm-server")), "alarm rows");
  await waitFor(win, `getComputedStyle(${q(id("rail-alarms"))}).backgroundColor !== getComputedStyle(${q(id("rail-audit"))}).backgroundColor`, "the open page is lit in the menu");
  await click(win, id("fleet-alarm-server"));
  await waitFor(win, current("nav-alarms"), "an alarm opens the server's alarms");
  await click(win, id("rail-audit"));
  await waitFor(win, q(id("operation-server")), "audit rows");
  await click(win, id("operation-server"));
  await waitFor(win, current("nav-audit"), "an operation opens the server's audit");
  await openServer(win, "fake@root");
  await click(win, id("tab-open-fake@test"));
  await waitFor(win, `${q(id("tab-fake@test"))}?.classList.contains("is-on")`, "a tab switches the server");
}

/** Bağlı GitHub: yönetim bağlantıları, kesme penceresinden vazgeçme, yeniden bağlanma. */
async function github(win: Page) {
  const connected = JSON.stringify({ connection: { state: "STATE_CONNECTED", login: "octo", reconnect_required: true, install_url: "https://github.com/apps/kadran/installations/new", installations: [] } });
  const pending = JSON.stringify({ connection: { state: "STATE_PENDING", pending: { user_code: "WDJB-MJHT", verification_uri: "https://github.com/login/device", expires_at: "2099-01-01T00:00:00Z" } } });
  await withStubs(win, `{ GitHubStatus: () => () => window.gitHubPending ? ${pending} : ${connected}, GitHubConnect: () => () => { window.gitHubPending = true; return { prompt: ${pending}.connection.pending }; },
    GitHubDisconnect: null, OpenGitHub: () => () => null, CopyText: () => () => null }`, async () => {
    await click(win, id("nav-github"));
    await waitFor(win, `${q(id("github-refresh"))}?.disabled === false`, "GitHub page");
    await clickCalls(win, id("github-refresh"), "GitHubStatus", "fake@test");
    await waitFor(win, q(id("github-connected")), "connected GitHub");
    await clickCalls(win, id("github-open-install"), "OpenGitHub", "https://github.com/apps/kadran/installations/new");
    await clickCalls(win, id("github-manage-installations"), "OpenGitHub", "https://github.com/settings/installations");
    await clickCalls(win, id("github-manage-authorizations"), "OpenGitHub", "https://github.com/settings/apps/authorizations");
    await click(win, id("github-disconnect"));
    await waitFor(win, q(id("github-disconnect-dialog")), "disconnect dialog");
    await click(win, id("github-disconnect-cancel"));
    await waitFor(win, `!${q(id("github-disconnect-dialog"))} && ${q(id("github-connected"))}`, "Cancel keeps the connection");
    expect((await count(win, "GitHubDisconnect")) === 0, "Cancel disconnected GitHub");
    await clickCalls(win, id("github-reconnect-button"), "GitHubConnect", "fake@test");
    await waitFor(win, q(id("github-open-device")), "a new code after Reconnect");
    await clickCalls(win, id("github-open-device"), "OpenGitHub", "https://github.com/login/device");
    await clickCalls(win, id("github-copy"), "CopyText", "WDJB-MJHT");
    await evaluate(win, "void (delete window.gitHubPending)");
  });
}

/** Yeni sunucu: adresten kurulum satırı çıkar, kopyalanır, bitince istemci hesabıyla bağlanılır. */
async function connectMachine(win: Page) {
  const step = (n: number) => `${id("connect-steps")} li:nth-child(${n}) ${id("command-copy")}`;
  await withStubs(win, "{ CopyText: () => () => null, AddServer: () => () => { throw new Error(\"no route to host\"); } }", async () => {
    await click(win, id("rail-servers"));
    await click(win, id("server-add"));
    await waitFor(win, `document.activeElement === ${q(id("connect-address"))} && ${q(id("connect"))}.disabled`, "nothing to connect to yet");
    await fill(win, id("connect-address"), "root@srv; calc");
    await waitFor(win, `${q(id("connect-wait"))}?.textContent.includes("not an address") && ${q(id("connect"))}.disabled`, "no command from something that is not an address");
    await fill(win, id("connect-address"), "ssh ubuntu@203.0.113.8");
    await waitFor(win, `${q(id("connect-sudo"))}?.textContent.includes("ubuntu")`, "sudo note for another account");
    await screenshot(win, "connect-machine");
    await clickCalls(win, step(1), "CopyText", "irm https://raw.githubusercontent.com/erkanrzgc/kadran/main/scripts/get-kadran.ps1 | iex");
    await clickCalls(win, step(2), "CopyText", "kadran bootstrap -sudo ubuntu@203.0.113.8");
    await click(win, id("connect"));
    await waitFor(win, `window.calls.some((c) => c[0] === "AddServer" && c[1].target === "kadran-client@203.0.113.8" && c[1].name === "203.0.113.8")`, "connects as the client account");
    await waitFor(win, `${q(id("server-error"))}?.textContent.includes("no route to host")`, "the reason stays in the dialog");
    await click(win, id("connect-existing"));
    await waitFor(win, `${q(id("target-input"))} && !${q(id("connect-steps"))}`, "a server that already has Kadran needs no steps");
    await click(win, id("connect-new"));
    await waitFor(win, `${q(id("connect-address"))}?.value === "ssh ubuntu@203.0.113.8"`, "the typed address is kept");
    await click(win, id("server-cancel"));
  });
}

async function platforms(win: Page) {
  await withStubs(win, "{ OpenVercel: () => () => null, OpenRailway: () => () => null, RailwayLogs: null, RailwayServices: null }", async () => {
    await click(win, id("rail-servers"));
    await waitFor(win, q(id("open-vercel")), "Vercel card");
    await click(win, id("open-vercel"));
    await waitFor(win, q(id("vc-address")), "Vercel address");
    await clickCalls(win, id("vc-address"), "OpenVercel", "demo.site");
    await clickCalls(win, id("vc-open"), "OpenVercel", "demo.site");
    await click(win, id("rail-servers"));
    await click(win, id("open-railway"));
    await waitFor(win, q(id("rw-address")), "Railway address");
    await clickCalls(win, id("rw-address"), "OpenRailway");
    await clickCalls(win, id("rw-open"), "OpenRailway");
    await click(win, id("rw-open-logs"));
    await waitFor(win, q(id("rw-reload-logs")), "Railway logs");
    await clickCalls(win, id("rw-reload-logs"), "RailwayLogs");
    await clickCalls(win, id("rw-refresh"), "RailwayServices");
    await waitFor(win, q(id("rw-address")), "Railway after refresh");
  });
}

async function settings(win: Page) {
  await click(win, id("nav-settings"));
  await click(win, id("settings-security"));
  await waitFor(win, q(id("security-login-fake@totp")), "locked server in Security");
  await click(win, id("security-login-fake@totp"));
  await prepared(win, "login", "totp");
  await withStubs(win, "{ RemoveServer: null }", async () => {
    await click(win, id("settings-servers"));
    await waitFor(win, q(id("remove-fake@totp-new")), "saved servers");
    await clickCalls(win, id("remove-fake@totp-new"), "RemoveServer", "fake@totp-new");
    await waitFor(win, `!${q(id("remove-fake@totp-new"))} && ${q(id("remove-fake@totp"))}`, "only the chosen server is removed");
  });
  await click(win, id("settings-console"));
  await waitFor(win, checked("console-admin-off"), "administrator commands start off");
  await click(win, id("console-admin-on"));
  await waitFor(win, checked("console-admin-on"), "administrator commands on");
  await click(win, id("console-admin-off"));
  await waitFor(win, checked("console-admin-off"), "administrator commands off again");
  await click(win, id("settings-notifications"));
  await click(win, id("notifications-off"));
  await waitFor(win, checked("notifications-off"), "notifications off before reset");
  await click(win, id("settings-appearance"));
  await click(win, id("theme-dark"));
  await waitFor(win, `document.documentElement.dataset.theme === "dark"`, "dark before reset");
  await click(win, id("reset"));
  await waitFor(win, `document.documentElement.dataset.theme === "light"`, "Reset brings the default theme back");
  await click(win, id("settings-notifications"));
  await waitFor(win, checked("notifications-off"), "Reset does not turn notifications back on");
  await click(win, id("notifications-on"));
  await click(win, id("settings-appearance"));
  await click(win, id("lang-en"));
  await waitFor(win, `${q(id("nav-settings"))}?.textContent === "Settings"`, "English after reset");
}

async function windowButtons(win: Page) {
  await withStubs(win, "{ WindowControl: () => () => null }", async () => {
    for (const action of ["minimize", "maximize", "close"]) await clickCalls(win, id(`window-${action}`), "WindowControl", action);
  });
}

/** Çizim hatası boş pencere bırakmaz; araç kurulu değilken platform nasıl kurulacağını söyler. */
async function crashAndSetup(win: Page) {
  await withStubs(win, `{ AppsOverview: (real) => (...args) => window.breakApps ? { apps: [null] } : real(...args),
    VercelInstalled: (real) => (...args) => window.noVercel ? false : real(...args), CopyText: () => () => null }`, async () => {
    const before = await evaluate<number>(win, "window.__smokeProblems.length");
    await flag(win, "noVercel", true);
    await flag(win, "breakApps", true);
    await click(win, id("rail-apps"));
    await click(win, id("sites-refresh"));
    await waitFor(win, q(id("crashed")), "the crash is shown");
    await screenshot(win, "crashed");
    await flag(win, "breakApps", false);
    await click(win, id("crash-retry"));
    await waitFor(win, `${q(id("screen-overview"))} && !${q(id("crashed"))}`, "Try again starts the page again");
    // Beklenen hata: React bunu konsola yazar; yalnız o sayılmasın.
    await evaluate(win, `void (window.__smokeProblems.length = ${before})`);

    await click(win, id("rail-servers"));
    await waitFor(win, `${q(id("card-railway"))} && !${q(id("card-vercel"))}`, "no Vercel card without its tool");
    await click(win, id("server-add"));
    await pickProvider(win, "vercel");
    await waitFor(win, q(id("platform-check")), "Vercel setup steps");
    await clickCalls(win, id("command-copy"), "CopyText");
    await click(win, id("platform-check"));
    await waitFor(win, `${q(id("setup-vercel"))}?.querySelector('[role="alert"]')`, "the tool is still missing");
    await flag(win, "noVercel", false);
    await click(win, id("platform-check"));
    await waitFor(win, q(id("platform-open")), "Check again finds the tool");
    await click(win, id("platform-cancel"));
    await waitFor(win, `!${q(id("server-dialog"))} && ${q(id("card-vercel"))}`, "Cancel closes the setup; the card is there");
  });
}

/** Öteki yolculukların basmadığı düğmeler: beklenen sonuç, hata ve vazgeçme. Geniş pencerede koşar. */
export async function buttonsJourney(win: Page): Promise<void> {
  await settings(win);
  await serverPages(win);
  await lists(win);
  await github(win);
  await connectMachine(win);
  await platforms(win);
  await windowButtons(win);
  await crashAndSetup(win);
  expect((await text(win, id("rail-version"))).length > 1, "the version is missing after the restart");
}
