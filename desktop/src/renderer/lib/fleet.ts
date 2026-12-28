/**
 * Filo görünümünün saf mantığı. Kart verisi sunucunun bugünkü çağrılarından
 * gelir (status, apps.list, alarms.list); yeni sunucu RPC'si yok.
 *
 * Okunamayan alan "yok" diye gösterilmez: alarm listesi gelmediyse kart
 * "alarm yok" iddia etmez, sayı null kalır ve kart uyarıya düşer. Toplu
 * listeler de okunamayan sunucuları adıyla söyler (coverage).
 */

import type { Profile } from "../bridge.ts";
import { errorText } from "./errors.ts";
import type { Tone } from "./chain.ts";
import type { AlarmsPayload, AppsListPayload, AuditRecord, HostInfo, StatusPayload } from "./types.ts";

export type CardState = "loading" | "ready" | "totp" | "unreachable";

export interface CardData {
  status?: StatusPayload;
  apps?: AppsListPayload;
  alarms?: AlarmsPayload;
  /** status çağrısının hata metni. */
  failure?: string;
  appsFailure?: string;
  alarmsFailure?: string;
}

export interface FleetCard {
  profile: Profile;
  state: CardState;
  tone: Tone;
  status: StatusPayload | null;
  apps: AppsListPayload | null;
  alarms: AlarmsPayload | null;
  appCount: number | null;
  alarmCount: number | null;
  failure: string | null;
  appsFailure: string | null;
  alarmsFailure: string | null;
}

export interface FleetSummary {
  servers: number;
  ready: number;
  warning: number;
  /** Giriş gereken. */
  signIn: number;
  /** Ulaşılamayan ya da bozuk kurulum. */
  failed: number;
  apps: number | null;
  appsPartial: boolean;
}

export interface ServerRecords {
  target: string;
  records: readonly AuditRecord[];
}

export interface FleetOperation {
  server: string;
  record: AuditRecord;
}

export interface Coverage {
  /** Henüz cevap vermemiş sunucu var: "yok" denemez. */
  loading: boolean;
  unread: UnreadServer[];
}

export interface UnreadServer {
  target: string;
  name: string;
  reason: "totp" | "unreachable";
}

/** Giriş isteyen sunucu mesajları "kadran login" der; "totp" sözcüğü sunucu adında da geçebilir. */
export function classifyFailure(message: string): "totp" | "unreachable" {
  return message.includes("kadran login") ? "totp" : "unreachable";
}

/** Bozuk kurulum: daemon root ile çalışıyor (Durum ekranıyla aynı ölçüt). */
export function isBrokenInstall(status: StatusPayload | null | undefined): boolean {
  return status?.running_as_user === "root";
}

function toneOf(state: CardState, data: CardData): Tone {
  if (state === "unreachable" || isBrokenInstall(data.status)) return "bad";
  if (state !== "ready") return "muted";
  const healthy = data.status?.executor_reachable === true && data.alarms !== undefined && data.alarms.alarms.length === 0;
  return healthy ? "ok" : "warn";
}

/** Üç okuma birbirinden bağımsız: biri düşünce ötekilerin sonucu atılmaz. */
export function cardData(status: PromiseSettledResult<StatusPayload>, apps: PromiseSettledResult<AppsListPayload>, alarms: PromiseSettledResult<AlarmsPayload>): CardData {
  return {
    ...(status.status === "fulfilled" ? { status: status.value } : { failure: errorText(status.reason) }),
    ...(apps.status === "fulfilled" ? { apps: apps.value } : { appsFailure: errorText(apps.reason) }),
    ...(alarms.status === "fulfilled" ? { alarms: alarms.value } : { alarmsFailure: errorText(alarms.reason) }),
  };
}

export function cardOf(profile: Profile, data: CardData): FleetCard {
  const state: CardState = data.failure !== undefined ? classifyFailure(data.failure) : data.status ? "ready" : "loading";
  return {
    profile,
    state,
    tone: toneOf(state, data),
    status: data.status ?? null,
    apps: data.apps ?? null,
    alarms: data.alarms ?? null,
    appCount: data.apps ? data.apps.apps.length : null,
    alarmCount: data.alarms ? data.alarms.alarms.length : null,
    appsFailure: data.appsFailure ?? null,
    alarmsFailure: data.alarmsFailure ?? null,
    failure: data.failure ?? null,
  };
}

export function alarmCount(cards: readonly FleetCard[]): number {
  return cards.reduce((sum, card) => sum + (card.alarmCount ?? 0), 0);
}

export function diskUsedPercent(host: HostInfo | null): number | null {
  if (!host) return null;
  const total = Number(host.disk_total_bytes);
  const available = Number(host.disk_available_bytes);
  if (!Number.isFinite(total) || !Number.isFinite(available) || total <= 0) return null;
  return Math.round(((total - available) / total) * 100);
}

/** Aynı sağlayıcının kartları yan yana, ilk görülme sırasında; etiketsizler en sonda. */
export function orderByProvider(cards: readonly FleetCard[]): FleetCard[] {
  const order = new Map<string, FleetCard[]>();
  for (const card of cards) {
    const key = card.profile.provider ?? "";
    order.set(key, [...(order.get(key) ?? []), card]);
  }
  const groups = [...order];
  return [...groups.filter(([key]) => key !== ""), ...groups.filter(([key]) => key === "")].flatMap(([, list]) => list);
}

export function summarize(cards: readonly FleetCard[]): FleetSummary {
  const counts = cards.flatMap((c) => c.appCount === null ? [] : [c.appCount]);
  return {
    servers: cards.length,
    ready: cards.filter((c) => c.tone === "ok").length,
    warning: cards.filter((c) => c.tone === "warn").length,
    signIn: cards.filter((c) => c.state === "totp").length,
    failed: cards.filter((c) => c.tone === "bad").length,
    apps: counts.length === 0 ? null : counts.reduce((sum, count) => sum + count, 0),
    appsPartial: counts.length > 0 && counts.length < cards.length,
  };
}

/** Bir toplu liste için: kim okundu, kim okunamadı? */
export function coverage(cards: readonly FleetCard[], list: "apps" | "alarms"): Coverage {
  return {
    loading: cards.some((c) => c.state === "loading"),
    unread: cards.filter((c) => c.state !== "loading" && c[list] === null).map((c) => ({
      target: c.profile.target,
      name: c.profile.name,
      reason: classifyFailure((list === "apps" ? c.appsFailure : c.alarmsFailure) ?? c.failure ?? ""),
    })),
  };
}

function semver(version: string): readonly [number, number, number] | null {
  const match = /^v?(\d+)\.(\d+)\.(\d+)/.exec(version);
  return match ? [Number(match[1]), Number(match[2]), Number(match[3])] : null;
}

/** Sunucu istemciden eski mi? Etiketsiz derlemede ("dev") karşılaştırma anlamsız. */
export function updateAvailable(server: string, client: string): boolean {
  const a = semver(server);
  const b = semver(client);
  if (!a || !b) return false;
  for (const i of [0, 1, 2] as const) {
    if (a[i] !== b[i]) return a[i] < b[i];
  }
  return false;
}

const timeOf = (record: AuditRecord): number => {
  const value = record.ts ? new Date(record.ts).getTime() : Number.NaN;
  return Number.isNaN(value) ? Number.NEGATIVE_INFINITY : value;
};

/** Bütün sunucuların kayıtları, en yeni üstte. */
export function mergeOperations(servers: readonly ServerRecords[], limit: number): FleetOperation[] {
  return servers
    .flatMap(({ target, records }) => records.map((record) => ({ server: target, record })))
    .sort((a, b) => timeOf(b.record) - timeOf(a.record))
    .slice(0, limit);
}

/** Denetim hedefi "app/<ad>/release/<id>" olabilir; tabloda yalnız uygulama adı. */
export function appOfTarget(target: string): string {
  const match = /^app\/([^/]+)/.exec(target);
  return match ? match[1]! : target;
}

export function listState(rows: number, loading: boolean, unread: readonly UnreadServer[]) {
  if (rows > 0) return "table";
  if (loading) return "loading";
  if (!unread.length) return "empty";
  return unread.some((s) => s.reason === "totp") ? "totp" : "unreachable";
}

export function recordResults(targets: readonly string[], results: readonly PromiseSettledResult<ServerRecords>[]) {
  return {
    servers: results.flatMap((r) => r.status === "fulfilled" ? [r.value] : []),
    failed: results.flatMap((r, i) => r.status === "rejected" ? [{ target: targets[i]!, message: errorText(r.reason) }] : []),
  };
}
