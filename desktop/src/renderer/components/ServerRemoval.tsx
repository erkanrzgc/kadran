import { useConsoleCommand } from "../hooks/useConsoleCommand.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { leftoversLine, uninstallLine } from "../lib/app-jobs.ts";
import { LineIcon, type LineIconName } from "./LineIcon.tsx";
import { Panel } from "./Panel.tsx";

/** Silinenlerden kalanlar ve Kadran'ın kendisi (K-213, K-214): komutlar konsola yazılır, orada onaylanır. */
export function ServerRemoval() {
  const t = useT();
  const toConsole = useConsoleCommand();
  const button = (id: string, icon: LineIconName, line: string, danger = false) => (
    <button type="button" className={danger ? "btn btn-danger" : "btn btn-ghost"} data-testid={`removal-${id}`} onClick={() => toConsole(line)}>
      <LineIcon name={icon} />{t(`removal.${id}`)}</button>
  );
  return (
    <Panel icon="trash" title={t("removal.title")}>
      <div className="app-lines" data-testid="server-removal">
        <div className="app-line">
          <div><strong>{t("removal.leftovers")}</strong><span className="meta">{t("removal.leftovers_help")}</span></div>
          {button("show", "search", "leftovers list")}
          {button("clean", "trash", leftoversLine(null))}
        </div>
        <div className="app-line">
          <div><strong>{t("removal.kadran")}</strong><span className="meta">{t("removal.kadran_help")}</span></div>
          {button("keep", "trash", uninstallLine("keep"))}
          {button("delete", "trash", uninstallLine("delete"), true)}
        </div>
      </div>
    </Panel>
  );
}
