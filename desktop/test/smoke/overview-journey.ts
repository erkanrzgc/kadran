import { installSites } from "./applications-journey.ts";
import { click, evaluate, expect, fill, noHorizontalOverflow, prepared, q, screenshot, text, waitFor, type Page } from "./page.ts";

const id = (name: string) => `[data-testid="${name}"]`;
const page = (win: Page, name: string) => waitFor(win, q(id(`screen-${name}`)), `screen ${name}`);
const count = (selector: string) => `document.querySelectorAll('${selector}').length`;
const called = (win: Page, method: string, ...args: string[]) =>
  waitFor(win, `window.siteCalls.some((c) => JSON.stringify(c) === ${JSON.stringify(JSON.stringify([method, ...args]))})`, `${method} ${args.join(" ")}`);

/** Yenile düğmesi gerçekten yeni bir okuma başlatır; eski içerik kanıt sayılmaz. */
async function refreshes(win: Page, button: string, method: string) {
  await evaluate(win, "void (window.siteCalls.length = 0)");
  await click(win, id(button));
  await waitFor(win, `window.siteCalls.some(([name]) => name === "${method}")`, `${button} reads again (${method})`);
}

async function home(win: Page) {
  await click(win, id("rail-overview"));
  await page(win, "overview");
}

/** Karolar ve "View all" düğmeleri kendi sayfasına gider. */
async function links(win: Page) {
  for (const [button, screen] of [
    ["overview-apps", "fleet-apps"], ["overview-deployments", "deployments"], ["overview-alarms", "fleet-alarms"], ["overview-servers", "servers"],
    ["overview-traffic", "traffic"], ["overview-domains", "domains"], ["overview-more-traffic", "traffic"], ["overview-more-apps", "fleet-apps"], ["overview-more-audit", "fleet-audit"],
    ["overview-more-servers", "servers"], ["overview-more-deployments", "deployments"], ["overview-more-domains", "domains"], ["overview-more-backups", "fleet-backups"],
  ] as const) {
    await home(win);
    await click(win, id(button));
    await page(win, screen);
  }
}

/** Site ve sunucu satırları kendi sayfasını açar; kilitli sunucu giriş ister. */
async function rows(win: Page) {
  await home(win);
  await waitFor(win, `${q(`${id("overview-domains")} strong`)}?.textContent === "24"`, "the median answer time");
  // Sorunlu olan önce: tabloda hangi satır üstteyse o açılmalı.
  const first = await evaluate<{ name: string; place: string }>(win, `({ ...${q(id("overview-site"))}.dataset })`);
  await click(win, `${id("overview-site")} ${id("overview-site-open")}`);
  await waitFor(win, `${q(id("sites-detail"))}?.dataset.name === ${JSON.stringify(first.name)} && ${q(id("sites-detail"))}.dataset.place === ${JSON.stringify(first.place)}`, "a site row opens its own application");
  // Sunucu en son açık kalan sayfasıyla gelir; platformların sayfası tektir.
  for (const [button, opened] of [
    ["overview-open-fake@test", `${q(".server-head .server-name")}?.textContent === "fake"`], ["overview-open-vercel", q(".vc-grid")], ["overview-open-railway", q(id("screen-railway"))],
  ] as const) {
    await home(win);
    await click(win, id(button));
    await waitFor(win, opened, `${button} opens its page`);
  }
  await home(win);
  await click(win, id("overview-login-fake@totp"));
  await waitFor(win, `${q(id("console-input"))}?.value === "login"`, "sign in from the server list");
  await fill(win, id("console-input"), "");
  await click(win, id("console-close"));
}

async function overview(win: Page, theme: string) {
  await home(win);
  await refreshes(win, "overview-refresh", "AppsOverview");
  await called(win, "CheckSite", "fake@test", "hello", "hello.example.org");
  await waitFor(win, `${q(id("overview-certificate"))}?.textContent.includes("60 days left")`, "certificate on the overview");
  await waitFor(win, `${q(id("overview-backup-fake@test"))}?.textContent.includes("KiB")`, "last backup on the overview");
  await waitFor(win, `${q(id("overview-backup-fake@totp"))}?.textContent.includes("sign-in required")`, "a locked server says why it has no backup");
  await waitFor(win, `${count(".panel .dep-row")} === 4`, "recent deployments");
  // Uzun liste kısa başlar; düğme hepsini açar, sonra yine kısaltır.
  const lines = `${q(id("overview-needs"))}.querySelectorAll(".dot").length`;
  expect(await evaluate<boolean>(win, `${lines} === 5`), "the attention list does not start short");
  await screenshot(win, `overview-${theme}`);
  await click(win, id("overview-needs-all"));
  await waitFor(win, `${lines} > 5`, "the whole attention list");
  const needs = await text(win, id("overview-needs"));
  for (const line of ["the last deployment failed", "totp needs a sign-in", "down cannot be reached", "noalarms: its alarms could not be read"]) expect(needs.includes(line), `attention list lacks "${line}": ${needs}`);
  expect(/^\d+ \/ \d+$/.test(await text(win, `${id("overview-apps")} strong`)), "working / total is missing");
  await noHorizontalOverflow(win, `overview ${theme}`);
  // Giriş isteyen satır giriş komutunu konsola yazar, çalıştırmaz.
  await evaluate(win, `[...document.querySelectorAll('${id("overview-go")}')].find((b) => b.textContent === "Sign in").click()`);
  await waitFor(win, `${q(id("console-input"))}?.value === "login"`, "sign in from the attention list");
  await fill(win, id("console-input"), "");
  await click(win, id("console-close"));
  await click(win, id("overview-needs-all"));
  await waitFor(win, `${lines} === 5`, "the attention list is short again");
  await evaluate(win, `[...document.querySelectorAll('${id("overview-go")}')].find((b) => b.textContent === "Open").click()`);
  await page(win, "fleet-apps");
  await home(win);
  await click(win, id("overview-certificate"));
  await waitFor(win, `${q(id("sites-detail"))}?.dataset.place === "server:fake@test"`, "the certificate opens its application");
}

async function deployments(win: Page, theme: string) {
  await click(win, id("rail-deployments"));
  const rows = id("deployment-row");
  // Önce bilinen son dağıtımlar görünür, geçmişler okundukça eklenir.
  await waitFor(win, `${count(rows)} > 6 && ${q(id("screen-deployments"))}.textContent.includes("ddddddd")`, "older releases of every application");
  await noHorizontalOverflow(win, `deployments ${theme}`);
  await screenshot(win, `deployments-${theme}`);
  await click(win, id("deployments-failed"));
  await waitFor(win, `${count(rows)} > 0 && [...document.querySelectorAll('${rows} .release-state')].every((el) => el.dataset.level === "bad")`, "only failed deployments");
  await click(win, id("deployments-all"));
  await evaluate(win, `(() => { const el = ${q(id("deployments-place"))}; el.value = "vercel"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
  await waitFor(win, `${count(rows)} > 0 && [...document.querySelectorAll('${rows}')].every((el) => el.dataset.place === "vercel")`, "deployments of one place");
  await refreshes(win, "deployments-refresh", "AppsOverview");
  await waitFor(win, `${count(rows)} > 0`, "deployments after refresh");
  await click(win, rows);
  await waitFor(win, `${q(id("sites-detail"))}?.dataset.place === "vercel"`, "a deployment opens its application");
}

async function domains(win: Page, theme: string) {
  await click(win, id("rail-domains"));
  const row = `${id("domain-row")}[data-domain="hello.example.org"]`;
  await waitFor(win, `${q(row)}?.textContent.includes("60 days left") && ${q(row)}.textContent.includes("Points to fake") && ${q(row)}.textContent.includes("24 ms")`, "domain row");
  await waitFor(win, `${q(id("domains-bare"))}?.textContent.includes("draft")`, "applications without a domain");
  await noHorizontalOverflow(win, `domains ${theme}`);
  await screenshot(win, `domains-${theme}`);
  await fill(win, id("domains-search"), "HELLO.example");
  await waitFor(win, `${count(id("domain-row"))} === 1`, "domain search");
  await click(win, `${row} ${id("domain-open")}`);
  await called(win, "OpenApp", "fake@test", "hello", "hello.example.org");
  await fill(win, id("domains-search"), "nothing-like-this");
  await waitFor(win, `${q(id("domains-empty"))}?.textContent.includes("No matches")`, "no matching domain");
  await fill(win, id("domains-search"), "");
  await refreshes(win, "domains-refresh", "AppsOverview");
  await waitFor(win, q(row), "domains after refresh");
  await click(win, `${row} ${id("domain-app")}`);
  await waitFor(win, `${q(id("sites-detail"))}?.dataset.name === "hello"`, "a domain opens its application");
}

async function backups(win: Page, theme: string) {
  await click(win, id("rail-backups"));
  const card = id("backups-fake@test");
  await waitFor(win, `${q(card)}?.textContent.includes("keeps 7")`, "backups of a server");
  await noHorizontalOverflow(win, `backups ${theme}`);
  await screenshot(win, `backups-${theme}`);
  await appBackups(win, theme);
  await click(win, id("backups-login-fake@totp"));
  await waitFor(win, `${q(id("console-input"))}?.value === "login"`, "sign in from the backups page");
  await fill(win, id("console-input"), "");
  await click(win, id("console-close"));
  await refreshes(win, "backups-refresh", "BackupsList");
  await waitFor(win, `${q(card)}?.textContent.includes("keeps 7")`, "backups after refresh");
  await click(win, id("backups-databases-fake@test"));
  await waitFor(win, `${q(id("rail-databases"))}.getAttribute("aria-current") === "page"`, "databases from the backups page");
  await click(win, id("rail-backups"));
  await waitFor(win, `${q(id("backups-open-fake@test"))}?.disabled === false`, "open the server's backups");
  await click(win, id("backups-open-fake@test"));
  await page(win, "backups");
}

/** Uygulama yedekleri: düğmeler komutu konsola yazar; eski sunucu ve okunamayan liste ayrı söylenir. */
async function appBackups(win: Page, theme: string) {
  const section = q(id("app-backups"));
  const card = id("appbackup-fake@test-hello");
  await waitFor(win, `${q(card)}?.textContent.includes("nightly") && ${section}.textContent.includes("Update these servers")`, "application backups");
  expect(await evaluate<boolean>(win, `${q(id("appbackup-fake@test-draft"))}.textContent.includes("Never backed up") && ${q(id("appbackup-fake@test-paused"))}.textContent.includes("Could not read")`), "an unread list looks like no backup");
  await evaluate(win, `void ${section}.scrollIntoView()`);
  await noHorizontalOverflow(win, `application backups ${theme}`);
  await screenshot(win, `app-backups-${theme}`);
  await click(win, `${card} ${id("appbackup-now")}`);
  await prepared(win, "app backup hello", "fake");
  await click(win, `${card} ${id("appbackup-nightly")}`);
  await prepared(win, "app update -daily-backup=false hello", "fake");
  await click(win, `${id("appbackup-fake@test-draft")} ${id("appbackup-nightly")}`);
  await prepared(win, "app update -daily-backup draft", "fake");
  await click(win, `${card} ${id("appbackup-list")}`);
  await click(win, `${card} ${id("appbackup-restore")}`);
  await prepared(win, "app restore hello 20261226T031500Z", "fake");
  await fill(win, id("console-input"), "");
  await click(win, id("console-close"));
}

/** Overview, Deployments, Domains, Backups: her düğme beklenen işi yapıyor mu? Geniş pencerede başlar ve biter. */
export async function overviewJourney(win: Page, theme: string) {
  const narrow = await evaluate<boolean>(win, "innerWidth < 1050");
  if (narrow) {
    await win.resize(1280, 820);
    await waitFor(win, "innerWidth >= 1050", "wide overview");
  }
  await installSites(win);
  try {
    await overview(win, theme);
    await links(win);
    await rows(win);
    await deployments(win, theme);
    await domains(win, theme);
    await backups(win, theme);
    await win.resize(760, 520);
    await waitFor(win, "Math.abs(innerWidth - 760) <= 1", "narrow overview");
    for (const name of ["overview", "deployments", "domains", "backups"]) {
      await click(win, id(`rail-${name}`));
      await page(win, name === "backups" ? "fleet-backups" : name);
      await noHorizontalOverflow(win, `${name} narrow ${theme}`);
    }
    await click(win, id("rail-overview"));
    expect(await evaluate<boolean>(win, `[...document.querySelectorAll(".rail .nav-label")].every((el) => el.scrollWidth <= el.clientWidth)`), "a menu name is cut off in a narrow window");
    await screenshot(win, `overview-narrow-${theme}`);
  } finally {
    await evaluate(win, "window.restoreSites()");
    if (!narrow) {
      await win.resize(1280, 820);
      await waitFor(win, "innerWidth >= 1050", "restore wide window");
    }
  }
  await click(win, id("nav-settings"));
  await page(win, "settings");
}
