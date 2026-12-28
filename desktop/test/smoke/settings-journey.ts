import { click, dismissToasts, evaluate, expect, noHorizontalOverflow, q, screenshot, text, waitFor, type Page } from "./page.ts";

const id = (name: string) => `[data-testid="${name}"]`;
const open = async (win: Page, section: string) => {
  await click(win, id(`settings-${section}`));
  await waitFor(win, `${q(id(`settings-${section}`))}?.getAttribute("aria-current") === "page"`, `settings section ${section}`);
};

/** Ayarların bölümleri: her düğme beklenen işi yapıyor mu? */
export async function settingsJourney(win: Page, theme: string): Promise<void> {
  await click(win, id("nav-settings"));
  await waitFor(win, q(id("settings-appearance")), "settings sections");
  await screenshot(win, `settings-appearance-${theme}`);

  // Güvenlik: oturum aralığı sunucudan okunur, saklanan liste kapatılıp temizlenebilir.
  await open(win, "security");
  await waitFor(win, `${q(id("security-fake@test"))}?.textContent.includes("8 hours")`, "sign-in length of the server");
  await noHorizontalOverflow(win, `settings security ${theme}`);
  await screenshot(win, `settings-security-${theme}`);
  await click(win, id("stored-clear"));
  await waitFor(win, `${q(id("toast"))}?.textContent.includes("stored list is deleted")`, "stored list cleared");
  await click(win, id("stored-off"));
  await waitFor(win, `${q(id("stored-off"))}?.getAttribute("aria-checked") === "true" && ${q(id("stored-clear"))}.disabled`, "stored list off");
  await click(win, id("stored-on"));
  await waitFor(win, `${q(id("stored-on"))}?.getAttribute("aria-checked") === "true" && !${q(id("stored-clear"))}.disabled`, "stored list on again");
  await click(win, id("security-change-fake@test"));
  await waitFor(win, q(id("sign-in")), "Change opens the server's sign-in card");

  // Bağlantılar: platformlar ve her sunucunun GitHub izni.
  await click(win, id("nav-settings"));
  await open(win, "connections");
  await waitFor(win, `/Projects: [1-9]/.test(${q(id("connection-vercel"))}?.textContent ?? "")`, "Vercel connection");
  await waitFor(win, `/Services: [1-9]/.test(${q(id("connection-railway"))}?.textContent ?? "")`, "Railway connection");
  expect((await text(win, id("connection-github-fake@test"))).includes("onnected"), "GitHub state is missing");
  await noHorizontalOverflow(win, `settings connections ${theme}`);
  await screenshot(win, `settings-connections-${theme}`);
  await click(win, id("connection-open-railway"));
  await waitFor(win, q(id("screen-railway")), "Open goes to Railway");
  await click(win, id("nav-settings"));
  await open(win, "connections");
  await click(win, id("connection-open-github-fake@test"));
  await waitFor(win, `${q(id("nav-github"))}?.getAttribute("aria-current") === "page"`, "Open goes to the server's GitHub page");

  await click(win, id("nav-settings"));
  await open(win, "about");
  expect(/Kadran|v\d/.test(await text(win, id("about"))), "the version is missing");
  await open(win, "appearance");
  expect(await evaluate<boolean>(win, `Boolean(${q(id("theme-light"))})`), "appearance section is empty");
  await dismissToasts(win);
}
