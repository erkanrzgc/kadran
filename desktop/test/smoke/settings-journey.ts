import { click, clickCalls, dismissToasts, evaluate, expect, fill, noHorizontalOverflow, prepared, q, screenshot, text, waitFor, withStubs, type Page } from "./page.ts";

const id = (name: string) => `[data-testid="${name}"]`;
const open = async (win: Page, section: string) => {
  await click(win, id(`settings-${section}`));
  await waitFor(win, `${q(id(`settings-${section}`))}?.getAttribute("aria-current") === "page"`, `settings section ${section}`);
};

/** Güncellemeler: denetim yalnız düğmeyle; düşerse söyler, sayfa ancak sürüm okununca açılır. */
async function updates(win: Page, theme: string) {
  await open(win, "updates");
  expect(/v\d/.test(await text(win, id("about"))), "the version is missing");
  expect(!(await evaluate<boolean>(win, `Boolean(${q(id("update-open"))})`)), "a release page before the check");
  await withStubs(win, `{ OpenRelease: () => () => null, LatestRelease: (real) => async () => { if (window.offline) throw new Error("could not read the latest version from github.com"); return window.newest ?? real(); } }`, async () => {
    await evaluate(win, "void (window.offline = true)");
    await clickCalls(win, id("update-check"), "LatestRelease");
    await waitFor(win, `${q(id("update-state"))}?.textContent.includes("could not read the latest version")`, "a failed check says so");
    await evaluate(win, "void (window.offline = false, window.newest = 'v0.5.1')");
    await click(win, id("update-check"));
    await waitFor(win, `${q(id("update-state"))}?.textContent.includes("newest version") && !${q(id("update-open"))}`, "up to date");
    await evaluate(win, "void (delete window.newest, delete window.offline)");
    await click(win, id("update-check"));
    await waitFor(win, `${q(id("update-state"))}?.textContent.includes("v99.0.0 is available")`, "a newer version");
    await clickCalls(win, id("update-open"), "OpenRelease");
  });
  expect((await text(win, id("update-server-fake@test"))).includes("up to date"), "the server's version is missing");
  await noHorizontalOverflow(win, `settings updates ${theme}`);
  await screenshot(win, `settings-updates-${theme}`);
}

/** Mağaza uygulamaları (K-223): canlı tarifi eski olan listede; düğme komutu o sunucuda hazırlar. */
async function storeUpdates(win: Page, theme: string) {
  await waitFor(win, `${q(id("update-store"))}?.dataset.state === "none"`, "no app from the store yet");
  const source = '{ git_owner: "erkanrzgc", git_repo: "kadran", git_branch: "catalog", dockerfile_path: "n8n/Dockerfile" }';
  const refresh = async () => {
    await click(win, id("rail-apps"));
    await click(win, id("sites-refresh"));
  };
  await withStubs(win, `{
    AppsOverview: (real) => async (target) => { const data = await real(target); return target === "fake@test" ? { ...data, apps: data.apps.map((a) => a.name === "hello" ? { ...a, repository: "kadran", branch: "catalog" } : a) } : data; },
    AppGet: (real) => async (target, name) => { const data = await real(target, name); if (name === "hello") Object.assign(data.app.spec, ${source}); return data; } }`, async () => {
    await refresh();
    await click(win, id("nav-settings"));
    await open(win, "updates");
    await waitFor(win, `${q(id("update-store"))}?.dataset.state === "new"`, "a store app with a newer recipe");
    await evaluate(win, `void ${q(id("update-store"))}.scrollIntoView({ block: "center" })`);
    await screenshot(win, `settings-store-updates-${theme}`);
    await click(win, id("update-app-go-hello"));
    await prepared(win, "app upgrade hello", "fake");
  });
  await refresh();
  await click(win, id("nav-settings"));
}

/** Bildirimler: seçim kaydedilir, deneme gerçekten gönderilir, düşerse sebebi görünür. */
async function notifications(win: Page, theme: string) {
  await open(win, "notifications");
  const chosen = (value: string) => `${q(id(`notifications-${value}`))}?.getAttribute("aria-checked") === "true"`;
  // waitFor bir Promise'i doğru sayardı; dosyadaki değer burada beklenerek okunur.
  const saved = async (value: boolean) => {
    for (let left = 50; left > 0; left--) {
      if ((await evaluate<boolean>(win, "window.go.bridge.Bridge.LoadAppearance().then((b) => b.appearance.notifications)")) === value) return;
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    throw new Error(`the notification choice was not saved as ${value}`);
  };
  await waitFor(win, chosen("on"), "notifications start on");
  await click(win, id("notifications-off"));
  await waitFor(win, chosen("off"), "notifications off");
  await saved(false);
  await click(win, id("notifications-on"));
  await saved(true);
  await withStubs(win, `{ TestNotification: (real) => async () => { if (window.noTray) throw new Error("windows did not accept the notification"); return real(); } }`, async () => {
    await clickCalls(win, id("notifications-test"), "TestNotification");
    await waitFor(win, `${q(id("toast"))}?.textContent.includes("Sent to Windows")`, "the test is sent");
    await evaluate(win, "void (window.noTray = true)");
    await click(win, id("notifications-test"));
    await waitFor(win, `${q(id("toast"))}?.textContent.includes("windows did not accept the notification")`, "a failed test says why");
    await evaluate(win, "void (delete window.noTray)");
  });
  await dismissToasts(win);
  // Tür seçimi ve sessiz saatler (K-223) dosyaya yazılır; sonda ilk hâline döner.
  const kept = async (expr: string, label: string) => {
    for (let left = 50; left > 0; left--) {
      if (await evaluate<boolean>(win, `window.go.bridge.Bridge.LoadAppearance().then(({ appearance: a }) => Boolean(${expr}))`)) return;
      await new Promise((resolve) => setTimeout(resolve, 100));
    }
    throw new Error(`not saved: ${label}`);
  };
  await click(win, id("choice-disk_low"));
  await kept('a.mutedAlarms.includes("disk_low")', "a muted alarm");
  await click(win, id("quiet-switch"));
  await fill(win, id("quiet-from"), "22:30");
  await kept("a.quietHours.enabled && a.quietHours.from === 1350", "quiet hours");
  await noHorizontalOverflow(win, `settings notifications ${theme}`);
  await screenshot(win, `settings-notifications-${theme}`);
  await click(win, id("choice-disk_low"));
  await click(win, id("quiet-switch"));
  await fill(win, id("quiet-from"), "23:00");
  await kept("!a.quietHours.enabled && a.quietHours.from === 1380 && a.mutedAlarms.length === 0", "the first choices again");
}

/** Taşıma (K-223): dosya yazılır, içindekiler önce gösterilir, onayla uygulanır. */
async function transfer(win: Page, theme: string) {
  await open(win, "transfer");
  await withStubs(win, "{ ExportSettings: null }", () => clickCalls(win, id("transfer-export"), "ExportSettings"));
  await waitFor(win, `${q(id("toast"))}?.textContent.includes("Saved")`, "the file is saved");
  await dismissToasts(win);
  await click(win, id("transfer-import"));
  await waitFor(win, `${q(id("transfer-preview"))}?.textContent.includes("no new server")`, "known servers are not added again");
  await click(win, id("transfer-look"));
  expect(await evaluate<boolean>(win, `${q(id("transfer-apply"))}.disabled`), "nothing to add but Add is open");
  await click(win, id("transfer-look"));
  await withStubs(win, "{ ImportSettings: null }", () => clickCalls(win, id("transfer-apply"), "ImportSettings", true));
  await waitFor(win, `!${q(id("transfer-preview"))}`, "the file is applied");
  await dismissToasts(win);
  await withStubs(win, `{ ReadSettingsFile: () => async () => ({ cancelled: false, added: [{ name: "home", target: "kadran-client@home.test" }], known: 2, skipped: [{ target: "bad target", reason: "invalid SSH target" }], appearance: true }) }`, async () => {
    await click(win, id("transfer-import"));
    await waitFor(win, `${q(id("transfer-preview"))}?.textContent.includes("home.test")`, "a new server is shown first");
    await noHorizontalOverflow(win, `settings transfer ${theme}`);
    await screenshot(win, `settings-transfer-${theme}`);
    await click(win, id("transfer-cancel"));
  });
}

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
  await updates(win, theme);
  await storeUpdates(win, theme);
  await notifications(win, theme);
  await transfer(win, theme);
  await open(win, "appearance");
  expect(await evaluate<boolean>(win, `Boolean(${q(id("theme-light"))})`), "appearance section is empty");
  await dismissToasts(win);
}
