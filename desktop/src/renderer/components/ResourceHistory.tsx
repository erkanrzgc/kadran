import { useMemo, useState } from "react";

import { useHistory } from "../hooks/useHistory.ts";
import { useResourceText } from "../hooks/useResourceText.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { formatTime } from "../lib/format.ts";
import { HISTORY_RANGES, hostSeries, type HistoryPoint } from "../lib/history.ts";
import { scaleMax } from "../lib/resource-chart.ts";
import { Panel } from "./Panel.tsx";
import { ResourceChart } from "./ResourceChart.tsx";
import { Segmented } from "./Segmented.tsx";

type Range = keyof typeof HISTORY_RANGES;
const UNREAD = { loading: "resource.loading", failed: "history.failed", signin: "history.signin", unsupported: "history.unsupported" } as const;

/** Sunucunun kaynak geçmişi (K-218): beş dakikada bir ölçüm, 30 gün. Ölçülmeyen aralık boşluktur. */
export function ResourceHistory({ target, revision }: { target: string; revision: number }) {
  const t = useT();
  const language = useLanguage();
  const text = useResourceText();
  const [range, setRange] = useState<Range>("day");
  const { state, history } = useHistory(target, "", HISTORY_RANGES[range], revision);
  const series = useMemo(() => (history ? hostSeries(history, HISTORY_RANGES[range]) : null), [history, range]);
  const pick = (key: Exclude<keyof HistoryPoint, "at">) => series?.points.map((p) => p?.[key] ?? null) ?? [];
  const moment = (i: number) => formatTime(new Date((series?.times[i] ?? 0) * 1000).toISOString(), language);
  const [rx, tx] = [pick("netRx"), pick("netTx")];
  return (
    <Panel icon="clock" title={t("history.title")} testId="resource-history" state={state} actions={
      <Segmented label={t("history.range")} value={range} onChange={setRange} options={(Object.keys(HISTORY_RANGES) as Range[]).map((r) => ({ value: r, label: t(`history.${r}`), testId: `history-${r}` }))} />
    }>
      {history === null ? <p className="empty">{t(state === "ready" ? "resource.loading" : UNREAD[state])}</p> : series?.points.every((p) => p === null) ? <p className="empty" data-testid="history-empty">{t("history.empty")}</p> : (
        <div className="history-charts">
          <div><h3>{t("history.cpu_memory")}</h3>
            <ResourceChart testId="history-cpu" max={100} format={text.percent} label={t("history.cpu_memory")} moment={moment}
              series={[{ key: "cpu", label: t("res.cpu"), values: pick("cpu"), tone: 1 }, { key: "memory", label: t("res.memory"), values: pick("memory"), tone: 2 }]} /></div>
          <div><h3>{t("res.network")}</h3>
            <ResourceChart testId="history-network" max={scaleMax([...rx, ...tx])} format={text.rate} label={t("res.network")} moment={moment}
              series={[{ key: "in", label: t("res.in"), values: rx, tone: 1 }, { key: "out", label: t("res.out"), values: tx, tone: 2 }]} /></div>
          <div><h3>{t("res.disk_space")}</h3>
            <ResourceChart testId="history-disk" max={100} format={text.percent} label={t("res.disk_space")} moment={moment}
              series={[{ key: "disk", label: t("res.disk_space"), values: pick("disk"), tone: 1 }]} /></div>
        </div>
      )}
      <p className="meta">{t("history.hint")}</p>
    </Panel>
  );
}
