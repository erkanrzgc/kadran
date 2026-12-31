/** Bu bilgisayarın bildirim seçimleri (K-223). Sunucudan giden Telegram ve e-posta uyarılarına dokunmaz. */

import { WATCHED, type WatchGroup } from "./alarm-kinds.ts";

/** Seçilebilen türler, Alarmlar sayfasındaki gruplarla. */
export const CHOICES: readonly { group: Exclude<WatchGroup, never>; kinds: readonly string[] }[] = [
  { group: "apps", kinds: WATCHED.apps.map(({ id }) => id) },
  { group: "data", kinds: WATCHED.data.map(({ id }) => id) },
  { group: "server", kinds: [...WATCHED.server.map(({ id }) => id), "login_recovery"] },
];

export function withMuted(muted: readonly string[], kind: string, on: boolean): string[] {
  const rest = muted.filter((m) => m !== kind);
  return on ? rest : [...rest, kind].sort();
}

/** Gece yarısından dakika ↔ `<input type="time">` değeri. */
export const toClock = (minutes: number): string => `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;

/** Yarım yazılmış saat boş gelir: null, eski değer kalır. */
export function fromClock(text: string): number | null {
  const [, hour, minute] = /^(\d{2}):(\d{2})$/.exec(text) ?? [];
  if (hour === undefined || minute === undefined) return null;
  const value = Number(hour) * 60 + Number(minute);
  return Number(hour) < 24 && Number(minute) < 60 ? value : null;
}
