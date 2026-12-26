import { useT } from "../i18n/I18nProvider.tsx";
import type { LineIconName } from "./LineIcon.tsx";
import { NavButton } from "./NavButton.tsx";
import { NavSlider } from "./NavSlider.tsx";

export type ServerView = "status" | "apps" | "alarms" | "backups" | "audit" | "github";

/** Sunucu sayfasının ikinci menüsü; dar pencerede CSS onu tek satıra çevirir. */
export function ServerSubnav({ view, onNavigate }: { view: ServerView; onNavigate: (view: ServerView) => void }) {
  const t = useT();
  const button = (name: ServerView, icon: LineIconName, key: string) => (
    <NavButton icon={icon} label={t(key)} active={view === name} onClick={() => onNavigate(name)} testId={`nav-${name}`} />
  );
  return (
    <aside className="subnav" aria-label={t("sub.label")}>
      <NavSlider activeKey={view} />
      <nav className="nav">
        {button("status", "server", "sub.status")}
        {button("apps", "layers", "sub.apps")}
        {button("alarms", "bell", "sub.alarms")}
        {button("backups", "database", "sub.backups")}
        {button("audit", "list", "sub.audit")}
        {button("github", "shield", "sub.github")}
      </nav>
    </aside>
  );
}
