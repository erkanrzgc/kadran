import { useState } from "react";

import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { formatCount, percentNumber } from "../lib/format.ts";
import type { HourSlot } from "../lib/history.ts";
import { axisTop } from "../lib/request-columns.ts";

/** Kaç sütunda bir saat yazılır. */
const LABEL_EVERY = 4;

/** Son saatlerin istekleri; 5xx yanıtlar üstte. Ölçülmeyen saat boş bir yer olarak durur, sıfır gibi görünmez. */
export function HourBars({ slots, testId }: { slots: readonly HourSlot[]; testId: string }) {
  const t = useT();
  const language = useLanguage();
  const [hover, setHover] = useState<number | null>(null);
  const top = axisTop(Math.max(0, ...slots.map((s) => s.requests ?? 0)));
  const n = (value: number) => formatCount(value, language);
  const all = slots.reduce((sum, s) => sum + (s.requests ?? 0), 0);
  const errors = slots.reduce((sum, s) => sum + s.errors, 0);
  const clock = (hour: number) => new Date(hour * 1000).toLocaleTimeString(language, { hour: "2-digit", minute: "2-digit" });
  const at = hover === null ? undefined : slots[hover];
  const center = hover === null ? 0 : ((hover + 0.5) / slots.length) * 100;
  return (
    <div className="rq" data-testid={testId} data-size="md">
      <div className="rq-sum">
        <span><i className="is-all" aria-hidden="true" /><b>{n(all)}</b>{t("traffic.requests")}</span>
        <span><i className="is-err" aria-hidden="true" /><b>{n(errors)}</b>{t("traffic.server_errors")}{all > 0 ? ` · ${t("unit.percent", { value: percentNumber((errors / all) * 100, language) })}` : ""}</span>
      </div>
      <div className="rq-plot">
        {[0, 0.5, 1].map((line) => <div key={line} className="rq-grid" style={{ bottom: `${line * 100}%` }} aria-hidden="true"><span>{n(top * line)}</span></div>)}
        <div className="rq-bars is-hours" role="img" aria-label={t("traffic.day")} onPointerLeave={() => setHover(null)}>{slots.map((s, i) => (
          <span key={s.hour} className={s.requests === null ? "is-unknown" : i === slots.length - 1 ? "is-now" : undefined} onPointerEnter={() => setHover(i)}>
            {s.errors > 0 ? <i className="is-err" style={{ height: `${(s.errors / top) * 100}%` }} /> : null}
            {(s.requests ?? 0) > s.errors ? <i className="is-all" style={{ height: `${(((s.requests ?? 0) - s.errors) / top) * 100}%` }} /> : null}
          </span>
        ))}</div>
        {at ? (
          <div className="chart-tip" style={center > 50 ? { right: `${100 - center}%` } : { left: `${center}%` }} role="status">
            <span>{clock(at.hour)} – {clock(at.hour + 3600)}</span>
            {at.requests === null ? <span>{t("traffic.not_measured")}</span> : <>
              <span className="chart-tip-row"><i className="chart-swatch tone-1" aria-hidden="true" />{t("traffic.requests")} <b>{n(at.requests)}</b></span>
              <span className="chart-tip-row"><i className="chart-swatch tone-2" aria-hidden="true" />{t("traffic.server_errors")} <b>{n(at.errors)}</b></span>
              {at.partial ? <span>{t("traffic.partly_measured")}</span> : null}
            </>}
          </div>
        ) : null}
      </div>
      <div className="rq-hours" aria-hidden="true">{slots.map((s, i) => <span key={s.hour}>{i % LABEL_EVERY === 0 ? clock(s.hour) : ""}</span>)}</div>
    </div>
  );
}
