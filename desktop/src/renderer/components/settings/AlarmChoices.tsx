import { useAppearance } from "../../appearance/AppearanceProvider.tsx";
import { useT } from "../../i18n/I18nProvider.tsx";
import { CHOICES, fromClock, toClock, withMuted } from "../../lib/alarm-choice.ts";
import { alarmTitle } from "../../lib/auto-deploy.ts";
import { Panel } from "../Panel.tsx";

/** Hangi alarm bildirilsin ve hangi saatlerde yalnız kritik olan çıksın (K-223). */
export function AlarmChoices() {
  const t = useT();
  const { appearance, update } = useAppearance();
  const { mutedAlarms: muted, quietHours: quiet, notifications: on } = appearance;
  const time = (key: "from" | "to") => (
    <input type="time" className="field quiet-time" required value={toClock(quiet[key])} disabled={!on || !quiet.enabled} aria-label={t(`quiet.${key}`)} data-testid={`quiet-${key}`}
      onChange={(event) => { const at = fromClock(event.target.value); if (at !== null) update({ quietHours: { ...quiet, [key]: at } }); }} />
  );
  return (
    <>
      <Panel icon="clock" title={t("quiet.title")} testId="quiet-hours" actions={
        <button type="button" role="switch" className="switch" aria-checked={quiet.enabled} aria-label={t("quiet.title")} disabled={!on} onClick={() => update({ quietHours: { ...quiet, enabled: !quiet.enabled } })} data-testid="quiet-switch" />
      }>
        <div className="quiet-row">{time("from")}<span aria-hidden="true">–</span>{time("to")}</div>
        <p className="hint">{t(quiet.enabled && quiet.from === quiet.to ? "quiet.same" : "quiet.hint")}</p>
      </Panel>
      <Panel icon="bell" title={t("choice.title")} testId="alarm-choices">
        <p className="hint">{t("choice.hint")}</p>
        {CHOICES.map(({ group, kinds }) => (
          <div className="choice-group" key={group}>
            <h3>{t(`watch.${group}`)}</h3>
            {kinds.map((kind) => (
              <div className="choice-row" key={kind}>
                <span>{alarmTitle(kind, t)}</span>
                <button type="button" role="switch" className="switch" aria-checked={!muted.includes(kind)} aria-label={alarmTitle(kind, t)} disabled={!on} onClick={() => update({ mutedAlarms: withMuted(muted, kind, muted.includes(kind)) })} data-testid={`choice-${kind}`} />
              </div>
            ))}
          </div>
        ))}
      </Panel>
    </>
  );
}
