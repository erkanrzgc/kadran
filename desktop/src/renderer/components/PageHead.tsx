import { Fragment, type ReactNode } from "react";

import type { Platform } from "../lib/providers.ts";
import { BrandGlyph } from "./BrandTile.tsx";
import { GlassIcon, LineIcon, type GlassIconName } from "./LineIcon.tsx";

export interface Crumb {
  label: string;
  onOpen: () => void;
  testId: string;
  disabled?: boolean;
}

interface Props {
  /** Menüdeki simgesi; platform sayfasında platformun logosu. */
  icon: GlassIconName | Platform;
  /** Üst sayfalar, dıştan içe; her biri oraya döner. */
  parents?: readonly Crumb[];
  title: string;
  /** Başlığın yanındaki soluk bilgi; sığmazsa kısalır, tamamı ipucunda. */
  note?: string | undefined;
  /** Not sabit açıklama değil, sayfanın güncel özeti: dar pencerede ikinci satıra iner, gizlenmez. */
  summary?: boolean;
  noteId?: string;
  /** Sayfanın düğmeleri, sağda. */
  children?: ReactNode;
}

/** Sayfanın üst şeridi: solda yol ve ad, sağda düğmeler. Kaydırırken yerinde kalır. */
export function PageHead({ icon, parents = [], title, note, summary = false, noteId, children }: Props) {
  return (
    <header className="page-head">
      <div className="page-path">
        <span className="page-icon">{icon === "vercel" || icon === "railway" ? <BrandGlyph icon={icon} /> : <GlassIcon name={icon} />}</span>
        {parents.map(({ label, onOpen, testId, disabled }) => (
          <Fragment key={testId}>
            <button type="button" className="crumb" disabled={disabled} onClick={onOpen} data-testid={testId}>{label}</button>
            <LineIcon name="next" size={12} />
          </Fragment>
        ))}
        <h1 className="page-title" title={title}>{title}</h1>
        {note ? <p className={summary ? "page-note is-summary" : "page-note"} title={note} data-testid={noteId}>{note}</p> : null}
      </div>
      {children}
    </header>
  );
}
