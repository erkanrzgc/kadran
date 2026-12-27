import { click, evaluate, expect, noHorizontalOverflow, q, screenshot, waitFor, type Page } from "./journey.ts";

export async function vercelJourney(win: Page, theme: string) {
  // Vercel sayfasının tek girişi Servers'taki karttır.
  await click(win, '[data-testid="rail-servers"]');
  const card = q('[data-testid="card-vercel"]');
  await waitFor(win, `${card}?.textContent.includes("demo.site")`, "Vercel card");
  await noHorizontalOverflow(win, "Servers with Vercel " + theme);
  await evaluate(win, `${card}.scrollIntoView({ block: "center" })`);
  await screenshot(win, "servers-vercel-" + theme);
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="rail-vercel"]')})`)), "Vercel is still in the sidebar");
  await click(win, '[data-testid="open-vercel"]');
  await waitFor(win, `${q('[data-testid="rail-servers"]')}?.getAttribute("aria-current") === "page"`, "Servers stays selected on the Vercel page");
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
  const result = q('[data-testid="vc-result"]');
  await click(win, '[data-testid="vc-rollback"]');
  await waitFor(win, `${result}?.textContent.includes("Rollback completed") && !${q(history)}`, "Vercel rollback");
  const paused = q('[data-testid="vc-paused"]');
  await waitFor(win, `${paused}?.textContent.includes("New pushes do not go live")` , "Vercel paused");
  await noHorizontalOverflow(win, "Vercel paused " + theme);
  await click(win, '[data-testid="vc-promote"]');
  await waitFor(win, `${result}?.textContent.includes("Latest deployment is live") && !${paused} && ${q(more)}`, "Vercel promoted");
  await click(win, '[data-testid="vc-redeploy"]');
  await waitFor(win, `${result}?.textContent.includes("Redeploy started")`, "Vercel redeploy");
  await click(win, '[data-testid="vc-refresh"]');
  await waitFor(win, `${q(more)} && !${q(history)}`, "Vercel refreshed");
  await click(win, '[data-testid="nav-settings"]');
  await waitFor(win, q('[data-testid="screen-settings"]'), "settings after Vercel");
}
