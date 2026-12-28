/** Overview, Deployments ve Domains sayfalarının ortak hesapları. Saf: DOM ve köprü yok. */

import { tone, type Release, type Row, type SiteResult } from "./applications.ts";
import type { FleetCard } from "./fleet.ts";

const DAY_MS = 86_400_000;
/** Caddy sertifikayı bitmeden yaklaşık 30 gün önce yeniler; bu kadar kaldıysa yenileme aksamıştır. */
const RENEWAL_LATE_DAYS = 14;

export interface SiteSummary { total: number; ok: number; problems: number; unknown: number }

export function siteSummary(rows: readonly Row[], checks: ReadonlyMap<string, SiteResult>): SiteSummary {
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
  if (card.state === "unreachable") return [{ key: `down:${target}`, tone: "bad", text: "attention.unreachable", params, go: null }];
  return (card.alarms?.alarms ?? []).map((alarm) => ({
    key: `alarm:${target}:${alarm.id}`, tone: alarm.severity === "ALARM_SEVERITY_CRITICAL" ? "bad" : "warn", text: "attention.alarm",
    params: { ...params, kind: alarm.kind, target: alarm.target }, go: { to: "server", target, view: "alarms" },
  }));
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
    : rows.flatMap((row) => {
        const trouble = siteTrouble(row, checks.get(row.key), now);
        return trouble ? [{ ...trouble, key: `site:${row.key}`, go: { to: "app" as const, key: row.key } }] : [];
      });
  const all = [...sites, ...cards.flatMap(serverTrouble)];
  return [...all.filter((x) => x.tone === "bad"), ...all.filter((x) => x.tone === "warn")];
}
