import type { Profile } from "../bridge.ts";
import { engines, type Backup, type DatabaseApp, type Engine } from "./databases.ts";
import { PLATFORMS, type Platform } from "./providers.ts";
import type { Service } from "./railway.ts";
import type { Project } from "./vercel.ts";

export interface Release {
  time: string;
  state: string;
  commit: string;
  /** Yayının sürdüğü saniye; bilinmiyorsa yok. */
  took?: number;
}
interface SavedApp {
  name: string;
  domain: string;
  repository: string;
  /** Yalnız gitlab.com için dolu (K-215). */
  host?: string;
  branch: string;
  replicas: number;
  releaseCount: number;
  /** Bu kadar dakika istek gelmezse uygulama uyur (K-204). */
  sleepAfter?: number;
  /** Dal önizlemesiyse asıl uygulama (K-202); dalı `branch`tir. */
  previewOf?: string;
  last?: Release;
}
/** Uygulama hazır bir imajdan mı kurulu (K-200)? İmajın tam adında hep "/" vardır, depo adında hiç. */
export const fromImage = (app?: { repository: string }) => !!app?.repository.includes("/");
/** Uygulama mağazadan mı kurulu? Mağaza tarifleri tek depoda, tek dalda durur (internal/catalog). */
export const fromStore = (repository: string, branch: string) => repository === "kadran" && branch === "catalog";
export interface OverviewApp extends SavedApp {
  state: "live" | "never" | "unknown" | "inactive" | "outside_history" | "failed";
  live?: Release;
  asleep?: boolean;
}
export interface Link { id: string; engine: Engine; state: string; seen?: string }
/** Bu bilgisayarda saklanan son veritabanı bilgisi; içerik ya da parola yok. */
export interface SavedDatabase { id: string; engine: Engine; state: "running" | "stopped" | "creating" | "deleting"; memory: string; last?: Backup }
export interface SavedAlarm { kind: string; target: string; severity: string; since_unix: string }
interface List<T> { rows: T[]; seen: string }
export interface FleetSnapshot { apps?: List<SavedApp>; databases?: List<SavedDatabase>; alarms?: List<SavedAlarm> }

export function linksFor(live: DatabaseApp[] | null, saved: FleetSnapshot): Link[] {
  const previous = saved.databases?.rows.map(({ id, engine, state }) => ({ id, engine, state, seen: saved.databases?.seen })) ?? [];
  if (!live) return previous;
  return live.flatMap(({ id, ...data }) => engines.flatMap<Link>(engine => {
    const state = data[engine].state;
    if (state === "failed" || state === "unsupported") return previous.filter(d => d.id === id && d.engine === engine);
    return state === "absent" ? [] : [{ id, engine, state }];
  }));
}

export function serverBatch() {
  const requests = new Map<string, symbol>();
  return {
    async read<T>(target: string, load: () => Promise<T>, publish: (value: T) => void) {
      const ticket = Symbol();
      requests.set(target, ticket);
      const value = await load();
      if (requests.get(target) !== ticket) return;
      requests.delete(target);
      publish(value);
    },
    /** Yanıtı beklenen sunucular. */
    waiting: () => [...requests.keys()],
    invalidate(target: string) { requests.delete(target); },
    stop() { requests.clear(); },
  };
}

export interface SiteResult {
  state: "open" | "responds" | "error" | "certificate_problem" | "no_answer";
  code?: number;
  durationMs: number;
  /** Sunulan sertifikanın bitişi; bağlantı kurulamadıysa yok. */
  certificateExpires?: string;
  /** Alan adı bu sunucuya mı bakıyor? Bilinmiyorsa yok. */
  points?: "server" | "elsewhere" | "missing";
}
export interface Row {
  key: string;
  place: string;
  label: string;
  name: string;
  domain: string;
  state: string;
  last?: Release;
  live?: Release;
  seen?: string;
  profile?: Profile;
  platform?: Platform;
  service?: string;
  app?: SavedApp;
  checkable?: boolean;
  /** Uyuyabilen uygulamaya kendiliğinden istek atılmaz: istek onu uyanık tutar. */
  sleeps?: boolean;
  asleep?: boolean;
  locked?: boolean;
}

export function serverRows(profile: Profile, apps: OverviewApp[] | null, snapshot: FleetSnapshot, locked = false): Row[] {
  const saved = new Map(snapshot.apps?.rows.map(a => [a.name, a]));
  const names = apps?.map(a => a.name) ?? [...saved.keys()];
  return names.map((name, i) => {
    const current = apps?.[i];
    const fresh = current?.state === "failed" ? undefined : current;
    const app = fresh ?? saved.get(name);
    const seen = !fresh && app ? snapshot.apps?.seen : undefined;
    // Köprü, yarım kalan canlı listede başarısız satırın alan adını açmaz.
    const checkable = !!app?.domain && (!current || !!fresh);
    return {
      key: JSON.stringify(["server", profile.target, name]), place: "server:" + profile.target,
      label: profile.name, name, domain: app?.domain ?? "", profile, app, seen, locked, checkable,
      sleeps: !!app?.sleepAfter, asleep: !!fresh?.asleep,
      state: fresh?.state ?? (seen ? "stored" : "failed"), live: fresh?.live, last: app?.last,
    };
  });
}

/**
 * Onayın dayandığı bilgi: yayında depo ve dal, geri almada canlı sürüm. Kutu
 * açıkken değişirse onay geçersizdir. null: işlem bu satırda yapılamaz.
 */
export function operationBasis(row: Row, action: "deploy" | "rollback"): string | null {
  if (row.locked || row.seen || row.state === "failed" || !row.app) return null;
  if (action === "deploy") return JSON.stringify([row.app.repository, row.app.branch]);
  return row.state === "live" || row.state === "outside_history" ? JSON.stringify([row.state, row.live]) : null;
}

/**
 * Platform listesinin gösterilecek hâli: yenilenirken son başarılı okuma, hata
 * gelince boş. Araç kurulu değilken dönen boş liste okuma sayılmaz.
 */
export function lastRead<T>(previous: T | null, installed: boolean, read: { data: T | null; error: string | null }): T | null {
  return installed && read.error === null ? read.data ?? previous : null;
}

/** Hiç okunmamış bir yer var mı? Varken "sorun yok" denemez. `installed` null: araca henüz bakılmadı. */
export function hasUnread(targets: readonly string[], servers: { has(target: string): boolean }, platforms: readonly { installed: boolean | null; loading: boolean; last: unknown }[]): boolean {
  return targets.some(target => !servers.has(target)) || platforms.some(p => p.installed === null || (p.loading && p.last === null));
}

export function vercelRows(projects: Project[]): Row[] {
  return projects.map(({ name, address, production: d }) => ({
    key: JSON.stringify(["vercel", name]), place: "vercel", label: PLATFORMS.vercel.name,
    platform: "vercel", name, domain: address, state: d?.state ?? "",
    last: d ? { time: new Date(d.createdAt).toISOString(), state: d.state, commit: d.commitMessage } : undefined,
  }));
}

export function railwayRows(services: Service[]): Row[] {
  return services.map(s => ({
    key: JSON.stringify(["railway", s.key]), place: "railway", platform: "railway", service: s.key,
    label: [PLATFORMS.railway.name, s.project, s.environment].join(" · "), name: s.name, domain: s.address,
    state: s.stopped ? "STOPPED" : s.state,
    last: s.deployedAt ? { time: new Date(s.deployedAt).toISOString(), state: s.state, commit: "" } : undefined,
  }));
}

// "failed" burada yok: o, okunamayan satırdır (güncel bilgi yok), düşen site değil.
const bad = new Set(["inactive", "ERROR", "BLOCKED", "FAILED", "CRASHED", "STOPPED", "REMOVED"]);
export type Tone = "bad" | "warn" | "ok" | "muted";

/**
 * Kırmızı: site çalışmıyor. Sarı: site ayakta ama ilgi istiyor (son dağıtım
 * düşmüş, beklenmeyen yanıt). Soluk: güncel bilgi yok (oturum bitmiş ya da kayıtlı satır, site de ölçülmemiş).
 */
export function tone(row: Row, result?: SiteResult): Tone {
  if (result?.state === "no_answer" || result?.state === "error" || result?.state === "certificate_problem") return "bad";
  // Kayıtlı durum eskidir ama sitenin yanıtı şimdi ölçüldü.
  if (row.locked || row.seen) return result?.state === "open" ? "ok" : result ? "warn" : "muted";
  if (bad.has(row.state)) return "bad";
  if (row.asleep) return "muted";
  if (row.last?.state === "failed" || result?.state === "responds") return "warn";
  if (row.state === "live" || row.state === "READY" || row.state === "SUCCESS" || result) return "ok";
  return "muted";
}

const RANK: Record<Tone, number> = { bad: 0, warn: 1, ok: 2, muted: 2 };

export function visibleRows(rows: readonly Row[], checks: ReadonlyMap<string, SiteResult>, search: string, place: string): Row[] {
  const query = search.trim().toLowerCase();
  const rank = (r: Row) => RANK[tone(r, checks.get(r.key))];
  return rows.filter(r => (!place || place === r.place) &&
    [r.name, r.domain, r.label, r.app?.repository ?? ""].some(v => v.toLowerCase().includes(query)))
    .sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name) || a.label.localeCompare(b.label));
}

/** Uygulamanın dal önizlemeleri: aynı sunucuda, ona bağlı satırlar. */
export const previewsOf = (row: Row, rows: readonly Row[]): Row[] => rows.filter(r => r.place === row.place && r.app?.previewOf === row.name);

/** Site denetimi bu satıra istek atar mı? */
export const watched = (row: Row) => !!row.checkable && !row.sleeps;

/** Sonucu olmayan sitede ne yazar: uyuyor, uyuyabildiği için bakılmıyor, ölçülüyor ya da `unknown`. */
export function siteNote(row: Row, ready: boolean, unknown: string): string {
  if (row.asleep) return "sites.asleep";
  if (row.sleeps) return "sites.sleeps";
  return row.checkable && !ready ? "sites.checking" : unknown;
}

/** Ölçülecek site ve son ölçülen sonucu. */
export interface Site { key: string; target: string; name: string; domain: string }
export interface Checked { domain: string; result: SiteResult }

/** Alan adı değişmeyen sitenin son sonucu yeni tur bitene dek geçerli kalır. */
export function knownChecks(sites: readonly Site[], checked: ReadonlyMap<string, Checked>): Map<string, SiteResult> {
  return new Map(sites.flatMap(({ key, domain }) => {
    const last = checked.get(key);
    return last?.domain === domain ? [[key, last.result] as const] : [];
  }));
}

export function offline(results: SiteResult[]) {
  return results.length > 0 && results.every(r => r.state === "no_answer");
}

/** Satırları en çok `limit` tanesi aynı anda sürecek biçimde sorar; görünen satırlar önce. */
export async function checkRound<T extends { key: string }, R = SiteResult>(rows: readonly T[], visible: ReadonlySet<string>,
  current: () => boolean, check: (row: T) => Promise<R>,
  publish?: (key: string, value: R) => void, limit = 8) {
  const order = [...rows].sort((a, b) => Number(visible.has(b.key)) - Number(visible.has(a.key)));
  const results = new Map<string, R>();
  let index = 0;
  async function worker() {
    while (current() && index < order.length) {
      const row = order[index++]!;
      const result = await check(row).catch(() => undefined);
      if (current() && result) {
        results.set(row.key, result);
        publish?.(row.key, result);
      }
    }
  }
  await Promise.all(Array.from({ length: limit }, worker));
  return results;
}

// Sayfa kapanıp açılsa da önceki turun bekleyen istekleriyle çakışma.
export function siteQueue() {
  let tail = Promise.resolve();
  return function enqueue<T>(current: () => boolean, run: () => Promise<T>) {
    const next = tail.then(async () => {
      if (!current()) return;
      const result = await run();
      return current() ? result : undefined;
    });
    tail = next.then(() => {}, () => {});
    return next;
  };
}
