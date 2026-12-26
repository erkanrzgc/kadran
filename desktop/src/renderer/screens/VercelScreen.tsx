import { useCallback, useEffect, useState } from "react";
import { bridge } from "../bridge.ts";
import { FleetResults } from "../components/FleetResults.tsx";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { failure, type Deployment, type Project } from "../lib/vercel.ts";

const login = "vercel login";

function Problem({ message }: { message: string }) {
  const t = useT();
  const [label, setLabel] = useState("github.copy");
  const key = failure(message);
  const copy = () => bridge.copyText(login).then(() => setLabel("vc.copied"), () => setLabel("vc.copyError"));
  return <div role="alert" className="fleet-note">
    <span>{t(key)}</span>
    {key === "vc.login" && <><code>{login}</code><button className="btn btn-ghost" onClick={copy}>{t(label)}</button></>}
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
  return <div>
    <div className="db-row"><strong>{state}</strong><time className="meta">{new Date(row.createdAt).toLocaleString(language)}</time></div>
    {row.commitMessage && <p className="meta" dir="auto">{row.commitMessage}</p>}
  </div>;
}

function History({ name }: { name: string }) {
  const t = useT();
  const load = useCallback(() => bridge.vercelDeployments(name), [name]);
  const { data, error, loading } = useManagementQuery(load);
  if (error) return <Problem message={error} />;
  if (loading || !data?.length) return <p role="status" className="meta">{t(loading ? "resource.loading" : "vc.none")}</p>;
  return <section className="vc-history" data-testid="vc-history">
    {data.map(row => <Release key={row.id} row={row} />)}
  </section>;
}

function Card({ site }: { site: Project }) {
  const t = useT();
  const [expanded, toggle] = useState(false);
  const [failed, setFailed] = useState(false);
  const open = () => bridge.openVercel(site.name).then(() => setFailed(false), () => setFailed(true));
  return <article className="kart db-card">
    <div className="kart-bas">
      <span className="rozet" aria-hidden="true">{site.name[0]?.toUpperCase()}</span>
      <div className="kart-kim">
        <div className="kart-ad"><span title={site.name}>{site.name}</span></div>
        {site.address && <button className="vc-address" title={site.address} onClick={open}>{site.address}</button>}
      </div>
    </div>
    {site.production ? <Release row={site.production} /> : <p className="meta">{t("vc.none")}</p>}
    {failed && <p role="alert">{t("vc.openError")}</p>}
    <div className="kart-alt head-actions">
      <button className="btn btn-ghost" disabled={!site.address} onClick={open}>{t("vc.open")}</button>
      <button className="btn btn-ghost" data-testid="vc-more" aria-expanded={expanded} onClick={() => toggle(!expanded)}>{t("vc.history")}</button>
    </div>
    {expanded && <History name={site.name} />}
  </article>;
}

export function VercelScreen() {
  const t = useT();
  const { data, error, loading, reload } = useManagementQuery(bridge.vercelProjects);
  useEffect(() => () => { void bridge.cancelVercel().catch(() => {}); }, []);
  return <div className="screen">
    <header className="resource-head">
      <div><h1 className="title">{t("nav.vercel")}</h1><p className="meta">{t("vc.note")}</p></div>
      <button className="btn btn-ghost" data-testid="vc-refresh" onClick={reload}>{t("status.refresh")}</button>
    </header>
    {data?.incomplete && data.projects.length > 0 && <p className="fleet-note" role="status">{t("vc.partial")}</p>}
    {error ? <Problem message={error} /> : <FleetResults id="vercel" icon="globe" empty={data?.incomplete ? "vc.partial" : "vc.empty"}
      rows={data?.projects.length ?? 0} loading={loading} unread={[]}>
      <div className="izgara db-grid vc-grid">
        {data?.projects.map(site => <Card key={site.id} site={site} />)}
      </div>
    </FleetResults>}
  </div>;
}
