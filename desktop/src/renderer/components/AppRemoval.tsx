import { useT } from "../i18n/I18nProvider.tsx";
import { removeAppLine } from "../lib/app-jobs.ts";
import { LineIcon } from "./LineIcon.tsx";

/**
 * Tek düğmeyle kaldırma (K-221): kod önce sorulur, sonra uygulama, veritabanı, Redis ve
 * yan servisler birlikte gider. "Bütün veriyle" seçilirse dosyaları silen ikinci komut
 * birincisi bitince yazılır (App); o iş sunucuda yönetici girişi ister.
 */
export function AppRemoval({ app, prepare }: { app: string; prepare: (line: string) => void }) {
  const t = useT();
  return (
    <section className="panel" data-testid="app-removal">
      <div className="panel-head"><h2 className="section-title"><LineIcon name="trash" />{t("uninstall.title")}</h2></div>
      <div className="well app-lines">
        <div className="app-line">
          <div><strong>{t("uninstall.label")}</strong><span className="meta">{t("uninstall.help")}</span></div>
          <button type="button" className="btn btn-ghost" data-testid="uninstall-keep" onClick={() => prepare(removeAppLine(app, "keep"))}><LineIcon name="trash" />{t("uninstall.keep")}</button>
          <button type="button" className="btn btn-danger" data-testid="uninstall-delete" onClick={() => prepare(removeAppLine(app, "delete"))}><LineIcon name="trash" />{t("uninstall.delete")}</button>
        </div>
      </div>
    </section>
  );
}
