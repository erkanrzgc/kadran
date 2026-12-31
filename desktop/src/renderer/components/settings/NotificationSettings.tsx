import { useState } from "react";

import { useAppearance } from "../../appearance/AppearanceProvider.tsx";
import { bridge } from "../../bridge.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { errorText } from "../../lib/errors.ts";
import { useToast } from "../../toast/ToastProvider.tsx";
import { LineIcon } from "../LineIcon.tsx";
import { Segmented } from "../Segmented.tsx";
import { SetRow } from "../SetRow.tsx";
import { Panel } from "../Panel.tsx";
import { AlarmChoices } from "./AlarmChoices.tsx";

/** Yeni alarmda Windows bildirimi. Yoklama Go'da: pencere gizliyken de sürer. */
export function NotificationSettings() {
  const t = useT();
  const toast = useToast();
  const { appearance, update } = useAppearance();
  const [sending, setSending] = useState(false);
  const send = () => {
    setSending(true);
    bridge
      .testNotification()
      .then(() => toast("notifications.sent"), (err: unknown) => toast("notifications.failed", { error: errorText(err) }))
      .finally(() => setSending(false));
  };
  return (<>
    <Panel icon="bell" title={t("notifications.title")}>
        <SetRow title={t("notifications.toggle")} hint={t("notifications.toggle_hint")}>
          <Segmented
            label={t("notifications.toggle")}
            value={appearance.notifications ? "on" : "off"}
            options={[{ value: "on", label: t("settings.console_on"), testId: "notifications-on" }, { value: "off", label: t("settings.console_off"), testId: "notifications-off" }]}
            onChange={(next) => update({ notifications: next === "on" })}
          />
        </SetRow>
        <SetRow title={t("notifications.test")} hint={t("notifications.test_hint")}>
          <button type="button" className="btn btn-ghost" disabled={sending} onClick={send} data-testid="notifications-test"><LineIcon name="bell" />{t("notifications.test_action")}</button>
        </SetRow>
        <p className="hint">{t("notifications.limits")}</p>
    </Panel>
    <AlarmChoices />
  </>);
}
