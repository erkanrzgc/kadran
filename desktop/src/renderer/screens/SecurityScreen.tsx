import { useEffect, useState, type ReactNode } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { BrandTile } from "../components/BrandTile.tsx";
import { LineIcon, type LineIconName } from "../components/LineIcon.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import type { Tone } from "../lib/chain.ts";
import type { FleetCard } from "../lib/fleet.ts";
import { formatCount, formatTime, relativeTime } from "../lib/format.ts";
import { providerView } from "../lib/providers.ts";
import { fleetSecurity, portList, portService, portText, securityLine, securityView, type FleetSecurity, type SecurityView } from "../lib/security.ts";

interface Props {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  onRefresh: () => void;
  prepare: (name: string, line: string) => void;
  onLogin: (name: string) => void;
}

interface Vault {
  /** Vynk bu bilgisayarda kurulu; değilse satır hiç çizilmez. */
  readonly available: boolean;
  readonly saved: Readonly<Record<string, string>>;
}

/** Kartlar her komuttan sonra yenilenir; kayıt tarihi de onlarla birlikte okunur. */
function useVault(cards: Props["cards"]): Vault {
  const [vault, setVault] = useState<Vault>({ available: false, saved: {} });
  useEffect(() => {
    let alive = true;
    Promise.all([bridge.vynkInstalled(), bridge.vaultCopies()]).then(
      ([available, saved]) => { if (alive) setVault({ available, saved }); },
      () => {},
    );
    return () => { alive = false; };
  }, [cards]);
  return vault;
}

const FAIL2BAN_TONE = { running: "ok", broken: "bad", stopped: "warn", none: "warn", unknown: "muted" } as const satisfies Record<SecurityView["fail2ban"], Tone>;

const age = (ms: number, language: string) => relativeTime(new Date(ms).toISOString(), Date.now(), language);

function Total({ icon, label, value, unit, note, tone = "muted" }: { icon: LineIconName; label: string; value: number | null; unit?: string; note: string; tone?: Tone }) {
  const language = useLanguage();
  return (
    <div className="ov-tile is-still" data-level={tone}>
      <span className="ov-tile-head"><LineIcon name={icon} /><span>{label}</span></span>
      <span className="ov-tile-value"><strong>{value === null ? "—" : formatCount(value, language)}</strong>{unit && value !== null ? <span>{unit}</span> : null}</span>
      <span className="ov-tile-note" title={note}>{note}</span>
    </div>
  );
}

function Totals({ sum: { rejected, banned, securityUpdates: updates, blocking, checked } }: { sum: FleetSecurity }) {
  const t = useT();
  const covered = blocking.value === checked;
  return (
    <div className="ov-tiles sec-totals" data-testid="security-totals">
      <Total icon="lock" label={t("security.rejected")} value={rejected.value} note={t(rejected.complete ? "security.last_day" : "security.last_day_some")} />
      <Total icon="shield" label={t("security.blocking_servers")} value={blocking.value} unit={`/ ${checked}`} tone={blocking.value === null ? "muted" : !covered ? "warn" : blocking.complete ? "ok" : "muted"} note={t(blocking.value === null ? "security.unknown" : !covered ? "security.blocking_some" : blocking.complete ? "security.blocking_all" : "security.some_unread")} />
      <Total icon="user" label={t("security.banned")} value={banned.value} note={t(banned.complete ? "security.banned_note" : "security.some_unread")} />
      <Total icon="refresh" label={t("security.security_updates")} value={updates.value} tone={updates.value ? "warn" : updates.value === 0 && updates.complete ? "ok" : "muted"} note={t(updates.value === null ? "security.unknown" : updates.value > 0 ? "security.updates_waiting" : updates.complete ? "security.updates_none" : "security.some_unread")} />
    </div>
  );
}

function Cell({ icon, label, value, tone, note, children }: { icon: LineIconName; label: string; value: string; tone?: Tone; note: string; children?: ReactNode }) {
  return (
    <section className="sec-cell">
      <h3 className="sec-cell-head"><LineIcon name={icon} />{label}</h3>
      <p className="sec-cell-value">{tone ? <span className={`dot is-${tone}`} aria-hidden="true" /> : null}{value}</p>
      <p className="sec-cell-note">{note}</p>
      {children}
    </section>
  );
}

interface ActionProps {
  view: SecurityView;
  action: keyof typeof securityLine;
  icon: LineIconName;
  label: string;
  prepare: Props["prepare"];
}

function Action({ view, action, icon, label, prepare }: ActionProps) {
  return <button type="button" className="btn btn-ghost" aria-label={`${label}: ${view.name}`} onClick={() => prepare(view.name, securityLine[action])} data-testid={`security-${action}-${view.target}`}><LineIcon name={icon} />{label}</button>;
}

const HOURS = 24;

function RejectedCell({ view: { rejected } }: { view: SecurityView }) {
  const t = useT();
  const language = useLanguage();
  const hourly = Math.round((rejected ?? 0) / HOURS);
  return (
    <Cell icon="lock" label={t("security.rejected")} value={rejected === null ? t("security.unknown") : formatCount(rejected, language)} note={t(rejected === null ? "security.rejected_unread" : "security.rejected_note")}>
      {rejected ? <p className="chip sec-rate"><LineIcon name="clock" />{hourly > 0 ? t("security.per_hour", { count: hourly, n: formatCount(hourly, language) }) : t("security.under_hour")}</p> : null}
    </Cell>
  );
}

function BlockingCell({ view, prepare }: { view: SecurityView; prepare: Props["prepare"] }) {
  const t = useT();
  const language = useLanguage();
  const { fail2ban, banned, bans } = view;
  const counts = [banned === null ? "" : t("security.banned_now", { count: banned, n: formatCount(banned, language) }), bans === null ? "" : t("security.bans_day", { count: bans, n: formatCount(bans, language) })].filter(Boolean).join(" · ");
  return (
    <Cell icon="shield" label={t("security.blocking")} value={t(`security.fail2ban.${fail2ban}`)} tone={FAIL2BAN_TONE[fail2ban]} note={fail2ban === "running" && counts ? counts : t(`security.fail2ban_note.${fail2ban}`)}>
      <div className="sec-cell-actions">
        {fail2ban === "running" ? <>
          <Action view={view} action="bans" icon="list" label={t("security.action.bans")} prepare={prepare} />
          <Action view={view} action="unban" icon="user" label={t("security.action.unban")} prepare={prepare} />
        </> : <Action view={view} action="fail2ban" icon="shield" label={t(fail2ban === "none" ? "security.action.install_fail2ban" : "security.action.repair_fail2ban")} prepare={prepare} />}
      </div>
    </Cell>
  );
}

function UpdatesCell({ view, prepare }: { view: SecurityView; prepare: Props["prepare"] }) {
  const t = useT();
  const language = useLanguage();
  const { updates, securityUpdates, reboot, lists } = view;
  const value = updates === null ? t("security.unknown") : updates === 0 ? t("security.up_to_date") : t("security.waiting", { count: updates, n: formatCount(updates, language) });
  const note = [
    reboot ? t("security.reboot") : "",
    securityUpdates ? t("security.of_security", { count: securityUpdates, n: formatCount(securityUpdates, language) }) : "",
    lists === null ? "" : t("security.lists_age", { age: age(lists, language) }),
  ].filter(Boolean).join(" · ");
  return (
    <Cell icon="refresh" label={t("security.updates")} value={value} tone={securityUpdates || reboot ? "warn" : updates === null || securityUpdates === null ? "muted" : "ok"} note={note || t("security.lists_unknown")}>
      <div className="sec-cell-actions">
        <Action view={view} action="updates" icon="list" label={t("security.action.updates")} prepare={prepare} />
        {updates === 0 ? null : <Action view={view} action="install" icon="play" label={t("security.action.install")} prepare={prepare} />}
      </div>
    </Cell>
  );
}

type PortRow = ReturnType<typeof portList>["others"][number];

function PortItem({ port, view, prepare }: { port: PortRow; view: SecurityView; prepare: Props["prepare"] }) {
  const t = useT();
  const name = portText(port);
  const verb = port.closed ? "open" : "close";
  const label = t(`security.action.${verb}`);
  return (
    <li data-state={port.closed ? "closed" : "listening"}>
      <span className="mono">{name}</span>
      {port.closed ? <span className="sec-port-state"><LineIcon name="lock" />{t("security.port_closed")}</span> : null}
      {port.closed === null ? null : <button type="button" className="btn btn-ghost" aria-label={`${label}: ${name}, ${view.name}`} onClick={() => prepare(view.name, `${securityLine[verb]}${name}`)} data-testid={`security-port-${view.target}-${port.protocol}-${port.number}`}><LineIcon name={port.closed ? "globe" : "lock"} />{label}</button>}
    </li>
  );
}

function PortsCell({ view, prepare }: { view: SecurityView; prepare: Props["prepare"] }) {
  const t = useT();
  const { ports, morePorts } = view;
  const { basic, others } = portList(view);
  const value = ports === null ? t("security.unknown") : ports.length === 0 ? t("security.ports_none") : t("security.ports_count", { count: ports.length + morePorts });
  return (
    <Cell icon="globe" label={t("security.ports")} value={value} note={t("security.ports_note")}>
      {basic.length > 0 || morePorts > 0 ? (
        <ul className="sec-ports">
          {basic.map((port) => <li className="chip" key={`${port.protocol}/${port.number}`}><span className="mono">{portText(port)}</span>{portService(port)}</li>)}
          {morePorts > 0 ? <li className="chip">{t("security.ports_more", { count: morePorts })}</li> : null}
        </ul>
      ) : null}
      {others.length > 0 ? <ul className="sec-port-rows">{others.map((port) => <PortItem key={portText(port)} port={port} view={view} prepare={prepare} />)}</ul> : null}
    </Cell>
  );
}

/** Kasa anahtarının Vynk'teki kopyası (K-207). Anahtar burada hiç görünmez; düğme yalnız komutu yazar. */
function VaultRow({ view, saved, prepare }: { view: SecurityView; saved: string | null; prepare: Props["prepare"] }) {
  const t = useT();
  const language = useLanguage();
  return (
    <div className="sec-vault" data-testid={`security-vault-${view.target}`}>
      <LineIcon name="lock" />
      <p><strong>{t("security.vault")}</strong>{saved === null ? t("security.vault_note") : t("security.vault_saved", { time: formatTime(saved, language) })}</p>
      <Action view={view} action={saved === null ? "vault" : "vaultAgain"} icon="lock" label={t(saved === null ? "security.action.vault" : "security.action.vault_again")} prepare={prepare} />
    </div>
  );
}

function LoginButton({ view, onLogin }: { view: SecurityView; onLogin: Props["onLogin"] }) {
  const t = useT();
  return <button type="button" className="btn btn-ghost" aria-label={`${t("integrations.login")}: ${view.name}`} onClick={() => onLogin(view.name)} data-testid={`security-login-${view.target}`}><LineIcon name="lock" />{t("integrations.login")}</button>;
}

function ServerCard({ view, provider, vault, prepare, onLogin }: { view: SecurityView; provider: string | undefined; vault: Vault } & Pick<Props, "prepare" | "onLogin">) {
  const t = useT();
  const language = useLanguage();
  const brand = providerView(provider ?? "");
  const ready = view.state === "ready";
  const verdict = !ready ? t(`security.state.${view.state}`) : view.issues.length > 0 ? t("security.todo", { count: view.issues.length }) : t(view.tone === "ok" ? "security.all_good" : "security.not_all_read");
  return (
    <article className="kart sec-card" data-testid={`security-card-${view.target}`} data-state={view.state}>
      <div className="kart-bas">
        <BrandTile icon={brand.icon} color={brand.color} ink={brand.ink} />
        <span className="kart-kim">
          <span className="kart-ad"><span title={view.name}>{view.name}</span></span>
          {view.checked === null ? null : <span className="sag-ad">{t("security.checked", { age: age(view.checked, language) })}</span>}
        </span>
        <span className="pill sec-verdict"><span className={`pill-dot is-${view.tone}`} aria-hidden="true" />{verdict}</span>
        {view.state === "totp" ? <LoginButton view={view} onLogin={onLogin} /> : null}
      </div>
      {ready ? (
        <div className="kart-ic sec-cells">
          <RejectedCell view={view} />
          <BlockingCell view={view} prepare={prepare} />
          <UpdatesCell view={view} prepare={prepare} />
          <PortsCell view={view} prepare={prepare} />
        </div>
      ) : view.closedPorts?.length ? (
        <div className="kart-ic sec-cells"><PortsCell view={view} prepare={prepare} /></div>
      ) : null}
      {ready && vault.available ? <VaultRow view={view} saved={vault.saved[view.target] ?? null} prepare={prepare} /> : null}
    </article>
  );
}

/** Sunucuların güvenlik durumu (K-188). Düğmeler yönetici komutunu konsola yazar; Enter'a kullanıcı basar. */
export function SecurityScreen({ profiles, cards, onRefresh, prepare, onLogin }: Props) {
  const t = useT();
  const views = cards.map(securityView);
  const sum = fleetSecurity(views);
  const vault = useVault(cards);
  return (
    <div className="screen" data-testid="screen-security">
      <PageHead icon="lock" title={t("nav.security")} note={t("security.subtitle")}>
        <div className="head-actions"><RefreshButton onClick={onRefresh} testId="security-refresh" /></div>
      </PageHead>
      {profiles.length === 0 ? <p className="meta">{t("settings.no_servers")}</p> : <>
        <Totals sum={sum} />
        {sum.partial ? <p className="fleet-note" data-testid="security-partial">{t(views.some((v) => v.state === "loading") ? "security.still_reading" : "security.partial")}</p> : null}
        <div className="sec-cards">
          {views.map((view) => <ServerCard key={view.target} view={view} provider={profiles.find((p) => p.target === view.target)?.provider} vault={vault} prepare={prepare} onLogin={onLogin} />)}
        </div>
        <p className="meta">{t("security.note")}</p>
      </>}
    </div>
  );
}
