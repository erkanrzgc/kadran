import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { agentName, choices, commandState, connections, needsApp, toggled, TOOLS, withApp } from "../src/renderer/lib/agents.ts";

const none = { read: true, deploy: false, rollback: false, backup: false, apps: [] as string[] };

test("bağlama komutu bütün sunucular için tek ve sunucu adı taşımaz", () => {
  assert.deepEqual(connections("claude").map((c) => c.text), ['claude mcp add --scope user kadran "--" kadran mcp']);
  assert.deepEqual(connections("chatgpt").map((c) => c.text), ['codex mcp add kadran "--" kadran mcp']);
  assert.deepEqual(connections("gemini").map((c) => c.text), ['agy mcp add kadran "--" kadran mcp', 'gemini mcp add --scope user kadran kadran "--" mcp']);
  assert.equal(connections("open")[0]!.text, 'opencode mcp add --global kadran "--" kadran mcp');
});

test("öteki istemcilere geçerli bir ayar bölümü verilir", () => {
  assert.deepEqual(JSON.parse(connections("other")[0]!.text), { mcpServers: { kadran: { command: "kadran", args: ["mcp"] } } });
  assert.equal(connections("open")[2]!.text, connections("other")[0]!.text);
});

test("tek komutu bilmeyen eski sürüm ayırt edilir", () => {
  const state = (version: string) => commandState({ installed: true, version });
  assert.equal(commandState({ installed: false, version: "" }), "missing");
  for (const v of ["v0.31.0", "v0.9.9", "0.31.9", "v0.32.0"]) assert.equal(state(v), "old", v);
  for (const v of ["v0.32.1", "v0.33.1", "v1.0.0", "dev", ""]) assert.equal(state(v), "ready", v);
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
