import { useT } from "../i18n/I18nProvider.tsx";
import { pruneLine } from "../lib/app-jobs.ts";
import { LineIcon } from "./LineIcon.tsx";

/** Eski sürümlerin temizliği (K-211): komutlar konsola yazılır, silmeyi kullanıcı orada onaylar. */
export function AppCleanup({ app, prepare }: { app: string; prepare: (line: string) => void }) {
  const t = useT();
  return (
    <section className="panel" data-testid="app-cleanup">
      <div className="panel-head"><h2 className="section-title"><LineIcon name="layers" />{t("cleanup.title")}</h2></div>
      <div className="well app-lines">
        <div className="app-line">
          <div><strong>{t("cleanup.label")}</strong><span className="meta">{t("cleanup.help")}</span></div>
          <button type="button" className="btn btn-ghost" data-testid="cleanup-check" onClick={() => prepare(pruneLine(app, true))}>
            <LineIcon name="search" />{t("cleanup.check")}</button>
          <button type="button" className="btn btn-ghost" data-testid="cleanup-run" onClick={() => prepare(pruneLine(app, false))}>
            <LineIcon name="trash" />{t("cleanup.run")}</button>
        </div>
      </div>
    </section>
  );
}
