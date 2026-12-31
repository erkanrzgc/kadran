/** Güvenlik sayfası: ölçümler, her düğmenin yazdığı komut ve bitince yenilenen durum (K-188). */
import { click, evaluate, expect, fill, freshRun, id, noHorizontalOverflow, prepared, q, screenshot, text, waitFor, withStubs, type Page } from "./page.ts";

const GOOD = "fake@verifyfail";
const BROKEN = "fake@root";
const OLD = "fake@test";
const INPUT = id("console-input");

const card = (target: string) => id(`security-card-${target}`);

async function measures(win: Page) {
  await waitFor(win, `${q(card(GOOD))}?.dataset.state === "ready"`, "security of a server");
  const good = await text(win, card(GOOD));
  for (const part of ["1,610", "about 67 an hour", "Blocking", "1 address blocked now", "12 bans in 24 hours", "21 waiting", "18 security updates", "restart needed", "443/udp", "3306/tcp"]) {
    expect(good.includes(part), `the server card does not show "${part}"`);
  }
  const broken = await text(win, card(BROKEN));
  expect(broken.includes("Blocks nothing"), "a fail2ban that blocks nothing looks fine");
  expect(!broken.includes("Up to date") && broken.includes("Unknown"), "unread updates look like none");
  expect((await text(win, card(OLD))).includes("Upgrade this server"), "an old server does not ask for an upgrade");
  await waitFor(win, q(id("security-partial")), "the totals say that a server is missing");
}

async function commands(win: Page) {
  const name = (target: string) => evaluate<string>(win, `${q(card(target))}.querySelector(".kart-ad").textContent`);
  const good = await name(GOOD);
  for (const [button, line] of [["bans", "security bans"], ["unban", "security unban "], ["updates", "security updates"], ["install", "security updates -install"]] as const) {
    await click(win, id(`security-${button}-${GOOD}`));
    await prepared(win, line, good);
  }
  for (const [port, line] of [["tcp-8080", "security close 8080/tcp"], ["tcp-3306", "security open 3306/tcp"]] as const) {
    await click(win, id(`security-port-${GOOD}-${port}`));
    await prepared(win, line, good);
  }
  await click(win, id(`security-vault-${GOOD}`) + " button");
  await prepared(win, "vault save", good);
  await click(win, id(`security-fail2ban-${BROKEN}`));
  await prepared(win, "security fail2ban", await name(BROKEN));
}

/** Yoklama 15 saniyede bir döner; bu süre içinde gelen okuma ondan değil, komuttan ya da düğmeden gelir. */
const SOON_MS = 4_000;
const rejected = (n: string) => `${q(card(GOOD))}?.querySelector(".sec-cell-value")?.textContent === "${n}"`;

/** Komut bitince ve düğmeye basınca karttaki sayı yenilenir. */
async function refreshed(win: Page) {
  const run = freshRun();
  await click(win, id("console-toggle"));
  await withStubs(win, `{ ConsoleRun: () => () => "${run}", Status: (real) => async (t) => { const s = await real(t); return s?.security ? { ...s, security: { ...s.security, rejected_logins: 7 } } : s; } }`, async () => {
    await fill(win, INPUT, "security bans");
    await evaluate(win, `void ${q(INPUT)}.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }))`);
    await waitFor(win, `window.calls.some(([name]) => name === "ConsoleRun")`, "the typed line runs");
    await evaluate(win, `void window.runtime.EventsEmit("console:done", { run: "${run}", exit: 0 })`);
    await waitFor(win, rejected("7"), "a finished security command shows the new numbers", SOON_MS);
  });
  await click(win, id("console-close"));
  await click(win, id("security-refresh"));
  await waitFor(win, rejected("1,610"), "refresh shows the new numbers", SOON_MS);
}

/** Kasa anahtarı kaydedilince tarih yazar ve düğme ikinci kaydı açıkça ister (K-207). */
async function vaultSaved(win: Page) {
  const row = id(`security-vault-${GOOD}`);
  await withStubs(win, `{ VaultCopies: () => () => ({ "${GOOD}": "2026-12-30T09:00:00Z" }) }`, async () => {
    await click(win, id("security-refresh"));
    await waitFor(win, `${q(row)}?.textContent.includes("A copy was saved in Vynk on")`, "the date of the saved vault key", SOON_MS);
    await evaluate(win, `void ${q(row)}.scrollIntoView({ block: "center" })`);
    await screenshot(win, "security-vault");
    await click(win, `${row} button`);
    await prepared(win, "vault save -again", await text(win, `${card(GOOD)} .kart-ad`));
  });
  await click(win, id("security-refresh"));
}

/** Hücre taşanı kırpar: sayfa taşmasa da düğme ya da port etiketi kesilebilir. */
async function nothingCut(win: Page, label: string) {
  const cut = await evaluate<string[]>(win, `[...document.querySelectorAll(".sec-cell, .sec-totals .ov-tile")].filter((el) => el.scrollWidth > el.clientWidth + 1).map((el) => el.textContent)`);
  expect(cut.length === 0, `${label}: cut off: ${cut.join(" | ")}`);
}

export async function securityJourney(win: Page, theme: string) {
  await click(win, id("rail-security"));
  await waitFor(win, q(id("screen-security")), "Security page");
  await measures(win);
  await noHorizontalOverflow(win, `security ${theme}`);
  await nothingCut(win, `security ${theme}`);
  await screenshot(win, `security-${theme}`);
  await commands(win);
  await refreshed(win);
  await vaultSaved(win);
  await click(win, id("security-login-fake@totp"));
  await waitFor(win, `${q(INPUT)}?.value === "login"`, "sign in from the security card");
  await fill(win, INPUT, "");
  await click(win, id("console-close"));
}
