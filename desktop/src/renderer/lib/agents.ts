/** Agents sayfasının saf mantığı (K-208). */

import type { AgentAction, AgentEntry, AgentPermissions } from "../bridge.ts";
import type { Tone } from "./chain.ts";

/** `open`: açık modelleri (Qwen, Llama, DeepSeek…) çalıştıran programlar. */
export const AGENTS = ["claude", "chatgpt", "gemini", "open", "other"] as const;
export type Agent = (typeof AGENTS)[number];

/** İzin denetimi (K-208) bu sürümle geldi; eskisi izinleri okumaz, yalnız okur. */
const FIRST_VERSION = [0, 32, 0] as const;

/** Terminalde tırnak gerektirmeyen ad. */
const PLAIN = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;
const PLAIN_TARGET = /^[A-Za-z0-9][A-Za-z0-9._:@[\]-]*$/;

/** Yardımcının ayarındaki ad: `kadran-<sunucu>`. */
export function connectionName(server: string): string {
  const slug = server.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "").replaceAll("ı", "i").replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 40);
  return slug ? `kadran-${slug}` : "kadran-server";
}

/** Sunucuyu kabukta güvenle anlatan argümanlar; adı boşluklu sunucuda adresi. */
function serverArgs(server: string, target: string): string | null {
  if (PLAIN.test(server)) return `-s ${server}`;
  return PLAIN_TARGET.test(target) ? target : null;
}

export interface Connection {
  /** Komutu çalıştıracak ya da ayarı okuyacak program. */
  app: string;
  text: string;
  /** `run`: bağlama komutu, `config`: ayar dosyasının bölümü, `start`: bağlandıktan sonra programı açan komut. */
  kind: "run" | "config" | "start";
}

/**
 * Programın bağlama komutu ya da ayar dosyasına yazılacak bölüm. `--` tırnaklı: PowerShell,
 * npm'in kurduğu .ps1 başlatıcılarına çıplak `--`yi vermez, `-s` de programın kendi bayrağı sayılır.
 */
export function connections(agent: Agent, server: string, target: string): Connection[] {
  const name = connectionName(server);
  const args = serverArgs(server, target);
  const config = `{\n  "mcpServers": {\n    ${JSON.stringify(name)}: {\n      "command": "kadran",\n      "args": ${JSON.stringify(["mcp", "-s", server])}\n    }\n  }\n}`;
  const entry = (app: string, command: string): Connection => (args ? { app, text: command, kind: "run" } : { app, text: config, kind: "config" });
  switch (agent) {
    case "claude": return [entry("Claude Code", `claude mcp add --scope user ${name} "--" kadran mcp ${args}`)];
    case "chatgpt": return [entry("ChatGPT", `codex mcp add ${name} "--" kadran mcp ${args}`)];
    case "gemini": return [
      entry("Antigravity", `agy mcp add ${name} "--" kadran mcp ${args}`),
      entry("Gemini CLI", `gemini mcp add --scope user ${name} kadran "--" mcp ${args}`),
    ];
    case "open": return [
      entry("OpenCode", `opencode mcp add --global ${name} "--" kadran mcp ${args}`),
      // Ollama'nın kendi MCP ayarı yok; OpenCode'u kendi modeliyle, OpenCode'un ayarlarına dokunmadan açar.
      { app: "Ollama", text: "ollama launch opencode", kind: "start" },
      { app: "LM Studio", text: config, kind: "config" },
    ];
    case "other": return [{ app: "", text: config, kind: "config" }];
  }
}

export type CommandState = "missing" | "old" | "ready";

/** `dev` gibi okunamayan sürüm, kendi derlemesini kullanandır: hazır sayılır. */
export function commandState({ installed, version }: { installed: boolean; version: string }): CommandState {
  if (!installed) return "missing";
  const parts = /^v?(\d+)\.(\d+)\.(\d+)/.exec(version)?.slice(1).map(Number);
  if (!parts) return "ready";
  for (const [i, want] of FIRST_VERSION.entries()) {
    if (parts[i] !== want) return parts[i]! > want ? "ready" : "old";
  }
  return "ready";
}

export const SWITCHES = ["read", "deploy", "rollback", "backup"] as const satisfies readonly AgentAction[];

export const toggled = (p: AgentPermissions, action: AgentAction): AgentPermissions => ({ ...p, [action]: !p[action] });

export const withApp = (p: AgentPermissions, app: string): AgentPermissions => ({ ...p, apps: p.apps.includes(app) ? p.apps.filter((a) => a !== app) : [...p.apps, app].sort() });

/** Seçilebilen uygulamalar: sunucudakiler ve önceden izin verilmiş ama artık görünmeyenler. */
export const choices = (apps: readonly string[], p: AgentPermissions): string[] => [...new Set([...apps, ...p.apps])].sort();

/** Dağıtma ya da geri alma açık ama uygulama seçilmemiş: izin hiçbir yerde geçmez. */
export const needsApp = (p: AgentPermissions): boolean => (p.deploy || p.rollback) && p.apps.length === 0;

const NAMES = [[/^claude-code/, "Claude Code"], [/^claude/, "Claude"], [/^codex/, "ChatGPT (Codex)"], [/^antigravity/, "Gemini (Antigravity)"], [/^gemini/, "Gemini CLI"], [/^opencode/, "OpenCode"], [/^lm-?studio/, "LM Studio"]] as const;

/** Yardımcının kendi söylediği ad; söylemediyse boş. */
export const agentName = (name: string): string => NAMES.find(([own]) => own.test(name))?.[1] ?? name;

export const TOOLS = ["server_status", "list_apps", "app_details", "app_logs", "alarms", "traffic", "backups", "app_store", "deploy_app", "rollback_app", "create_backup"] as const;
const known: ReadonlySet<string> = new Set(TOOLS);

export const isKnownTool = (tool: string): boolean => known.has(tool);

export const OUTCOMES = { started: "muted", done: "ok", failed: "bad", denied: "warn" } as const satisfies Record<AgentEntry["outcome"], Tone>;
