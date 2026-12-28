import { useConsoleAdmin } from "../../hooks/useConsoleAdmin.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { Segmented } from "../Segmented.tsx";
import { SetRow } from "../SetRow.tsx";

/** Konsolda yönetici komutları. */
export function ConsoleSettings() {
  const t = useT();
  const consoleAdmin = useConsoleAdmin();
  return (
    <section>
      <h2 className="section-title">{t("settings.console")}</h2>
      <div className="set-card">
        <SetRow title={t("settings.console_admin")} hint={t("settings.console_admin_hint")}>
          {/* Değeri Go döndürür; okunana kadar kapalı gösterilir ve değiştirilemez. */}
          <Segmented
            label={t("settings.console_admin")}
            value={consoleAdmin.admin ? "on" : "off"}
            options={[
              { value: "off", label: t("settings.console_off"), testId: "console-admin-off" },
              { value: "on", label: t("settings.console_on"), testId: "console-admin-on" },
            ]}
            disabled={consoleAdmin.admin === null || consoleAdmin.pending}
            onChange={(next) => consoleAdmin.set(next === "on")}
          />
        </SetRow>
      </div>
    </section>
  );
}
