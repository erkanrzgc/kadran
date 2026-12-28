import type { ReactNode } from "react";

export interface ShareRow {
  key: string;
  label: ReactNode;
  note?: string;
  count: number;
  /** Sayının okunur hâli. */
  value: string;
  tone?: "ok" | "warn" | "bad" | "muted";
}

/** Payları çubukla gösteren liste; çubuklar en büyük satıra göre. */
export function ShareList({ rows, empty, testId }: { rows: readonly ShareRow[]; empty: string; testId: string }) {
  const top = Math.max(1, ...rows.map((row) => row.count));
  if (rows.length === 0) return <p className="meta" data-testid={testId}>{empty}</p>;
  return (
    <ul className="share-list" data-testid={testId}>
      {rows.map((row) => (
        <li key={row.key}>
          <span className="share-label">{row.label}{row.note ? <span className="cell-faint">{row.note}</span> : null}</span>
          <span className="share-value mono">{row.value}</span>
          <span className="share-track" aria-hidden="true"><i className={`is-${row.tone ?? "muted"}`} style={{ transform: `scaleX(${row.count / top})` }} /></span>
        </li>
      ))}
    </ul>
  );
}
