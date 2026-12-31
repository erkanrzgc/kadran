/** Integrations: durum satırları, düğmelerin yazdığı komutlar ve konsolda gizli yanıt (K-185). */
import { click, evaluate, expect, fill, freshRun, id, noHorizontalOverflow, prepared, q, screenshot, text, waitFor, withStubs, type Page } from "./page.ts";

const CONNECTED = "fake@verifyfail";
const OLD = "fake@test";
const INPUT = id("console-input");

async function open(win: Page) {
  await click(win, id("rail-integrations"));
  await waitFor(win, q(id("screen-integrations")), "Integrations page");
}

const row = (service: string, button: string) => `${q(id(`integration-${service}`))}?.querySelector('${id(button)}')?.closest(".integration-row")`;

async function channels(win: Page) {
  const telegram = row("telegram", `integration-channel-test-telegram-${CONNECTED}`);
  await waitFor(win, `${telegram}?.dataset.state === "ok"`, "a working channel");
  const name = await evaluate<string>(win, `${telegram}.querySelector(".integration-server").textContent`);
  expect((await evaluate<string>(win, `${telegram}.textContent`)).includes("last alert"), "the working channel does not show its last alert");
  expect((await text(win, id("integration-telegram"))).includes("Upgrade this server"), "an old server does not ask for an upgrade");
  expect(!(await evaluate<boolean>(win, `Boolean(${q(id(`integration-connect-telegram-${OLD}`))})`)), "an old server offers a command it does not know");
  await click(win, id(`integration-channel-test-telegram-${CONNECTED}`));
  await prepared(win, "notify test telegram", name);
  await click(win, id(`integration-channel-off-telegram-${CONNECTED}`));
  await prepared(win, "notify off telegram", name);
  // Reddedilen anahtar: neden yazılı, yeniden bağlama açık.
  expect((await evaluate<string>(win, `${row("gmail", `integration-connect-gmail-${CONNECTED}`)}.textContent`)).includes("Key refused"), "a refused key has no reason");
  await click(win, id(`integration-connect-gmail-${CONNECTED}`));
  await prepared(win, "notify gmail", name);
  for (const service of ["discord", "slack"]) {
    await click(win, id(`integration-connect-${service}-${CONNECTED}`));
    await prepared(win, `notify ${service}`, name);
    expect(await evaluate<boolean>(win, `${q(`${id(`integration-${service}`)} img`)}?.naturalWidth > 0`), `the ${service} card has no logo`);
  }
}

const enter = (win: Page) => evaluate(win, `void ${q(INPUT)}.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }))`);
// Biten çalışmanın kimliği yeniden benimsenmez: her koşuya yenisi.
/** Elle yazılan `github disconnect` bitince açık sayfa GitHub durumunu yeniden okur. */
async function typedDisconnect(win: Page, page: string) {
  const run = freshRun();
  await click(win, id("console-toggle"));
  await withStubs(win, `{ ConsoleRun: () => () => "${run}", GitHubStatus: null }`, async () => {
    await fill(win, INPUT, "github disconnect");
    await enter(win);
    await waitFor(win, `window.calls.some(([name]) => name === "ConsoleRun")`, "the typed line runs");
    expect(!(await evaluate<boolean>(win, `window.calls.some(([name]) => name === "GitHubStatus")`)), `${page} read GitHub before the command finished`);
    await evaluate(win, `void window.runtime.EventsEmit("console:done", { run: "${run}", exit: 0 })`);
    await waitFor(win, `window.calls.some(([name]) => name === "GitHubStatus")`, `${page} reads GitHub again after a typed disconnect`);
  });
  await click(win, id("console-close"));
}

/** İstem gizliyse yanıt nokta görünür; düz istemde ve komut bitince yazı geri gelir. */
async function hiddenAnswer(win: Page) {
  const run = freshRun();
  const emit = (event: string, data: object) => evaluate(win, `void window.runtime.EventsEmit(${JSON.stringify(event)}, ${JSON.stringify({ run, ...data })})`);
  await withStubs(win, `{ ConsoleRun: () => () => "${run}", ConsoleInput: () => () => null }`, async () => {
    await click(win, id(`integration-connect-gmail-${CONNECTED}`));
    await waitFor(win, `${q(INPUT)}?.value === "notify gmail"`, "the connect line");
    await enter(win);
    await waitFor(win, `window.calls.some(([name]) => name === "ConsoleRun")`, "the line runs");
    await emit("console:input", { prompt: "Gmail address: ", secret: false });
    await waitFor(win, `${q(INPUT)}?.readOnly === false && ${q(INPUT)}.placeholder === "" && ${q(INPUT)}.type === "text"`, "a plain answer is visible");
    await emit("console:input", { prompt: "app password (hidden): ", secret: true });
    await waitFor(win, `${q(INPUT)}?.type === "password"`, "a secret answer is hidden");
    await fill(win, INPUT, "abcdefghijklmnop");
    expect(!(await evaluate<string>(win, "document.body.innerText")).includes("abcdefghijklmnop"), "the secret answer is on the page");
    await emit("console:done", { exit: 0 });
    await waitFor(win, `${q(INPUT)}?.type === "text" && ${q(INPUT)}.value === ""`, "the prompt is plain again");
  });
  await click(win, id("console-close"));
}

/** Cloudflare: bağlı değilken nasıl bağlanacağı, bağlıyken alan adları ve ayırma (K-198). */
async function cloudflare(win: Page, theme: string) {
  const card = id("integration-cloudflare");
  const states = {
    off: `{ state: "off", domains: [] }`,
    ok: `{ state: "ok", domains: ["example.com", "a.dev", "b.dev", "c.dev", "d.dev", "e.dev", "a-very-long-domain-name-that-must-not-push-the-card-open.example.org"] }`,
    refused: `{ state: "refused", domains: [] }`,
  };
  const show = async (state: keyof typeof states, then: () => Promise<void>) => withStubs(win, `{ Cloudflare: () => () => (${states[state]}) }`, async () => {
    await click(win, id("integrations-refresh"));
    await waitFor(win, `${q(`${card} .integration-row`)}?.dataset.state === "${state}"`, `Cloudflare ${state}`);
    await then();
  });
  const name = await evaluate<string>(win, `${q(`${id("integration-telegram")} .integration-server`)}.textContent`);
  await show("off", async () => {
    expect((await text(win, card)).includes("Edit zone DNS"), "the card does not say which token to create");
    expect(await evaluate<boolean>(win, `${q(`${card} img`)}?.naturalWidth > 0`), "the Cloudflare card has no logo");
    await click(win, id("integration-cloudflare-connect"));
    await prepared(win, "cloudflare connect", name);
  });
  await show("ok", async () => {
    expect((await text(win, id("integration-cloudflare-domains"))).includes("+1"), "the domains past the sixth are not counted");
    await noHorizontalOverflow(win, `integrations with long domains ${theme}`);
    await evaluate(win, `void ${q(card)}.scrollIntoView({ block: "center" })`);
    await screenshot(win, `integrations-cloudflare-${theme}`);
    await click(win, id("integration-cloudflare-off"));
    await prepared(win, "cloudflare disconnect", name);
  });
  await show("refused", async () => expect((await text(win, card)).includes("Key refused"), "a refused token has no reason"));
}

/** GitLab: bağlı, anahtarı bitmiş ve bağlı olmayan sunucu; düğmeler komutu konsola yazar (K-215). */
async function gitlab(win: Page, theme: string) {
  const card = id("integration-gitlab");
  const button = (action: string, target: string) => id(`integration-gitlab-${action}-${target}`);
  const line = async (action: string, target: string, command: string) => {
    const name = await evaluate<string>(win, `${row("gitlab", `integration-gitlab-${action}-${target}`)}.querySelector(".integration-server").textContent`);
    await click(win, button(action, target));
    await prepared(win, command, name);
  };
  await waitFor(win, q(button("renew", CONNECTED)), "a connected GitLab server");
  expect((await text(win, card)).includes("token until 2027-03-01"), "the card does not say when the token ends");
  expect((await text(win, card)).includes("The token expired or GitLab refused it"), "a refused token has no reason");
  expect((await text(win, card)).includes("Read for Project, Branch and Repository"), "the card does not say which token to create");
  expect(await evaluate<boolean>(win, `${q(`${card} img`)}?.naturalWidth > 0`), "the GitLab card has no logo");
  await evaluate(win, `void ${q(card)}.scrollIntoView({ block: "center" })`);
  await screenshot(win, `integrations-gitlab-${theme}`);
  await line("renew", CONNECTED, "gitlab connect");
  await line("off", CONNECTED, "gitlab disconnect");
  await line("connect", "fake@root", "gitlab connect");
  await line("connect", OLD, "gitlab connect");
}

export async function integrationsJourney(win: Page, theme: string) {
  await open(win);
  await waitFor(win, q(id(`integration-github-${OLD}`)), "GitHub state of a server");
  await noHorizontalOverflow(win, `integrations ${theme}`);
  await screenshot(win, `integrations-${theme}`);
  await channels(win);
  await gitlab(win, theme);
  await cloudflare(win, theme);
  await hiddenAnswer(win);
  await typedDisconnect(win, "Integrations");
  await withStubs(win, "{ GitHubStatus: null, GitLabStatus: null, Status: null, Cloudflare: null }", async () => {
    await click(win, id("integrations-refresh"));
    await waitFor(win, `["GitHubStatus", "GitLabStatus", "Status", "Cloudflare"].every((method) => window.calls.some(([name]) => name === method))`, "refresh reads GitHub and the channels again");
  });
  for (const service of ["github", "gitlab", "telegram"]) {
    await waitFor(win, q(id(`integration-login-${service}-fake@totp`)), "sign-in button");
    await click(win, id(`integration-login-${service}-fake@totp`));
    await waitFor(win, `${q(INPUT)}?.value === "login"`, `sign in from the ${service} card`);
    await fill(win, INPUT, "");
    await click(win, id("console-close"));
  }
  await click(win, id(`integration-github-${OLD}`));
  await waitFor(win, q(id("screen-github")), "the server's GitHub page");
  await typedDisconnect(win, "the GitHub page");
  await open(win);
}
