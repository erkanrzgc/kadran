import { useT } from "../i18n/I18nProvider.tsx";
import { railVersion, versionLabel } from "../lib/format.ts";
import type { VersionPayload } from "../lib/types.ts";
import { BrandWordmark } from "./BrandWordmark.tsx";
import { NavButton } from "./NavButton.tsx";
import { NavSlider } from "./NavSlider.tsx";

export type FleetView = "servers" | "apps" | "databases" | "vercel" | "alarms" | "audit" | "settings";

interface Props {
  vercel: boolean;
  view: FleetView | null;
  serverOpen: boolean;
  alarmCount: number;
  version: VersionPayload | null;
  onNavigate: (view: FleetView) => void;
}

export function Rail({ vercel, view, serverOpen, alarmCount, version, onNavigate }: Props) {
  const t = useT();
  const item = (name: FleetView) => ({ active: !serverOpen && view === name, onClick: () => onNavigate(name), testId: name === "settings" ? "nav-settings" : `rail-${name}` });

  return (
    <aside className="rail">
      <NavSlider activeKey={serverOpen ? "servers" : (view ?? "")} />
      <div className="rail-brand">
        <BrandWordmark label={t("brand.logo")} />
      </div>
      <nav className="nav" aria-label={t("nav.label")}>
        <NavButton icon="server" label={t("nav.servers")} {...item("servers")} active={serverOpen || view === "servers"} />
        <NavButton icon="layers" label={t("nav.apps")} {...item("apps")} />
        <NavButton icon="database" label={t("nav.databases")} {...item("databases")} />
        {vercel && <NavButton icon="globe" label={t("nav.vercel")} {...item("vercel")} />}
        <NavButton icon="bell" label={t("nav.alarms")} {...item("alarms")} count={alarmCount} />
        <NavButton icon="shield" label={t("nav.audit")} {...item("audit")} />
        <NavButton icon="settings" label={t("nav.settings")} {...item("settings")} />
      </nav>

      <div className="rail-foot">
        <span>Kadran</span>
        <span className="rail-version" data-testid="rail-version" title={version ? versionLabel(version.version) : undefined}>{version ? railVersion(version.version) : "…"}</span>
      </div>
    </aside>
  );
}
