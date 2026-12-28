/** Servers sayfasındaki platform kartının site satırları (Vercel, Railway). */

export type SiteTone = "ok" | "warn" | "bad" | "muted";

export interface CardSite {
  name: string;
  /** Çeviri anahtarı; aracın tanımadığımız durumu olduğu gibi. */
  state: string;
  tone: SiteTone;
  /** Son yayının zamanı (ms); 0: hiç yayınlanmamış. */
  at: number;
}

export interface CardSites {
  rows: CardSite[];
  /** Karta sığmayan site sayısı. */
  more: number;
  tone: SiteTone;
  last: number | null;
}

const MAX_ROWS = 3;
const WORST_FIRST: readonly SiteTone[] = ["bad", "warn", "ok", "muted"];
const rank = (site: CardSite): number => WORST_FIRST.indexOf(site.tone);

/** Sorunlu site önce, aynı durumda en yeni yayın önce. */
export function cardSites(sites: readonly CardSite[]): CardSites {
  const sorted = [...sites].sort((a, b) => rank(a) - rank(b) || b.at - a.at || a.name.localeCompare(b.name));
  const last = Math.max(0, ...sites.map((s) => s.at));
  return { rows: sorted.slice(0, MAX_ROWS), more: Math.max(0, sorted.length - MAX_ROWS), tone: sorted[0]?.tone ?? "muted", last: last || null };
}
