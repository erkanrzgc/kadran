import type { Tone } from "./chain.ts";
import type { FleetCard } from "./fleet.ts";

interface Kind {
  id: string;
  /** Bu koşulu izlemeye başlayan ilk sunucu sürümü, baştaki "0." olmadan ("31", "32.1"); boşsa hep vardı. */
  since?: string;
}

/** Sunucunun izlediği koşullar (internal/alarm). `login_recovery` bir arıza değil, tek seferlik kayıttır. */
export const WATCHED = {
  apps: [{ id: "heal_exhausted" }, { id: "app_crashing", since: "31" }, { id: "app_slow", since: "32.1" }, { id: "part_down", since: "31" }, { id: "auto_deploy_failed" }],
  data: [{ id: "database_down" }, { id: "redis_down" }, { id: "backup_failed" }, { id: "database_backup" }, { id: "redis_backup" }, { id: "app_backup", since: "31" }],
  server: [{ id: "proxy_unreconciled" }, { id: "disk_low" }, { id: "login_lockout" }],
} as const satisfies Record<string, readonly Kind[]>;

export type WatchGroup = keyof typeof WATCHED;

const KNOWN: ReadonlySet<string> = new Set([...Object.values(WATCHED).flat().map(({ id }) => id), "login_recovery"]);

/** Koşulun i18n anahtarı; tanınmayan (daha yeni sunucudan gelen) tür kendi adıyla gösterilir. */
export function alarmKindKey(kind: string): string | null {
  if (kind === "auto_deploy_failed") return "auto.alarm";
  return KNOWN.has(kind) ? `alarm.kind.${kind}` : null;
}

export interface WatchState {
  text: "watch.open" | "watch.ok" | "watch.ok_some" | "watch.needs" | "watch.unknown";
  tone: Tone;
  count: number;
  /** `watch.needs`: gereken sürüm. */
  version: string;
}

/** Sunucunun sürümü `since`ten eski değil mi; okunamayan sürüm eski sayılır. */
function knows(version: string | undefined, since: string): boolean {
  if (since === "") return true;
  const [, major, minor, patch] = /^v?(\d+)\.(\d+)(?:\.(\d+))?/.exec(version ?? "") ?? [];
  if (major === undefined) return false;
  if (Number(major) > 0) return true;
  const [wantMinor = 0, wantPatch = 0] = since.split(".").map(Number);
  return Number(minor) > wantMinor || (Number(minor) === wantMinor && Number(patch ?? 0) >= wantPatch);
}

/** Koşulun filodaki hâli. "Yok" yalnız alarmı okunan ve bu koşulu izleyen sunucular için denir. */
export function watchState({ id, since = "" }: Kind, cards: readonly FleetCard[]): WatchState {
  const read = cards.filter((card) => card.alarms !== null);
  const open = read.flatMap((card) => card.alarms?.alarms ?? []).filter((alarm) => alarm.kind === id).length;
  if (open > 0) return { text: "watch.open", tone: "bad", count: open, version: "" };
  const watching = read.filter((card) => knows(card.status?.daemon_version, since));
  if (watching.length === 0) return { text: read.length > 0 ? "watch.needs" : "watch.unknown", tone: "muted", count: 0, version: since };
  return { text: watching.length === cards.length ? "watch.ok" : "watch.ok_some", tone: "ok", count: watching.length, version: "" };
}
