import { readableHost } from "./builds.ts";
import { alarmKindKey } from "./alarm-kinds.ts";
import type { Row } from "./applications.ts";
import type { FleetCard } from "./fleet.ts";
import type { AppUpdate, AutoDeploy, ManagedApp } from "./types.ts";

const sha = (v: unknown) => typeof v === "string" && /^[a-f0-9]{40}$/.test(v);

// Proto zamanı UTC'dir. Date.parse tek başına 31 Şubat'ı kabul eder.
function timestamp(v: unknown) {
  if (v === null) return true;
  if (typeof v !== "string" || !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,9})?Z$/.test(v)) return false;
  const date = new Date(v);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 19) === v.slice(0, 19);
}

// Uygulamanın dalı ile bu kayıt sunucuda ayrı okunur; arada dal değişirse uyuşmazlar. Bu yüzden
// yalnız biçim denetlenir: karşılaştırma bütün listeyi "bozuk yanıt" yapardı.
export function validAutoDeploy(value: unknown): value is AutoDeploy | null | undefined {
  // EmitUnpopulated eski sunucunun eksik alanını null yazar.
  if (value == null) return true;
  if (typeof value !== "object" || Array.isArray(value)) return false;
  const a = value as Record<string, unknown>;
  if (typeof a.enabled !== "boolean" || typeof a.branch !== "string" || (a.enabled && !a.branch)
    || typeof a.paused !== "boolean"
    || (a.seen_sha !== "" && !sha(a.seen_sha)) || !timestamp(a.checked_at) || !timestamp(a.attempted_at)
    || typeof a.check_error !== "string" || typeof a.release_id !== "string"
    || typeof a.detail !== "string" || typeof a.outcome !== "string") return false;
  return a.outcome === "" ? a.attempt_sha === "" && a.attempted_at === null : sha(a.attempt_sha) && a.attempted_at !== null;
}

const issues = ["failed", "build_failed", "proxy_pending", "drain_failed", "interrupted", "timed_out", "pre_deploy_failed", "post_deploy_failed"] as const;
export const outcomes = ["running", "success", ...issues, "unknown"] as const;
export const outcomeKey = (word: string) => outcomes.find((key) => key === word) ?? "unknown";

export function autoView({ spec, auto_deploy: a }: ManagedApp) {
  // Açmak uygulamanın dalını izletir; açıkken izlenen dal kaydın kendisindedir (iki okuma arasında ayrışabilirler).
  const branch = spec.git_branch;
  if (!a) return { state: "older", action: null, mark: null, branch } as const;
  if (!readableHost(spec.git_host)) return { state: "unavailable", action: null, mark: null, branch } as const;
  if (!a.enabled) return { state: "off", action: "on", mark: null, branch } as const;
  if (a.paused) return { state: "paused", action: "again", mark: "paused", branch } as const;
  const failed = a.check_error || issues.some((word) => word === a.outcome);
  const unknown = a.outcome && outcomeKey(a.outcome) === "unknown";
  return { state: "on", action: "off", mark: failed ? "failed" : unknown ? "unknown" : "on", branch: a.branch } as const;
}

// Satır işaretleri mevcut filo yoklamasından gelir. Saklanan veriye eklenmez.
export function fleetMarks(cards: readonly FleetCard[]) {
  const servers = new Map(cards.map(card => [card.profile.target,
    new Map(card.apps?.apps.map(app => [app.spec.app_id, app]))]));
  return (row: Row) => {
    if (!row.profile || !row.app || row.seen || row.locked || row.state === "failed") return null;
    const app = servers.get(row.profile.target)?.get(row.name);
    if (!app || app.spec.git_branch !== row.app.branch || app.spec.git_repo !== row.app.repository) return null;
    return autoView(app).mark;
  };
}

// Karma güncellemeyi bölme, ortam değerlerini konsola taşıma.
export function branchCommand(id: string, changes: AppUpdate) {
  const branch = changes.git_branch;
  if (Object.keys(changes).length !== 1 || !branch || !/^[a-zA-Z0-9_][a-zA-Z0-9_./-]*$/.test(branch)) return;
  return `app update -branch=${branch} ${id}`;
}

type Translate = (key: string, params?: Record<string, string>) => string;
export function alarmTitle(kind: string, t: Translate): string {
  const key = alarmKindKey(kind);
  return key ? t(key) : kind;
}

// Alarmda sonuç kodu yok. Yalnız sunucunun sabit cümlelerini çevir.
const details = new Map<string, typeof issues[number]>([
  ["Deploy failed before activation. Check the release and deploy manually.", "failed"],
  ["Build failed. Check the release and deploy manually.", "build_failed"],
  ["Activated, but the reverse proxy has not been reconciled. Check routing.", "proxy_pending"],
  ["Live, but old containers could not be stopped. Check the previous release.", "drain_failed"],
  ["Auto-deploy interrupted. Check the live release and deploy manually.", "interrupted"],
  ["Stopped after 45 minutes. Check the release and deploy manually.", "timed_out"],
  ["The pre-deploy command failed. The previous release is still live.", "pre_deploy_failed"],
  ["Live, but the post-deploy command failed. Check the release.", "post_deploy_failed"],
]);
const REPLACED = "This name now points to another repository. Turn auto-deploy off and on again to trust it.";

export function alarmDetail(kind: string, detail: string, t: Translate) {
  if (kind !== "auto_deploy_failed") return detail;
  if (detail === REPLACED) return t("auto.repository");
  return t(`auto.outcome.${details.get(detail) ?? "unknown"}`);
}

/** Sunucunun sabit cümleleri siteyi adıyla söyler (internal/autodeploy/apply.go). */
const CHECKS: readonly (readonly [RegExp, string])[] = [
  [/^(GitHub|GitLab) rate limit reached\.$/, "auto.limit"],
  [/^Cannot read the branch\. Check the (GitHub|GitLab) connection and branch\.$/, "auto.connection"],
  [/^Cannot read the repository\. Check the (GitHub|GitLab) connection and repository\.$/, "auto.repositoryUnread"],
];

export function checkError(error: string, t: Translate) {
  if (error === REPLACED) return t("auto.repository");
  for (const [pattern, key] of CHECKS) {
    const site = pattern.exec(error)?.[1];
    if (site) return t(key, { site });
  }
  return t("auto.checkUnknown");
}
