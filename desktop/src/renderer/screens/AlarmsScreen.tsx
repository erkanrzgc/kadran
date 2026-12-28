import { alarmDetail, alarmTitle } from "../lib/auto-deploy.ts";
import { useCallback } from "react";

import { bridge } from "../bridge.ts";
import { EmptyState } from "../components/EmptyState.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { formatUnix } from "../lib/format.ts";

export function AlarmsScreen({ target }: { target: string | null }) {
  const t = useT();
  if (!target) return <EmptyState icon="bell" title={t("alarms.title")} body={t("apps.connect_first")} />;
  return <AlarmList target={target} />;
}

function AlarmList({ target }: { target: string }) {
  const t = useT();
  const language = useLanguage();
  const load = useCallback(() => bridge.alarmsList(target), [target]);
  const query = useManagementQuery(load);
  return <div className="screen" data-testid="screen-alarms"><header className="stage-head resource-head"><div><h1 className="title">{t("alarms.title")}</h1><p className="meta">{t("alarms.subtitle")}</p></div><RefreshButton disabled={query.loading} onClick={() => void query.reload()} testId="alarms-refresh" /></header>
    {query.data?.delivery_is_local_only ? <p className="scope-banner">{t("alarms.local_only")}</p> : null}
    <section className="panel"><div className="well">{query.loading ? <p className="meta" role="status">{t("resource.loading")}</p> : null}{query.error ? <p className="operation-message is-bad" role="alert">{query.error}</p> : null}{query.data?.alarms.length === 0 ? <p className="meta" data-testid="alarms-empty">{t("alarms.empty")}</p> : null}
      <div className="alarm-list">{query.data?.alarms.map((alarm) => <article className="alarm-row" key={alarm.id} data-testid="alarm-row"><div className="alarm-top"><h2 className="mono">{alarm.target}</h2><span className={`badge is-${alarm.severity === "ALARM_SEVERITY_CRITICAL" ? "bad" : "warn"}`}><LineIcon name="alert" size={13} />{t(`alarm.${alarm.severity}`)}</span></div><p className="meta mono">{alarmTitle(alarm.kind, t)}</p><p className="operation-message">{alarmDetail(alarm.kind, alarm.detail, t)}</p><p className="hint">{t("alarms.since", { time: formatUnix(alarm.since_unix, language) })}</p></article>)}</div>
    </div></section></div>;
}
