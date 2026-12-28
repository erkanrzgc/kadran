import { click, evaluate, expect, noHorizontalOverflow, pickProvider, q, screenshot, text, waitFor, type Page } from "./page.ts";

export async function railwayJourney(win: Page, theme: string) {
  // Platformlar "Add" penceresinde de var; seçilince SSH alanları kalkar.
  await click(win, '[data-testid="rail-servers"]');
  await waitFor(win, `${q('[data-testid="card-railway"]')}?.querySelectorAll(".kart-site").length === 2`, "Railway card");
  // Çöken servis en üstte ve kartın noktası da onun renginde.
  expect((await text(win, '[data-testid="card-railway"] .kart-site')).includes("worker") && await evaluate<boolean>(win, `${q('[data-testid="card-railway"]')}.dataset.tone === "bad"`), "the crashed service is not on top");
  await click(win, '[data-testid="server-add"]');
  await waitFor(win, q('[data-testid="connect-address"]'), "add dialog");
  expect(await evaluate<boolean>(win, `document.activeElement === ${q('[data-testid="connect-address"]')}`), "the address field is not focused");
  await pickProvider(win, "vercel");
  await waitFor(win, `${q('[data-testid="setup-vercel"]')}?.textContent.includes("vercel login")`, "Vercel setup");
  await pickProvider(win, "railway");
  await waitFor(win, `${q('[data-testid="setup-railway"]')}?.textContent.includes("railway login")`, "Railway setup");
  expect(!(await evaluate<boolean>(win, `Boolean(${q('[data-testid="connect-address"]')})`)), "SSH fields stay for a platform");
  await screenshot(win, "add-railway-" + theme);
  await pickProvider(win, "hetzner");
  await waitFor(win, q('[data-testid="connect-address"]'), "SSH fields back");
  await pickProvider(win, "railway");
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
  // Yeniden başlatma bitince liste yeniden okunur; düğme o sırada yok.
  await waitFor(win, q(web + ' [data-testid="rw-deploy"][aria-disabled="false"]'), "Railway list after the restart");
  // Sonuç, işlem bitmeden sayfadan çıkılsa da dönüşte görünür.
  await evaluate(win, `(${q(web + ' [data-testid="rw-deploy"]')}.click(), ${q('[data-testid="rail-servers"]')}.click())`);
  await waitFor(win, q('[data-testid="card-railway"]'), "Servers during the deploy");
  await click(win, '[data-testid="open-railway"]');
  await waitFor(win, `${result}?.textContent.includes("Deployment started")`, "Railway deploy");
  await waitFor(win, `${q(web)}?.textContent.includes("Building")`, "Railway list refreshed after deploy");
  // Platformun da sekmesi var: geri döndürür, kapatınca Servers'a iner.
  await click(win, '[data-testid="rail-servers"]');
  await click(win, '[data-testid="tab-platform-railway"] .tab-main');
  await waitFor(win, `${q('[data-testid="screen-railway"]')} && ${q('[data-testid="tab-platform-railway"]')}.classList.contains("is-on")`, "the tab opens Railway");
  await click(win, '[data-testid="tab-close-platform-railway"]');
  await waitFor(win, `${q('[data-testid="screen-servers"]')} && !${q('[data-testid="tab-platform-railway"]')}`, "closing the tab goes back to Servers");
  await click(win, '[data-testid="nav-settings"]');
  await waitFor(win, q('[data-testid="screen-settings"]'), "settings after Railway");
}
