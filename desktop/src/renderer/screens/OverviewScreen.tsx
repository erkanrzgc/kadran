import { useState } from "react";

import type { Profile } from "../bridge.ts";
import { DeploymentRows } from "../components/DeploymentRows.tsx";
import type { FleetView } from "../components/Rail.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { Activity } from "../components/overview/Activity.tsx";
import { Fleet } from "../components/overview/Fleet.tsx";
import { LiveTraffic } from "../components/overview/LiveTraffic.tsx";
import { Panel } from "../components/overview/Panel.tsx";
import { SITE_ROWS, Sites } from "../components/overview/Sites.tsx";
import { Bars, Levels, Spark, Split, Stat } from "../components/overview/Stat.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { SetupHelp } from "../components/SetupHelp.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { useFleetBackups } from "../hooks/useFleetBackups.ts";
import { useFleetResources } from "../hooks/useFleetResources.ts";
import { useFleetTraffic } from "../hooks/useFleetTraffic.ts";
import { useInventory } from "../hooks/useInventory.ts";
import { useRecentRecords } from "../hooks/useRecentRecords.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { alarmTitle } from "../lib/auto-deploy.ts";
import type { FleetCard } from "../lib/fleet.ts";
import { formatCount, formatUnix, humanBytes, relativeTime } from "../lib/format.ts";
import { answerTimes, dailyDeployments, mergeTraffic, missingTraffic, statusBar } from "../lib/overview-detail.ts";
import { alarmTile, attention, certificate, deploymentsOf, deploysTile, serversTile, sitesTile, siteSummary, stillChecking, type Destination } from "../lib/overview.ts";
import type { Platform } from "../lib/providers.ts";
import { AppIcon } from "../components/AppIcon.tsx";

const METER_POLL_MS = 5_000;
/** Seri bir dakikalık: bu aralıkta okununca hiçbir saniye kaçmaz. */
const TRAFFIC_POLL_MS = 10_000;
const ACTIVITY_PER_SERVER = 30;
const RECENT_ROWS = 6;
/** Bakılması gerekenlerin yanındayken en az bu kadar satır; o liste uzunsa ona uyar. */
const RECENT_BESIDE_NEEDS = 4;
const NEEDS_ROWS = 5;
const CERTIFICATE_ROWS = 4;

interface Props {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  clientVersion: string | null;
  platforms: readonly Platform[];
  onPlatform: (platform: Platform) => void;
  onOpen: (target: string) => void;
  onLogin: (name: string) => void;
  onNavigate: (view: FleetView) => void;
  onGo: (to: Destination) => void;
  onApp: (key: string) => void;
}

/** Bakılması gerekenler; hiçbiri yoksa bunu söyler (boş kalmaz). */
function Needs({ items, checking, blind, onGo }: { items: ReturnType<typeof attention>; checking: boolean; blind: number; onGo: (to: Destination) => void }) {
  const t = useT();
  const [all, setAll] = useState(false);
  const shown = all ? items : items.slice(0, NEEDS_ROWS);
  if (items.length === 0 && checking) return <p className="meta" role="status" data-testid="overview-checking">{t("overview.checking")}</p>;
  if (items.length === 0 && blind > 0) return <p className="meta" data-testid="overview-partly">{t("overview.calm_partly", { count: blind })}</p>;
  if (items.length === 0) return <p className="ov-calm" data-testid="overview-calm"><LineIcon name="check" />{t("overview.calm")}</p>;
  return (
    <ul className="ov-needs" data-testid="overview-needs">
      {shown.map(({ key, tone, text, params, go }) => (
        <li key={key}>
          <i className={`dot is-${tone}`} aria-hidden="true" />
          <span>{t(text, typeof params.kind === "string" ? { ...params, kind: alarmTitle(params.kind, t) } : params)}</span>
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
      <AppIcon row={row} size="sm" /><span className="ov-line-name">{row.domain}</span>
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

/** Açılış sayfası: tek bakışta ne çalışıyor, ne bozuk, yük ne, son ne oldu. */
export function OverviewScreen(props: Props) {
  const { profiles, cards, onNavigate } = props;
  const t = useT();
  const language = useLanguage();
  const { rows, site, loading, unread, login, down, problems, refresh } = useInventory();
  // Canlı sayılar oturum ister: giriş bekleyen sunucuya sorulmaz, boş bölümü de çizilmez.
  const ready = cards.filter((c) => c.state === "ready").map((c) => c.profile);
  const targets = ready.map((p) => p.target);
  const meters = useFleetResources(targets, METER_POLL_MS);
  const views = useFleetTraffic(targets, TRAFFIC_POLL_MS);
  const activity = useRecentRecords(ready, ready.length > 0, ACTIVITY_PER_SERVER);
  const traffic = mergeTraffic(views);
  // Hatırlanan satırı da olmayan sunucu ile okunamayan platform: orada ne çalıştığı bilinmiyor.
  const blind = [...login, ...down].filter((p) => !rows.some((row) => row.place === `server:${p.target}`)).length + problems.length;
  const sites = sitesTile(siteSummary(rows, site.checks), unread, blind);
  const servers = serversTile(cards);
  const alarms = alarmTile(cards);
  const answers = answerTimes(rows, site.checks);
  const recent = deploymentsOf(rows);
  const days = dailyDeployments(recent, site.now);
  const week = days.reduce((sum, day) => sum + day.ok + day.failed, 0);
  const failed = days.reduce((sum, day) => sum + day.failed, 0);
  const deploys = deploysTile({ week, failed, last: recent[0]?.release.time }, loading || unread, blind);
  const needs = attention({ rows, checks: site.checks, cards, offline: site.offline, now: site.now });
  const empty = profiles.length === 0 && props.platforms.length === 0;
  const ms = (value: number) => `${formatCount(value, language)} ms`;
  const deployments = (
    <Panel title={t("overview.recent")} icon="deploy" view="deployments" onNavigate={onNavigate}>
      {recent.length > 0 ? <DeploymentRows items={recent.slice(0, traffic ? RECENT_BESIDE_NEEDS : Math.min(RECENT_ROWS, Math.max(RECENT_BESIDE_NEEDS, needs.length)))} now={site.now} onOpen={props.onApp} />
        : <p className="meta">{t(loading ? "resource.loading" : blind > 0 ? "overview.sites_unread" : "overview.deploys_none", { count: blind })}</p>}
    </Panel>
  );
  return (
    <div className="screen overview" data-testid="screen-overview">
      <PageHead icon="overview" title={t("nav.overview")} note={t("overview.subtitle")}>
        <div className="head-actions">
          <RefreshButton onClick={refresh} testId="overview-refresh" />
        </div>
      </PageHead>
      {empty ? <SetupHelp /> : <>
        <div className="ov-tiles">
          <Stat view="apps" icon="layers" label={t("nav.apps")} value={sites.value} onNavigate={onNavigate} tone={sites.tone} note={t(sites.note, { count: sites.count })}>
            <Split parts={statusBar(rows, site.checks)} />
          </Stat>
          <Stat view="traffic" icon="activity" label={t("overview.traffic")} value={traffic ? formatCount(traffic.total, language) : "—"} onNavigate={onNavigate}
            note={t(!traffic ? missingTraffic(views, ready.length) : traffic.stale ? "overview.traffic_stale" : "overview.traffic_note")}>
            {traffic ? <Spark values={traffic.requests} /> : null}
          </Stat>
          <Stat view="domains" icon="clock" label={t("overview.answer")} value={answers ? formatCount(answers.median, language) : "—"} unit={answers ? "ms" : undefined} onNavigate={onNavigate}
            note={answers ? t("overview.answer_note", { time: ms(answers.slowest) }) : t(site.ready ? "overview.answer_none" : "sites.checking")}>
            {answers ? <Levels values={answers.values} /> : null}
          </Stat>
          <Stat view="deployments" icon="deploy" label={t("nav.deployments")} value={deploys.value} unit={deploys.value === String(week) ? t("overview.week", { count: week }) : undefined} onNavigate={onNavigate} tone={deploys.tone}
            note={t(deploys.note, { count: deploys.count, age: recent[0] ? relativeTime(recent[0].release.time, site.now, language) : "" })}>
            <Bars days={days} />
          </Stat>
          <Stat view="alarms" icon="bell" label={t("nav.alarms")} value={alarms.value} onNavigate={onNavigate} tone={alarms.tone} note={t(alarms.note, { count: alarms.count })}>
            <Split parts={[{ tone: alarms.tone, count: 1 }]} />
          </Stat>
          <Stat view="servers" icon="server" label={t("nav.servers")} value={servers.value} onNavigate={onNavigate} tone={servers.tone} note={t(servers.note, { count: servers.count })}>
            <Split parts={cards.map((card) => ({ tone: card.tone, count: 1 }))} />
          </Stat>
        </div>
        <div className="ov-pair">
          <div className="ov-stack">
          <Panel title={t("overview.needs")} icon="alert" note={needs.length > 0 ? String(needs.length) : undefined}>
            <Needs items={needs} checking={stillChecking(unread, cards, rows, site.checks, site.ready)} blind={blind} onGo={props.onGo} />
          </Panel>
          {traffic ? deployments : null}
          </div>
          {traffic ? (
            <Panel title={t("overview.traffic")} icon="activity" note={traffic.stale ? t("overview.traffic_stale") : t("overview.traffic_scope", { count: traffic.servers })} view="traffic" onNavigate={onNavigate}>
              <LiveTraffic traffic={traffic} profiles={profiles} />
            </Panel>
          ) : deployments}
        </div>
        {rows.length > 0 ? (
          <Panel title={t("overview.sites")} icon="layers" note={rows.length > SITE_ROWS ? t("overview.sites_note", { shown: SITE_ROWS, count: rows.length }) : String(rows.length)} view="apps" onNavigate={onNavigate}>
            <Sites rows={rows} checks={site.checks} traffic={views} now={site.now} onApp={props.onApp} />
          </Panel>
        ) : null}
        <Panel title={t("overview.infrastructure")} icon="server" view="servers" onNavigate={onNavigate}>
          <Fleet cards={cards} clientVersion={props.clientVersion} meters={meters} platforms={props.platforms} onOpen={props.onOpen} onLogin={props.onLogin} onPlatform={props.onPlatform} />
        </Panel>
        {traffic || ready.length > 0 ? (
          <div className="ov-pair">
            <Panel title={t("overview.activity")} icon="shield" view="audit" onNavigate={onNavigate}><Activity recent={activity} profiles={profiles} now={site.now} /></Panel>
          </div>
        ) : null}
        <div className="ov-pair">
          <Panel title={t("overview.certificates")} icon="lock" view="domains" onNavigate={onNavigate}><Certificates onApp={props.onApp} /></Panel>
          <Panel title={t("nav.backups")} icon="archive" view="backups" onNavigate={onNavigate}><Backups profiles={profiles} now={site.now} /></Panel>
        </div>
      </>}
    </div>
  );
}
