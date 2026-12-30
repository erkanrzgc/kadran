import { installSites } from "./applications-journey.ts";
import { click, clickCalls, evaluate, expect, fill, id, noHorizontalOverflow, prepared, q, screenshot, waitFor, withStubs, type Page } from "./page.ts";

const card = id("db-fake@test-hello-db");
const inCard = (name: string) => `${card} ${id(name)}`;

/** Kartın düğmeleri: hepsi komutu konsola yazar, hiçbiri kendisi çalıştırmaz. */
async function actions(win: Page) {
  const more = inCard("db-more");
  await click(win, more);
  await waitFor(win, q(".db-menu"), "More opened");
  await evaluate(win, `${q(more)}.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }))`);
  await waitFor(win, `!${q(".db-menu")} && document.activeElement === ${q(more)}`, "Escape returns focus");
  for (const action of ["upgrade", "delete"]) {
    await click(win, more);
    await click(win, inCard(`db-menu-${action}`));
    await prepared(win, `db ${action} hello`, "fake");
  }
  await click(win, inCard("db-backup"));
  await prepared(win, "db backup hello", "fake");
  await click(win, inCard("db-backups"));
  await waitFor(win, q(inCard("db-restore")), "database backup");
  await noHorizontalOverflow(win, "database backups at 760x520");
  await click(win, inCard("db-restore"));
  await prepared(win, "db restore hello 20261226T223000Z", "fake");
}

async function create(win: Page) {
  await click(win, id("db-new"));
  await waitFor(win, `document.querySelectorAll("dialog select")[2]?.value === "redis"`, "existing engine excluded");
  await click(win, id("db-cancel"));
  await waitFor(win, `!${q("dialog")} && ${q(id("console-input"))}?.value !== "redis create hello"`, "Cancel prepares nothing");
  await click(win, id("db-new"));
  await click(win, id("db-prepare"));
  await prepared(win, "redis create hello", "fake");
}

/** Yarım kalan işler, hiç uygulama olmaması ve Refresh. */
async function states(win: Page) {
  const stub = `{ DatabasesList: (real) => async (target) => {
    if (window.noApps) return { apps: [] };
    const value = await real(target);
    if (target === "fake@test" && window.dbState) value.apps.find((a) => a.id === "hello").db.state = window.dbState;
    return value;
  } }`;
  await withStubs(win, stub, async () => {
    for (const [state, line] of [["creating", "db create hello"], ["deleting", "db delete hello"]] as const) {
      await evaluate(win, `void (window.dbState = "${state}")`);
      await clickCalls(win, id("db-refresh"), "DatabasesList", "fake@test");
      await waitFor(win, `${q(card)}?.textContent.includes("${state === "creating" ? "Resume setup" : "Resume removal"}")`, `${state} database`);
      await click(win, inCard("db-resume"));
      await prepared(win, line, "fake");
    }
    await evaluate(win, "void (delete window.dbState, window.noApps = true)");
    await click(win, id("db-refresh"));
    await waitFor(win, q(id("db-apps")), "no application yet");
    await click(win, id("db-apps"));
    await waitFor(win, q(id("screen-fleet-apps")), "Applications from an empty Databases page");
    await click(win, id("rail-databases"));
    await waitFor(win, q(id("fleet-view-servers")), "empty Databases page");
    await click(win, id("fleet-view-servers"));
    await waitFor(win, q(id("screen-servers")), "Servers from an empty list");
    await evaluate(win, "void (delete window.noApps)");
  });
}

/** Hazır servisler: gerçek logolar, arama, eklenemeyen uygulama ve konsola yazılan komutlar. */
async function services(win: Page, theme: string) {
  const cards = `[...document.querySelectorAll('${id("service-card")}')]`;
  await waitFor(win, `${cards}.length > 30 && ${q(id("services-added"))}?.textContent.includes("MySQL")`, "ready-made services");
  // Ekran dışındaki kart çizilmez, logosu da yüklenmez: önce kartlara, görüntü için bölümün başına.
  await evaluate(win, `void ${cards}[0].scrollIntoView()`);
  await waitFor(win, `${cards}.slice(0, 4).every((el) => el.querySelector("img")?.naturalWidth === 96)`, "real service logos");
  await evaluate(win, `void ${q(id("services"))}.scrollIntoView()`);
  await noHorizontalOverflow(win, `services ${theme}`);
  await screenshot(win, `services-${theme}`);
  await fill(win, id("services-search"), "zzz-no-such-service");
  await waitFor(win, q(id("services-empty")), "no matching service");
  await fill(win, id("services-search"), "mysql");
  await click(win, `[data-service="mysql"]`);
  await waitFor(win, `${q(id("service-app"))}?.querySelector('option[value="fake@test hello"]')?.disabled`, "the app that has MySQL already");
  await noHorizontalOverflow(win, `service dialog ${theme}`);
  await screenshot(win, `service-dialog-${theme}`);
  await click(win, id("service-cancel"));
  await waitFor(win, `!${q(id("service-dialog"))}`, "closed service window");
  await click(win, `[data-service="mysql"]`);
  await click(win, id("service-prepare"));
  await prepared(win, "service add draft mysql", "fake");
  await click(win, id("service-remove"));
  await prepared(win, "service remove hello mysql", "fake");
  await fill(win, id("services-search"), "");
}

/** Giriş isteyen sunucunun son bilinen veritabanı ve alarmı girişsiz görünür; işlem sunmaz. */
async function stored(win: Page, theme: string) {
  await installSites(win);
  try {
    await click(win, id("rail-apps"));
    await click(win, id("sites-refresh"));
    await click(win, id("rail-databases"));
    const saved = id("db-stored-fake@totp-hello-redis");
    await waitFor(win, `${q(saved)}?.textContent.includes("Seen 2 hours ago") && ${q(saved)}.textContent.includes("4.0 MiB")`, "stored database");
    expect(await evaluate<boolean>(win, `${q(saved)}.querySelectorAll("button").length === 1`), "a stored database offers operations");
    await noHorizontalOverflow(win, "database cards " + theme);
    await screenshot(win, "databases-" + theme);
    await click(win, id("db-login-fake@totp"));
    await prepared(win, "login", "totp");
    await click(win, id("rail-alarms"));
    await waitFor(win, `${q(id("fleet-alarm-stored"))}?.textContent.includes("Disk is almost full · hello") && ${q(id("fleet-alarm-stored"))}.textContent.includes("Seen 2 hours ago")`, "stored alarm");
    const live = await evaluate<number>(win, `document.querySelectorAll('${id("fleet-alarm-row")}').length`);
    expect(await evaluate<boolean>(win, `Number(${q(`${id("rail-alarms")} .nav-count`)}.textContent) === ${live}`), "a stored alarm is counted as open");
    await noHorizontalOverflow(win, "alarms " + theme);
    await screenshot(win, "alarms-" + theme);
  } finally {
    await evaluate(win, "window.restoreSites()");
  }
}

export async function databaseJourney(win: Page, theme: string) {
  await stored(win, theme);
  await click(win, id("rail-databases"));
  await waitFor(win, q(card), "Postgres card");
  await services(win, theme);
  if (theme === "light") {
    await actions(win);
    await create(win);
    await states(win);
  }
  await click(win, id("nav-settings"));
  await waitFor(win, q(id("screen-settings")), "settings after databases");
}
