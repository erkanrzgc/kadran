/** Uygulama mağazası: gerçek logolar, arama, kategori, yanlış adres ve konsola yazılan kurulum komutu. */
import { click, clickCalls, evaluate, expect, id, noHorizontalOverflow, prepared, q, screenshot, fill, text, waitFor, withStubs, type Page } from "./page.ts";

const apps = `[...document.querySelectorAll('[data-testid="store-app"]')]`;

/** Vynk bu bilgisayarda çalışır: sunucu sorulmaz; kurulur, açılır, güncellenir, durdurulur ve kaldırılır (K-207). */
async function vynk(win: Page, theme: string) {
  const state = (want: string) => waitFor(win, `${q(id("vynk-state"))}?.dataset.state === "${want}"`, `Vynk is ${want}`);
  await fill(win, id("store-search"), "vynk");
  await click(win, id("store-vynk"));
  await state("missing");
  expect(await evaluate<boolean>(win, `!${q(id("vynk-start"))}`), "a missing Vynk can be opened");
  await screenshot(win, `store-vynk-missing-${theme}`);
  await click(win, id("vynk-install"));
  await state("stopped");
  expect(await evaluate<boolean>(win, `!${q(id("vynk-stop"))}`), "a stopped Vynk can be stopped");
  await click(win, id("vynk-start"));
  await state("running");
  await noHorizontalOverflow(win, `Vynk ${theme}`);
  await screenshot(win, `store-vynk-${theme}`);
  await click(win, id("vynk-update"));
  await waitFor(win, `!${q(id("vynk-update"))}`, "updated Vynk");
  await state("running");
  await click(win, id("vynk-stop"));
  await state("stopped");
  await click(win, id("vynk-remove"));
  await waitFor(win, q(id("vynk-remove-ask")), "removal question");
  await screenshot(win, `store-vynk-remove-${theme}`);
  await click(win, id("vynk-keep"));
  await click(win, id("vynk-remove"));
  await click(win, id("vynk-remove-confirm"));
  await state("missing");
  await withStubs(win, "{ OpenCatalogSite: () => () => null }", async () => {
    await clickCalls(win, id("vynk-site"), "OpenCatalogSite", "vynk");
  });
  await click(win, id("vynk-cancel"));
  await waitFor(win, `!${q(id("vynk-dialog"))}`, "closed Vynk window");
}

export async function storeJourney(win: Page, theme: string, serverName: string) {
  await click(win, id("rail-apps"));
  await click(win, id("sites-store"));
  await waitFor(win, `${apps}.length > 20`, "app store");
  expect(await evaluate<boolean>(win, `${q(id("rail-apps"))}.classList.contains("is-active")`), "Applications is not marked in the menu");
  await waitFor(win, `${apps}.slice(0, 6).every((el) => el.querySelector('img')?.naturalWidth === 96)`, "real app logos");
  await noHorizontalOverflow(win, `store ${theme}`);
  await screenshot(win, `store-${theme}`);

  const all = await evaluate<number>(win, `${apps}.length`);
  await click(win, id("store-category-monitoring"));
  const some = await evaluate<number>(win, `${apps}.length`);
  expect(some > 0 && some < all, `the category shows ${some} of ${all}`);
  await click(win, id("store-category-all"));
  await fill(win, id("store-search"), "zzz-no-such-app");
  await waitFor(win, q(id("store-empty")), "no match");
  await fill(win, id("store-search"), "uptime");
  await waitFor(win, `${apps}[0]?.dataset.app === "uptime-kuma"`, "Uptime Kuma first");

  await vynk(win, theme);
  await fill(win, id("store-search"), "uptime");

  await click(win, `[data-app="uptime-kuma"]`);
  await waitFor(win, q(id("store-dialog")), "install window");
  await noHorizontalOverflow(win, `store dialog ${theme}`);
  await screenshot(win, `store-dialog-${theme}`);
  await withStubs(win, "{ OpenCatalogSite: () => () => null }", async () => {
    await clickCalls(win, id("store-site"), "OpenCatalogSite", "uptime-kuma");
  });
  await fill(win, id("store-address"), "not a domain");
  await click(win, id("store-install"));
  expect(await evaluate<boolean>(win, `${q(id("store-address"))}.getAttribute("aria-invalid") === "true"`), "a wrong address was accepted");
  await click(win, id("store-cancel"));
  await waitFor(win, `!${q(id("store-dialog"))}`, "closed window");

  await click(win, `[data-app="uptime-kuma"]`);
  await fill(win, id("store-address"), "https://Status.example.com/");
  await fill(win, id("store-name"), "status");
  await click(win, id("store-install"));
  await prepared(win, "app install -domain status.example.com -name status uptime-kuma", serverName);
  await click(win, `[data-app="uptime-kuma"]`);
  await click(win, id("store-free"));
  expect(await evaluate<boolean>(win, `${q(id("store-address"))}.disabled`), "the address can be typed next to a free one");
  await noHorizontalOverflow(win, `store free address ${theme}`);
  await screenshot(win, `store-free-${theme}`);
  await click(win, id("store-install"));
  await prepared(win, "app install -domain auto uptime-kuma", serverName);
  await click(win, id("store-back"));
  await waitFor(win, q(id("screen-fleet-apps")), "Applications page");
}
