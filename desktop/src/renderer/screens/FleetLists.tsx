import type { Profile } from "../bridge.ts";
import { FleetResults } from "../components/FleetResults.tsx";
import { OperationsTable } from "../components/OperationsTable.tsx";
import { useRecentRecords } from "../hooks/useRecentRecords.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { classifyFailure, coverage, mergeOperations, type FleetCard } from "../lib/fleet.ts";
import { formatUnix } from "../lib/format.ts";

const AUDIT_ROWS = 100;
const AUDIT_PER_SERVER = 100;

interface ListProps {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  onLogin: (name: string) => void;
  onServers: () => void;
  onOpen: (target: string, view?: "apps" | "alarms" | "audit") => void;
}

/** Tüm uygulamalar: salt okunur. Satıra basınca o sunucunun uygulamaları açılır. */
export function FleetApps({ cards, onOpen, onLogin, onServers }: ListProps) {
  const t = useT();
  const rows = cards.flatMap((card) => (card.apps?.apps ?? []).flatMap((app) => (app.spec ? [{ card, app }] : [])));
  const { loading, unread } = coverage(cards, "apps");
  return (
    <div className="screen" data-testid="screen-fleet-apps">
      <header className="stage-head"><h1 className="title">{t("nav.apps")}</h1><p className="meta">{t("fleet.apps_subtitle")}</p></header>
      <FleetResults id="fleet-apps" icon="layers" empty="fleet.no_apps" rows={rows.length} loading={loading} unread={unread} onLogin={onLogin} onServers={onServers}>
        <div className="table-wrap">
          <table className="data-table" data-testid="fleet-apps">
            <thead><tr><th scope="col">{t("fleet.col_app")}</th><th scope="col">{t("fleet.col_server")}</th><th scope="col">{t("fleet.col_domain")}</th><th scope="col">{t("fleet.col_branch")}</th><th scope="col">{t("fleet.col_releases")}</th></tr></thead>
            <tbody>
              {rows.map(({ card, app }) => (
                <tr key={`${card.profile.target}:${app.spec.app_id}`} data-testid="fleet-app-row">
                  <td><button type="button" className="row-button mono" onClick={() => onOpen(card.profile.target, "apps")}>{app.spec.app_id}</button></td>
                  <td className="cell-dim cell-fit" title={card.profile.target}>{card.profile.name}</td>
                  <td className="mono cell-dim">{app.spec.domain || "—"}</td>
                  <td className="mono cell-dim">{app.spec.git_branch}</td>
                  <td className="cell-dim">{app.release_count}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </FleetResults>
    </div>
  );
}

/** Tüm alarmlar: salt okunur. */
export function FleetAlarms({ cards, onOpen, onLogin, onServers }: ListProps) {
  const t = useT();
  const language = useLanguage();
  const rows = cards.flatMap((card) => (card.alarms?.alarms ?? []).map((alarm) => ({ card, alarm })));
  const { loading, unread } = coverage(cards, "alarms");
  return (
    <div className="screen" data-testid="screen-fleet-alarms">
      <header className="stage-head"><h1 className="title">{t("nav.alarms")}</h1><p className="meta">{t("fleet.alarms_subtitle")}</p></header>
      <FleetResults id="fleet-alarms" icon="bell" empty="alarms.empty" rows={rows.length} loading={loading} unread={unread} onLogin={onLogin} onServers={onServers}>
        <div className="table-wrap">
          <table className="data-table" data-testid="fleet-alarms">
            <thead><tr><th scope="col">{t("fleet.col_server")}</th><th scope="col">{t("fleet.col_alarm")}</th><th scope="col">{t("fleet.col_severity")}</th><th scope="col">{t("fleet.col_detail")}</th><th scope="col">{t("fleet.col_since")}</th></tr></thead>
            <tbody>
              {rows.map(({ card, alarm }) => (
                <tr key={`${card.profile.target}:${alarm.id}`} data-testid="fleet-alarm-row">
                  <td><button type="button" className="row-button" onClick={() => onOpen(card.profile.target, "alarms")}>{card.profile.name}</button></td>
                  <td className="mono">{alarm.kind} · {alarm.target}</td>
                  <td><span className={`badge is-${alarm.severity === "ALARM_SEVERITY_CRITICAL" ? "bad" : "warn"}`}><i className="pill-dot" aria-hidden="true" />{t(`alarm.${alarm.severity}`)}</span></td>
                  <td className="cell-dim cell-wrap">{alarm.detail}</td>
                  <td className="cell-dim">{formatUnix(alarm.since_unix, language)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </FleetResults>
    </div>
  );
}

/** Bütün sunucuların denetim kayıtları, en yeni üstte. Tam liste sunucunun kendi sayfasında. */
export function FleetAudit({ profiles, onOpen, onLogin, onServers }: ListProps) {
  const t = useT();
  const recent = useRecentRecords(profiles, true, AUDIT_PER_SERVER);
  const operations = mergeOperations(recent.servers, AUDIT_ROWS);
  const loading = !recent.loaded;
  const unread = recent.failed.map(({ target, message }) => ({
    target,
    name: profiles.find((p) => p.target === target)?.name ?? target,
    reason: classifyFailure(message),
  }));
  return (
    <div className="screen" data-testid="screen-fleet-audit">
      <header className="stage-head"><h1 className="title">{t("nav.audit")}</h1><p className="meta">{t("fleet.audit_subtitle")}</p></header>
      <FleetResults id="fleet-audit" icon="shield" empty="fleet.no_operations" rows={operations.length} loading={loading} unread={unread} onLogin={onLogin} onServers={onServers}>
        <OperationsTable operations={operations} profiles={profiles} testId="fleet-audit" onOpen={(target) => onOpen(target, "audit")} />
      </FleetResults>
    </div>
  );
}
