/** Help sayfasının içeriği. Konu adları masaüstünün `helpPages` listesindeki adlar (internal/bridge/help.go). */

import type { LineIconName } from "../components/LineIcon.tsx";

export interface HelpTopic {
  topic: string;
  icon: LineIconName;
}

export const GUIDES = [
  { topic: "desktop", icon: "book" },
  { topic: "domains", icon: "globe" },
  { topic: "private-git", icon: "branch" },
  { topic: "totp", icon: "lock" },
  { topic: "operations", icon: "archive" },
] as const satisfies readonly HelpTopic[];

export const CONTACT = [
  { topic: "bug", icon: "bug" },
  { topic: "idea", icon: "idea" },
  { topic: "security", icon: "shield" },
  { topic: "releases", icon: "list" },
] as const satisfies readonly HelpTopic[];

/** Tuşlar gerçekte lib/consoleKeys.ts ve App.tsx'te dinleniyor. `console`: yalnız konsolun satırında. */
export const SHORTCUTS = [
  { key: "search", keys: ["Ctrl", "K"], console: false },
  { key: "console", keys: ["Ctrl", "`"], console: false },
  { key: "complete", keys: ["Tab"], console: true },
  { key: "history", keys: ["↑", "↓"], console: true },
  { key: "stop", keys: ["Ctrl", "C"], console: true },
  { key: "clear", keys: ["Ctrl", "L"], console: true },
] as const;
