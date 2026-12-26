import { useVercelProjects } from "../hooks/useVercelProjects.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { cardNote } from "../lib/vercel.ts";
import { LineIcon } from "./LineIcon.tsx";

/** Servers sayfasındaki Vercel kartı: sunucu değildir, Vercel sayfasını açar. */
export function VercelCard({ onOpen }: { onOpen: () => void }) {
  const t = useT();
  const { data, error } = useVercelProjects();
  const note = cardNote(data, error);
  const text = "names" in note ? note.names : t(note.key);
  return (
    <article className="kart" data-testid="card-vercel">
      <button type="button" className="kart-main" title={text} onClick={onOpen} data-testid="open-vercel">
        <span className="kart-bas">
          <span className="rozet" aria-hidden="true"><LineIcon name="globe" size={18} /></span>
          <span className="kart-kim">
            <span className="kart-ad"><span>{t("nav.vercel")}</span></span>
            <span className="sag-ad">{t("vc.card")}</span>
          </span>
        </span>
        <span className="kart-acik">{text}</span>
      </button>
      <div className="kart-alt"><span>{data ? t(data.incomplete ? "vc.partial" : "vc.count", { count: data.projects.length }) : "—"}</span></div>
    </article>
  );
}
