import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { limitLine, REQUEST_LIMITS } from "../lib/app-jobs.ts";
import type { AppSpec } from "../lib/types.ts";
import { LineIcon } from "./LineIcon.tsx";

/** Ziyaretçi başına istek sınırı (K-210). Seçim komutu konsola yazar; kutu kayıtlı değeri gösterir. */
export function AppLimit({ spec, prepare }: { spec: AppSpec; prepare: (line: string) => void }) {
  const t = useT();
  const language = useLanguage();
  const saved = spec.request_limit ?? 0;
  const choices = [...new Set([...REQUEST_LIMITS, saved])].sort((a, b) => a - b);
  return (
    <section className="panel" data-testid="app-limit">
      <div className="panel-head"><h2 className="section-title"><LineIcon name="shield" />{t("limit.title")}</h2></div>
      <div className="well app-lines">
        <div className="app-line">
          <div><strong>{t("limit.label")}</strong><span className="meta">{t("limit.help")}</span></div>
          <select className="sel" aria-label={t("limit.label")} value={saved} data-testid="rate-limit"
            onChange={(e) => prepare(limitLine(spec.app_id, Number(e.target.value)))}>
            {choices.map((n) => <option key={n} value={n}>{n === 0 ? t("limit.none") : t("limit.perMinute", { count: n.toLocaleString(language) })}</option>)}
          </select>
        </div>
        {saved > 0 && <p className="meta">{t("limit.shared")}</p>}
      </div>
    </section>
  );
}
