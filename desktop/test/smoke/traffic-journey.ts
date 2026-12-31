import { installSites } from "./applications-journey.ts";
import { click, dismissToasts, evaluate, expect, fill, noHorizontalOverflow, q, screenshot, text, waitFor, type Page } from "./page.ts";

const id = (name: string) => `[data-testid="${name}"]`;
const count = (selector: string) => `document.querySelectorAll('${selector}').length`;
const state = (value: string) => `${q(id("screen-traffic"))}?.dataset.state === "${value}"`;
const choose = (win: Page, name: string, value: string) =>
  evaluate(win, `(() => { const el = ${q(id(name))}; el.value = ${JSON.stringify(value)}; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
const asked = (win: Page, ...args: (string | boolean)[]) =>
  waitFor(win, `window.siteCalls.some((c) => JSON.stringify(c) === ${JSON.stringify(JSON.stringify(["Traffic", ...args]))})`, `traffic asked for ${args.join(" ")}`);

/** Canlı sayılar: sunucunun son dakikası olduğu gibi görünür. */
async function live(win: Page, theme: string) {
  await click(win, id("rail-traffic"));
  await waitFor(win, `${state("live")} && ${q(id("traffic-live"))}`, "live traffic");
  await choose(win, "traffic-server", "fake@test");
  await asked(win, "fake@test", "", true);
  await waitFor(win, `${q(id("traffic-rate"))}?.textContent.includes("531 in the last minute · peak 13")`, "requests of the last minute");
  expect((await text(win, id("traffic-errors"))).includes("1.1%") && (await text(win, id("traffic-errors"))).includes("6 server (5xx) · 11 client (4xx)"), `error rate: ${await text(win, id("traffic-errors"))}`);
  expect((await text(win, id("traffic-time"))).includes("18 ms") && (await text(win, id("traffic-time"))).includes("74 ms"), "answer time");
  expect(await evaluate<boolean>(win, `${count(`${id("traffic-chart")} .rq-line.is-all`)} === 1 && ${count(`${id("traffic-chart")} .rq-line.is-err`)} === 1`), "the chart lacks requests or errors");
  await waitFor(win, `${count(`${id("traffic-hours")} .rq-bars > span`)} === 24 && ${count(`${id("traffic-hours")} .is-unknown`)} === 1`, "24 hours with the unmeasured one left empty");
  expect((await text(win, `${id("traffic-chart")} .rq-sum`)).includes("531"), "the chart total");
  expect((await text(win, id("traffic-pages"))).includes("/orders/{id}") && (await text(win, id("traffic-codes"))).includes("502server error"), "pages or answer codes are missing");
  expect(await evaluate<boolean>(win, `${count(id("traffic-visitor"))} === 2 && ${q(id("traffic-visitors"))}.textContent.includes("203.0.113.7")`), "visitor addresses are missing");
  await noHorizontalOverflow(win, `traffic ${theme}`);
  await screenshot(win, `traffic-${theme}`);
  await evaluate(win, `${q(id("traffic-visitors"))}.scrollIntoView({ block: "end" })`);
  await screenshot(win, `traffic-visitors-${theme}`);
}

/** Adresleri gizlemek onları hemen ekrandan siler ve sunucudan istemeyi keser. */
async function addresses(win: Page) {
  await evaluate(win, "void (window.siteCalls.length = 0)");
  await click(win, id("traffic-ips-off"));
  await waitFor(win, `${q(id("traffic-visitors-empty"))}?.textContent.includes("Addresses are hidden") && !${q(id("screen-traffic"))}.textContent.includes("203.0.113.7")`, "hidden addresses");
  await asked(win, "fake@test", "", false);
  expect(await evaluate<boolean>(win, `${state("live")} && ${q(id("traffic-rate"))}.textContent.includes("531")`), "hiding addresses dropped the numbers");
  await evaluate(win, "void (window.siteCalls.length = 0)");
  await click(win, id("traffic-ips-on"));
  await asked(win, "fake@test", "", true);
  await waitFor(win, `${count(id("traffic-visitor"))} === 2`, "addresses again");
}

async function application(win: Page) {
  await choose(win, "traffic-app", "hello");
  await asked(win, "fake@test", "hello", true);
  await waitFor(win, `${state("live")} && ${count(id("traffic-visitor"))} === 1 && !${q(id("traffic-apps"))}`, "traffic of one application");
}

/** Silinen uygulamanın seçimi bütün uygulamaların sayılarına dönmez. */
async function goneApplication(win: Page) {
  await evaluate(win, `(() => { const el = ${q(id("traffic-app"))}; el.add(new Option("ghost", "ghost")); el.value = "ghost"; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);
  await waitFor(win, `${q(id("traffic-gone"))}?.textContent.includes("ghost is no longer on this server") && !${q(id("traffic-rate"))}`, "a deleted application is named, not replaced by all of them");
  await choose(win, "traffic-app", "hello");
  await waitFor(win, `${state("live")} && ${count(id("traffic-visitor"))} === 1`, "the application again");
}

/** Bir uygulamadan çıkıp hemen dönünce eski adresler okunmadan geri gelmez. */
async function quickReturn(win: Page) {
  await evaluate(win, `void (window.trafficRead = window.go.bridge.Bridge.Traffic, window.go.bridge.Bridge.Traffic = () => new Promise(() => {}))`);
  await choose(win, "traffic-app", "worker");
  await choose(win, "traffic-app", "hello");
  await evaluate(win, "new Promise((done) => setTimeout(done, 300))");
  expect(await evaluate<boolean>(win, `!${q(id("screen-traffic"))}.textContent.includes("203.0.113.7") && !(${state("live")})`), "old addresses came back without a reading");
  await evaluate(win, "void (window.go.bridge.Bridge.Traffic = window.trafficRead, delete window.trafficRead)");
  // Yanıtsız kalan istek seçim değişince bırakılır.
  await choose(win, "traffic-app", "");
  await choose(win, "traffic-app", "hello");
  await waitFor(win, `${state("live")} && ${count(id("traffic-visitor"))} === 1`, "a new reading");
}

/** Okuma düşünce sayılar canlıymış gibi durmaz ve adresler silinir. */
async function broken(win: Page) {
  await evaluate(win, `void (window.trafficRead = window.go.bridge.Bridge.Traffic, window.go.bridge.Bridge.Traffic = async () => { throw new Error("call failed: rpc error: code = Internal desc = could not read traffic from the reverse proxy"); })`);
  await waitFor(win, `${q(id("traffic-stale"))}?.textContent.includes("The last reading failed") && !${q(id("traffic-live"))} && ${count(id("traffic-visitor"))} === 0 && ${q(id("traffic-visitors-empty"))}?.textContent.includes("next reading")`, "numbers of a failed reading are marked old");
  await evaluate(win, "void (window.go.bridge.Bridge.Traffic = window.trafficRead, delete window.trafficRead)");
  await waitFor(win, `${state("live")} && !${q(id("traffic-stale"))}`, "live again");
}

async function otherServers(win: Page) {
  await choose(win, "traffic-server", "fake@noalarms");
  await waitFor(win, `${state("unsupported")} && ${q(id("traffic-empty"))}?.textContent.includes("Upgrade Kadran")`, "an old server asks for an upgrade");
  await choose(win, "traffic-server", "fake@down");
  await waitFor(win, `${state("failed")} && ${q(id("traffic-empty"))}?.textContent.includes("down")`, "an unreachable server is named");
  await choose(win, "traffic-server", "fake@totp");
  await waitFor(win, state("signin"), "a locked server");
  await click(win, id("login-fake@totp"));
  await waitFor(win, `${q(id("console-input"))}?.value === "login"`, "sign in from the traffic page");
  await fill(win, id("console-input"), "");
  await click(win, id("console-close"));
  const toasts = await text(win, id("toast"));
  expect(toasts === "", `the traffic page raised a toast: ${toasts}`);
}

/** Uygulama ayrıntısındaki özet adres istemez; düğmesi o uygulamayı seçili açar. */
async function fromApplication(win: Page) {
  await evaluate(win, "void (window.siteCalls.length = 0)");
  await click(win, id("rail-apps"));
  await waitFor(win, q(`${id("fleet-app-row")}[data-place="server:fake@test"][data-name="hello"]`), "the application row");
  await click(win, `${id("fleet-app-row")}[data-place="server:fake@test"][data-name="hello"]`);
  await waitFor(win, `${q(id("sites-traffic"))}?.dataset.state === "live" && ${q(id("sites-traffic"))}.textContent.includes("531")`, "traffic in the application's details");
  await asked(win, "fake@test", "hello", false);
  expect(await evaluate<boolean>(win, `!window.siteCalls.some(([name, , , visitors]) => name === "Traffic" && visitors)`), "the summary asks for visitor addresses");
  await click(win, id("sites-traffic-open"));
  await waitFor(win, `${state("live")} && ${q(id("traffic-server"))}.value === "fake@test" && ${q(id("traffic-app"))}.value === "hello"`, "the traffic page opens on that application");
}

/** Traffic sayfası (K-180). Geniş pencerede başlar; pencereyi bulduğu boyda bırakır. */
export async function trafficJourney(win: Page, theme: string) {
  const narrow = await evaluate<boolean>(win, "innerWidth < 1050");
  await win.resize(1280, 820);
  await waitFor(win, "innerWidth >= 1050", "wide traffic");
  await dismissToasts(win);
  await installSites(win);
  try {
    await live(win, theme);
    await addresses(win);
    await application(win);
    await goneApplication(win);
    await quickReturn(win);
    await broken(win);
    await otherServers(win);
    await fromApplication(win);
    await win.resize(760, 520);
    await waitFor(win, "Math.abs(innerWidth - 760) <= 1", "narrow traffic");
    await noHorizontalOverflow(win, `traffic narrow ${theme}`);
    await screenshot(win, `traffic-narrow-${theme}`);
  } finally {
    await evaluate(win, "window.restoreSites()");
    if (!narrow) {
      await win.resize(1280, 820);
      await waitFor(win, "innerWidth >= 1050", "restore wide window");
    }
  }
  await click(win, id("nav-settings"));
  await waitFor(win, q(id("screen-settings")), "settings after traffic");
}
