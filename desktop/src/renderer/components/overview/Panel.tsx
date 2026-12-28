import type { ReactNode } from "react";

import { useT } from "../../i18n/I18nProvider.tsx";
import type { FleetView } from "../Rail.tsx";
import { LineIcon, type LineIconName } from "../LineIcon.tsx";

interface Props {
  icon: LineIconName;
  title: string;
  /** Başlığın yanındaki soluk ek bilgi. */
  note?: string | undefined;
  /** "View all" bu sayfayı açar. */
  view?: FleetView;
  onNavigate?: (view: FleetView) => void;
  children: ReactNode;
}

/** Çift çerçeveli bölüm: dışta başlık, içte kendi yüzeyi olan içerik. */
export function Panel({ icon, title, note, view, onNavigate, children }: Props) {
  const t = useT();
  return (
    <section className="ov-section">
      <div className="ov-head">
        <h2 className="section-title"><LineIcon name={icon} />{title}</h2>
        {note ? <span className="ov-note">{note}</span> : null}
        {view && onNavigate ? <button type="button" className="ov-more" onClick={() => onNavigate(view)} data-testid={`overview-more-${view}`}>{t("overview.all")}<LineIcon name="next" size={12} /></button> : null}
      </div>
      <div className="ov-body">{children}</div>
    </section>
  );
}
