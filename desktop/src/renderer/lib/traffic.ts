/**
 * Canlı trafik (K-180): sunucunun son 60 saniyelik sayımı. Saf: DOM ve köprü yok.
 *
 * Yanıt burada yeniden doğrulanır; bozuk alan 0 sayılmaz, okuma düşer. Ziyaretçi
 * adresleri yalnız ekrandaki görünümde durur: hata metnine ve kayda girmez.
 */

import { errorText } from "./errors.ts";
import { classifyFailure } from "./fleet.ts";
import { decimal, formatCount } from "./format.ts";

const SECONDS = 60;
/** Sayılar son 60 saniyeyi anlatır; bundan eski okuma ekranda tutulmaz. */
export const STALE_MS = SECONDS * 1000;
export const MAX_ROWS = 50;
const MAX_PATH = 64;
const INVALID = "invalid traffic";

export interface TrafficPage { app: string; path: string; count: number }
export interface TrafficVisitor { app: string; ip: string; count: number; seen: number }
export interface TrafficApp { app: string; count: number; errors: number }

export interface Traffic {
  at: number;
  /** Saniye saniye, en eski önce; son eleman bitmiş son saniye. */
  requests: readonly number[];
  /** 5xx yanıtlar. */
  errors: readonly number[];
  /** 4xx yanıtlar; kod listesi kısaltılsa da tam. */
  clientErrors: number;
  codes: readonly { code: number; count: number }[];
  otherCodes: number;
  /** WebSocket ve SSE; yanıt süresine katılmaz. */
  streams: number;
  /** Süresi ölçülen yanıtlar; 0 ise süreler ölçülmedi. */
  timed: number;
  averageUs: number;
  p95Us: number;
  pages: readonly TrafficPage[];
  visitors: readonly TrafficVisitor[];
  apps: readonly TrafficApp[];
}

type Raw = Record<string, unknown>;

function record(value: unknown): Raw {
  if (typeof value !== "object" || value === null || Array.isArray(value)) throw new Error(INVALID);
  return value as Raw;
}

function count(value: unknown): number {
  if (typeof value === "number" && Number.isSafeInteger(value) && value >= 0) return value;
  throw new Error(INVALID);
}

/** 64 bit sayı: protojson dize olarak yazıyor. */
function long(value: unknown): number {
  if (typeof value === "string" && /^\d{1,15}$/.test(value)) return Number(value);
  throw new Error(INVALID);
}

function text(value: unknown, ok: (s: string) => boolean): string {
  if (typeof value === "string" && ok(value)) return value;
  throw new Error(INVALID);
}

function list<T>(value: unknown, max: number, read: (row: Raw) => T): T[] {
  if (!Array.isArray(value) || value.length > max) throw new Error(INVALID);
  return value.map((row) => read(record(row)));
}

function seconds(value: unknown): number[] {
  if (!Array.isArray(value) || value.length !== SECONDS) throw new Error(INVALID);
  return value.map(count);
}

const app = (row: Raw) => text(row.app_id, (s) => /^[a-z][a-z0-9-]{0,31}$/.test(s));
// Görünmeyen ve yön değiştiren karakterler satırı başka gösterir.
const isPath = (s: string) => s === "other" || (s.startsWith("/") && s.length <= MAX_PATH && !/[\p{C}\p{Zl}\p{Zp}]/u.test(s));
const isAddress = (s: string) => /^[0-9a-f:.]{2,45}$/.test(s);

function code(value: unknown): number {
  const n = count(value);
  if (n < 100 || n > 999) throw new Error(INVALID);
  return n;
}

/** Köprünün yanıtı; biçim bozuksa fırlatır. */
export function parseTraffic(raw: unknown): Traffic {
  const r = record(raw);
  return {
    at: long(r.at_unix_ms),
    requests: seconds(r.requests),
    errors: seconds(r.errors),
    clientErrors: count(r.client_errors),
    codes: list(r.codes, MAX_ROWS, (row) => ({ code: code(row.code), count: count(row.count) })),
    otherCodes: count(r.other_codes),
    streams: count(r.streams),
    timed: count(r.timed),
    averageUs: long(r.average_us),
    p95Us: long(r.p95_us),
    pages: list(r.pages, MAX_ROWS, (row) => ({ app: app(row), path: text(row.path, isPath), count: count(row.count) })),
    visitors: list(r.visitors, MAX_ROWS, (row) => ({ app: app(row), ip: text(row.ip, isAddress), count: count(row.count), seen: long(row.seen_unix) })),
    apps: list(r.apps, MAX_ROWS, (row) => ({ app: app(row), count: count(row.count), errors: count(row.errors) })),
  };
}

const sum = (values: readonly number[]) => values.reduce((a, b) => a + b, 0);

export interface TrafficSummary {
  total: number;
  /** Son dakikanın ortalaması. */
  perSecond: number;
  peak: number;
  serverErrors: number;
  clientErrors: number;
  /** 5xx yüzdesi; istek yoksa null. */
  errorRate: number | null;
  averageUs: number | null;
  p95Us: number | null;
}

export function summary(t: Traffic): TrafficSummary {
  const total = sum(t.requests);
  const serverErrors = sum(t.errors);
  return {
    total,
    perSecond: total / SECONDS,
    peak: Math.max(...t.requests),
    serverErrors,
    clientErrors: t.clientErrors,
    errorRate: total > 0 ? (serverErrors / total) * 100 : null,
    averageUs: t.timed > 0 ? t.averageUs : null,
    p95Us: t.timed > 0 ? t.p95Us : null,
  };
}

export type CodeClass = "success" | "redirect" | "client" | "server" | "other";

export function codeClass(code: number): CodeClass {
  return ({ 2: "success", 3: "redirect", 4: "client", 5: "server" } as const)[Math.floor(code / 100)] ?? "other";
}

/** Sunucunun en uzun süre dilimi: bunun üstündeki p95 yalnız "daha uzun" demektir. */
export const LONGEST_US = 60_000_000;

/** Mikrosaniyeyi okunur yazar. */
export function duration(us: number, locale: string): string {
  const ms = us / 1000;
  if (Math.round(ms) >= 1000) return `${decimal(ms / 1000, 1, locale)} s`;
  return `${ms < 10 ? decimal(ms, 1, locale) : formatCount(Math.round(ms), locale)} ms`;
}

export type TrafficFailure = "unsupported" | "signin" | "failed";

/** Eski sunucu ve oturum isteyen sunucu hata değildir: yoklama durur, ne yapılacağı yazar. */
export function trafficFailure(error: unknown): TrafficFailure {
  if (error === undefined || error === null) return "failed";
  const message = errorText(error);
  if (/code = Unimplemented|unknown method GetTraffic/.test(message)) return "unsupported";
  return classifyFailure(message) === "totp" ? "signin" : "failed";
}

export interface TrafficView {
  state: "loading" | "live" | TrafficFailure;
  traffic: Traffic | null;
  /** Son başarılı okumanın anı, bu bilgisayarın saati. */
  readAt: number | null;
}

/** Ekrandaki görünümün geçişleri. Adresler yalnız son okuma başarılıyken durur. */
export const trafficView = {
  initial: { state: "loading", traffic: null, readAt: null } as TrafficView,
  read: (_: TrafficView, traffic: Traffic, now: number): TrafficView => ({ state: "live", traffic, readAt: now }),
  fail: (view: TrafficView, state: TrafficFailure, now: number): TrafficView =>
    state === "failed" && view.readAt !== null && now - view.readAt <= STALE_MS ? { ...trafficView.hide(view), state } : { state, traffic: null, readAt: null },
  hide: (view: TrafficView): TrafficView => (view.traffic && view.traffic.visitors.length > 0 ? { ...view, traffic: { ...view.traffic, visitors: [] } } : view),
};
