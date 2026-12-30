/**
 * Güvenlik sayfasının saf mantığı (K-188). Ölçümler sunucunun `status`
 * yanıtındaki `security` alanından gelir; IP adresi orada yok. Okunamayan
 * ölçüm null ya da "unknown" kalır: sıfır, "yok" ya da "korunuyor" denmez.
 */

import type { Tone } from "./chain.ts";
import type { CardState, FleetCard } from "./fleet.ts";

/** `old`: sunucu bu bilgiyi vermeyecek kadar eski. `missing`: okuyucu henüz koşmadı. */
export type SecurityState = Exclude<CardState, "ready"> | "old" | "missing" | "unknown" | "ready";
export type Fail2ban = "none" | "stopped" | "running" | "broken" | "unknown";
export type Issue = "fail2ban" | "updates" | "reboot";

export interface ListeningPort {
  protocol: "tcp" | "udp";
  number: number;
}

interface Measures {
  /** Ölçümün anı, Unix ms. */
  checked: number | null;
  /** Son 24 saatte giriş yapamadan kapanan SSH bağlantısı. */
  rejected: number | null;
  fail2ban: Fail2ban;
  banned: number | null;
  bans: number | null;
  updates: number | null;
  securityUpdates: number | null;
  reboot: boolean;
  /** Paket listelerinin yenilendiği an, Unix ms. */
  lists: number | null;
  ports: readonly ListeningPort[] | null;
  morePorts: number;
  /** Kadran'ın kapattığı portlar; null: bilinmiyor. */
  closedPorts: readonly ListeningPort[] | null;
}

export interface SecurityView extends Measures {
  target: string;
  name: string;
  state: SecurityState;
  tone: Tone;
  issues: readonly Issue[];
}

const NOTHING: Measures = {
  checked: null, rejected: null, fail2ban: "unknown", banned: null, bans: null, updates: null, securityUpdates: null,
  reboot: false, lists: null, ports: null, morePorts: 0, closedPorts: null,
};

const FAIL2BAN: Readonly<Record<string, Fail2ban>> = {
  FAIL2BAN_STATE_NOT_INSTALLED: "none",
  FAIL2BAN_STATE_STOPPED: "stopped",
  FAIL2BAN_STATE_RUNNING: "running",
  FAIL2BAN_STATE_BROKEN: "broken",
};

/** `Date`in taşıyabildiği son an; ötesi `toISOString` içinde hata fırlatır. */
const MAX_DATE = 8.64e15;
const MAX_PORT = 65_535;

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
const count = (v: unknown): number | null => (typeof v === "number" && Number.isSafeInteger(v) && v >= 0 ? v : null);

function moment(seconds: unknown): number | null {
  const ms = Number(seconds) * 1000;
  return ms > 0 && ms <= MAX_DATE ? ms : null;
}

const isPort = (v: unknown): v is ListeningPort =>
  isRecord(v) && (v.protocol === "tcp" || v.protocol === "udp") && typeof v.number === "number" && Number.isInteger(v.number) && v.number > 0 && v.number <= MAX_PORT;

const plainPort = ({ protocol, number }: ListeningPort): ListeningPort => ({ protocol, number });

/** Bir satır bile tanınmazsa liste null: eksik liste "hepsi bu" diye gösterilmez. */
function readPorts(raw: Record<string, unknown>): ListeningPort[] | null {
  if (raw.ports_known !== true || !Array.isArray(raw.ports) || !raw.ports.every(isPort)) return null;
  return raw.ports.map(plainPort);
}

/** Kaydın anı yoksa liste bilinmiyor: boş liste "kapatılmış port yok" diye okunmaz. */
function readClosedPorts(raw: Record<string, unknown>): ListeningPort[] | null {
  if (moment(raw.closed_checked_unix) === null || !Array.isArray(raw.closed_ports) || !raw.closed_ports.every(isPort)) return null;
  return raw.closed_ports.map(plainPort);
}

function readMeasures(raw: Record<string, unknown>): Measures {
  const fail2ban = String(raw.fail2ban);
  return {
    checked: moment(raw.checked_unix),
    rejected: count(raw.rejected_logins),
    fail2ban: Object.hasOwn(FAIL2BAN, fail2ban) ? FAIL2BAN[fail2ban]! : "unknown",
    banned: fail2ban === "FAIL2BAN_STATE_RUNNING" ? count(raw.banned) : null,
    bans: count(raw.bans),
    updates: count(raw.updates),
    securityUpdates: count(raw.security_updates),
    reboot: raw.reboot_required === true,
    lists: moment(raw.lists_unix),
    ports: readPorts(raw),
    morePorts: count(raw.more_ports) ?? 0,
    closedPorts: readClosedPorts(raw),
  };
}

function verdict(m: Measures): Pick<SecurityView, "tone" | "issues"> {
  const issues: Issue[] = [
    ...(m.fail2ban === "running" || m.fail2ban === "unknown" ? [] : ["fail2ban" as const]),
    ...(m.securityUpdates ? ["updates" as const] : []),
    ...(m.reboot ? ["reboot" as const] : []),
  ];
  if (m.fail2ban === "broken") return { tone: "bad", issues };
  if (issues.length > 0) return { tone: "warn", issues };
  const read = m.fail2ban !== "unknown" && ![m.banned, m.bans, m.checked, m.rejected, m.updates, m.securityUpdates, m.ports].includes(null);
  return { tone: read ? "ok" : "muted", issues };
}

export function securityView(card: FleetCard): SecurityView {
  const { target, name } = card.profile;
  const plain = (state: SecurityState): SecurityView => ({ target, name, state, ...NOTHING, tone: "muted", issues: [] });
  if (card.state !== "ready") return plain(card.state);
  const raw = card.status?.security;
  if (raw === undefined) return plain("old");
  if (!isRecord(raw)) return plain("unknown");
  // Kapatılan portların kendi kaydı var: güvenlik raporu eskiyken de geçerlidir.
  const partial = (state: SecurityState): SecurityView => ({ ...plain(state), closedPorts: readClosedPorts(raw) });
  if (raw.report === "SECURITY_REPORT_MISSING") return partial("missing");
  if (raw.report !== "SECURITY_REPORT_FRESH") return partial("unknown");
  const measures = readMeasures(raw);
  return { target, name, state: "ready", ...measures, ...verdict(measures) };
}

export interface Total {
  /** Okunabilen sunucuların toplamı; hiçbiri okunamadıysa null. */
  value: number | null;
  /** Her sunucudan okundu. Eksik toplam "hiç yok" kanıtı değildir. */
  complete: boolean;
}

export interface FleetSecurity {
  rejected: Total;
  banned: Total;
  securityUpdates: Total;
  /** fail2ban'ın gerçekten engellediği sunucu sayısı. */
  blocking: Total;
  /** fail2ban'ının durumu bilinen sunucu sayısı; okunamayan "engellemiyor" sayılmaz. */
  checked: number;
  /** Toplamlardan en az biri eksik. */
  partial: boolean;
}

export function fleetSecurity(views: readonly SecurityView[]): FleetSecurity {
  const total = (values: readonly (number | null)[]): Total => {
    const known = values.filter((n) => n !== null);
    return { value: known.length === 0 ? null : known.reduce((a, b) => a + b, 0), complete: known.length === values.length };
  };
  const totals = {
    rejected: total(views.map((v) => v.rejected)),
    // Çalışmayan fail2ban'ın yasak sayısı yoktur; bu bir eksik okuma değildir.
    banned: total(views.filter((v) => v.fail2ban === "running" || v.fail2ban === "unknown").map((v) => v.banned)),
    securityUpdates: total(views.map((v) => v.securityUpdates)),
    blocking: total(views.map((v) => (v.fail2ban === "unknown" ? null : Number(v.fail2ban === "running")))),
  };
  return {
    ...totals,
    checked: views.filter((v) => v.fail2ban !== "unknown").length,
    partial: Object.values(totals).some((sum) => !sum.complete),
  };
}

const SERVICES: Readonly<Record<string, string>> = { "tcp/22": "SSH", "tcp/80": "HTTP", "tcp/443": "HTTPS", "udp/443": "HTTP/3" };

/** Portun alışılmış adı; dinleyenin gerçekten o olduğunu söylemez. */
export const portService = ({ protocol, number }: ListeningPort): string => SERVICES[`${protocol}/${number}`] ?? "";

export interface PortList {
  /** SSH ve web portları: kapatma düğmesi yok, kapatmak siteyi ya da girişi keser. */
  basic: readonly ListeningPort[];
  others: readonly (ListeningPort & { closed: boolean | null })[];
}

/** Kapatılan port dinleyicisi görünmese de listede kalır: yoksa açma düğmesi kaybolurdu. */
export function portList({ ports, closedPorts }: Pick<SecurityView, "ports" | "closedPorts">): PortList {
  const key = ({ protocol, number }: ListeningPort) => `${protocol}/${number}`;
  const closed = new Set((closedPorts ?? []).map(key));
  const listening = ports ?? [];
  const seen = new Set(listening.map(key));
  const all = [...listening, ...(closedPorts ?? []).filter((port) => !seen.has(key(port)))];
  const others = all.filter((port) => portService(port) === "" || closed.has(key(port))).map((port) => ({ ...port, closed: closedPorts === null ? null : closed.has(key(port)) }));
  return { basic: listening.filter((port) => portService(port) !== "" && !closed.has(key(port))), others: others.sort((a, b) => a.number - b.number) };
}

/** Komutun beklediği yazım: `3306/tcp`. */
export const portText = ({ protocol, number }: ListeningPort): string => `${number}/${protocol}`;

/** Konsola yazılacak komutlar; hepsi yönetici sınıfında, Enter'a kullanıcı basar. `unban` adresi bekler. */
export const securityLine = {
  bans: "security bans",
  unban: "security unban ",
  fail2ban: "security fail2ban",
  updates: "security updates",
  install: "security updates -install",
  close: "security close ",
  open: "security open ",
  vault: "vault save",
  vaultAgain: "vault save -again",
} as const;
