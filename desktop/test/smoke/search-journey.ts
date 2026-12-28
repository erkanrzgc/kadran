import { click, evaluate, expect, fill, id, q, screenshot, text, waitFor, type Page } from "./page.ts";

const press = (win: Page, key: string, ctrl = false) =>
  evaluate(win, `void (document.activeElement ?? document.body).dispatchEvent(new KeyboardEvent("keydown", { key: ${JSON.stringify(key)}, ctrlKey: ${ctrl}, bubbles: true, cancelable: true }))`);
const isOpen = q(id("search"));
const chosen = `document.querySelector('${id("search")} [aria-selected="true"]')`;
const search = async (win: Page, query: string) => {
  await press(win, "k", true);
  await waitFor(win, `${isOpen} && document.activeElement === ${q(id("search-input"))}`, "Ctrl+K opens the search with the field focused");
  await fill(win, id("search-input"), query);
};

/** Ctrl+K: açılır, bulur, klavye ve fareyle gider, Esc ile bir şey yapmadan kapanır. */
export async function searchJourney(win: Page): Promise<void> {
  await click(win, id("rail-overview"));
  await click(win, id("search-open"));
  await waitFor(win, isOpen, "the search button opens the search");
  await screenshot(win, "search");
  const suggested = await text(win, "#search-list");
  expect(suggested.includes("Applications"), `an empty search has no suggestions: ${suggested}`);
  await press(win, "k", true);
  await waitFor(win, `!${isOpen}`, "Ctrl+K closes the search");

  // Uygulama: alan adıyla bulunur, Enter satırını seçili açar.
  await search(win, "demo.example.org vercel");
  await waitFor(win, `${chosen}?.textContent.includes("demo.site")`, "an application found by its address");
  await press(win, "Enter");
  await waitFor(win, `!${isOpen} && ${q(id("rail-apps"))}?.getAttribute("aria-current") === "page" && document.querySelector(".sites-detail h2, [data-testid='sites-detail'] h2, main h2")?.textContent === "demo.site"`, "Enter opens the application");

  // Sayfa açıkken başka sunucudaki aynı adlı uygulama: ayrıntı da o sunucuya geçer.
  for (const place of ["fake@test", "fake@root"]) {
    await search(win, "hello");
    const found = `[...document.querySelectorAll(".search-option")].find((el) => el.dataset.testid === ${JSON.stringify(`search-app:["server","${place}","hello"]`)})`;
    await waitFor(win, found, `hello on ${place} in the results`);
    await evaluate(win, `void ${found}.click()`);
    await waitFor(win, `!${isOpen} && ${q(id("sites-detail"))}?.dataset.place === "server:${place}"`, `the found application of ${place} is selected`);
  }

  // Sunucu: ok tuşuyla seçim değişir, fareyle açılır.
  await search(win, "fake");
  const first = await evaluate<string>(win, `${chosen}.id`);
  await press(win, "ArrowDown");
  await waitFor(win, `${chosen}.id !== ${JSON.stringify(first)} && ${q(id("search-input"))}.getAttribute("aria-activedescendant") === ${chosen}.id`, "the arrow key moves the choice");
  await click(win, id("search-server:fake@test"));
  await waitFor(win, `!${isOpen} && ${q(id("tab-fake@test"))}?.classList.contains("is-on")`, "a click opens the server");

  // Ayar bölümü doğrudan açılır.
  await search(win, "updates");
  await press(win, "Enter");
  await waitFor(win, q(id("update-check")), "a settings section opens directly");

  // Eşleşme yoksa Enter bir şey yapmaz; Esc kapatır, sayfa yerinde kalır.
  await search(win, "nothing-like-this");
  await waitFor(win, q(id("search-none")), "no match is said");
  await press(win, "Enter");
  expect(await evaluate<boolean>(win, `Boolean(${isOpen})`), "Enter without a match closed the search");
  await evaluate(win, `void ${isOpen}.dispatchEvent(new Event("cancel", { cancelable: true }))`);
  await waitFor(win, `!${isOpen} && ${q(id("update-check"))}`, "Esc closes the search only");

  // Eylemler: yeni uygulama formu o sunucuda; açık kutunun üstüne arama açılmaz.
  await search(win, "new application on fake");
  await click(win, id("search-action:new_app:fake@test"));
  await waitFor(win, q(id("app-form")), "New application opens the form");
  // Sayfa zaten açıkken de aynı eylem formu açar.
  await click(win, id("app-form-cancel"));
  await waitFor(win, `!${q(id("app-form"))}`, "the form closes");
  await search(win, "new application on fake");
  await click(win, id("search-action:new_app:fake@test"));
  await waitFor(win, q(id("app-form")), "New application opens the form on the open page");
  // Bağlanırken vazgeçilen istek, sunucu sonra açılınca geri gelmez.
  await search(win, "new application on slow");
  await click(win, id("search-action:new_app:fake@slow"));
  await click(win, id("rail-overview"));
  await search(win, "slow");
  await click(win, id("search-server:fake@slow"));
  await waitFor(win, `${q(id("tab-fake@slow"))}?.classList.contains("is-on") && ${q(id("nav-apps"))}`, "the slow server opens");
  await click(win, id("nav-apps"));
  await waitFor(win, q(id("app-new")), "the slow server's applications");
  expect(!(await evaluate<boolean>(win, `Boolean(${q(id("app-form"))})`)), "an abandoned request opened the form");
  await search(win, "new application on fake");
  await click(win, id("search-action:new_app:fake@test"));
  await waitFor(win, q(id("app-form")), "the form after the slow server");
  await click(win, id("app-form-cancel"));
  await search(win, "add a server");
  await press(win, "Enter");
  await waitFor(win, q(id("server-dialog")), "Add a server opens its dialog");
  await press(win, "k", true);
  expect(!(await evaluate<boolean>(win, `Boolean(${isOpen})`)), "the search opened over a dialog");
  await click(win, id("server-cancel"));

  const theme = await evaluate<string>(win, "document.documentElement.dataset.theme");
  await search(win, "theme");
  await press(win, "Enter");
  await waitFor(win, `document.documentElement.dataset.theme !== ${JSON.stringify(theme)}`, "the theme changes");
  await search(win, "theme");
  await press(win, "Enter");
  await waitFor(win, `document.documentElement.dataset.theme === ${JSON.stringify(theme)}`, "the theme changes back");
}
