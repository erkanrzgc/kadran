/** Help: çözüm aranır, sunucu denetlenir, özet görünür; her satır kendi konusunu açar. */
import { click, clickCalls, evaluate, expect, fill, id, noHorizontalOverflow, q, screenshot, text, waitFor, withStubs, type Page } from "./page.ts";

async function fixes(win: Page) {
  await fill(win, id("fix-search"), "502 bad gateway");
  await waitFor(win, `document.querySelectorAll('[data-testid^="fix-toggle-"]').length === 1 && ${q(id("fix-toggle-site_502"))}`, "the 502 fix is found");
  await click(win, id("fix-toggle-site_502"));
  await waitFor(win, `${q(id("fix-site_502"))}?.querySelectorAll("li").length === 3`, "the fix opens");
  await fill(win, id("fix-search"), "NXDOMAIN");
  await click(win, id("fix-toggle-dns"));
  await withStubs(win, "{ OpenHelp: () => () => null }", () => clickCalls(win, id("fix-guide-dns"), "OpenHelp", "domains"));
  await click(win, id("fix-toggle-dns"));
  await fill(win, id("fix-search"), "502 bad gateway");
  await click(win, id("fix-toggle-site_502"));
}

async function check(win: Page, theme: string) {
  await withStubs(win, `{ CheckSite: () => async () => ({ state: "error", code: 502, durationMs: 31, points: "server", certificateExpires: "2099-01-01T00:00:00Z" }), CopyText: () => () => null,
    AppsOverview: (real) => async (...args) => { const data = await real(...args); return { ...data, apps: data.apps.map((a) => a.name === "hello" ? { ...a, domain: "hello.example.org" } : a) }; } }`, async () => {
    const pick = (box: string, value: string) => evaluate(win, `(() => { const el = ${q(id(box))}; el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    await pick("check-server", "fake@test");
    await waitFor(win, `${q(id("check-app"))}?.querySelector('option[value="hello"]')`, "applications of the server");
    await pick("check-app", "hello");
    await click(win, id("check-run"));
    await waitFor(win, `${q(id("check-site"))}?.dataset.level === "bad" && ${q(id("check-certificate"))}?.dataset.level === "ok"`, "the site's problem is named");
    await screenshot(win, `help-check-${theme}`);
    await click(win, id("report-show"));
    const report = await text(win, id("report-text"));
    expect(report.includes("site: bad (code 502)"), "the summary has no results");
    expect(!/fake|hello|example/.test(report), `the summary names a server or an app:\n${report}`);
    await clickCalls(win, id("report-copy"), "CopyText", report);
    await noHorizontalOverflow(win, `help summary ${theme}`);
    await click(win, id("check-fix-site"));
    await waitFor(win, `document.activeElement === ${q(id("fix-toggle-site_502"))} && ${q(id("fix-site_502"))}?.dataset.open === "true"`, "What to do opens the fix");
    await screenshot(win, `help-summary-${theme}`);
  });
  await click(win, id("fix-toggle-site_502"));
}

export async function helpJourney(win: Page, theme: string) {
  await click(win, id("rail-help"));
  await waitFor(win, q(id("screen-help")), "Help page");
  expect(/v\d/.test(await text(win, id("rail-version"))), "the version is missing under the logo");
  expect(await evaluate<boolean>(win, `${q(id("rail-version"))}.getBoundingClientRect().top >= ${q(".marka")}.getBoundingClientRect().bottom`), "the version is not under the logo");
  await noHorizontalOverflow(win, `help ${theme}`);
  await fixes(win);
  await screenshot(win, `help-${theme}`);
  await check(win, theme);
  await withStubs(win, "{ OpenHelp: () => () => null }", async () => {
    const topics = await evaluate<string[]>(win, `[...document.querySelectorAll('[data-testid^="help-open-"]')].map((el) => el.dataset.testid.slice("help-open-".length))`);
    expect(topics.length >= 9, `only ${topics.length} help rows`);
    for (const topic of topics) await clickCalls(win, id(`help-open-${topic}`), "OpenHelp", topic);
  });
}
