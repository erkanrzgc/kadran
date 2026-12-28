import { useTraffic } from "../hooks/useTraffic.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { formatCount, percentNumber, relativeTime } from "../lib/format.ts";
import { duration, summary } from "../lib/traffic.ts";
import { LineIcon } from "./LineIcon.tsx";
import { TrafficChart } from "./TrafficChart.tsx";

const POLL_MS = 5_000;
const UNREAD = { loading: "resource.loading", live: "resource.loading", failed: "traffic.failed", signin: "traffic.signin", unsupported: "traffic.unsupported" } as const;

/** Uygulama ayrıntısındaki küçük trafik özeti. Adres istemez: onlar yalnız Traffic sayfasında. */
export function AppTraffic({ target, app, onOpen }: { target: string; app: string; onOpen: () => void }) {
  const t = useT();
  const language = useLanguage();
  const { state, traffic, readAt } = useTraffic(target, app, false, POLL_MS);
  const s = traffic ? summary(traffic) : null;
  return (
    <section className="sites-traffic" data-testid="sites-traffic" data-state={state}>
      <div className="sites-traffic-head">
        <h3 className="section-title">{t("traffic.last_minute")}</h3>
        <button type="button" className="btn btn-ghost" onClick={onOpen} data-testid="sites-traffic-open"><LineIcon name="activity" />{t("nav.traffic")}</button>
      </div>
      {traffic && s ? (
        <>
          {state === "failed" ? <p className="meta" role="status">{t("traffic.stale", { age: relativeTime(new Date(readAt!).toISOString(), Date.now(), language) })}</p> : null}
          <TrafficChart traffic={traffic} testId="sites-traffic-chart" />
          <dl className="sites-resources">
            <div><dt>{t("traffic.requests")}</dt><dd>{formatCount(s.total, language)}</dd></div>
            <div><dt>{t("traffic.error_rate")}</dt><dd>{s.errorRate === null ? "—" : t("unit.percent", { value: percentNumber(s.errorRate, language) })}</dd></div>
            <div><dt>{t("traffic.answer_time")}</dt><dd>{s.averageUs === null ? "—" : duration(s.averageUs, language)}</dd></div>
          </dl>
        </>
      ) : <p className="meta">{t(UNREAD[state])}</p>}
    </section>
  );
}
