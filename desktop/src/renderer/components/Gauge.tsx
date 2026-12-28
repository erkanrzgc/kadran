import { useId } from "react";

import type { FleetMeter } from "../hooks/useFleetResources.ts";
import { useResourceText } from "../hooks/useResourceText.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { WARN_PERCENT, clampPercent } from "../lib/resources.ts";

/** Yayın açıklığı: çemberin dörtte üçü, ağzı altta. */
const SWEEP = 75;

interface Props {
  name: string;
  label: string;
  /** Yüzde; ölçülemediyse null: yay boş kalır, sahte bir 0 söylenmez. */
  value: number | null;
  tone: "sky" | "green" | "teal";
}

function meterProps(name: string, label: string, value: number | null, text: string) {
  const aria = value === null ? {} : { role: "meter", "aria-label": label, "aria-valuemin": 0, "aria-valuemax": 100, "aria-valuenow": Math.round(clampPercent(value)), "aria-valuetext": text };
  return { "data-meter": name, ...aria };
}

const isHigh = (value: number | null) => value !== null && value >= WARN_PERCENT;

/** Yuvarlak kadran: koyu yüz, renkli yay, ortada değer ile adı. */
export function Gauge({ name, label, value, tone }: Props) {
  const id = useId();
  const text = useResourceText().percent(value);
  return (
    <div className={`gauge tone-${isHigh(value) ? "amber" : tone}`} {...meterProps(name, label, value, text)}>
      <svg viewBox="0 0 124 124" fill="none" aria-hidden="true">
        <defs>
          <linearGradient id={`${id}rim`} x1="0" y1="0" x2="0" y2="1"><stop className="gauge-rim-top" /><stop offset="1" className="gauge-rim-end" /></linearGradient>
          <linearGradient id={`${id}arc`} x1="8" y1="0" x2="116" y2="0" gradientUnits="userSpaceOnUse"><stop className="gauge-from" /><stop offset="1" className="gauge-to" /></linearGradient>
        </defs>
        <circle cx="62" cy="62" r="60" stroke={`url(#${id}rim)`} strokeWidth="1.2" />
        <circle className="gauge-face" cx="62" cy="62" r="53.4" />
        <circle className="gauge-line" cx="62" cy="62" r="11" />
        <circle className="gauge-line" cx="62" cy="62" r="22" />
        <path className="gauge-line" d="M62 20V104M20 62H104" />
        <circle className="gauge-track" cx="62" cy="62" r="48.8" pathLength={100} strokeDasharray={`${SWEEP} 100`} />
        {value === null || value <= 0 ? null : <circle className="gauge-value" cx="62" cy="62" r="48.8" stroke={`url(#${id}arc)`} pathLength={100} strokeDasharray={`${(clampPercent(value) * SWEEP) / 100} 100`} />}
      </svg>
      <span className="gauge-text"><strong>{text}</strong><span>{label}</span></span>
    </div>
  );
}

/** Yan sütundaki üç yük: küçük halka, ad ve yüzde. */
export function UsageRings({ meter }: { meter: FleetMeter }) {
  const t = useT();
  const text = useResourceText();
  const rows: ReadonlyArray<readonly [string, string, number | null]> = [
    ["cpu", t("res.cpu"), meter.cpu],
    ["memory", t("res.memory"), meter.memory],
    ["disk", t("res.disk"), meter.disk],
  ];
  return (
    <div className="rings">
      {rows.map(([name, label, value]) => (
        <div className={isHigh(value) ? "ring is-high" : "ring"} key={name} {...meterProps(name, label, value, text.percent(value))}>
          <svg viewBox="0 0 18 18" fill="none" aria-hidden="true">
            <circle className="ring-track" cx="9" cy="9" r="7.5" />
            {value === null || value <= 0 ? null : <circle className="ring-value" cx="9" cy="9" r="7.5" pathLength={100} strokeDasharray={`${clampPercent(value)} 100`} />}
          </svg>
          <span>{label}</span>
          <strong>{text.percent(value)}</strong>
        </div>
      ))}
    </div>
  );
}
