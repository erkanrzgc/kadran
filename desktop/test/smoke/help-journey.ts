/** Help: her satır kendi konusunu açar; sürüm logonun altında. */
import { click, clickCalls, evaluate, expect, id, noHorizontalOverflow, q, screenshot, text, waitFor, withStubs, type Page } from "./page.ts";

export async function helpJourney(win: Page, theme: string) {
  await click(win, id("rail-help"));
  await waitFor(win, q(id("screen-help")), "Help page");
  expect(/v\d/.test(await text(win, id("rail-version"))), "the version is missing under the logo");
  expect(await evaluate<boolean>(win, `${q(id("rail-version"))}.getBoundingClientRect().top >= ${q(".marka")}.getBoundingClientRect().bottom`), "the version is not under the logo");
  await noHorizontalOverflow(win, `help ${theme}`);
  await screenshot(win, `help-${theme}`);
  await withStubs(win, "{ OpenHelp: () => () => null }", async () => {
    const topics = await evaluate<string[]>(win, `[...document.querySelectorAll('[data-testid^="help-open-"]')].map((el) => el.dataset.testid.slice("help-open-".length))`);
    expect(topics.length >= 9, `only ${topics.length} help rows`);
    for (const topic of topics) await clickCalls(win, id(`help-open-${topic}`), "OpenHelp", topic);
  });
}
