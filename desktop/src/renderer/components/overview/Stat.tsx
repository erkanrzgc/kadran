import type { ReactNode } from "react";

import type { DeploymentDay } from "../../lib/overview-detail.ts";
import type { FleetView } from "../Rail.tsx";
import { LineIcon, type LineIconName } from "../LineIcon.tsx";

export interface StatProps {
  view: FleetView;
  /** Aynı sayfayı açan iki karo ayrı ayrı bulunabilsin. */
  id?: string;
  icon: LineIconName;
  label: string;
  value: string;
  /** Değerin yanındaki soluk ek: "/ 6", "ms". */
  unit?: string | undefined;
  note: string;
  tone?: "ok" | "warn" | "bad" | "muted";
  /** Karonun altındaki küçük grafik; süsleyicidir, sayı zaten yazılı. */
  children?: ReactNode;
  onNavigate: (view: FleetView) => void;
}

export function Stat({ view, id = view, icon, label, value, unit, note, tone = "muted", children, onNavigate }: StatProps) {
  return (
    <button type="button" className="ov-tile" data-level={tone} onClick={() => onNavigate(view)} data-testid={`overview-${id}`}>
      <span className="ov-tile-head"><LineIcon name={icon} /><span>{label}</span></span>
      <span className="ov-tile-value"><strong>{value}</strong>{unit ? <span>{unit}</span> : null}</span>
      <span className="ov-tile-chart" aria-hidden="true">{children}</span>
      <span className="ov-tile-note" title={note}>{note}</span>
    </button>
  );
}

/** Payları yan yana gösteren ince çubuk. */
export function Split({ parts }: { parts: readonly { tone: string; count: number }[] }) {
  return <span className="ov-split">{parts.map(({ tone, count }, i) => <i key={i} className={`is-${tone}`} style={{ flexGrow: count }} />)}</span>;
}

/** Sütunlar en büyüğüne göre; sıfır olan gün de ince bir iz bırakır. */
export function Bars({ days }: { days: readonly DeploymentDay[] }) {
  const top = Math.max(1, ...days.map((d) => d.ok + d.failed));
  return (
    <span className="ov-bars">
      {days.map((d) => (
        <span key={d.day}>
          {d.failed > 0 ? <i className="is-bad" style={{ height: `${(d.failed / top) * 100}%` }} /> : null}
          <i className={d.ok > 0 ? "is-on" : undefined} style={{ height: `${(d.ok / top) * 100}%` }} />
        </span>
      ))}
    </span>
  );
}

/** Her değer bir sütun, en büyüğüne göre. */
export function Levels({ values }: { values: readonly number[] }) {
  const top = Math.max(1, ...values);
  return <span className="ov-bars">{values.map((value, i) => <span key={i}><i className="is-on" style={{ height: `${(value / top) * 100}%` }} /></span>)}</span>;
}

const W = 120;
const H = 24;

/** Küçük alan grafiği; hepsi sıfırsa dipte düz çizgi. */
export function Spark({ values }: { values: readonly number[] }) {
  const top = Math.max(1, ...values);
  const step = W / Math.max(1, values.length - 1);
  const line = values.map((v, i) => `${i === 0 ? "M" : "L"}${(i * step).toFixed(1)} ${(H - 1 - (v / top) * (H - 3)).toFixed(1)}`).join("");
  return (
    <svg className="ov-spark" viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none">
      <path className="ov-spark-area" d={`${line}L${W} ${H}L0 ${H}Z`} />
      <path className="ov-spark-line" d={line} />
    </svg>
  );
}
