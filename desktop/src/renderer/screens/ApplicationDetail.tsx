import { useCallback, useState } from "react";
import { isCancelled } from "../../shared/management.ts";
import { bridge } from "../bridge.ts";
import { BrandTile } from "../components/BrandTile.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { OperationDialog } from "../components/OperationDialog.tsx";
import { operations } from "../hooks/useApplications.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useResources } from "../hooks/useResources.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import type { Link, Release, Row, SiteResult } from "../lib/applications.ts";
import { formatTime, humanBytes, percentNumber, relativeTime } from "../lib/format.ts";
import { PLATFORMS, providerView, type Platform } from "../lib/providers.ts";
import { stateKey } from "../lib/railway.ts";
import { stateKey as vercelStateKey } from "../lib/vercel.ts";
import { AppLogs } from "./AppsScreen.tsx";

interface Props {
  row: Row;
  links: Link[];
  now: number;
  ready: boolean;
  result?: SiteResult;
  busy: boolean;
  onLogin: (name: string) => void;
  onOpen: (target: string, view: "apps") => void;
  onPlatform: (platform: Platform) => void;
}

export function PlaceTile({ row }: { row: Row }) {
  const brand = row.platform ? PLATFORMS[row.platform] : providerView(row.profile?.provider ?? "");
  return <BrandTile {...brand} />;
}

function SiteStatus({ row, result, ready }: Pick<Props, "row" | "result" | "ready">) {
  const t = useT();
  if (!row.domain || row.platform) return null;
  if (!result) return <span className="meta">{t(!row.checkable || ready ? "sites.unchecked" : "sites.checking")}</span>;
  const color = result.state === "open" ? "ok" : result.state === "responds" ? "warn" : "bad";
  return <span className="pill" data-testid="sites-status">
    <i className={`dot is-${color}`} />{t(`sites.${result.state}`, { code: result.code ?? "" })}
    {result.code != null && <span className="meta">{t("topbar.rtt", { ms: result.durationMs })}</span>}
  </span>;
}

function open(row: Row) {
  if (row.platform === "vercel") return bridge.openVercel(row.name);
  if (row.platform === "railway") return bridge.openRailway(row.service!);
  return bridge.openApp(row.profile!.target, row.name);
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

function Actions({ row, busy, onLogin, onOpen, onPlatform }: Props) {
  const t = useT();
  const [error, setError] = useState(false);
  const [action, setAction] = useState<Action | null>(null);
  const [logs, setLogs] = useState(false);
  const blocked = !!row.seen || row.state === "failed";
  const act = (fn: () => void) => row.locked ? onLogin(row.label) : fn();
  return <>
    <div className="sites-actions">
      <button className="btn btn-primary" data-testid="sites-open" disabled={!row.domain || (!row.platform && !row.checkable)}
        onClick={() => void open(row).then(() => setError(false), () => setError(true))}>
        <LineIcon name="external" />{t("sites.openSite")}</button>
      {row.platform ? <button className="btn btn-ghost" data-testid="sites-platform" onClick={() => onPlatform(row.platform!)}>
        <LineIcon name="settings" />{t("sites.manage", { platform: PLATFORMS[row.platform].name })}</button> : <>
        {(["deploy", "rollback"] as const).map(kind =>
          <button key={kind} className="btn btn-ghost" data-testid={`sites-${kind}`}
            disabled={busy || (!row.locked && (blocked || kind === "rollback" && !["live", "outside_history"].includes(row.state)))}
            onClick={() => act(() => setAction(kind))}>
            <LineIcon name={row.locked ? "lock" : kind} />{t(`action.${kind}`)}</button>)}
        <button className="btn btn-ghost" data-testid="sites-logs" aria-expanded={logs} disabled={!row.locked && blocked}
          onClick={() => act(() => setLogs(!logs))}>
          <LineIcon name={row.locked ? "lock" : "list"} />{t("apps.tab_logs")}</button>
        <button className="btn btn-ghost" data-testid="sites-settings" onClick={() => act(() => onOpen(row.profile!.target, "apps"))}>
          <LineIcon name={row.locked ? "lock" : "settings"} />{t("nav.settings")}</button>
      </>}
    </div>
    {error && <p role="alert" className="is-bad">{t("vc.openError")}</p>}
    {busy && <p role="status" className="meta">{t("operation.running")}</p>}
    {action && <OperationDialog action={action} appId={row.name} branch={row.app!.branch}
      pending={busy} error={null} onClose={() => setAction(null)}
      onConfirm={(ref, confirmation) => { setAction(null); run(row, action, ref, confirmation); }} />}
    {logs && <AppLogs target={row.profile!.target} appId={row.name} />}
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

function status(state: string, t: ReturnType<typeof useT>) {
  if (["built", "failed", "building"].includes(state)) {
    const code = "RELEASE_STATUS_" + state.toUpperCase();
    return t(`release.${code}`);
  }
  const key = stateKey(state) ?? vercelStateKey(state);
  return key ? t(key) : state;
}

function ReleaseInfo({ release, now }: { release: Release; now: number }) {
  const t = useT();
  const lang = useLanguage();
  return <div className="sites-release">
    <strong className={["failed", "ERROR", "FAILED", "CRASHED"].includes(release.state) ? "is-bad" : ""}>
      {status(release.state, t)}</strong>
    {release.commit && <span className="mono" dir="auto">{release.commit}</span>}
    <time className="meta" title={formatTime(release.time, lang)}>{relativeTime(release.time, now, lang)}</time>
  </div>;
}

async function history(target: string, name: string, platform?: Platform, service?: string): Promise<Release[]> {
  if (platform) {
    const deployments = platform === "railway" ? await bridge.railwayDeployments(service!) : await bridge.vercelDeployments(name);
    return deployments.map(d => ({ time: new Date(d.createdAt).toISOString(), state: d.state, commit: d.commitMessage }));
  }
  const data = await bridge.appGet(target, name);
  if (data.app.spec.app_id !== name) throw new Error("Unexpected application");
  return data.releases.filter(r => r.app_id === name).map(r => ({
    time: r.started_at ?? "", state: r.status.replace("RELEASE_STATUS_", "").toLowerCase(), commit: r.commit_sha.slice(0, 7),
  }));
}

function History({ row, now }: Pick<Props, "row" | "now">) {
  const t = useT();
  const { name, platform, service } = row;
  const target = row.profile?.target ?? "";
  const load = useCallback(() => history(target, name, platform, service), [target, name, platform, service]);
  const { data, loading, error } = useManagementQuery(load);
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
  const fresh = !row.seen && row.state !== "failed";
  return <article className="kart sites-detail" data-testid="sites-detail" data-place={row.place} data-name={row.name} data-key={row.key}>
    <header className="sites-identity">
      <PlaceTile row={row} />
      <div><h2>{row.name}</h2><span className="meta">{row.label}{row.seen && " · " + seen(row.seen)}</span></div>
      <SiteStatus {...props} />
    </header>
    <div className="mono sites-address">{row.domain || t(row.state === "failed" ? "sites.failed" : "sites.noDomain")}</div>
    <Actions {...props} />
    <Versions row={row} now={now} />
    {row.app && <>
      <div className="sites-source"><BrandTile icon="github" color="#24292f" size="sm" />
        <strong>{row.app.repository}</strong><span className="mono">{row.app.branch}</span></div>
      <dl className="sites-resources">
        <div><dt>{t("form.replicas")}</dt><dd>{row.app.replicas}</dd></div>
        {fresh && <Resources row={row} />}
      </dl>
    </>}
    {links.map(db => <div className="sites-source" key={db.engine}>
      <BrandTile icon={db.engine === "db" ? "postgresql" : "redis"} color={db.engine === "db" ? "var(--db-postgres)" : "var(--db-redis)"} size="sm" />
      <strong>{t(`db.${db.engine}`)}</strong>
      <span className="meta">{t(`db.${db.state}`)}{db.seen && " · " + seen(db.seen)}</span>
    </div>)}
    {fresh && <History row={row} now={now} />}
  </article>;
}
