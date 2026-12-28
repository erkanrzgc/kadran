import { useCallback, useState } from "react";

import { bridge } from "../bridge.ts";
import { BrandTile } from "../components/BrandTile.tsx";
import { CommandLine } from "../components/CommandLine.tsx";
import { Notices } from "../components/Notices.tsx";
import { FleetResults } from "../components/FleetResults.tsx";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useOperations } from "../hooks/useOperations.ts";
import { useVercelProjects } from "../hooks/useVercelProjects.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { errorText } from "../lib/errors.ts";
import { Operations } from "../lib/operations.ts";
import { PLATFORMS } from "../lib/providers.ts";
import { failure, type Deployment, type Project } from "../lib/vercel.ts";

type Operation = "redeploy" | "promote" | { rollback: string };
type Change = (name: string, op: Operation) => void;
type Actions = { busy: boolean; change: Change };

const operations = new Operations();

function operate(name: string, op: Operation) {
  void operations.start(name, name, async () => {
    try {
      const ok = await (op === "promote" ? bridge.vercelPromote(name)
        : op === "redeploy" ? bridge.vercelRedeploy(name) : bridge.vercelRollback(name, op.rollback));
      return !ok ? "vc.cancelled" : op === "promote" ? "vc.promoted" : op === "redeploy" ? "vc.started" : "vc.rolled";
    } catch (err) {
      const key = failure(errorText(err));
      return key === "vc.error" ? "vc.unknown" : key;
    }
  });
}

function Problem({ message }: { message: string }) {
  const t = useT();
  const key = failure(message);
  return <div role="alert" className="fleet-note">
    <span>{t(key)}</span>
    {key === "vc.login" && <CommandLine command={PLATFORMS.vercel.login} />}
  </div>;
}

const states = new Map([
  ["READY", "vc.READY"], ["ERROR", "vc.ERROR"], ["BUILDING", "vc.BUILDING"],
  ["QUEUED", "vc.QUEUED"], ["CANCELED", "vc.CANCELED"], ["INITIALIZING", "vc.INITIALIZING"], ["PENDING", "vc.PENDING"], ["BLOCKED", "vc.BLOCKED"],
]);

function Release({ row }: { row: Deployment }) {
  const t = useT();
  const language = useLanguage();
  const key = states.get(row.state);
  const state = key ? t(key) : row.state.replaceAll("_", " ");
  const bad = row.state === "ERROR" || row.state === "BLOCKED";
  return <div>
    <div className="db-row"><strong className={bad ? "is-bad" : undefined}>{bad && <span aria-hidden="true">⚠ </span>}{state}</strong><time className="meta">{new Date(row.createdAt).toLocaleString(language)}</time></div>
    {row.commitMessage && <p className="meta" dir="auto">{row.commitMessage}</p>}
  </div>;
}

function History({ name, busy, change }: { name: string } & Actions) {
  const t = useT();
  const load = useCallback(() => bridge.vercelDeployments(name), [name]);
  const { data, error, loading } = useManagementQuery(load);
  if (error) return <Problem message={error} />;
  if (loading || !data?.length) return <p role="status" className="meta">{t(loading ? "resource.loading" : "vc.none")}</p>;
  return <section className="vc-history" data-testid="vc-history">
    {data.map(row => <div key={row.id}>
      <Release row={row} />
      {row.rollbackEligible && <button className="btn btn-ghost" data-testid="vc-rollback" aria-disabled={busy}
        onClick={() => change(name, { rollback: row.id })}>{t("vc.rollback")}</button>}
    </div>)}
  </section>;
}

function Card({ site, busy, change }: { site: Project } & Actions) {
  const t = useT();
  const [expanded, toggle] = useState(false);
  const [failed, setFailed] = useState(false);
  const open = () => bridge.openVercel(site.name).then(() => setFailed(false), () => setFailed(true));
  return <article className="kart db-card" data-site={site.name} aria-busy={busy}>
    <div className="kart-bas">
      <BrandTile icon="vercel" color={PLATFORMS.vercel.color} />
      <div className="kart-kim">
        <div className="kart-ad"><span title={site.name}>{site.name}</span></div>
        {site.address && <button className="vc-address" title={site.address} onClick={open}>{site.address}</button>}
      </div>
    </div>
    {site.production ? <Release row={site.production} /> : <p className="meta">{t("vc.none")}</p>}
    {site.autoAssignCustomDomains === false && <div data-testid="vc-paused">
      <p role="status"><span aria-hidden="true">⚠ </span>{t("vc.paused")}</p>
      <button className="btn btn-ghost" data-testid="vc-promote" aria-disabled={busy}
        onClick={() => change(site.name, "promote")}>{t("vc.promote")}</button>
    </div>}
    {failed && <p role="alert">{t("vc.openError")}</p>}
    <div className="kart-alt head-actions">
      <button className="btn btn-ghost" disabled={!site.address} onClick={open}>{t("vc.open")}</button>
      <button className="btn btn-ghost" data-testid="vc-more" aria-expanded={expanded} onClick={() => toggle(!expanded)}>{t("vc.history")}</button>
      {site.production && <button className="btn btn-ghost" data-testid="vc-redeploy" aria-disabled={busy}
        onClick={() => change(site.name, "redeploy")}>{t(busy ? "vc.working" : "vc.redeploy")}</button>}
    </div>
    {expanded && <History name={site.name} busy={busy} change={change} />}
  </article>;
}

export function VercelScreen() {
  const t = useT();
  const { data, error, loading, reload } = useVercelProjects();
  const { refresh, busy, notices, clearNotices } = useOperations(operations, reload);
  return <div className="screen">
    <header className="resource-head">
      <div><h1 className="title">{PLATFORMS.vercel.name}</h1><p className="meta">{t("vc.note")}</p></div>
      <button className="btn btn-ghost" ref={refresh} data-testid="vc-refresh" onClick={() => { clearNotices(); void reload(); }}>{t("status.refresh")}</button>
    </header>
    {notices.length > 0 && <Notices notices={notices} id="vc-result" />}
    {data?.incomplete && data.projects.length > 0 && <p className="fleet-note" role="status">{t("vc.partial")}</p>}
    {error ? <Problem message={error} /> : <FleetResults id="vercel" icon="globe" empty={data?.incomplete ? "vc.partial" : "vc.empty"}
      rows={data?.projects.length ?? 0} loading={loading} unread={[]}>
      <div className="izgara db-grid vc-grid">
        {data?.projects.map(site => <Card key={site.id} site={site} busy={busy.has(site.name)} change={operate} />)}
      </div>
    </FleetResults>}
  </div>;
}
