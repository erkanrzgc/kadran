/** Agents: bağlama komutu, izin anahtarları, yapılan işler ve sunucu seçimi (K-208). */
import { click, clickCalls, evaluate, expect, id, noHorizontalOverflow, q, screenshot, text, waitFor, withStubs, type Page } from "./page.ts";

const TARGET = "fake@test";
const checked = (name: string) => `${q(id(`agents-switch-${name}`))}?.getAttribute("aria-checked")`;

async function open(win: Page) {
  await click(win, id("rail-agents"));
  await waitFor(win, `${q(id("agents-permissions"))} && ${q(id("agents-command"))}`, "Agents page");
}

const pick = (win: Page, target: string) => evaluate(win, `(() => { const el = ${q(id("agents-server"))}; el.value = ${JSON.stringify(target)}; el.dispatchEvent(new Event("change", { bubbles: true })); })()`);

/** Sekiz iş; dosyaya yazılmaz, köprünün yanıtı değiştirilir. */
const WORK = `() => async (target) => ({ permissions: { read: true, deploy: true, rollback: false, backup: false, apps: ["hello"] }, saved: true, problem: "", entries: [
  ["claude-code", "deploy_app", "hello", "started"], ["claude-code", "app_logs", "hello", "done"], ["codex-mcp-client", "rollback_app", "draft", "denied"], ["", "server_status", "", "done"],
  ["codex-mcp-client", "create_backup", "", "failed"], ["claude-code", "alarms", "", "done"], ["claude-code", "traffic", "", "done"], ["claude-code", "unknown_tool", "", "done"],
].map(([agent, tool, app, outcome], i) => ({ id: String(i), at: new Date(Date.now() - i * 60000).toISOString(), agent, tool, app, outcome })) })`;

async function connect(win: Page, theme: string) {
  const line = () => text(win, `${id("agents-connect")} code`);
  expect((await line()).startsWith("claude mcp add --scope user kadran \"--\""), "no Claude Code command");
  for (const [tab, start] of [["chatgpt", "codex mcp add kadran "], ["gemini", "agy mcp add kadran "], ["open", "opencode mcp add --global kadran "]] as const) {
    await click(win, id(`agents-${tab}`));
    expect((await line()).startsWith(start), `no ${tab} command`);
    if (tab === "open") {
      expect(await evaluate<boolean>(win, `document.querySelectorAll('${id("agents-connection")}').length === 3`), "OpenCode, Ollama and LM Studio are not all there");
      await noHorizontalOverflow(win, "open models");
      await screenshot(win, `agents-open-${theme}`);
    }
  }
  await click(win, id("agents-other"));
  JSON.parse(await line());
  await click(win, id("agents-claude"));
  expect((await text(win, id("agents-command"))).includes("installed"), "the kadran command is not reported");
  await withStubs(win, "{ CopyText: () => () => null }", async () => {
    await clickCalls(win, `${id("agents-connect")} ${id("command-copy")}`, "CopyText", await line());
  });
}

/** Sahte sunucuda onay kutusu açılmaz; gerçek dosya (geçici APPDATA) yazılır ve geri alınır. */
async function permissions(win: Page, theme: string) {
  // İkinci tema aynı dosyayı bulur: seçim artık kayıtlıdır.
  await waitFor(win, `${checked("read")} === "false" && ${checked("deploy")} === "false" && ${theme === "light"} === Boolean(${q(id("agents-unsaved"))})`, "nothing is allowed at first");
  await click(win, id("agents-switch-deploy"));
  await waitFor(win, `${checked("deploy")} === "true"`, "deploy is allowed");
  expect((await text(win, id("agents-permissions"))).includes("Choose at least one app"), "deploying without an app has no warning");
  await click(win, id("agents-app-hello"));
  await waitFor(win, `${q(id("agents-app-hello"))}?.getAttribute("aria-pressed") === "true"`, "the app is chosen");
  await click(win, id("rail-help"));
  await open(win);
  await pick(win, TARGET);
  await waitFor(win, `${checked("deploy")} === "true" && ${q(id("agents-app-hello"))}?.getAttribute("aria-pressed") === "true"`, "the permissions are kept");
  await click(win, id("agents-app-hello"));
  await waitFor(win, `${q(id("agents-app-hello"))}?.getAttribute("aria-pressed") === "false"`, "the app is removed");
  await click(win, id("agents-switch-deploy"));
  await waitFor(win, `${checked("deploy")} === "false"`, "deploy is turned off");
}

async function refusals(win: Page) {
  await withStubs(win, "{ AgentPermissions: () => async () => ({ cancelled: true }) }", async () => {
    await clickCalls(win, id("agents-switch-backup"), "AgentPermissions", TARGET);
    await waitFor(win, `${q(id("agents-switch-backup"))}?.disabled === false && ${checked("backup")} === "false"`, "a cancelled change leaves the switch off");
  });
  await withStubs(win, `{ AgentPermissions: () => async () => { throw new Error("disk full"); } }`, async () => {
    await click(win, id("agents-switch-rollback"));
    await waitFor(win, `${q(id("agents-error"))}?.textContent === "disk full" && ${checked("rollback")} === "false"`, "a failed change says why");
  });
  await withStubs(win, `{ AgentState: () => async () => ({ permissions: { read: false, deploy: false, rollback: false, backup: false, apps: [] }, saved: false, problem: "newer", entries: [] }) }`, async () => {
    await waitFor(win, `${q(id("agents-problem"))} && ${q(id("agents-switch-read"))}?.disabled`, "a file from a newer Kadran is read only");
  });
  await waitFor(win, `!${q(id("agents-problem"))}`, "the next reading clears the problem");
}

async function work(win: Page, theme: string) {
  await withStubs(win, `{ AgentState: ${WORK} }`, async () => {
    const rows = `document.querySelectorAll('${id("agents-entry")}').length`;
    // Kendiliğinden: sayfa açıkken yeni işler görünür.
    await waitFor(win, `${rows} === 6`, "new work appears by itself");
    const seen = await text(win, id("agents-work"));
    for (const word of ["Claude Code", "ChatGPT", "Unnamed agent", "Not allowed", "Failed"]) expect(seen.includes(word), `recent work does not say ${word}`);
    await click(win, id("agents-all"));
    await waitFor(win, `${rows} === 8`, "the whole list");
    await click(win, id("agents-all"));
    await evaluate(win, `void ${q(".stage")}.scrollTo(0, 0)`);
    await noHorizontalOverflow(win, `agents ${theme}`);
    await screenshot(win, `agents-${theme}`);
    await evaluate(win, `void ${q(id("agents-work"))}.scrollIntoView()`);
    await screenshot(win, `agents-work-${theme}`);
  });
}

/** Az sunucuda seçenekler yan yana durur; liste pencere odağa gelince yeniden okunur. */
async function fewServers(win: Page, theme: string) {
  const focus = () => evaluate(win, `void window.dispatchEvent(new Event("focus"))`);
  await withStubs(win, "{ ListServers: (real) => async () => (await real()).slice(0, 2) }", async () => {
    await focus();
    const second = `[data-testid^="agents-server-"]:not([aria-checked="true"])`;
    await waitFor(win, q(second), "two servers side by side");
    await win.resize(1280, 1000);
    await waitFor(win, "Math.abs(innerWidth - 1280) <= 1", "a wide window");
    await evaluate(win, `void ${q(".stage")}.scrollTo(0, 0)`);
    await screenshot(win, `agents-wide-${theme}`);
    await win.resize(760, 520);
    await waitFor(win, "Math.abs(innerWidth - 760) <= 1", "the narrow window again");
    await click(win, second);
    await waitFor(win, `document.querySelectorAll('[data-testid^="agents-server-"][aria-checked="true"]').length === 1`, "the other server is picked");
  });
  await focus();
  await waitFor(win, q(id("agents-server")), "the full list again");
  expect(await evaluate<boolean>(win, `${q(`${id("screen-agents")} .page-title`)}.getBoundingClientRect().width > 30`), "the server list hides the page title");
}

export async function agentsJourney(win: Page, theme: string) {
  await open(win);
  await pick(win, TARGET);
  await waitFor(win, `${q(id("agents-permissions"))} && ${q(id("agents-app-hello"))}`, "the server's apps");
  await connect(win, theme);
  await permissions(win, theme);
  await refusals(win);
  await work(win, theme);
  await fewServers(win, theme);
}
