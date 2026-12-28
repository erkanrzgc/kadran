import { useState, type ReactNode } from "react";

import type { Profile } from "../bridge.ts";
import { DeploymentRows } from "../components/DeploymentRows.tsx";
import type { FleetView } from "../components/Rail.tsx";
import { LineIcon, type LineIconName } from "../components/LineIcon.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { isFailedRelease } from "../components/ReleaseState.tsx";
import { ServerCards } from "../components/ServerCards.tsx";
import { SetupHelp } from "../components/SetupHelp.tsx";
import { useFleetBackups } from "../hooks/useFleetBackups.ts";
import { useFleetResources } from "../hooks/useFleetResources.ts";
import { useInventory } from "../hooks/useInventory.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { summarize, type FleetCard } from "../lib/fleet.ts";
import { formatUnix, humanBytes, relativeTime } from "../lib/format.ts";
import { alarmTile, attention, certificate, deploymentsOf, siteSummary, stillChecking, type Destination } from "../lib/overview.ts";
import type { Platform } from "../lib/providers.ts";
import { PlaceTile } from "./ApplicationDetail.tsx";

const METER_POLL_MS = 5_000;
const RECENT_ROWS = 6;
const NEEDS_ROWS = 5;
const CERTIFICATE_ROWS = 4;
const WEEK_MS = 7 * 86_400_000;

interface Props {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  clientVersion: string | null;
  platforms: readonly Platform[];
  onPlatform: (platform: Platform) => void;
  onOpen: (target: string) => void;
  onNewApp: (target: string) => void;
  onLogin: (name: string) => void;
  onEdit: (target: string) => void;
  onNavigate: (view: FleetView) => void;
  onGo: (to: Destination) => void;
  onApp: (key: string) => void;
}

interface TileProps {
  view: FleetView;
  icon: LineIconName;
  label: string;
  value: string;
  note: string;
  tone?: "ok" | "warn" | "bad" | "muted";
  onNavigate: (view: FleetView) => void;
}

function Tile({ view, icon, label, value, note, tone = "muted", onNavigate }: TileProps) {
  return (
    <button type="button" className="ov-tile" data-level={tone} onClick={() => onNavigate(view)} data-testid={`overview-${view}`}>
      <span className="ov-tile-head"><LineIcon name={icon} /><span>{label}</span></span>
      <strong>{value}</strong>
      <span className="ov-tile-note">{note}</span>
    </button>
  );
}

function Section({ title, icon, view, onNavigate, children }: { title: string; icon: LineIconName; view: FleetView; onNavigate: (view: FleetView) => void; children: ReactNode }) {
  const t = useT();
  return (
    <section className="ov-section">
      <div className="ov-head">
        <h2 className="section-title"><LineIcon name={icon} />{title}</h2>
        <button type="button" className="ov-more" onClick={() => onNavigate(view)} data-testid={`overview-more-${view}`}>{t("overview.all")}</button>
      </div>
      {children}
    </section>
  );
}

/** Bakılması gerekenler; hiçbiri yoksa bunu söyler (boş kalmaz). */
function Needs({ items, checking, onGo }: { items: ReturnType<typeof attention>; checking: boolean; onGo: (to: Destination) => void }) {
  const t = useT();
  const [all, setAll] = useState(false);
  const shown = all ? items : items.slice(0, NEEDS_ROWS);
  if (items.length === 0 && checking) return <p className="meta" role="status" data-testid="overview-checking">{t("overview.checking")}</p>;
  if (items.length === 0) return <p className="ov-calm" data-testid="overview-calm"><LineIcon name="check" />{t("overview.calm")}</p>;
  return (
    <ul className="ov-needs" data-testid="overview-needs">
      {shown.map(({ key, tone, text, params, go }) => (
        <li key={key}>
          <i className={`dot is-${tone}`} aria-hidden="true" />
          <span>{t(text, params)}</span>
          {go ? <button type="button" className="btn btn-ghost" onClick={() => onGo(go)} data-testid="overview-go"><LineIcon name="next" />{t(go.to === "login" ? "overview.sign_in" : "overview.open")}</button> : null}
        </li>
      ))}
      {items.length > NEEDS_ROWS ? <li><button type="button" className="ov-more" aria-expanded={all} onClick={() => setAll(!all)} data-testid="overview-needs-all">{t(all ? "overview.fewer" : "overview.show_all", { count: items.length })}</button></li> : null}
    </ul>
  );
}

function Certificates({ onApp }: { onApp: (key: string) => void }) {
  const t = useT();
  const { rows, site } = useInventory();
  const list = rows.flatMap((row) => {
    const cert = certificate(site.checks.get(row.key)?.certificateExpires, site.now);
    return cert ? [{ row, cert }] : [];
  }).sort((a, b) => a.cert.days - b.cert.days).slice(0, CERTIFICATE_ROWS);
  if (list.length === 0) return <p className="meta">{t(site.ready ? "domains.no_certificates" : "sites.checking")}</p>;
  return <div className="ov-list">{list.map(({ row, cert }) => (
    <button type="button" className="ov-line" key={row.key} onClick={() => onApp(row.key)} data-testid="overview-certificate">
      <PlaceTile row={row} size="sm" /><span className="ov-line-name">{row.domain}</span>
      <span className={`ov-line-note is-${cert.tone}`}>{t(cert.days < 0 ? "domains.expired" : "domains.days_left", { count: Math.max(0, cert.days) })}</span>
    </button>
  ))}</div>;
}

function Backups({ profiles, now }: { profiles: readonly Profile[]; now: number }) {
  const t = useT();
  const language = useLanguage();
  const { data, loading } = useFleetBackups(profiles, "");
  if (loading || !data) return <p className="meta">{t("resource.loading")}</p>;
  return <div className="ov-list">{data.map(({ profile, backups, failure }) => {
    const last = backups?.[0];
    return (
      <div className="ov-line" key={profile.target} data-testid={`overview-backup-${profile.target}`}>
        <LineIcon name="archive" /><span className="ov-line-name">{profile.name}</span>
        {last ? <span className="ov-line-note" title={formatUnix(last.taken_unix, language)}>{relativeTime(new Date(Number(last.taken_unix) * 1000).toISOString(), now, language)} · {humanBytes(last.bytes)}</span>
          : <span className="ov-line-note">{t(failure === "totp" ? "fleet.totp_required" : failure ? "fleet.unreachable" : "backups.never")}</span>}
      </div>
    );
  })}</div>;
}

/** Açılış sayfası: tek bakışta ne çalışıyor, ne bozuk, son ne oldu. */
export function OverviewScreen(props: Props) {
  const { profiles, cards, onNavigate } = props;
  const t = useT();
  const language = useLanguage();
  const { rows, site, loading, unread, refresh } = useInventory();
  const meters = useFleetResources(cards.filter((c) => c.state === "ready").map((c) => c.profile.target), METER_POLL_MS);
  const sites = siteSummary(rows, site.checks);
  const servers = summarize(cards);
  const alarms = alarmTile(cards);
  const recent = deploymentsOf(rows);
  const week = recent.filter((d) => site.now - Date.parse(d.release.time) < WEEK_MS);
  const failed = week.filter((d) => isFailedRelease(d.release.state)).length;
  const waiting = loading && rows.length === 0;
  const count = (n: number) => (waiting ? "…" : String(n));
  const needs = attention({ rows, checks: site.checks, cards, offline: site.offline, now: site.now });
  const empty = profiles.length === 0 && props.platforms.length === 0;
  return (
    <div className="screen overview" data-testid="screen-overview">
      <header className="resource-head">
        <div><h1 className="title">{t("nav.overview")}</h1><p className="meta">{t("overview.subtitle")}</p></div>
        <RefreshButton onClick={refresh} testId="overview-refresh" />
      </header>
      {empty ? <SetupHelp /> : <>
        <div className="ov-tiles">
          <Tile view="apps" icon="layers" label={t("nav.apps")} value={waiting ? "…" : `${sites.ok} / ${sites.total}`} onNavigate={onNavigate}
            tone={sites.problems > 0 ? "warn" : sites.ok > 0 ? "ok" : "muted"}
            note={sites.problems > 0 ? t("overview.sites_problem", { count: sites.problems }) : sites.unknown > 0 ? t("overview.sites_unknown", { count: sites.unknown }) : t("overview.sites_ok")} />
          <Tile view="deployments" icon="deploy" label={t("nav.deployments")} value={count(week.length)} onNavigate={onNavigate} tone={failed > 0 ? "warn" : "muted"}
            note={failed > 0 ? t("overview.deploys_failed", { count: failed }) : recent[0] ? t(week.length > 0 ? "overview.deploys_last" : "overview.deploys_idle", { age: relativeTime(recent[0].release.time, site.now, language) }) : t("overview.deploys_none")} />
          <Tile view="alarms" icon="bell" label={t("nav.alarms")} value={alarms.value} onNavigate={onNavigate} tone={alarms.tone}
            note={t(alarms.note, { count: alarms.count })} />
          <Tile view="servers" icon="server" label={t("nav.servers")} value={`${servers.ready + servers.warning} / ${servers.servers}`} onNavigate={onNavigate}
            tone={servers.failed > 0 ? "bad" : servers.signIn > 0 ? "warn" : "ok"}
            note={servers.failed > 0 ? t("fleet.sum_failed", { count: servers.failed }) : servers.signIn > 0 ? t("fleet.sum_sign_in", { count: servers.signIn }) : t("overview.servers_ok")} />
        </div>
        <Needs items={waiting ? [] : needs} checking={stillChecking(unread, cards, rows, site.checks, site.ready)} onGo={props.onGo} />
        <Section title={t("overview.infrastructure")} icon="server" view="servers" onNavigate={onNavigate}>
          <ServerCards cards={cards} clientVersion={props.clientVersion} meters={meters} onOpen={props.onOpen} onNewApp={props.onNewApp} onLogin={props.onLogin} onEdit={props.onEdit} platforms={props.platforms} onPlatform={props.onPlatform} />
        </Section>
        <Section title={t("overview.recent")} icon="deploy" view="deployments" onNavigate={onNavigate}>
          {recent.length > 0 ? <div className="well is-flush"><DeploymentRows items={recent.slice(0, RECENT_ROWS)} now={site.now} onOpen={props.onApp} /></div>
            : <p className="meta">{t(loading ? "resource.loading" : "overview.deploys_none")}</p>}
        </Section>
        <div className="ov-pair">
          <Section title={t("overview.certificates")} icon="lock" view="domains" onNavigate={onNavigate}><div className="well"><Certificates onApp={props.onApp} /></div></Section>
          <Section title={t("nav.backups")} icon="archive" view="backups" onNavigate={onNavigate}><div className="well"><Backups profiles={profiles} now={site.now} /></div></Section>
        </div>
      </>}
    </div>
  );
}
