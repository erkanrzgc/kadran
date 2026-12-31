/**
 * Hata özeti (K-224). Yalnız aşağıda sayılan alanlar yazılır; hiçbir yanıt olduğu gibi
 * konmaz. Tek serbest metin bağlantı hatasıdır ve `scrub`tan geçer. Metin İngilizcedir:
 * GitHub'daki hata kaydına yapıştırılır. Kullanıcı kopyalamadan önce hepsini görür.
 */

import type { CheckLine, Findings } from "./problem-check.ts";
import type { VersionPayload } from "./types.ts";

const MAX_ERROR = 400;
const MIN_KNOWN = 3;

const RULES: readonly (readonly [RegExp, string])[] = [
  [/[\p{Cc}\p{Cf}]+/gu, " "],
  [/-----BEGIN [^-]*-----[\s\S]*?(?:-----END [^-]*-----|$)/g, "[key]"],
  [/\b[a-z][a-z0-9+.-]*:\/\/[^\s"'<>]+/gi, "[address]"],
  [/\bSHA256:[A-Za-z0-9+/=]+/g, "[fingerprint]"],
  [/\b(?:gh[pousr]_|github_pat_|glpat-|sk[-_])[A-Za-z0-9_-]+/g, "[token]"],
  [/\beyJ[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]*)+/g, "[token]"],
  [/\b[\w.-]*(?:password|passwd|secret|token|api[_-]?key|credential)[\w.-]*["']?\s*[:=]\s*(?:"[^"]*"?|'[^']*'?|[^\s,;]+)/gi, "[secret]"],
  [/\b[A-Z][A-Z0-9_]+=\S+/g, "[setting]"],
  [/[\w.+-]+@[\w.:[\]-]+/g, "[address]"],
  [/\b\d{1,3}(?:\.\d{1,3}){3}\b(?::\d+)?/g, "[address]"],
  [/\[?(?:[0-9a-f]{0,4}:){2,7}[0-9a-f]{0,4}\]?(?::\d+)?/gi, "[address]"],
  [/\b(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}\b/gi, "[address]"],
  [/(?:[A-Za-z]:\\|\/(?:home|Users|root)\/)\S*/g, "[path]"],
  [/\b[A-Za-z0-9+/_-]{32,}={0,2}/g, "[long text]"],
];

const escaped = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** Bilinen adlar (sunucu, uygulama, kullanıcı) ve sır biçimindeki her şey çıkarılır. */
export function scrub(text: string, known: readonly string[]): string {
  const names = known.filter((name) => name.length >= MIN_KNOWN).sort((a, b) => b.length - a.length);
  const hidden = names.reduce((out, name) => out.replace(new RegExp(escaped(name), "gi"), "[name]"), text);
  const clean = RULES.reduce((out, [rule, mark]) => out.replace(rule, mark), hidden).replace(/ {2,}/g, " ").trim();
  return clean.length > MAX_ERROR ? `${clean.slice(0, MAX_ERROR)}…` : clean;
}

/** Sunucudan gelen kısa değer: beklenen harflerin dışındaki her şey atılır. */
const short = (value: string | undefined) => (value ?? "").replace(/[^\w.+ ()-]/g, "").slice(0, 60) || "unknown";

export interface ReportInput {
  version: VersionPayload | null;
  found: Findings;
  lines: readonly CheckLine[];
  /** Metinde geçmemesi gereken adlar. */
  known: readonly string[];
}

export function bugReport({ version, found, lines, known }: ReportInput): string {
  const { status, alarms, failure } = found;
  const host = status?.host;
  const kinds = [...new Set((alarms?.alarms ?? []).map((a) => a.kind.replace(/[^a-z_]/g, "")))].join(", ");
  return [
    "Kadran problem summary",
    `Desktop app: ${short(version?.version)}`,
    `Server: ${short(status?.daemon_version)}, executor ${short(status?.executor_version)}`,
    `System: ${short(host?.os)}, ${short(host?.architecture)}, kernel ${short(host?.kernel_version)}, Docker ${short(host?.docker_version)}`,
    ...lines.map(({ id, level, text, value }) => `${id}: ${level} (${text}${value === undefined ? "" : ` ${value}`})`),
    `Open alarms: ${alarms ? kinds || "none" : "unknown"}`,
    ...(failure ? [`Error: ${scrub(failure, known)}`] : []),
  ].join("\n");
}
