import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { formatCount } from "../lib/format.ts";
import { scaleMax } from "../lib/resource-chart.ts";
import type { Traffic } from "../lib/traffic.ts";
import { ResourceChart } from "./ResourceChart.tsx";

/** Son 60 saniyenin istekleri ve 5xx yanıtları, saniye saniye. */
export function TrafficChart({ traffic, testId }: { traffic: Traffic; testId: string }) {
  const t = useT();
  const language = useLanguage();
  return (
    <div className="traffic-chart">
      <ResourceChart
        series={[{ key: "requests", label: t("traffic.requests"), values: traffic.requests, tone: 1 }, { key: "errors", label: t("traffic.server_errors"), values: traffic.errors, tone: 2 }]}
        max={scaleMax(traffic.requests)}
        format={(n) => formatCount(n, language)}
        label={t("traffic.chart")}
        testId={testId}
      />
      <div className="traffic-axis" aria-hidden="true"><span>{t("traffic.minute_ago")}</span><span>{t("traffic.now")}</span></div>
    </div>
  );
}
