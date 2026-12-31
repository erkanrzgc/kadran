/**
 * "Sorunu kontrol et" (K-224): var olan salt okunur çağrıların sonucunu satırlara çevirir.
 * Ölçülemeyen satır "bilinmiyor"dur; hiçbir zaman "tamam" sayılmaz.
 */

import type { OverviewApp, SiteResult } from "./applications.ts";
import type { FixId } from "./fixes.ts";
import { classifyFailure, diskUsedPercent } from "./fleet.ts";
import { WARN_PERCENT } from "./resources.ts";
import type { AlarmsPayload, StatusPayload } from "./types.ts";

export type Level = "ok" | "warn" | "bad" | "unknown";

export const CHECKS = ["connection", "executor", "disk", "alarms", "app", "dns", "certificate", "site"] as const;
export type CheckId = (typeof CHECKS)[number];

export const SAID = [
  "unknown", "connected", "signin", "unreachable", "running", "stopped", "used", "open", "no_alarms", "live", "asleep", "last_failed", "not_running", "never",
  "points_here", "points_elsewhere", "no_record", "days_left", "bad_certificate", "answers", "code", "no_https", "no_answer",
] as const;
type Said = (typeof SAID)[number];

export interface CheckLine {
  id: CheckId;
  level: Level;
  /** `check.said.<text>`. */
  text: Said;
  value?: string | number;
  fix?: FixId;
}

/** Okunamayan her şey null; sebep yalnız bağlantıda gerekir. */
export interface Findings {
  status: StatusPayload | null;
  /** status okunamadıysa hata metni. */
  failure: string | null;
  ms: number;
  alarms: AlarmsPayload | null;
  /** Seçilen uygulama; seçilmediyse undefined, okunamadıysa null. */
  app?: OverviewApp | null;
  site?: SiteResult | null;
}

const DISK_FULL = 95;
const EXPIRES_SOON_DAYS = 14;
const DAY = 86_400_000;

export function checkLines(found: Findings, now: number): CheckLine[] {
  const lines = [connection(found), ...server(found)];
  if (found.app === undefined) return lines;
  return [...lines, app(found.app), ...(found.app?.domain ? site(found.site ?? null, now) : [])];
}

function connection({ status, failure, ms }: Findings): CheckLine {
  if (status) return { id: "connection", level: "ok", text: "connected", value: ms };
  if (classifyFailure(failure ?? "") === "totp") return { id: "connection", level: "warn", text: "signin", fix: "sign_in" };
  return { id: "connection", level: "bad", text: "unreachable", fix: "ssh" };
}

function server({ status, alarms }: Findings): CheckLine[] {
  const unknown = (id: CheckId): CheckLine => ({ id, level: "unknown", text: "unknown" });
  const disk = diskUsedPercent(status?.host ?? null);
  const open = alarms?.alarms.length ?? null;
  return [
    !status ? unknown("executor") : status.executor_reachable ? { id: "executor", level: "ok", text: "running" } : { id: "executor", level: "bad", text: "stopped", fix: "executor" },
    disk === null ? unknown("disk") : { id: "disk", level: disk >= DISK_FULL ? "bad" : disk >= WARN_PERCENT ? "warn" : "ok", text: "used", value: disk, ...(disk >= WARN_PERCENT ? { fix: "disk" as const } : {}) },
    open === null ? unknown("alarms") : { id: "alarms", level: open > 0 ? "warn" : "ok", text: open > 0 ? "open" : "no_alarms", value: open },
  ];
}

function app(found: OverviewApp | null): CheckLine {
  const line = (level: Level, text: Said, fix?: FixId): CheckLine => ({ id: "app", level, text, ...(fix ? { fix } : {}) });
  switch (found?.state) {
    case "live":
    case "outside_history":
      return found.asleep ? line("ok", "asleep") : found.last?.state === "failed" ? line("warn", "last_failed", "deploy_failed") : line("ok", "live");
    case "inactive":
      return line("bad", "not_running", "crashing");
    case "never":
      return line("warn", "never", "deploy_failed");
    default:
      return line("unknown", "unknown");
  }
}

function site(result: SiteResult | null, now: number): CheckLine[] {
  const expires = result?.certificateExpires ? Date.parse(result.certificateExpires) : NaN;
  const days = Math.floor((expires - now) / DAY);
  const line = (id: CheckId, level: Level, text: Said, more: Partial<CheckLine> = {}): CheckLine => ({ id, level, text, ...more });
  const dns = { server: line("dns", "ok", "points_here"), elsewhere: line("dns", "warn", "points_elsewhere", { fix: "dns" }), missing: line("dns", "bad", "no_record", { fix: "dns" }) };
  const answers = {
    open: () => line("site", "ok", "answers", { value: result!.durationMs }),
    responds: () => line("site", "warn", "code", { value: result!.code ?? 0, fix: "site_502" }),
    error: () => line("site", "bad", "code", { value: result!.code ?? 0, fix: "site_502" }),
    certificate_problem: () => line("site", "bad", "no_https", { fix: "certificate" }),
    no_answer: () => line("site", "bad", "no_answer", { fix: "site_down" }),
  };
  return [
    result?.points ? dns[result.points] : line("dns", "unknown", "unknown"),
    result?.state === "certificate_problem" ? line("certificate", "bad", "bad_certificate", { fix: "certificate" })
      : Number.isNaN(expires) ? line("certificate", "unknown", "unknown")
      : line("certificate", days < 0 ? "bad" : days < EXPIRES_SOON_DAYS ? "warn" : "ok", days < 0 ? "bad_certificate" : "days_left", { value: days, ...(days < EXPIRES_SOON_DAYS ? { fix: "certificate" as const } : {}) }),
    result ? answers[result.state]() : line("site", "unknown", "unknown"),
  ];
}
