import type { ReactNode } from "react";

import { LineIcon, type LineIconName } from "./LineIcon.tsx";

interface Props {
  icon: LineIconName;
  title: string;
  /** Başlığın yanındaki soluk ek bilgi; sığmazsa kısalır. */
  note?: ReactNode;
  /** Başlığın sağındaki düğmeler. */
  actions?: ReactNode;
  /** İçerik kenara kadar uzanır (tablo, satır listesi). */
  flush?: boolean;
  testId?: string;
  state?: string;
  children: ReactNode;
}

/** Çift çerçeveli bölüm: dışta simgeli başlık, içte kendi yüzeyi olan içerik. */
export function Panel({ icon, title, note, actions, flush = false, testId, state, children }: Props) {
  return (
    <section className="panel" data-testid={testId} data-state={state}>
      <div className="panel-head">
        <h2 className="section-title"><LineIcon name={icon} />{title}</h2>
        {note ? <div className="panel-note" title={typeof note === "string" ? note : undefined}>{note}</div> : null}
        {actions ? <div className="panel-actions">{actions}</div> : null}
      </div>
      <div className={flush ? "well is-flush" : "well"}>{children}</div>
    </section>
  );
}
