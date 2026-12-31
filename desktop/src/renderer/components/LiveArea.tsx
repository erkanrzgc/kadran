import { useId, useState, type PointerEvent } from "react";

import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { formatCount } from "../lib/format.ts";
import { smoothPath } from "../lib/history.ts";
import { axisTop } from "../lib/request-columns.ts";

interface Props {
  requests: readonly number[];
  errors: readonly number[];
  testId: string;
  size?: "sm" | "md" | "lg";
}

const W = 600;
const H = 100;

/** Son 60 saniyenin istekleri yumuşak alan olarak; 5xx yanıtlar kendi rengiyle önde. Üstüne gelince o saniyenin sayıları. */
export function LiveArea({ requests, errors, testId, size = "md" }: Props) {
  const t = useT();
  const language = useLanguage();
  const fill = useId();
  const [hover, setHover] = useState<number | null>(null);
  const top = axisTop(Math.max(0, ...requests));
  const n = (value: number) => formatCount(value, language);
  const total = (list: readonly number[]) => n(list.reduce((a, b) => a + b, 0));
  const last = requests.length - 1;
  const line = smoothPath(requests, W, H, top);
  const bad = errors.some((e) => e > 0) ? smoothPath(errors, W, H, top) : "";
  const onMove = (e: PointerEvent<HTMLDivElement>) => {
    const box = e.currentTarget.getBoundingClientRect();
    if (box.width > 0) setHover(Math.min(last, Math.max(0, Math.round(((e.clientX - box.left) / box.width) * last))));
  };
  const at = hover === null || last <= 0 ? 0 : (hover / last) * 100;
  return (
    <div className="rq" data-testid={testId} data-size={size}>
      <div className="rq-sum">
        <span><i className="is-all" aria-hidden="true" /><b>{total(requests)}</b>{t("traffic.requests")}</span>
        <span><i className="is-err" aria-hidden="true" /><b>{total(errors)}</b>{t("traffic.server_errors")}</span>
      </div>
      <div className="rq-plot">
        {[0, 0.5, 1].map((mark) => <div key={mark} className="rq-grid" style={{ bottom: `${mark * 100}%` }} aria-hidden="true"><span>{n(top * mark)}</span></div>)}
        <div className="rq-area" onPointerMove={onMove} onPointerLeave={() => setHover(null)}>
          <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={t("traffic.chart")}>
            <defs><linearGradient id={fill} x1="0" y1="0" x2="0" y2="1"><stop offset="0" className="rq-fade-from" /><stop offset="1" className="rq-fade-to" /></linearGradient></defs>
            {line ? <path className="rq-fill" d={`${line} L${W} ${H} L0 ${H} Z`} fill={`url(#${fill})`} /> : null}
            {line ? <path className="rq-line is-all" d={line} /> : null}
            {bad ? <path className="rq-line is-err" d={bad} /> : null}
          </svg>
          {hover === null ? null : <i className="rq-cross" style={{ left: `${at}%` }} aria-hidden="true" />}
        </div>
        {hover === null ? null : (
          <div className="chart-tip" style={at > 50 ? { right: `${100 - at}%` } : { left: `${at}%` }} role="status">
            <span>{t("traffic.seconds_ago", { count: requests.length - hover })}</span>
            <span className="chart-tip-row"><i className="chart-swatch tone-1" aria-hidden="true" />{t("traffic.requests")} <b>{n(requests[hover] ?? 0)}</b></span>
            <span className="chart-tip-row"><i className="chart-swatch tone-2" aria-hidden="true" />{t("traffic.server_errors")} <b>{n(errors[hover] ?? 0)}</b></span>
          </div>
        )}
      </div>
      <div className="rq-axis" aria-hidden="true"><span>{t("traffic.minute_ago")}</span><span>{t("traffic.now")}</span></div>
    </div>
  );
}
