import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { SLEEP_MINUTES, sleepLine } from "../lib/app-jobs.ts";
import { formatTime, humanDuration } from "../lib/format.ts";
import type { ManagedApp } from "../lib/types.ts";
import { LineIcon } from "./LineIcon.tsx";

/** İstek gelmeyince uyuyan uygulama (K-204). Seçim komutu konsola yazar; kutu kayıtlı değeri gösterir. */
export function AppSleep({ app, prepare }: { app: ManagedApp; prepare: (line: string) => void }) {
  const t = useT();
  const language = useLanguage();
  const saved = app.spec.sleep_after_minutes ?? 0;
  const since = Number(app.asleep_since_unix ?? 0);
  const choices = [...new Set([...SLEEP_MINUTES, saved])].sort((a, b) => a - b);
  return (
    <section className="panel" data-testid="app-sleep">
      <div className="panel-head">
        <h2 className="section-title"><LineIcon name="clock" />{t("sleep.title")}</h2>
        {since > 0 && <span className="panel-note">{t("sleep.since", { time: formatTime(new Date(since * 1000).toISOString(), language) })}</span>}
      </div>
      <div className="well app-lines">
        <div className="app-line">
          <div><strong>{t("sleep.label")}</strong><span className="meta">{t("sleep.help")}</span></div>
          <select className="sel" aria-label={t("sleep.label")} value={saved} data-testid="sleep-after"
            onChange={(e) => prepare(sleepLine(app.spec.app_id, Number(e.target.value)))}>
            {choices.map((m) => <option key={m} value={m}>{m === 0 ? t("sleep.never") : humanDuration(m * 60)}</option>)}
          </select>
        </div>
        {saved > 0 && <p className="meta">{t("sleep.warning")}</p>}
      </div>
    </section>
  );
}
