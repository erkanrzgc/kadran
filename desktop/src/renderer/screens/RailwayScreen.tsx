import { useCallback, useState } from "react";

import { bridge } from "../bridge.ts";
import { BrandTile } from "../components/BrandTile.tsx";
import { CommandLine } from "../components/CommandLine.tsx";
import { Notices } from "../components/Notices.tsx";
import { FleetResults } from "../components/FleetResults.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { useInventory } from "../hooks/useInventory.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useOperations } from "../hooks/useOperations.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { errorText } from "../lib/errors.ts";
import { Operations } from "../lib/operations.ts";
import { PLATFORMS } from "../lib/providers.ts";
import { failure, isBad, operationFailure, stateKey, type Service } from "../lib/railway.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { PageHead } from "../components/PageHead.tsx";

type Change = "deploy" | "restart";
type Panel = "deployments" | "logs";

const operations = new Operations();

function change(service: Service, action: Change) {
  void operations.start(service.key, `${service.name} · ${service.project} · ${service.environment}`, async () => {
    try {
      const ok = await (action === "deploy" ? bridge.railwayDeploy(service.key) : bridge.railwayRestart(service.key));
      if (!ok) return "vc.cancelled";
      return action === "deploy" ? "rw.deployStarted" : "rw.restarted";
    } catch (err) {
      return operationFailure(errorText(err));
    }
  });
}

function Problem({ message }: { message: string }) {
  const t = useT();
  const key = failure(message);
  return <div role="alert" className="fleet-note">
    <span>{t(key)}</span>
    {key === "vc.login" && <CommandLine command={PLATFORMS.railway.login} />}
  </div>;
}

function State({ state, at, message }: { state: string; at: number; message?: string }) {
  const t = useT();
  const language = useLanguage();
  const key = stateKey(state);
  const bad = isBad(state);
  return <div>
    <div className="db-row">
      <strong data-testid="rw-state" className={bad ? "is-bad" : undefined}>{bad && <span aria-hidden="true">⚠ </span>}{key ? t(key) : state.replaceAll("_", " ")}</strong>
      <time className="meta">{new Date(at).toLocaleString(language)}</time>
    </div>
    {message && <p className="meta" dir="auto">{message}</p>}
  </div>;
}

function Deployments({ id }: { id: string }) {
  const t = useT();
  const load = useCallback(() => bridge.railwayDeployments(id), [id]);
  const { data, error, loading } = useManagementQuery(load);
  if (error) return <Problem message={error} />;
  if (loading || !data?.length) return <p role="status" className="meta">{t(loading ? "resource.loading" : "rw.none")}</p>;
  return <section className="vc-history" data-testid="rw-deployments">
    {data.map((row) => <div key={row.id}><State state={row.state} at={row.createdAt} message={row.commitMessage} /></div>)}
  </section>;
}

function Logs({ id }: { id: string }) {
  const t = useT();
  const language = useLanguage();
  const load = useCallback(() => bridge.railwayLogs(id), [id]);
  const { data, error, loading, reload } = useManagementQuery(load);
  if (error) return <Problem message={error} />;
  if (loading || !data?.length) return <p role="status" className="meta">{t(loading ? "resource.loading" : "rw.noLogs")}</p>;
  return <section>
    <pre className="rw-logs mono" tabIndex={0} aria-label={t("rw.logs")} data-testid="rw-logs">
      {data.map((line, i) => <span key={i}><time>{new Date(line.at).toLocaleTimeString(language)}</time> {line.message}{"\n"}</span>)}
    </pre>
    <button type="button" className="btn btn-ghost" onClick={() => void reload()} data-testid="rw-reload-logs"><LineIcon name="refresh" />{t("rw.reloadLogs")}</button>
  </section>;
}

function Card({ service, busy }: { service: Service; busy: boolean }) {
  const t = useT();
  const [panel, setPanel] = useState<Panel | null>(null);
  const [failed, setFailed] = useState(false);
  const open = () => bridge.openRailway(service.key).then(() => setFailed(false), () => setFailed(true));
  const toggle = (next: Panel) => setPanel(panel === next ? null : next);
  return <article className="kart db-card" data-service={service.name} aria-busy={busy}>
    <div className="kart-bas">
      <BrandTile icon="railway" color={PLATFORMS.railway.color} />
      <div className="kart-kim">
        <div className="kart-ad"><span title={service.name}>{service.name}</span></div>
        <span className="sag-ad">{service.project} · {service.environment}</span>
      </div>
    </div>
    <div className="kart-ic">
      {service.address && <button type="button" className="vc-address" title={service.address} onClick={open} data-testid="rw-address">{service.address}</button>}
      {service.deployedAt > 0 ? <State state={service.stopped ? "STOPPED" : service.state} at={service.deployedAt} /> : <p className="meta">{t("rw.none")}</p>}
      {failed && <p role="alert">{t("vc.openError")}</p>}
    </div>
    <div className="kart-alt head-actions">
      <button type="button" className="btn btn-ghost" disabled={!service.address} onClick={open} data-testid="rw-open"><LineIcon name="external" />{t("vc.open")}</button>
      <button type="button" className="btn btn-ghost" data-testid="rw-history" aria-expanded={panel === "deployments"} onClick={() => toggle("deployments")}><LineIcon name="clock" />{t("vc.history")}</button>
      <button type="button" className="btn btn-ghost" data-testid="rw-open-logs" aria-expanded={panel === "logs"} onClick={() => toggle("logs")}><LineIcon name="list" />{t("rw.logs")}</button>
      <button type="button" className="btn btn-ghost" data-testid="rw-deploy" aria-disabled={busy} onClick={() => change(service, "deploy")}><LineIcon name="deploy" />{t(busy ? "vc.working" : "rw.deploy")}</button>
      {service.deployedAt > 0 && <button type="button" className="btn btn-ghost" data-testid="rw-restart" aria-disabled={busy} onClick={() => change(service, "restart")}><LineIcon name="refresh" />{t("rw.restart")}</button>}
    </div>
    {panel === "deployments" && <div className="kart-ic is-ek"><Deployments id={service.key} /></div>}
    {panel === "logs" && <div className="kart-ic is-ek"><Logs id={service.key} /></div>}
  </article>;
}

export function RailwayScreen({ onServers }: { onServers: () => void }) {
  const t = useT();
  const { data, error, loading, reload } = useInventory().railway;
  const { refresh, busy, notices, clearNotices } = useOperations(operations, reload);
  return <div className="screen" data-testid="screen-railway">
    <PageHead icon="railway" parents={[{ label: t("nav.servers"), onOpen: onServers, testId: "crumb-servers" }]} title={PLATFORMS.railway.name} note={t("rw.note")}>
      <div className="head-actions">
        <RefreshButton ref={refresh} onClick={() => { clearNotices(); void reload(); }} testId="rw-refresh" />
      </div>
    </PageHead>
    {notices.length > 0 && <Notices notices={notices} id="rw-result" />}
    {data?.incomplete && data.services.length > 0 && <p className="fleet-note" role="status">{t("rw.partial")}</p>}
    {error ? <Problem message={error} /> : <FleetResults id="railway" icon="layers" empty={data?.incomplete ? "rw.partial" : "rw.empty"}
      rows={data?.services.length ?? 0} loading={loading} unread={[]}>
      <div className="izgara db-grid vc-grid">
        {data?.services.map((service) => <Card key={service.key} service={service} busy={busy.has(service.key)} />)}
      </div>
    </FleetResults>}
  </div>;
}
