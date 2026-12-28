import type { Profile } from "../../bridge.ts";
import { useLanguage, useT } from "../../i18n/I18nProvider.tsx";
import { formatCount } from "../../lib/format.ts";
import type { MergedTraffic } from "../../lib/overview-detail.ts";
import { scaleMax } from "../../lib/resource-chart.ts";
import { ResourceChart } from "../ResourceChart.tsx";
import { ShareList } from "../ShareList.tsx";

const PAGES = 3;

/** Okunan sunucuların toplam trafiği ve en çok açılan sayfalar. */
export function LiveTraffic({ traffic, profiles }: { traffic: MergedTraffic; profiles: readonly Profile[] }) {
  const t = useT();
  const language = useLanguage();
  const serverName = (target: string) => profiles.find((p) => p.target === target)?.name ?? target;
  return (
    <div className="ov-live">
      <div className="traffic-chart">
        <ResourceChart
          series={[{ key: "requests", label: t("traffic.requests"), values: traffic.requests, tone: 1 }, { key: "errors", label: t("traffic.server_errors"), values: traffic.errors, tone: 2 }]}
          max={scaleMax(traffic.requests)}
          format={(n) => formatCount(n, language)}
          label={t("traffic.chart")}
          testId="overview-traffic-chart"
        />
      </div>
      <ShareList testId="overview-pages" empty={t("traffic.no_pages")} rows={traffic.pages.slice(0, PAGES).map((page) => ({
        key: `${page.target}:${page.app}:${page.path}`, label: <span className="mono">{page.path}</span>, note: `${page.app} · ${serverName(page.target)}`, count: page.count, value: formatCount(page.count, language),
      }))} />
    </div>
  );
}
