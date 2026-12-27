import { click, evaluate, expect, noHorizontalOverflow, q, screenshot, waitFor, type Page } from "./journey.ts";

const pick = (win: Page, key: string) => evaluate(win, `(() => { const el = ${q('[data-testid="server-provider"]')}; Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value").set.call(el, "${key}"); el.dispatchEvent(new Event("change", { bubbles: true })); })()`);

export async function railwayJourney(win: Page, theme: string) {
  // Platformlar "Add" penceresinde de var; seçilince SSH alanları kalkar.
  await click(win, '[data-testid="rail-servers"]');
  await waitFor(win, `${q('[data-testid="card-railway"]')}?.textContent.includes("web, worker")`, "Railway card");
  await click(win, '[data-testid="server-add"]');
  await waitFor(win, q('[data-testid="target-input"]'), "add dialog");
  expect(await evaluate<boolean>(win, `document.activeElement === ${q('[data-testid="target-input"]')}`), "the address field is not focused");
  await pick(win, "vercel");
  await waitFor(win, `${q('[data-testid="setup-vercel"]')}?.textContent.includes("vercel login")`, "Vercel setup");
  await pick(win, "railway");
  await waitFor(win, `${q('[data-testid="setup-railway"]')}?.textContent.includes("railway login")`, "Railway setup");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="target-input"]')})`)), "SSH fields stay for a platform");
  await screenshot(win, "add-railway-" + theme);
  await pick(win, "hetzner");
  await waitFor(win, q('[data-testid="target-input"]'), "SSH fields back");
  await pick(win, "railway");
  await click(win, '[data-testid="platform-open"]');

  const web = '[data-service="web"]';
  await waitFor(win, `${q(web)} && !${q('[data-testid="server-dialog"]')}`, "Railway page");
  await waitFor(win, `${q('[data-testid="rail-servers"]')}?.getAttribute("aria-current") === "page"`, "Servers stays selected on the Railway page");
  const page = await evaluate<string>(win, `${q('[data-testid="screen-railway"]')}?.textContent ?? ""`);
  for (const word of ["shop · production", "web.example.org", "worker"]) expect(page.includes(word), "Railway missing " + word);
  const states = await evaluate<string[]>(win, `[...document.querySelectorAll('[data-testid="rw-state"]')].map((el) => el.textContent)`);
  // Sahte hesap ilk turdaki yayını hatırlar.
  expect(states.join() === (theme === "light" ? "Deployed" : "Building") + ",⚠ Crashed", "Railway states: " + states.join());
  await click(win, `${web} [data-testid="rw-history"]`);
  await waitFor(win, `${q('[data-testid="rw-deployments"]')}?.textContent.includes("First draft")`, "Railway deployments");
  await screenshot(win, "railway-" + theme);
  await click(win, `${web} [data-testid="rw-open-logs"]`);
  await waitFor(win, `${q('[data-testid="rw-logs"]')}?.textContent.includes("listening on 3000") && !${q('[data-testid="rw-deployments"]')}`, "Railway logs");
  await noHorizontalOverflow(win, "Railway " + theme);
  await screenshot(win, "railway-logs-" + theme);
  const result = q('[data-testid="rw-result"]');
  await click(win, `${web} [data-testid="rw-restart"]`);
  await waitFor(win, `${result}?.textContent === "web · shop · production · Restart requested"`, "Railway restart");
  // Sonuç, işlem bitmeden sayfadan çıkılsa da dönüşte görünür.
  await evaluate(win, `(${q(web + ' [data-testid="rw-deploy"]')}.click(), ${q('[data-testid="rail-servers"]')}.click())`);
  await waitFor(win, q('[data-testid="card-railway"]'), "Servers during the deploy");
  await click(win, '[data-testid="open-railway"]');
  await waitFor(win, `${result}?.textContent.includes("Deployment started")`, "Railway deploy");
  await waitFor(win, `${q(web)}?.textContent.includes("Building")`, "Railway list refreshed after deploy");
  await click(win, '[data-testid="nav-settings"]');
  await waitFor(win, q('[data-testid="screen-settings"]'), "settings after Railway");
}
