import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { agentName, choices, commandState, connectionName, connections, type Agent, needsApp, toggled, TOOLS, withApp } from "../src/renderer/lib/agents.ts";

const none = { read: true, deploy: false, rollback: false, backup: false, apps: [] as string[] };

const text = (agent: Agent, server: string, target: string, at = 0) => connections(agent, server, target)[at]!.text;

test("bağlama komutu sunucuyu adıyla, kabuğa uygun yazar", () => {
  const commands: [Agent, string][] = [
    ["claude", 'claude mcp add --scope user kadran-hetzner "--" kadran mcp -s hetzner'],
    ["chatgpt", 'codex mcp add kadran-hetzner "--" kadran mcp -s hetzner'],
    ["gemini", 'agy mcp add kadran-hetzner "--" kadran mcp -s hetzner'],
    ["open", 'opencode mcp add --global kadran-hetzner "--" kadran mcp -s hetzner'],
  ];
  for (const [agent, line] of commands) assert.equal(text(agent, "hetzner", "root@203.0.113.10"), line);
  assert.equal(text("gemini", "hetzner", "x", 1), 'gemini mcp add --scope user kadran-hetzner kadran "--" mcp -s hetzner');
  for (const [agent] of commands) {
    // Boşluklu ya da kabukta anlamı olan ad komuta girmez, adres girer.
    for (const name of ["İş sunucusu", "a;calc", "a$(b)", "-x", "a b"]) {
      const line = text(agent, name, "root@203.0.113.10:22");
      assert.ok(line.endsWith(" mcp root@203.0.113.10:22"), line);
      assert.match(line, /^[A-Za-z0-9 .:@"-]+$/);
    }
    // Adres de uygun değilse kabuk komutu hiç üretilmez.
    assert.ok(text(agent, "a b", "root@x;calc").startsWith("{"));
  }
});

test("öteki istemcilere geçerli bir ayar bölümü verilir", () => {
  const body = JSON.parse(text("other", 'a "b"', "x")) as { mcpServers: Record<string, { command: string; args: string[] }> };
  assert.deepEqual(body.mcpServers["kadran-a-b"], { command: "kadran", args: ["mcp", "-s", 'a "b"'] });
  assert.equal(text("open", "a", "x", 2), text("other", "a", "x"));
  assert.equal(connectionName("Işık Çiğ"), "kadran-isik-cig");
  assert.equal(connectionName("日本"), "kadran-server");
});

test("izinleri denetlemeyen eski komut ayırt edilir", () => {
  const state = (version: string) => commandState({ installed: true, version });
  assert.equal(commandState({ installed: false, version: "" }), "missing");
  for (const v of ["v0.31.0", "v0.9.9", "0.31.9"]) assert.equal(state(v), "old", v);
  for (const v of ["v0.32.0", "v0.33.1", "v1.0.0", "dev", ""]) assert.equal(state(v), "ready", v);
});

test("izin değişikliği yeni bir nesne verir", () => {
  const p = withApp(toggled(none, "deploy"), "shop");
  assert.deepEqual(withApp(p, "blog").apps, ["blog", "shop"]);
  assert.deepEqual(withApp(p, "shop").apps, []);
  assert.deepEqual(none, { read: true, deploy: false, rollback: false, backup: false, apps: [] });
  assert.deepEqual(choices(["blog"], p), ["blog", "shop"]);
  assert.equal(needsApp(toggled(none, "rollback")), true);
  assert.equal(needsApp(p), false);
  assert.equal(needsApp(toggled(none, "backup")), false);
});

test("sayfadaki araç adları kadran mcp'nin araçlarıyla aynı", async () => {
  const root = new URL("../../internal/cli/", import.meta.url);
  const source = (await Promise.all(["mcp.go", "mcpwrite.go"].map((f) => readFile(new URL(f, root), "utf8")))).join("\n");
  const tools = [...source.matchAll(/\{Name: "([a-z_]+)", Title:/g)].map((m) => m[1]!);
  // last_change kendi başlattığı işi sorar, kaydedilmez.
  assert.deepEqual(tools.filter((name) => name !== "last_change").sort(), [...TOOLS].sort());
  assert.equal(agentName("codex-mcp-client"), "ChatGPT (Codex)");
  assert.equal(agentName("claude-code"), "Claude Code");
  assert.equal(agentName("gemini-cli-mcp-client"), "Gemini CLI");
  assert.equal(agentName("antigravity-client"), "Gemini (Antigravity)");
  assert.equal(agentName("lmstudio-mcp-server-session"), "LM Studio");
  assert.equal(agentName("başka"), "başka");
});
