import { useCallback, useEffect, useRef, useState } from "react";

import { bridge } from "../bridge.ts";
import { AppRemoval } from "../components/AppRemoval.tsx";
import { AutoDeployMark, AutoDeployPanel } from "../components/AutoDeploy.tsx";
import { AppForm } from "../components/AppForm.tsx";
import { EmptyState } from "../components/EmptyState.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { OperationDialog, type AppAction } from "../components/OperationDialog.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { readApp } from "../hooks/appHistory.ts";
import { useConsoleCommand } from "../hooks/useConsoleCommand.ts";
import { leftoversLine } from "../lib/app-jobs.ts";
import { useManagementOperation } from "../hooks/useManagementOperation.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { autoView, branchCommand } from "../lib/auto-deploy.ts";
import { logsBody } from "../lib/logs-view.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { isCancelled } from "../../shared/management.ts";
import { formatTime } from "../lib/format.ts";
import type { Params } from "../lib/i18n.ts";
import { deletePath, draftToSpec, editableUpdate, releaseVersion, type AppDraft, vynkChoice } from "../lib/management.ts";
import type { AppDeletePayload, ManagedApp } from "../lib/types.ts";
import { HeadActions } from "../components/HeadActions.tsx";
import { PageTabs, type PageTab } from "../components/PageTabs.tsx";
import { Panel } from "../components/Panel.tsx";
import { useServerDetail } from "../hooks/useServerFrame.ts";

type Tab = "deployments" | "logs" | "configuration";
const DETAIL_TABS: readonly Omit<PageTab<Tab>, "label">[] = [
  { name: "deployments", icon: "deploy", testId: "app-tab-deployments" },
  { name: "logs", icon: "list", testId: "app-tab-logs" },
  { name: "configuration", icon: "settings", testId: "app-tab-configuration" },
];
interface Message { key: string; params?: Params; detail?: string; output?: string; truncated?: boolean }

interface AppsProps {
  revision: number;
  target: string | null;
  /** Başka bir sayfadan istenen: `app` varsa onun ayarları, yoksa yeni uygulama formu. */
  request?: { app?: string } | null;
  /** İstek bir kez geçerli: sayfa yeniden açılınca yinelenmez. */
  onStarted?: () => void;
}

export function AppsScreen({ target, revision, request = null, onStarted }: AppsProps) {
  const t = useT();
  const [selected, setSelected] = useState<string | null>(request?.app ?? null);
  const [tab, setTab] = useState<Tab>(request?.app ? "configuration" : "deployments");
  const [creating, setCreating] = useState(request !== null && !request.app);
  useEffect(() => {
    if (request) onStarted?.();
  }, [request, onStarted]);
  const [deleted, setDeleted] = useState<AppDeletePayload | null>(null);
  const [warning, setWarning] = useState<string>();
  if (!target) return <EmptyState icon="layers" title={t("apps.no_target")} body={t("apps.connect_first")} />;
  if (selected) return <AppDetail revision={revision} key={`${target}:${selected}`} target={target} appId={selected} start={tab} warning={warning} onBack={() => setSelected(null)} onDeleted={(result) => { setDeleted(result); setSelected(null); }} />;
  return <AppsList target={target} creating={creating} deleted={deleted} onCreate={setCreating} onSelect={(id, detail) => { setCreating(false); setDeleted(null); setWarning(detail); setTab("deployments"); setSelected(id); }} />;
}

function AppsList({ target, creating, deleted, onCreate, onSelect }: { target: string; creating: boolean; deleted: AppDeletePayload | null; onCreate: (value: boolean) => void; onSelect: (id: string, warning?: string) => void }) {
  const t = useT();
  const load = useCallback(() => bridge.appsList(target), [target]);
  const query = useManagementQuery(load);
  const operation = useManagementOperation();
  const toConsole = useConsoleCommand();
  const create = async (draft: AppDraft) => {
    const result = await operation.run(() => bridge.appCreate(target, draftToSpec(draft), vynkChoice(draft)));
    if (result?.app?.spec) onSelect(result.app.spec.app_id, result.volume_detail);
  };
  return (
    <div className="screen" data-testid="screen-apps">
      <HeadActions><RefreshButton disabled={query.loading || operation.pending} onClick={() => void query.reload()} testId="apps-refresh" /><button type="button" className="btn btn-primary" disabled={operation.pending || creating} onClick={() => { operation.clearError(); onCreate(true); }} data-testid="app-new"><LineIcon name="plus" />{t("apps.new")}</button></HeadActions>
      {operation.notice ? <p className="scope-note" role="status" data-testid="operation-notice">{operation.notice}</p> : null}
      {deleted ? <section className="panel" role="status" data-testid="app-deleted"><div className="well"><p className="is-ok" style={{ margin: 0 }}>{t("operation.deleted", { app: deleted.app_id, containers: deleted.containers_removed, releases: deleted.releases_deleted, deployments: deleted.deployments_deleted })}</p><p className="scope-note">{t("operation.volumes_kept", { names: deleted.volumes_kept.join(", ") || t("value.none") })}</p><button type="button" className="btn btn-ghost" onClick={() => toConsole(leftoversLine(deleted.app_id))} data-testid="app-deleted-clean"><LineIcon name="trash" />{t("operation.clean")}</button></div></section> : null}
      {creating ? <Panel icon="plus" title={t("apps.new")}><AppForm target={target} pending={operation.pending} error={operation.error} onSave={(draft) => void create(draft)} onCancel={() => onCreate(false)} /></Panel> : null}
      <section className="app-cards">
        {query.error ? <p className="operation-message is-bad" role="alert" data-testid="apps-error">{query.error}</p> : null}
        {query.loading ? <p className="meta" role="status">{t("resource.loading")}</p> : query.data?.apps.length === 0 ? <div className="resource-empty"><h3>{t("apps.empty_title")}</h3><p className="meta">{t("apps.empty_body")}</p></div> : null}
        <div className="resource-grid">
          {query.data?.apps.map((app) => app.spec ? <button type="button" className="resource-card" key={app.spec.app_id} onClick={() => onSelect(app.spec!.app_id)} data-testid={`app-card-${app.spec.app_id}`}>
            <span className="resource-card-top"><span className="ikon"><LineIcon name="layers" /></span><span className="kart-text"><span className="resource-card-title">{app.spec.app_id} <AutoDeployMark mark={autoView(app).mark} /></span><span className="resource-card-domain">{app.spec.domain || t("apps.no_domain")}</span></span></span><span className="kart-ic">{app.spec.image ? <><span className="mono">{app.spec.image}</span><span>{t("apps.from_image")}</span></> : <><span className="mono">{app.spec.git_owner}/{app.spec.git_repo}</span><span>{t("apps.branch", { branch: app.spec.git_branch })}</span></>}</span><span className="resource-card-foot"><span>{t("apps.releases", { count: app.release_count })}</span></span>
          </button> : null)}
        </div>
      </section>
    </div>
  );
}

function AppDetail({ target, revision, appId, start, warning, onBack, onDeleted }: { /** Yeni açılan uygulamanın uyarısı. */ warning: string | undefined; revision: number; target: string; appId: string; start: Tab; onBack: () => void; onDeleted: (result: AppDeletePayload) => void }) {
  const t = useT();
  const language = useLanguage();
  const [tab, setTab] = useState<Tab>(start);
  const [action, setAction] = useState<AppAction | null>(null);
  const [message, setMessage] = useState<Message | null>(warning ? { key: "operation.saved", detail: warning } : null);
  // at: okuma başlarken konsolda biten komut sayısı.
  const seen = useRef(revision);
  useEffect(() => { seen.current = revision; }, [revision]);
  const load = useCallback(async () => ({ at: seen.current, ...(await readApp(target, appId)) }), [target, appId]);
  const query = useManagementQuery(load);
  // Konsoldaki bir komut dalı ya da otomatik dağıtımı değiştirmiş olabilir: yalnız panel ile Deploy
  // penceresinin dalı yeniden okunur, açık form korunur.
  const { app: current = null, at } = query.data ?? {};
  const loadLatest = useCallback(async () => revision === at || !current ? current : (await readApp(target, appId)).app, [revision, at, current, target, appId]);
  const latest = useManagementQuery(loadLatest);
  const operation = useManagementOperation();
  const toConsole = useConsoleCommand();
  useServerDetail({ title: appId, parent: { label: t("sub.apps"), onOpen: onBack, testId: "apps-back", disabled: operation.pending } });
  const spec = query.data?.app?.spec;
  const active = query.data?.active_release_id;
  // Yerel kutuda vazgeçilince modal kapanır; "vazgeçildi" iletisi ekranda kalır.
  const closeDialog = () => setAction(null);
  const execute = async (ref: string, confirmation: string) => {
    if (!action || !query.data || !spec) return;
    setMessage(null);
    const performed = action;
    if (performed === "deploy") {
      const result = await operation.run(async () => {
        const value = await bridge.appDeploy(target, appId, ref);
        if (isCancelled(value)) return value;
        if (!value.release_id || !value.image_id) throw new Error(t("operation.no_success"));
        return value;
      }, closeDialog);
      if (!result) return;
      setMessage({ key: "operation.deployed", params: { release: result.release_id }, output: result.output, truncated: result.truncated });
    } else if (performed === "rollback") {
      const result = await operation.run(() => bridge.appRollback(target, appId, confirmation), closeDialog);
      if (!result) return;
      setMessage({ key: "operation.rolled_back", params: { from: result.from_release_id, to: result.to_release_id }, detail: result.recreated ? t("operation.recreated") : undefined });
    } else {
      if (deletePath(query.data) !== "dialog") return;
      const result = await operation.run(() => bridge.appDelete(target, appId, confirmation), closeDialog, `app delete ${appId}`);
      if (!result) return;
      onDeleted(result);
      return;
    }
    setAction(null);
    await query.reload();
  };
  const update = async (draft: AppDraft) => {
    if (!spec) return;
    setMessage(null);
    // Değişen alan yoksa sunucuya boş güncelleme gitmez (sunucu onu reddeder).
    const changes = editableUpdate(draft, spec);
    if (!changes) { setMessage({ key: "operation.no_changes" }); return; }
    const result = await operation.run(() => bridge.appUpdate(target, appId, changes, vynkChoice(draft)), undefined, branchCommand(appId, changes));
    if (!result) return;
    setMessage({ key: "operation.saved", detail: [result.proxy_detail, result.env_detail, result.volume_detail].filter(Boolean).join("\n") });
    await query.reload();
  };
  return (
    <div className="screen" data-testid="screen-app-detail">
      <HeadActions><button type="button" className="btn btn-primary" disabled={!latest.data || operation.pending} onClick={() => { operation.clearError(); setAction("deploy"); }} data-testid="app-deploy"><LineIcon name="deploy" />{t("action.deploy")}</button><button type="button" className="btn btn-ghost" disabled={!spec || !active || operation.pending} onClick={() => { operation.clearError(); setAction("rollback"); }} data-testid="app-rollback"><LineIcon name="rollback" />{t("action.rollback")}</button></HeadActions>
      <div className="page-top">
        <div className="server-head"><span className="ikon"><LineIcon name="layers" /></span><strong className="server-name mono">{appId}</strong><div className="server-chips"><span className="chip mono">{spec ? spec.image || `${spec.git_host}/${spec.git_owner}/${spec.git_repo}` : target}</span></div></div>
        {spec && query.data ? <PageTabs label={t("apps.tabs")} tabs={DETAIL_TABS.map((entry) => ({ ...entry, label: t(`apps.tab_${entry.name}`) }))} active={tab} onSelect={setTab} disabled={operation.pending} /> : null}
      </div>
      {operation.notice ? <p className="scope-note" role="status" data-testid="operation-notice">{operation.notice}</p> : null}
      {query.loading ? <p className="meta" role="status">{t("resource.loading")}</p> : null}
      {query.error ? <section className="panel"><div className="well"><p className="operation-message is-bad" role="alert" data-testid="app-detail-error">{query.error}</p><button type="button" className="btn btn-ghost" onClick={() => void query.reload()} data-testid="app-detail-retry"><LineIcon name="refresh" />{t("action.retry")}</button></div></section> : null}
      {message ? <section className="panel" role="status" data-testid="operation-result"><div className="well"><p className="is-ok" style={{ margin: 0 }}>{t(message.key, message.params)}</p>{message.detail ? <p className="operation-message">{message.detail}</p> : null}{message.output ? <details><summary>{t("operation.build_output")}</summary><pre className="log-output mono">{message.output}</pre></details> : null}{message.truncated ? <p className="scope-note">{t("logs.truncated")}</p> : null}</div></section> : null}
      {spec && query.data ? <>
        <section className="panel app-overview"><div className="well"><dl className="kv"><div><dt className="kv-label">{t("apps.active")}</dt><dd className="kv-value mono" data-testid="app-active-release">{active === undefined ? t("apps.active_unknown") : active || t("apps.not_deployed")}</dd></div><div><dt className="kv-label">{t("form.domain")}</dt><dd className="kv-value mono">{spec.domain || t("apps.no_domain")}</dd></div><div><dt className="kv-label">{t("form.replicas")}</dt><dd className="kv-value">{spec.replicas}</dd></div></dl></div></section>
        {latest.error ? <section className="panel"><div className="well"><p role="alert" className="operation-message is-bad">{latest.error}</p><button type="button" className="btn btn-ghost" onClick={() => void latest.reload()} data-testid="app-latest-retry"><LineIcon name="refresh" />{t("action.retry")}</button></div></section>
          : latest.data?.spec.image ? null : latest.data ? <AutoDeployPanel prepare={toConsole} app={latest.data} pending={operation.pending || query.loading} />
          : <p role="status" className="meta">{t("resource.loading")}</p>}
        <div className="app-content">{tab === "deployments" ? <Panel icon="deploy" title={t("apps.history")} actions={<RefreshButton disabled={operation.pending} onClick={() => void query.reload()} testId="app-detail-refresh" />}><p className="scope-note" style={{ marginTop: 0 }}>{t("apps.build_status_note")}</p><div className="release-list">
          {query.data.releases.length === 0 ? <p className="meta">{t("apps.no_releases")}</p> : null}
          {query.data.releases.map((release) => <details className="release-row" key={release.release_id} data-testid={`release-${release.release_id}`}><summary><span className="mono">{release.release_id}</span><span className="release-commit mono">{releaseVersion(release).slice(0, 12)}</span><span className={`badge is-${release.status === "RELEASE_STATUS_FAILED" ? "bad" : release.status === "RELEASE_STATUS_BUILT" ? "ok" : "warn"}`}>{t(`release.${release.status}`)}</span>{active === release.release_id ? <span className="pill is-ok">{t("apps.live")}</span> : null}</summary><dl className="rows"><div className="row"><dt>{t(release.image ? "release.source_image" : "release.commit")}</dt><dd className="mono">{release.image || release.commit_sha}</dd></div><div className="row"><dt>{t("release.image")}</dt><dd className="mono">{release.image_id || t("release.no_image")}</dd></div><div className="row"><dt>{t("release.started")}</dt><dd>{formatTime(release.started_at, language)}</dd></div><div className="row"><dt>{t("release.finished")}</dt><dd>{formatTime(release.finished_at, language)}</dd></div><div className="row"><dt>{t("release.detail")}</dt><dd className="operation-message">{release.detail || "—"}</dd></div></dl></details>)}
        </div></Panel> : tab === "logs" ? <AppLogs target={target} appId={appId} /> : <Panel icon="settings" title={t("apps.tab_configuration")}><AppForm target={target} original={spec} pending={operation.pending} error={operation.error} onSave={(draft) => void update(draft)} />{active ? <><p className="scope-note">{t("apps.delete_live")}</p><AppRemoval app={appId} prepare={toConsole} /></> : <div className="danger-zone"><h3>{t("apps.delete_title")}</h3><p className="scope-note">{t(active === undefined ? "apps.delete_unknown" : "apps.delete_scope")}</p><button type="button" className="btn btn-danger" disabled={deletePath(query.data) === "unknown" || operation.pending} onClick={() => { operation.clearError(); setAction("delete"); }} data-testid="app-delete"><LineIcon name="trash" />{t("action.delete")}</button></div>}</Panel>}</div>
      </> : null}
      {action && spec ? <OperationDialog action={action} appId={appId} branch={(latest.data?.spec ?? spec).git_branch} repository={spec.git_repo} {...(spec.image ? { image: (latest.data?.spec ?? spec).image ?? spec.image } : {})} pending={operation.pending} error={operation.error} onConfirm={(ref, confirmation) => void execute(ref, confirmation)} onClose={() => setAction(null)} /> : null}
    </div>
  );
}

export function AppLogs({ target, appId }: { target: string; appId: string }) {
  const t = useT();
  const [tail, setTail] = useState("100");
  const load = useCallback(() => bridge.appLogs(target, appId, Number(tail)), [target, appId, tail]);
  const query = useManagementQuery(load);
  // Hata varken veri yoktur: "günlük boş" yanlış iddiası çizilmez.
  const body = logsBody(query.data);
  return <Panel icon="list" title={t("apps.tab_logs")} note={t("logs.snapshot")} actions={<><label className="filter">{t("logs.tail")}<select className="sel" value={tail} onChange={(event) => setTail(event.target.value)} data-testid="logs-tail">{["100", "500", "1000"].map((value) => <option value={value} key={value}>{value}</option>)}</select></label><RefreshButton disabled={query.loading} onClick={() => void query.reload()} testId="logs-refresh" /></>}>{query.error ? <p className="operation-message is-bad" role="alert">{query.error}</p> : null}{query.loading ? <p className="meta" role="status">{t("resource.loading")}</p> : body.kind === "none" ? null : <pre className="log-output mono" data-testid="app-logs">{body.kind === "empty" ? t("logs.empty") : body.text}</pre>}{query.data?.truncated ? <p className="scope-note">{t("logs.truncated")}</p> : null}</Panel>;
}
