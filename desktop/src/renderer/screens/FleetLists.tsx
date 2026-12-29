import { alarmDetail, alarmTitle } from "../lib/auto-deploy.ts";
import type { Profile } from "../bridge.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { AlarmWatch } from "../components/AlarmWatch.tsx";
import { FleetResults } from "../components/FleetResults.tsx";
import { OperationsTable } from "../components/OperationsTable.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { Th } from "../components/Th.tsx";
import { useInventory } from "../hooks/useInventory.ts";
import { useRecentRecords } from "../hooks/useRecentRecords.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { classifyFailure, coverage, mergeOperations, type FleetCard } from "../lib/fleet.ts";
import { formatUnix, relativeTime } from "../lib/format.ts";

const AUDIT_ROWS = 100;
const AUDIT_PER_SERVER = 100;

interface ListProps {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  onLogin: (name: string) => void;
  onServers: () => void;
  onOpen: (target: string, view?: "alarms" | "audit") => void;
}

/** Tüm alarmlar: salt okunur. */
export function FleetAlarms({ cards, onOpen, onLogin, onServers, onIntegrations }: ListProps & { onIntegrations: () => void }) {
  const t = useT();
  const language = useLanguage();
  const rows = cards.flatMap((card) => (card.alarms?.alarms ?? []).map((alarm) => ({ card, alarm })));
  const { loading, unread } = coverage(cards, "alarms");
  const { servers } = useInventory();
  // Şu an okunamayan sunucunun son bilinen alarmları; hâlâ açık olduğu iddia edilmez.
  const stored = unread.flatMap((server) => {
    const saved = servers.get(server.target)?.saved.alarms;
    return saved ? saved.rows.map((alarm) => ({ server, alarm, seen: saved.seen })) : [];
  });
  return (
    <div className="screen" data-testid="screen-fleet-alarms">
      <PageHead icon="bell" title={t("nav.alarms")} note={t("fleet.alarms_subtitle")} />
      <FleetResults id="fleet-alarms" icon="bell" empty="alarms.empty" rows={rows.length + stored.length} loading={loading} unread={unread} onLogin={onLogin} onServers={onServers}>
        <div className="table-wrap">
          <table className="data-table stack-table alarm-table" data-testid="fleet-alarms">
            <thead><tr><Th icon="server" label={t("fleet.col_server")} /><Th icon="bell" label={t("fleet.col_alarm")} /><Th icon="alert" label={t("fleet.col_severity")} /><Th icon="info" label={t("fleet.col_detail")} /><Th icon="clock" label={t("fleet.col_since")} /></tr></thead>
            <tbody>
              {rows.map(({ card, alarm }) => (
                <tr key={`${card.profile.target}:${alarm.id}`} data-testid="fleet-alarm-row">
                  <td className="cell-name" title={card.profile.name}><button type="button" className="row-button" onClick={() => onOpen(card.profile.target, "alarms")} data-testid="fleet-alarm-server">{card.profile.name}</button></td>
                  <td className="mono">{alarmTitle(alarm.kind, t)} · {alarm.target}</td>
                  <td><span className={`badge is-${alarm.severity === "ALARM_SEVERITY_CRITICAL" ? "bad" : "warn"}`}><LineIcon name="alert" size={13} />{t(`alarm.${alarm.severity}`)}</span></td>
                  <td className="cell-dim cell-wrap">{alarmDetail(alarm.kind, alarm.detail, t)}</td>
                  <td className="cell-dim">{formatUnix(alarm.since_unix, language)}</td>
                </tr>
              ))}
              {stored.map(({ server, alarm, seen }) => (
                <tr className="is-stored" key={`${server.target}:${alarm.kind}:${alarm.target}`} data-testid="fleet-alarm-stored">
                  <td className="cell-name" title={server.name}>{server.name}</td>
                  <td className="mono">{alarmTitle(alarm.kind, t)} · {alarm.target}</td>
                  <td><span className="badge is-muted"><LineIcon name="alert" size={13} />{t(`alarm.${alarm.severity}`)}</span></td>
                  <td className="cell-dim cell-wrap">{t("sites.seen", { age: relativeTime(seen, Date.now(), language) })}</td>
                  <td className="cell-dim">{formatUnix(alarm.since_unix, language)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </FleetResults>
      <AlarmWatch cards={cards} onIntegrations={onIntegrations} />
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
      <PageHead icon="shield" title={t("nav.audit")} note={t("fleet.audit_subtitle")} />
      <FleetResults id="fleet-audit" icon="shield" empty="fleet.no_operations" rows={operations.length} loading={loading} unread={unread} onLogin={onLogin} onServers={onServers}>
        <OperationsTable operations={operations} profiles={profiles} testId="fleet-audit" onOpen={(target) => onOpen(target, "audit")} />
      </FleetResults>
    </div>
  );
}
