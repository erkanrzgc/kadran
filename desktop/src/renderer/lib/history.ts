/**
 * Geçmiş (K-218): sunucunun sakladığı saatlik trafik ve 30 günlük kaynak ölçümleri.
 * Saf: DOM ve köprü yok. Ölçülmeyen saat ve nokta null kalır; sıfır "hiç istek yok" demektir.
 */

import { errorText } from "./errors.ts";
import { classifyFailure } from "./fleet.ts";

const HOUR = 3600;
const INVALID = "invalid history";

export interface HistoryHour { hour: number; requests: number; errors: number; covered: number }

export interface HistoryPoint {
  at: number;
  /** Yüzde. */
  cpu: number | null;
  memory: number | null;
  disk: number | null;
  /** Bayt/sn. */
  netRx: number | null;
  netTx: number | null;
}

export interface History {
  /** Sunucunun saati, Unix saniyesi. */
  at: number;
  step: number;
  traffic: readonly HistoryHour[];
  host: readonly HistoryPoint[];
}

type Raw = Record<string, unknown>;

/** 64 bit sayı protojson'da dizedir, 32 bit sayı sayı. */
function whole(value: unknown): number {
  const n = typeof value === "string" && /^\d{1,15}$/.test(value) ? Number(value) : value;
  if (typeof n === "number" && Number.isSafeInteger(n) && n >= 0) return n;
  throw new Error(INVALID);
}

const maybe = (value: unknown): number | null => (value === null || value === undefined ? null : whole(value));

function rows<T>(value: unknown, max: number, read: (row: Raw) => T): T[] {
  if (!Array.isArray(value) || value.length > max) throw new Error(INVALID);
  return value.map((row: unknown) => {
    if (typeof row !== "object" || row === null) throw new Error(INVALID);
    return read(row as Raw);
  });
}

function share(used: unknown, total: unknown): number | null {
  const [u, t] = [maybe(used), maybe(total)];
  return u === null || t === null || t === 0 ? null : Math.min(100, (u / t) * 100);
}

/** Köprünün yanıtı; biçim bozuksa fırlatır. */
export function parseHistory(raw: unknown): History {
  if (typeof raw !== "object" || raw === null) throw new Error(INVALID);
  const r = raw as Raw;
  const step = whole(r.step_seconds);
  if (step === 0) throw new Error(INVALID);
  return {
    at: whole(r.at_unix),
    step,
    traffic: rows(r.traffic, 721, (h) => ({ hour: whole(h.hour_unix), requests: whole(h.requests), errors: whole(h.errors), covered: whole(h.covered_seconds) })),
    host: rows(r.host, 1000, (p) => {
      const cpu = maybe(p.cpu_permille);
      return {
        at: whole(p.at_unix), cpu: cpu === null ? null : cpu / 10,
        memory: share(p.memory_used_bytes, p.memory_total_bytes), disk: share(p.disk_used_bytes, p.disk_total_bytes),
        netRx: maybe(p.net_rx_per_second), netTx: maybe(p.net_tx_per_second),
      };
    }),
  };
}

/** Kaynak geçmişinde seçilebilen aralıklar, saat; sunucu 30 gün saklar. */
export const HISTORY_RANGES = { day: 24, week: 168, month: 720 } as const;

export interface HourSlot {
  hour: number;
  /** null: o saat hiç ölçülmedi. */
  requests: number | null;
  errors: number;
  /** Saatin tamamı ölçülmedi: sayı eksik olabilir. Süren saat eksik sayılmaz. */
  partial: boolean;
}

/** Bir saatte kaçırılan en çok bu kadar saniye söylenmez: yeniden başlatma ve okuma aralığı. */
const SLACK = 120;

/** Son `hours` saat, eskiden yeniye; sonuncusu içinde bulunulan saat. */
export function hourSlots(h: History, hours = 24): HourSlot[] {
  const current = Math.floor(h.at / HOUR) * HOUR;
  const known = new Map(h.traffic.map((row) => [row.hour, row]));
  return Array.from({ length: hours }, (_, i) => {
    const hour = current - (hours - 1 - i) * HOUR;
    const row = known.get(hour);
    const passed = Math.min(HOUR, h.at - hour);
    return row === undefined ? { hour, requests: null, errors: 0, partial: false } : { hour, requests: row.requests, errors: row.errors, partial: row.covered + SLACK < passed };
  });
}

/** Ölçümleri aralığın eşit adımlarına yerleştirir; boş kalan adım null'dur ve çizgi orada kopar. */
export function hostSeries(h: History, hours: number): { times: number[]; points: (HistoryPoint | null)[] } {
  const last = Math.floor(h.at / h.step) * h.step;
  const count = Math.floor((hours * HOUR) / h.step);
  const known = new Map(h.host.map((p) => [Math.floor(p.at / h.step), p]));
  const times = Array.from({ length: count }, (_, i) => last - (count - 1 - i) * h.step);
  return { times, points: times.map((at) => known.get(at / h.step) ?? null) };
}

export type HistoryFailure = "unsupported" | "signin" | "failed";

/** v0.32.1'den eski sunucu geçmiş tutmaz; hata değildir. */
export function historyFailure(error: unknown): HistoryFailure {
  const message = errorText(error);
  if (/code = Unimplemented|unknown method GetHistory/.test(message)) return "unsupported";
  return classifyFailure(message) === "totp" ? "signin" : "failed";
}

/**
 * Noktalardan geçen yumuşak eğri (monoton kübik): tepe ve çukur uydurmaz, sıfırın altına inmez.
 * Noktalar eşit aralıklıdır.
 */
export function smoothPath(values: readonly number[], width: number, height: number, max: number): string {
  if (values.length < 2 || max <= 0) return "";
  const dx = width / (values.length - 1);
  const y = values.map((v) => height - (Math.min(v, max) / max) * height);
  const slope = y.slice(1).map((next, i) => next - y[i]!);
  const tangent = y.map((_, i) => {
    const [a, b] = [slope[i - 1] ?? 0, slope[i] ?? 0];
    if (i === 0 || i === y.length - 1 || a * b <= 0) return 0;
    return (2 * a * b) / (a + b);
  });
  const f = (n: number) => n.toFixed(1);
  return y.slice(1).reduce(
    (path, next, i) => `${path} C${f((i + 1 / 3) * dx)} ${f(y[i]! + tangent[i]! / 3)} ${f((i + 2 / 3) * dx)} ${f(next - tangent[i + 1]! / 3)} ${f((i + 1) * dx)} ${f(next)}`,
    `M0.0 ${f(y[0]!)}`,
  );
}
