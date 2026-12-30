/** Overview, Deployments ve Domains sayfalarının ortak hesapları. Saf: DOM ve köprü yok. */

import { tone, watched, type Release, type Row, type SiteResult } from "./applications.ts";
import { alarmCount, coverage, type FleetCard } from "./fleet.ts";

const DAY_MS = 86_400_000;
/** Caddy sertifikayı bitmeden yaklaşık 30 gün önce yeniler; bu kadar kaldıysa yenileme aksamıştır. */
const RENEWAL_LATE_DAYS = 14;

/** Dal önizlemesi bir denemedir: bozuk dal ne sayıda ne de dikkat listesinde yer alır (K-202). */
const withoutPreviews = (rows: readonly Row[]): Row[] => rows.filter((row) => !row.app?.previewOf);

export interface SiteSummary { total: number; ok: number; problems: number; unknown: number }

export function siteSummary(all: readonly Row[], checks: ReadonlyMap<string, SiteResult>): SiteSummary {
  const rows = withoutPreviews(all);
  const tones = rows.map((row) => tone(row, checks.get(row.key)));
  const ok = tones.filter((x) => x === "ok").length;
  const unknown = tones.filter((x) => x === "muted").length;
  return { total: rows.length, ok, unknown, problems: rows.length - ok - unknown };
}

export interface Certificate { days: number; tone: "ok" | "warn" | "bad" }

export function certificate(expires: string | undefined, now: number): Certificate | null {
  const end = expires ? Date.parse(expires) : Number.NaN;
  if (Number.isNaN(end)) return null;
  const days = Math.floor((end - now) / DAY_MS);
  return { days, tone: days < 0 ? "bad" : days < RENEWAL_LATE_DAYS ? "warn" : "ok" };
}

export interface Deployment { row: Row; release: Release }

export const newestFirst = (a: Deployment, b: Deployment): number => Date.parse(b.release.time) - Date.parse(a.release.time);

/** Her uygulamanın son dağıtımı, en yeni önce. */
export function deploymentsOf(rows: readonly Row[]): Deployment[] {
  return rows.flatMap((row) => (row.last?.time ? [{ row, release: row.last }] : [])).sort(newestFirst);
}

/** Bu bilgisayarın takvim gününe göre gruplar; sıra korunur. */
export function byDay(list: readonly Deployment[]): { day: number; items: Deployment[] }[] {
  const days = new Map<number, Deployment[]>();
  for (const item of list) {
    const day = new Date(item.release.time).setHours(0, 0, 0, 0);
    days.set(day, [...(days.get(day) ?? []), item]);
  }
  return [...days].map(([day, items]) => ({ day, items }));
}

export type Destination =
  | { to: "app"; key: string }
  | { to: "server"; target: string; view: "status" | "alarms" }
  | { to: "login"; name: string };

export interface Attention {
  key: string;
  tone: "bad" | "warn";
  /** Çeviri anahtarı ve değerleri. */
  text: string;
  params: Record<string, string | number>;
  go: Destination | null;
}

function siteTrouble(row: Row, result: SiteResult | undefined, now: number): Pick<Attention, "tone" | "text" | "params"> | null {
  const params = { name: row.name, place: row.label, domain: row.domain };
  const color = tone(row, result);
  // DNS kaydı yoksa yanıt da yoktur; nedeni söyleyen satır kalır.
  if (result?.points === "missing") return { tone: "bad", text: "attention.dns_missing", params };
  if (color === "bad") {
    if (result?.state === "error") return { tone: "bad", text: "attention.error", params: { ...params, code: result.code ?? "" } };
    if (result?.state === "certificate_problem") return { tone: "bad", text: "attention.certificate_problem", params };
    return { tone: "bad", text: result?.state === "no_answer" ? "attention.no_answer" : "attention.stopped", params };
  }
  if (color === "warn") {
    if (row.last?.state === "failed") return { tone: "warn", text: "attention.deploy_failed", params };
    return { tone: "warn", text: "attention.responds", params: { ...params, code: result?.code ?? "" } };
  }
  const cert = certificate(result?.certificateExpires, now);
  if (cert && cert.tone !== "ok") return { tone: cert.tone, text: "attention.certificate_soon", params: { ...params, count: Math.max(0, cert.days) } };
  return null;
}

function serverTrouble(card: FleetCard): Attention[] {
  const { target, name } = card.profile;
  const params = { name };
  if (card.state === "totp") return [{ key: `login:${target}`, tone: "warn", text: "attention.login", params, go: { to: "login", name } }];
  const alarms: Attention[] = (card.alarms?.alarms ?? []).map((alarm) => ({
    key: `alarm:${target}:${alarm.id}`, tone: alarm.severity === "ALARM_SEVERITY_CRITICAL" ? "bad" : "warn", text: "attention.alarm",
    params: { ...params, kind: alarm.kind, target: alarm.target }, go: { to: "server", target, view: "alarms" },
  }));
  if (card.state === "unreachable") return [{ key: `down:${target}`, tone: "bad", text: "attention.unreachable", params, go: null }, ...alarms];
  // Okunamayan alarm listesi "alarm yok" demek değildir.
  if (card.alarmsFailure) return [{ key: `unread:${target}`, tone: "warn", text: "attention.alarms_unread", params, go: { to: "server", target, view: "status" } }];
  return alarms;
}

/** Alarm karosu: okunamayan ya da beklenen sunucu varken "hiç alarm yok" denmez. */
export function alarmTile(cards: readonly FleetCard[]): Tile {
  const count = alarmCount(cards);
  const { loading, unread } = coverage(cards, "alarms");
  if (count > 0) {
    const critical = cards.some((c) => c.alarms?.alarms.some((a) => a.severity === "ALARM_SEVERITY_CRITICAL"));
    return { value: String(count), note: critical ? "overview.alarms_critical" : "overview.alarms_open", tone: critical ? "bad" : "warn", count };
  }
  if (loading) return { value: "…", note: "resource.loading", tone: "muted", count };
  if (unread.length > 0) return { value: "—", note: "overview.alarms_unread", tone: "muted", count: unread.length };
  return { value: "0", note: "overview.alarms_none", tone: "ok", count };
}

export interface Tile { value: string; note: string; tone: "ok" | "warn" | "bad" | "muted"; count: number }

/** Uygulama karosu. pending: hiç okunmamış yer var; blind: okunamayan yer sayısı. İkisinde de "hepsi çalışıyor" denmez. */
export function sitesTile({ total, ok, problems, unknown }: SiteSummary, pending: boolean, blind: number): Tile {
  const value = `${ok} / ${total}`;
  if (problems > 0) return { value, note: "overview.sites_problem", tone: "warn", count: problems };
  if (pending) return { value: total === 0 ? "…" : value, note: "resource.loading", tone: "muted", count: 0 };
  if (total === 0) return blind > 0 ? { value: "—", note: "overview.sites_unread", tone: "muted", count: blind } : { value: "0", note: "overview.sites_none", tone: "muted", count: 0 };
  if (unknown > 0) return { value, note: "overview.sites_unknown", tone: ok > 0 ? "ok" : "muted", count: unknown };
  return blind > 0 ? { value, note: "overview.sites_unread", tone: "muted", count: blind } : { value, note: "overview.sites_ok", tone: "ok", count: 0 };
}

/** Sunucu karosu: cevabı beklenen sunucu ulaşılmış sayılmaz. */
export function serversTile(cards: readonly FleetCard[]): Tile {
  const count = (state: FleetCard["state"]) => cards.filter((c) => c.state === state).length;
  const failed = cards.filter((c) => c.tone === "bad").length;
  const value = `${count("ready")} / ${cards.length}`;
  if (cards.length === 0) return { value: "0", note: "overview.servers_none", tone: "muted", count: 0 };
  if (failed > 0) return { value, note: "fleet.sum_failed", tone: "bad", count: failed };
  if (count("totp") > 0) return { value, note: "fleet.sum_sign_in", tone: "warn", count: count("totp") };
  return count("loading") > 0 ? { value, note: "resource.loading", tone: "muted", count: 0 } : { value, note: "overview.servers_ok", tone: "ok", count: 0 };
}

interface Deploys { week: number; failed: number; last: string | undefined }

/** Dağıtım karosu: okunamayan yerin dağıtımı bilinmez, "0" ya da "henüz yok" denmez. */
export function deploysTile({ week, failed, last }: Deploys, pending: boolean, blind: number): Tile {
  const none = last === undefined;
  if (failed > 0) return { value: String(week), note: "overview.deploys_failed", tone: "warn", count: failed };
  if (pending && week === 0) return { value: "…", note: "resource.loading", tone: "muted", count: 0 };
  if (blind > 0) return { value: week === 0 ? "—" : String(week), note: "overview.sites_unread", tone: "muted", count: blind };
  return { value: String(week), note: none ? "overview.deploys_none" : week > 0 ? "overview.deploys_last" : "overview.deploys_idle", tone: "muted", count: 0 };
}

/** İlk okumalar bitmeden "her şey yolunda" denmez. unread: uygulamaları hiç okunmamış yer var. */
export function stillChecking(unread: boolean, cards: readonly FleetCard[], rows: readonly Row[], checks: ReadonlyMap<string, SiteResult>, ready: boolean): boolean {
  return unread || cards.some((c) => c.state === "loading") || (!ready && rows.some((row) => watched(row) && !checks.has(row.key)));
}

interface Input {
  rows: readonly Row[];
  checks: ReadonlyMap<string, SiteResult>;
  cards: readonly FleetCard[];
  /** Hiçbir site yanıt vermedi: sorun büyük olasılıkla bu bilgisayarda. */
  offline: boolean;
  now: number;
}

/** Bakılması gerekenler: kırmızılar önce, sonra siteler, sonra sunucular. */
export function attention({ rows, checks, cards, offline, now }: Input): Attention[] {
  const sites: Attention[] = offline
    ? [{ key: "offline", tone: "warn", text: "attention.offline", params: {}, go: null }]
    : withoutPreviews(rows).flatMap((row) => {
        const trouble = siteTrouble(row, checks.get(row.key), now);
        return trouble ? [{ ...trouble, key: `site:${row.key}`, go: { to: "app" as const, key: row.key } }] : [];
      });
  const all = [...sites, ...cards.flatMap(serverTrouble)];
  return [...all.filter((x) => x.tone === "bad"), ...all.filter((x) => x.tone === "warn")];
}
