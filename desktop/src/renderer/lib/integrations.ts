/**
 * Integrations sayfasının saf mantığı (K-185). Kanal durumu sunucunun `status`
 * yanıtındaki `notify` alanından gelir; anahtar, adres ve sohbet kimliği orada
 * yok. Okunamayan, eski ya da tanınmayan durum "bilinmiyor" olur: ne "bağlı"
 * ne "bağlı değil" denir.
 */

import type { Profile } from "../bridge.ts";
import type { Tone } from "./chain.ts";
import { errorText } from "./errors.ts";
import { classifyFailure, type FleetCard } from "./fleet.ts";
import type { GitLabConnection } from "./gitlab.ts";
import { githubFailure, rejectedNotice, type GitHubConnection } from "./github.ts";

export const CHANNELS = ["telegram", "gmail", "discord", "slack"] as const;
export type Channel = (typeof CHANNELS)[number];

/**
 * `old`: sunucu bu bilgiyi vermeyecek kadar eski. `missing`: gönderici hiç
 * bildirmedi (kanal yok ya da henüz koşmadı). `unknown`: bildirdiği eski ya da
 * tanınmıyor.
 */
export type RowState = "loading" | "totp" | "unreachable" | "old" | "missing" | "unknown" | "off" | "pending" | "ok" | "failed";

export interface ServerRow {
  target: string;
  name: string;
  state: RowState;
  /** i18n anahtarı. */
  text: string;
  tone: Tone;
}

export interface ChannelRow extends ServerRow {
  /** Son başarılı gönderim, Unix ms; kayıt yoksa null. */
  lastSent: number | null;
}

export interface GitHubRow extends ServerRow {
  login: string;
}

interface ChannelReport {
  state: string;
  lastSent: number | null;
}

type Notify = { kind: "old" | "missing" | "unknown" } | { kind: "fresh"; channels: ReadonlyMap<Channel, ChannelReport> };

/** `Date`in taşıyabildiği son an; ötesi `toISOString` içinde hata fırlatır. */
const MAX_DATE = 8.64e15;

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
const isChannel = (v: unknown): v is Channel => CHANNELS.some((c) => c === v);

const TEXT = {
  loading: ["resource.loading", "muted"],
  totp: ["fleet.totp_required", "warn"],
  unreachable: ["fleet.unreachable", "bad"],
  old: ["integrations.old", "muted"],
  missing: ["integrations.missing", "muted"],
  unknown: ["integrations.unknown", "warn"],
  off: ["integrations.off", "muted"],
  pending: ["integrations.pending", "warn"],
  ok: ["integrations.ok", "ok"],
  failed: ["integrations.other", "bad"],
} as const satisfies Record<RowState, readonly [string, Tone]>;

const FAILED: Readonly<Record<string, string>> = {
  NOTIFY_STATE_CONFIG: "integrations.config",
  NOTIFY_STATE_AUTH: "integrations.auth",
  NOTIFY_STATE_NETWORK: "integrations.network",
  NOTIFY_STATE_OTHER: "integrations.other",
};

function row({ name, target }: Profile, state: RowState, text: string = TEXT[state][0]): ServerRow {
  return { target, name, state, text, tone: TEXT[state][1] };
}

/** `status` yanıtındaki `notify`; alan yoksa sunucu eskidir. Gönderici kanalsız satır yazmaz: boş liste bozuktur. */
export function readNotify(raw: unknown): Notify {
  if (raw === undefined) return { kind: "old" };
  if (!isRecord(raw)) return { kind: "unknown" };
  if (raw.report === "NOTIFY_REPORT_MISSING") return { kind: "missing" };
  if (raw.report !== "NOTIFY_REPORT_FRESH" || !Array.isArray(raw.channels) || !raw.channels.every(isRecord) || raw.channels.length === 0) return { kind: "unknown" };
  const channels = new Map<Channel, ChannelReport>();
  for (const { name, state, last_sent_unix } of raw.channels) {
    if (!isChannel(name)) continue;
    const ms = Number(last_sent_unix) * 1000;
    channels.set(name, { state: String(state), lastSent: ms > 0 && ms <= MAX_DATE ? ms : null });
  }
  return { kind: "fresh", channels };
}

export function channelRow(card: FleetCard, channel: Channel): ChannelRow {
  const plain = (state: RowState): ChannelRow => ({ ...row(card.profile, state), lastSent: null });
  if (card.state === "loading" || card.state === "totp" || card.state === "unreachable") return plain(card.state);
  const notify = readNotify(card.status?.notify);
  if (notify.kind !== "fresh") return plain(notify.kind);
  const report = notify.channels.get(channel);
  if (!report) return plain("off");
  const { state, lastSent } = report;
  if (state === "NOTIFY_STATE_OK") return { ...row(card.profile, "ok"), lastSent };
  const failed = Object.hasOwn(FAILED, state) ? FAILED[state] : undefined;
  return failed ? { ...row(card.profile, "failed", failed), lastSent } : plain("unknown");
}

/** Bir sunucunun `github.status` yanıtı ya da hatası. */
export interface GitHubResult {
  connection: GitHubConnection | null;
  error: string | null;
}

export function githubRow(profile: Profile, { connection, error }: GitHubResult): GitHubRow {
  const plain = (state: RowState, text?: string): GitHubRow => ({ ...row(profile, state, text), login: "" });
  if (!connection) {
    if (githubFailure(error) === "unsupported") return plain("old");
    return plain(classifyFailure(errorText(error)));
  }
  if (rejectedNotice(connection)) return plain("failed", "integrations.github_refused");
  switch (connection.state) {
    case "connected": return { ...plain("ok"), login: connection.login };
    case "pending": return plain("pending");
    case "not_connected": return plain("off");
    case "failed": return plain("failed", connection.failureKey ?? undefined);
  }
}

/** Bir sunucunun GitLab satırı; expires: anahtarın biteceği gün, bilinmiyorsa boş. */
export interface GitLabRow extends ServerRow {
  expires: string;
}

export function gitlabRow(profile: Profile, connection: GitLabConnection | null, error: string | null): GitLabRow {
  const plain = (state: RowState, text?: string): GitLabRow => ({ ...row(profile, state, text), expires: "" });
  if (!connection) return plain(githubFailure(error) === "unsupported" ? "old" : classifyFailure(errorText(error)));
  if (!connection.connected) return plain("off");
  if (connection.reconnectRequired) return plain("failed", "integrations.gitlab_refused");
  return { ...plain("ok"), expires: connection.expires };
}

/** Bağlıyken de anahtar değiştirilebilir: bitmeden yenisi yapıştırılır. */
export function gitlabActions(state: RowState): readonly ("connect" | "renew" | "off")[] {
  if (state === "ok") return ["renew", "off"];
  if (state === "failed") return ["connect", "off"];
  return state === "off" ? ["connect"] : [];
}

export type ChannelAction = "connect" | "test" | "off";

/** Satırın düğmeleri. Durum bilinmiyorken hepsi durur: kanal bağlı olabilir. */
export function channelActions(state: RowState): readonly ChannelAction[] {
  if (state === "ok") return ["test", "off"];
  if (state === "failed" || state === "unknown") return ["connect", "test", "off"];
  return state === "off" || state === "missing" ? ["connect"] : [];
}

/** Konsola yazılacak komutlar; hepsi yönetici sınıfında, Enter'a kullanıcı basar. */
export const notifyLine = {
  connect: (channel: Channel) => `notify ${channel}`,
  test: (channel: Channel) => `notify test ${channel}`,
  off: (channel: Channel) => `notify off ${channel}`,
} as const;

/** Cloudflare anahtarı sunucuda değil bu bilgisayarda durur (K-198). */
export interface CloudflareState {
  state: "off" | "ok" | "refused" | "unreachable";
  domains: string[];
}

export const CLOUDFLARE_TEXT = {
  off: { tone: "muted", text: "integrations.off" },
  ok: { tone: "ok", text: "integrations.ok" },
  refused: { tone: "bad", text: "integrations.auth" },
  unreachable: { tone: "warn", text: "integrations.network" },
} as const satisfies Record<CloudflareState["state"], { tone: string; text: string }>;
