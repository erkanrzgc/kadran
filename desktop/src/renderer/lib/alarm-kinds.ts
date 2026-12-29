import type { Tone } from "./chain.ts";
import type { FleetCard } from "./fleet.ts";

interface Kind {
  id: string;
  /** Bu koşulu izlemeye başlayan ilk sunucu sürümü (0.x); boşsa hep vardı. */
  since?: number;
}

/** Sunucunun izlediği koşullar (internal/alarm). `login_recovery` bir arıza değil, tek seferlik kayıttır. */
export const WATCHED = {
  apps: [{ id: "heal_exhausted" }, { id: "app_crashing", since: 31 }, { id: "part_down", since: 31 }, { id: "auto_deploy_failed" }],
  data: [{ id: "database_down" }, { id: "redis_down" }, { id: "backup_failed" }, { id: "database_backup" }, { id: "redis_backup" }, { id: "app_backup", since: 31 }],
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
}

const minorOf = (version: string | undefined): number => {
  const [, major, minor] = /^v?(\d+)\.(\d+)/.exec(version ?? "") ?? [];
  return major === undefined ? 0 : Number(major) > 0 ? Infinity : Number(minor);
};

/** Koşulun filodaki hâli. "Yok" yalnız alarmı okunan ve bu koşulu izleyen sunucular için denir. */
export function watchState({ id, since = 0 }: Kind, cards: readonly FleetCard[]): WatchState {
  const read = cards.filter((card) => card.alarms !== null);
  const open = read.flatMap((card) => card.alarms?.alarms ?? []).filter((alarm) => alarm.kind === id).length;
  if (open > 0) return { text: "watch.open", tone: "bad", count: open };
  const watching = read.filter((card) => since === 0 || minorOf(card.status?.daemon_version) >= since);
  if (watching.length === 0) return { text: read.length > 0 ? "watch.needs" : "watch.unknown", tone: "muted", count: since };
  return { text: watching.length === cards.length ? "watch.ok" : "watch.ok_some", tone: "ok", count: watching.length };
}
