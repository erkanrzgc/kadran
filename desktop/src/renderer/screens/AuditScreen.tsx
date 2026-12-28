import { useEffect, useMemo, useState } from "react";

import { AuditTable } from "../components/AuditTable.tsx";
import { EmptyState } from "../components/EmptyState.tsx";
import { OutcomeBar } from "../components/OutcomeBar.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { Segmented } from "../components/Segmented.tsx";
import { useAudit } from "../hooks/useAudit.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { auditPlaceholderKey, effectiveChoice } from "../lib/audit-view.ts";
import { filterRecords, OUTCOME_KEYS, type OutcomeKey } from "../lib/chain.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { HeadActions } from "../components/HeadActions.tsx";
import { Panel } from "../components/Panel.tsx";

const RANGES = ["50", "200", "1000"] as const;
type Range = (typeof RANGES)[number];

export function AuditScreen({ target }: { target: string | null }) {
  const t = useT();
  const [range, setRange] = useState<Range>("50");
  const [action, setAction] = useState("");
  const [outcome, setOutcome] = useState<OutcomeKey | "">("");
  const audit = useAudit(target, Number(range));

  // Süzgeç bir sunucuya göre seçilir; hedef değişince sıfırlanır ki
  // öbür sunucunun kayıtları sessizce gizlenmesin. Aralık korunur.
  useEffect(() => {
    setAction("");
    setOutcome("");
  }, [target]);

  const actions = useMemo(() => [...new Set(audit.records.map((r) => r.action))].sort(), [audit.records]);
  // Seçici ile süzgeç aynı değeri kullanır: listeden düşen eylem "All" gösterip kayıt gizlemez.
  const actionFilter = effectiveChoice(action, actions);
  const shown = useMemo(
    () => filterRecords(audit.records, { action: actionFilter, outcome }),
    [audit.records, actionFilter, outcome],
  );

  if (!target) return <EmptyState icon="shield" title={t("audit.no_target_title")} body={t("audit.no_target_body")} />;

  const placeholderKey = auditPlaceholderKey({
    total: audit.records.length,
    shown: shown.length,
    failed: audit.failed,
    loaded: audit.loaded,
  });
  const placeholder = placeholderKey ? t(placeholderKey) : undefined;

  return (
    <div className="screen" data-testid="screen-audit">
      <HeadActions><RefreshButton onClick={() => void audit.loadNewest()} testId="audit-refresh" /></HeadActions>
      <Panel
        icon="shield"
        title={t("audit.outcomes")}
        note={t("audit.subtitle")}
        actions={
          <Segmented
            label={t("audit.range")}
            value={range}
            options={RANGES.map((n) => ({ value: n, label: t("audit.last", { n }), testId: `range-${n}` }))}
            onChange={setRange}
          />
        }
      >
        <OutcomeBar records={audit.records} />
      </Panel>

      <section className="audit-list">
        <div className="filters">
          <label className="filter">
            {t("audit.filter_action")}
            <select className="sel" value={actionFilter} onChange={(e) => setAction(e.target.value)} data-testid="filter-action">
              <option value="">{t("audit.filter_all")}</option>
              {actions.map((a) => (
                <option key={a} value={a}>{a}</option>
              ))}
            </select>
          </label>
          <label className="filter">
            {t("audit.filter_outcome")}
            <select className="sel" value={outcome} onChange={(e) => setOutcome(e.target.value as OutcomeKey | "")} data-testid="filter-outcome">
              <option value="">{t("audit.filter_all")}</option>
              {OUTCOME_KEYS.map((k) => (
                <option key={k} value={k}>{t(`outcome.${k}`)}</option>
              ))}
            </select>
          </label>
        </div>

        <div className="table-card">
          <AuditTable records={shown} testId="audit-full" placeholder={placeholder} />

          {audit.hasOlder ? (
            <div className="panel-foot">
              <button type="button" className="btn btn-ghost" disabled={audit.loading} onClick={() => void audit.loadOlder()} data-testid="load-older">
                <LineIcon name="clock" />
                {audit.loading ? t("audit.loading") : t("audit.load_older")}
              </button>
            </div>
          ) : null}
        </div>
      </section>
    </div>
  );
}
