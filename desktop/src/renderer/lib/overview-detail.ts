/** Overview'daki küçük grafiklerin ve site tablosunun hesapları. Saf: DOM ve köprü yok. */

import { isFailedRelease } from "./releases.ts";
import { tone, type Row, type SiteResult, type Tone } from "./applications.ts";
import type { Deployment } from "./overview.ts";
import type { TrafficPage, TrafficView } from "./traffic.ts";

const DAYS = 7;

export interface DeploymentDay { day: number; ok: number; failed: number }

/** Son yedi takvim günü (bu bilgisayarın saatiyle), en eski önce. */
export function dailyDeployments(items: readonly Deployment[], now: number): DeploymentDay[] {
  const days = Array.from({ length: DAYS }, (_, i) => {
    const date = new Date(now);
    date.setHours(0, 0, 0, 0);
    // setDate yaz saati geçişinde de takvim gününde kalır; 24 saat çıkarmak kalmaz.
    date.setDate(date.getDate() - (DAYS - 1 - i));
    return date.getTime();
  });
  return days.map((day) => {
    const mine = items.filter(({ release }) => new Date(release.time).setHours(0, 0, 0, 0) === day);
    const failed = mine.filter(({ release }) => isFailedRelease(release.state)).length;
    return { day, ok: mine.length - failed, failed };
  });
}

export interface AnswerTimes { median: number; slowest: number; values: number[] }

/** Yanıt veren sitelerin süreleri. Yanıtsız sitenin süresi zaman aşımıdır, katılmaz. */
export function answerTimes(rows: readonly Row[], checks: ReadonlyMap<string, SiteResult>): AnswerTimes | null {
  const values = rows.flatMap((row) => {
    const result = checks.get(row.key);
    return result && result.state !== "no_answer" ? [result.durationMs] : [];
  });
  if (values.length === 0) return null;
  const sorted = [...values].sort((a, b) => a - b);
  const middle = Math.floor(sorted.length / 2);
  const median = sorted.length % 2 === 1 ? sorted[middle]! : Math.round((sorted[middle - 1]! + sorted[middle]!) / 2);
  return { median, slowest: sorted.at(-1)!, values };
}

export interface MergedTraffic {
  /** Saniye saniye, en eski önce. */
  requests: readonly number[];
  errors: readonly number[];
  total: number;
  /** Toplama giren sunucu sayısı. */
  servers: number;
  pages: (TrafficPage & { target: string })[];
}

const add = (a: readonly number[], b: readonly number[]): readonly number[] => a.map((n, i) => n + (b[i] ?? 0));

/** Okunabilen sunucuların son dakikası; hiçbiri okunamadıysa null ("0 istek" denmez). */
export function mergeTraffic(views: ReadonlyMap<string, TrafficView>): MergedTraffic | null {
  const read = [...views].flatMap(([target, { traffic }]) => (traffic ? [{ target, traffic }] : []));
  if (read.length === 0) return null;
  const requests = read.map((r) => r.traffic.requests).reduce(add);
  return {
    requests,
    errors: read.map((r) => r.traffic.errors).reduce(add),
    total: requests.reduce((a, b) => a + b, 0),
    servers: read.length,
    pages: read.flatMap(({ target, traffic }) => traffic.pages.map((page) => ({ ...page, target }))).sort((a, b) => b.count - a.count),
  };
}

/** Sitenin son dakikadaki istekleri; o yer ölçülmüyorsa null. */
export function requestsOf(row: Row, views: ReadonlyMap<string, TrafficView>): number | null {
  if (!row.place.startsWith("server:")) return null;
  const traffic = views.get(row.place.slice("server:".length))?.traffic;
  return traffic ? (traffic.apps.find((app) => app.app === row.name)?.count ?? 0) : null;
}

const ORDER: readonly Tone[] = ["bad", "warn", "ok", "muted"];

/** Sitelerin durum payları, en kötü önce. */
export function statusBar(rows: readonly Row[], checks: ReadonlyMap<string, SiteResult>): { tone: Tone; count: number }[] {
  const tones = rows.map((row) => tone(row, checks.get(row.key)));
  return ORDER.map((t) => ({ tone: t, count: tones.filter((x) => x === t).length })).filter((part) => part.count > 0);
}
