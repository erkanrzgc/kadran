import { useCallback, useEffect, useState } from "react";
import { isCancelled } from "../../shared/management.ts";
import { bridge } from "../bridge.ts";
import { AppIcon, PlaceLabel } from "../components/AppIcon.tsx";
import { AppFolders, DeployCommands } from "../components/AppJobs.tsx";
import { AppCleanup } from "../components/AppCleanup.tsx";
import { AppLimit } from "../components/AppLimit.tsx";
import { AppPages } from "../components/AppPages.tsx";
import { AppRemoval } from "../components/AppRemoval.tsx";
import { AppSleep } from "../components/AppSleep.tsx";
import { AppPreviews } from "../components/AppPreviews.tsx";
import { AppTraffic } from "../components/AppTraffic.tsx";
import { AutoDeployPanel } from "../components/AutoDeploy.tsx";
import { BrandTile, SourceTile } from "../components/BrandTile.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { OperationDialog } from "../components/OperationDialog.tsx";
import { ReleaseState } from "../components/ReleaseState.tsx";
import { StoreUpdate } from "../components/StoreUpdate.tsx";
import { readDetail } from "../hooks/appHistory.ts";
import { operations } from "../hooks/useApplications.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useResources } from "../hooks/useResources.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { fromImage, fromStore, operationBasis, siteNote, type Link, type Release, type Row, type SiteResult } from "../lib/applications.ts";
import { formatTime, humanBytes, percentNumber, relativeTime } from "../lib/format.ts";
import { canPreview } from "../lib/previews.ts";
import { PLATFORMS, type Platform } from "../lib/providers.ts";
import { AppLogs } from "./AppsScreen.tsx";

interface Props {
  row: Row;
  links: Link[];
  now: number;
  ready: boolean;
  result?: SiteResult;
  busy: boolean;
  /** Değişince geçmiş yeniden okunur; açık onay kutusu ve günlük yerinde kalır. */
  revision: string;
  prepare: (name: string, line: string) => void;
  onLogin: (name: string) => void;
  onSettings: (target: string, app: string) => void;
  onTraffic: (target: string, app: string) => void;
  onPlatform: (platform: Platform) => void;
  /** Bu uygulamanın dal önizlemeleri. */
  previews: readonly Row[];
  onPreview: (row: Row) => void;
}

function SiteStatus({ row, result, ready }: Pick<Props, "row" | "result" | "ready">) {
  const t = useT();
  if (!row.domain || row.platform) return null;
  if (!result) return <span className="meta" data-testid="sites-note">{t(siteNote(row, !!ready, "sites.unchecked"))}</span>;
  const color = result.state === "open" ? "ok" : result.state === "responds" ? "warn" : "bad";
  return <span className="pill" data-testid="sites-status">
    <i className={`dot is-${color}`} />{t(`sites.${result.state}`, { code: result.code ?? "" })}
    {result.state !== "no_answer" && <span className="meta">{t("topbar.rtt", { ms: result.durationMs })}</span>}
  </span>;
}

function open(row: Row) {
  if (row.platform === "vercel") return bridge.openVercel(row.name);
  if (row.platform === "railway") return bridge.openRailway(row.service!);
  return bridge.openApp(row.profile!.target, row.name, row.domain);
}

type Action = "deploy" | "rollback";
function run(row: Row, action: Action, ref: string, confirmation: string) {
  const target = row.profile!.target;
  void operations.start(row.key, row.label + " / " + row.name, async () => {
    try {
      const result = action === "deploy" ? await bridge.appDeploy(target, row.name, ref)
        : await bridge.appRollback(target, row.name, confirmation);
      if (isCancelled(result)) return "operation.cancelled";
      return action === "deploy" ? "sites.deployed" : "sites.rolledBack";
    } catch {
      return "sites.changeFailed";
    }
  });
}

function Actions({ row, busy, onLogin, onSettings, onPlatform }: Props) {
  const t = useT();
  const [failedAddress, setFailedAddress] = useState<string | null>(null);
  const [asking, setAsking] = useState<{ action: Action; basis: string } | null>(null);
  const [changed, setChanged] = useState(false);
  const [logs, setLogs] = useState(false);
  const blocked = !!row.seen || row.state === "failed";
  const act = (fn: () => void) => row.locked ? onLogin(row.label) : fn();
  const stale = asking !== null && operationBasis(row, asking.action) !== asking.basis;
  useEffect(() => {
    if (!stale) return;
    setAsking(null);
    setChanged(true);
  }, [stale]);
  const ask = (action: Action) => {
    const basis = operationBasis(row, action);
    setChanged(false);
    if (basis !== null) setAsking({ action, basis });
  };
  return <>
    <div className="sites-actions">
      <button className="btn btn-primary" data-testid="sites-open" disabled={!row.domain || (!row.platform && !row.checkable)}
        onClick={() => void open(row).then(() => setFailedAddress(null), () => setFailedAddress(row.domain))}>
        <LineIcon name="external" />{t("sites.openSite")}</button>
      {row.platform ? <button className="btn btn-ghost" data-testid="sites-platform" onClick={() => onPlatform(row.platform!)}>
        <LineIcon name="settings" />{t("sites.manage", { platform: PLATFORMS[row.platform].name })}</button> : <>
        {(["deploy", "rollback"] as const).map(kind =>
          <button key={kind} className="btn btn-ghost" data-testid={`sites-${kind}`}
            disabled={busy || (!row.locked && operationBasis(row, kind) === null)}
            onClick={() => act(() => ask(kind))}>
            <LineIcon name={row.locked ? "lock" : kind} />{t(`action.${kind}`)}</button>)}
        <button className="btn btn-ghost" data-testid="sites-logs" aria-expanded={logs} disabled={!row.locked && blocked}
          onClick={() => act(() => setLogs(!logs))}>
          <LineIcon name={row.locked ? "lock" : "list"} />{t("apps.tab_logs")}</button>
        {!row.app?.previewOf && <button className="btn btn-ghost" data-testid="sites-settings" onClick={() => act(() => onSettings(row.profile!.target, row.name))}>
          <LineIcon name={row.locked ? "lock" : "settings"} />{t("nav.settings")}</button>}
      </>}
    </div>
    {failedAddress === row.domain && <p role="alert" className="is-bad" data-testid="sites-open-failed">{t("vc.openError")}</p>}
    {changed && <p role="status" className="meta" data-testid="sites-changed">{t("sites.changed")}</p>}
    {busy && <p role="status" className="meta">{t("operation.running")}</p>}
    {asking && !stale && row.app && <OperationDialog action={asking.action} appId={row.name} branch={row.app.branch} repository={row.app.repository} {...(fromImage(row.app) ? { image: row.app.repository } : {})}
      pending={busy} error={null} onClose={() => setAsking(null)}
      onConfirm={(ref, confirmation) => { setAsking(null); run(row, asking.action, ref, confirmation); }} />}
    {logs && !blocked && <AppLogs key={row.live?.time} target={row.profile!.target} appId={row.name} />}
  </>;
}

function Resources({ row }: { row: Row }) {
  const t = useT();
  const language = useLanguage();
  const usage = useResources(row.profile!.target, 5000, true);
  const app = usage.state === "live" && usage.snapshot?.apps?.find(a => a.appId === row.name);
  const cpu = usage.rates?.apps.get(row.name)?.cpu;
  return <>
    <div><dt>{t("res.cpu")}</dt><dd>{app && cpu != null ? t("unit.percent", { value: percentNumber(cpu, language) }) : "—"}</dd></div>
    <div><dt>{t("res.memory")}</dt><dd>{app ? humanBytes(app.memory) : "—"}</dd></div>
  </>;
}

function ReleaseInfo({ release, now }: { release: Release; now: number }) {
  const t = useT();
  const lang = useLanguage();
  return <div className="sites-release">
    <ReleaseState state={release.state} />
    {release.commit && <span className="mono" dir="auto">{release.commit}</span>}
    <time className="meta" title={formatTime(release.time, lang)}>{relativeTime(release.time, now, lang)}</time>
  </div>;
}

function History({ data, loading, error, now }: { data?: Release[]; loading: boolean; error: string | null; now: number }) {
  const t = useT();
  return <section className="sites-history" data-testid="sites-history">
    <h3 className="section-title">{t("sites.history")}</h3>
    {!data?.length && <p className="meta">{t(loading ? "resource.loading" : error ? "sites.historyFailed" : "apps.no_releases")}</p>}
    {data?.slice(0, 5).map((release, i) => <ReleaseInfo key={i} release={release} now={now} />)}
  </section>;
}

function Versions({ row, now }: Pick<Props, "row" | "now">) {
  const t = useT();
  const empty = row.state === "failed" ? "sites.failed" : row.platform === "vercel" ? "vc.none" : "sites.never";
  return <div className="sites-versions">
    {!row.platform && <div data-testid="sites-live">
      <h3>{t("sites.live")}</h3>
      {row.live ? <ReleaseInfo release={row.live} now={now} /> : t(`sites.${row.state}`)}
    </div>}
    <div data-testid="sites-last">
      <h3>{t(row.platform === "vercel" ? "sites.production" : "sites.last")}</h3>
      {row.last ? <ReleaseInfo release={row.last} now={now} /> : t(empty)}
      {row.state === "STOPPED" && <strong className="is-bad">{t("rw.STOPPED")}</strong>}
    </div>
  </div>;
}

export function ApplicationDetail(props: Props) {
  const { row, links, now } = props;
  const t = useT();
  const lang = useLanguage();
  const seen = (time: string) => t("sites.seen", { age: relativeTime(time, now, lang) });
  const fresh = !row.locked && !row.seen && row.state !== "failed";
  const load = useCallback(async () => fresh ? readDetail(row) : null, [fresh, row.key, props.revision]);
  const { data, loading, error } = useManagementQuery(load);
  // Önizlemenin ayarı asıl uygulamadadır; sunucu onu tek başına değiştirmez.
  const preview = !!row.app?.previewOf;
  return <article className="kart sites-detail" data-testid="sites-detail" data-place={row.place} data-name={row.name} data-key={row.key}>
    <header className="sites-identity">
      <AppIcon row={row} />
      <div><h2>{row.name}</h2><span className="meta"><PlaceLabel row={row} />{row.seen && " · " + seen(row.seen)}</span></div>
      <SiteStatus {...props} />
    </header>
    <div className="mono sites-address">{row.domain || t(row.state === "failed" ? "sites.failed" : "sites.noDomain")}</div>
    {preview && <p className="meta" data-testid="preview-of">{t("previews.of", { name: row.app!.previewOf!, branch: row.app!.branch })}</p>}
    <Actions {...props} />
    <Versions row={row} now={now} />
    {fresh && data?.app && <StoreUpdate spec={data.app.spec} live={data.live} prepare={line => props.prepare(row.label, line)} />}
    {fresh && row.profile && data?.app && !data.app.spec.image && !preview && <AutoDeployPanel app={data.app} pending={props.busy}
      prepare={line => props.prepare(row.label, line)} />}
    {fresh && data?.app && canPreview(data.app.spec) && <AppPreviews key={"previews" + row.key} spec={data.app.spec} rows={props.previews} onOpen={props.onPreview}
      prepare={line => props.prepare(row.label, line)} />}
    {/* Mağaza uygulamasının tarifi sabittir, sunucu komutu reddeder. */}
    {fresh && row.profile && data?.app && !preview && !fromStore(data.app.spec.git_repo, data.app.spec.git_branch)
      && <DeployCommands key={"jobs" + row.key} spec={data.app.spec} prepare={line => props.prepare(row.label, line)} />}
    {fresh && row.domain && data?.app && !preview && <AppSleep app={data.app} prepare={line => props.prepare(row.label, line)} />}
    {fresh && row.domain && data?.app && !preview && <AppLimit spec={data.app.spec} prepare={line => props.prepare(row.label, line)} />}
    {fresh && row.domain && data?.app && !preview && <AppPages spec={data.app.spec} prepare={line => props.prepare(row.label, line)} />}
    {fresh && row.live && row.profile && data?.app && <AppCleanup app={data.app.spec.app_id} prepare={line => props.prepare(row.label, line)} />}
    {fresh && row.live && data?.app && <AppFolders spec={data.app.spec} prepare={line => props.prepare(row.label, line)} />}
    {row.app && <>
      <div className="sites-source"><SourceTile image={fromImage(row.app)} host={row.app.host} size="sm" />
        <strong>{row.app.repository}</strong>{fromImage(row.app) ? null : <span className="mono">{row.app.branch}</span>}</div>
      <dl className="sites-resources">
        <div><dt>{t("form.replicas")}</dt><dd>{row.app.replicas}</dd></div>
        {fresh && <Resources row={row} />}
      </dl>
    </>}
    {row.app && fresh && <AppTraffic key={props.revision} target={row.profile!.target} app={row.name} onOpen={() => props.onTraffic(row.profile!.target, row.name)} />}
    {links.map(db => <div className="sites-source" key={db.engine}>
      <BrandTile icon={db.engine === "db" ? "postgresql" : "redis"} color={db.engine === "db" ? "var(--db-postgres)" : "var(--db-redis)"} size="sm" />
      <strong>{t(`db.${db.engine}`)}</strong>
      <span className="meta">{t(`db.${db.state}`)}{db.seen && " · " + seen(db.seen)}</span>
    </div>)}
    {fresh && <History data={data?.releases} loading={loading} error={error} now={now} />}
    {fresh && row.profile && data?.app && !preview && <AppRemoval app={data.app.spec.app_id} prepare={line => props.prepare(row.label, line)} />}
  </article>;
}
