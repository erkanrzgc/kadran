import { useState } from "react";

import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { formatCount } from "../lib/format.ts";
import { axisTop, columns } from "../lib/request-columns.ts";

interface Props {
  requests: readonly number[];
  errors: readonly number[];
  testId: string;
  /** Bir sütun kaç saniye. */
  step?: number;
  size?: "sm" | "md" | "lg";
}

/** Son 60 saniyenin istekleri sütun sütun; 5xx yanıtlar üstte ayrı renkte. Üstüne gelince o anın sayıları. */
export function RequestColumns({ requests, errors, testId, step = 2, size = "md" }: Props) {
  const t = useT();
  const language = useLanguage();
  const [hover, setHover] = useState<number | null>(null);
  const slots = columns(requests, errors, step);
  const top = axisTop(Math.max(0, ...slots.map((s) => s.all)));
  const n = (value: number) => formatCount(value, language);
  const total = (key: "all" | "errors") => n(slots.reduce((sum, s) => sum + s[key], 0));
  const at = hover === null ? undefined : slots[hover];
  const center = hover === null ? 0 : ((hover + 0.5) / slots.length) * 100;
  return (
    <div className="rq" data-testid={testId} data-size={size}>
      <div className="rq-sum">
        <span><i className="is-all" aria-hidden="true" /><b>{total("all")}</b>{t("traffic.requests")}</span>
        <span><i className="is-err" aria-hidden="true" /><b>{total("errors")}</b>{t("traffic.server_errors")}</span>
      </div>
      <div className="rq-plot">
        {[0, 0.5, 1].map((line) => <div key={line} className="rq-grid" style={{ bottom: `${line * 100}%` }} aria-hidden="true"><span>{n(top * line)}</span></div>)}
        <div className="rq-bars" role="img" aria-label={t("traffic.chart")} onPointerLeave={() => setHover(null)}>{slots.map((s, i) => (
          <span key={s.ago} onPointerEnter={() => setHover(i)}>
            {s.errors > 0 ? <i className="is-err" style={{ height: `${(s.errors / top) * 100}%` }} /> : null}
            {s.all > s.errors ? <i className="is-all" style={{ height: `${((s.all - s.errors) / top) * 100}%` }} /> : null}
          </span>
        ))}</div>
        {at ? (
          <div className="chart-tip" style={center > 50 ? { right: `${100 - center}%` } : { left: `${center}%` }} role="status">
            <span>{t("traffic.seconds_ago", { count: at.ago })}</span>
            <span className="chart-tip-row"><i className="chart-swatch tone-1" aria-hidden="true" />{t("traffic.requests")} <b>{n(at.all)}</b></span>
            <span className="chart-tip-row"><i className="chart-swatch tone-2" aria-hidden="true" />{t("traffic.server_errors")} <b>{n(at.errors)}</b></span>
          </div>
        ) : null}
      </div>
      <div className="rq-axis" aria-hidden="true"><span>{t("traffic.minute_ago")}</span><span>{t("traffic.now")}</span></div>
    </div>
  );
}
