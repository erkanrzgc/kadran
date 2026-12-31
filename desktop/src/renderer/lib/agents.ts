/** Agents sayfasının saf mantığı (K-208). */

import type { AgentAction, AgentEntry, AgentPermissions } from "../bridge.ts";
import type { Tone } from "./chain.ts";

/** `open`: açık modelleri (Qwen, Llama, DeepSeek…) çalıştıran programlar. */
export const AGENTS = ["claude", "chatgpt", "gemini", "open", "other"] as const;
export type Agent = (typeof AGENTS)[number];

/** Bütün sunucuları tek komutla bağlayan ilk sürüm (K-222); eskisi hedefsiz komutla yalnız bu bilgisayara bağlanır. */
const FIRST_VERSION = [0, 32, 1] as const;

export interface Connection {
  /** Komutu çalıştıracak ya da ayarı okuyacak program. */
  app: string;
  text: string;
  /** `run`: bağlama komutu, `config`: ayar dosyasının bölümü, `start`: bağlandıktan sonra programı açan komut. */
  kind: "run" | "config" | "start";
}

const CONFIG = JSON.stringify({ mcpServers: { kadran: { command: "kadran", args: ["mcp"] } } }, null, 2);

const run = (app: string, text: string): Connection => ({ app, text, kind: "run" });

/**
 * Programın bağlama komutu ya da ayar dosyasına yazılacak bölüm; kayıtlı bütün sunucular için tek (K-222).
 * `--` tırnaklı: PowerShell, npm'in kurduğu .ps1 başlatıcılarına çıplak `--`yi vermez.
 */
export function connections(agent: Agent): Connection[] {
  switch (agent) {
    case "claude": return [run("Claude Code", 'claude mcp add --scope user kadran "--" kadran mcp')];
    case "chatgpt": return [run("ChatGPT", 'codex mcp add kadran "--" kadran mcp')];
    case "gemini": return [run("Antigravity", 'agy mcp add kadran "--" kadran mcp'), run("Gemini CLI", 'gemini mcp add --scope user kadran kadran "--" mcp')];
    case "open": return [
      run("OpenCode", 'opencode mcp add --global kadran "--" kadran mcp'),
      // Ollama'nın kendi MCP ayarı yok; OpenCode'u kendi modeliyle, OpenCode'un ayarlarına dokunmadan açar.
      { app: "Ollama", text: "ollama launch opencode", kind: "start" },
      { app: "LM Studio", text: CONFIG, kind: "config" },
    ];
    case "other": return [{ app: "", text: CONFIG, kind: "config" }];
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
