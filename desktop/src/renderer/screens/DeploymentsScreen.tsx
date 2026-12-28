import { useState } from "react";

import { DeploymentRows } from "../components/DeploymentRows.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { PlaceSelect } from "../components/PlaceSelect.tsx";
import { isFailedRelease } from "../components/ReleaseState.tsx";
import { Segmented } from "../components/Segmented.tsx";
import { useDeployments } from "../hooks/useDeployments.ts";
import { useInventory } from "../hooks/useInventory.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { byDay } from "../lib/overview.ts";

const MAX_ROWS = 100;

/** Bütün uygulamaların yayınları, güne göre. Satır uygulamayı açar. */
export function DeploymentsScreen({ onApp }: { onApp: (key: string) => void }) {
  const t = useT();
  const language = useLanguage();
  const { rows, site, version, refresh, loading: reading } = useInventory();
  const { items, loading, failed } = useDeployments(rows, version);
  const [place, setPlace] = useState("");
  const [only, setOnly] = useState<"all" | "failed">("all");
  const shown = items.filter((d) => (!place || d.row.place === place) && (only === "all" || isFailedRelease(d.release.state))).slice(0, MAX_ROWS);
  const busy = loading || reading;
  return (
    <div className="screen" data-testid="screen-deployments">
      <header className="resource-head">
        <div><h1 className="title">{t("nav.deployments")}</h1><p className="meta">{t("deployments.subtitle")}</p></div>
        <button type="button" className="btn btn-ghost" onClick={refresh} data-testid="deployments-refresh"><LineIcon name="refresh" />{t("status.refresh")}</button>
      </header>
      <div className="list-filters">
        <PlaceSelect rows={rows} value={place} onChange={setPlace} testId="deployments-place" />
        <Segmented label={t("deployments.filter")} value={only} onChange={setOnly}
          options={[{ value: "all", label: t("deployments.all"), testId: "deployments-all" }, { value: "failed", label: t("deployments.failed"), testId: "deployments-failed" }]} />
      </div>
      {failed.length > 0 ? <p className="fleet-note" role="status">{t("deployments.unread", { names: failed.map((row) => row.name).join(", ") })}</p> : null}
      {byDay(shown).map(({ day, items: list }) => (
        <section className="dep-day" key={day}>
          <h2 className="section-title">{new Date(day).toLocaleDateString(language, { weekday: "long", day: "numeric", month: "long" })}</h2>
          <div className="well is-flush"><DeploymentRows items={list} now={site.now} onOpen={onApp} /></div>
        </section>
      ))}
      {shown.length === 0 ? <p className="meta" role="status" data-testid="deployments-empty">{t(busy ? "resource.loading" : items.length > 0 ? "sites.noMatch" : "overview.deploys_none")}</p> : null}
      {shown.length > 0 && busy ? <p className="meta" role="status">{t("deployments.loading")}</p> : null}
    </div>
  );
}
