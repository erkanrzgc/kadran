import { click, evaluate, expect, noHorizontalOverflow, q, screenshot, waitFor, type Page } from "./journey.ts";

export async function vercelJourney(win: Page, theme: string) {
  await click(win, '[data-testid="rail-vercel"]');
  const more = '[data-testid="vc-more"]';
  const history = '[data-testid="vc-history"]';
  await waitFor(win, q(more), "Vercel projects");
  const page = await evaluate<string>(win, `${q(".stage")}?.textContent ?? ""`);
  for (const word of ["demo.site", "demo.example.org", "Ready", "Update landing page", "No production deployment", "incomplete"]) {
    expect(page.includes(word), "Vercel missing " + word);
  }
  await click(win, more);
  await waitFor(win, `${q(history)}?.textContent.includes("Failed")`, "Vercel history");
  await noHorizontalOverflow(win, "Vercel " + theme);
  await screenshot(win, "vercel-" + theme);
  await click(win, '[data-testid="vc-refresh"]');
  await waitFor(win, `${q(more)} && !${q(history)}`, "Vercel refreshed");
  await click(win, '[data-testid="nav-settings"]');
  await waitFor(win, q('[data-testid="screen-settings"]'), "settings after Vercel");
}
