import { useT } from "../i18n/I18nProvider.tsx";
import { railVersion, versionLabel } from "../lib/format.ts";
import { isPlatform, type Platform } from "../lib/providers.ts";
import type { VersionPayload } from "../lib/types.ts";
import { BrandWordmark } from "./BrandWordmark.tsx";
import { GlassIcon } from "./LineIcon.tsx";
import { NavButton } from "./NavButton.tsx";

export type FleetView = "overview" | "apps" | "store" | "databases" | "deployments" | "domains" | "servers" | Platform | "backups" | "integrations" | "agents" | "traffic" | "security" | "alarms" | "audit" | "settings" | "help";

/** Menüdeki sayılar; bilinmeyen sayı yazılmaz. */
export interface RailCounts {
  apps: number | null;
  databases: number;
  domains: number;
  servers: number;
  alarms: number;
}

interface Props {
  view: FleetView | null;
  serverOpen: boolean;
  counts: RailCounts;
  version: VersionPayload | null;
  onNavigate: (view: FleetView) => void;
  onSearch: () => void;
}

export function Rail({ view, serverOpen, counts, version, onNavigate, onSearch }: Props) {
  const t = useT();
  // Platform sayfaları Servers'taki karttan açılır; menüde o satır seçili kalır.
  const onServers = serverOpen || view === "servers" || (view !== null && isPlatform(view));
  // Mağaza Applications sayfasından açılır; menüde o satır seçili kalır.
  const item = (name: FleetView) => ({ active: !serverOpen && view === name, onClick: () => onNavigate(name) });

  return (
    <aside className="rail">
      <div className="rail-brand">
        <BrandWordmark label={t("brand.logo")} />
        <span className="rail-version" data-testid="rail-version" title={version ? versionLabel(version.version) : undefined}>{version ? railVersion(version.version) : "…"}</span>
      </div>
      <button type="button" className="rail-search" title={t("search.hint")} onClick={onSearch} data-testid="search-open">
        <GlassIcon name="search" size={14} />
        <span>{t("search.open")}</span>
      </button>
      <nav className="nav" aria-label={t("nav.label")}>
        <NavButton icon="overview" label={t("nav.overview")} {...item("overview")} testId="rail-overview" />
        <p className="nav-group">{t("nav.group.projects")}</p>
        <NavButton icon="layers" label={t("nav.apps")} {...item("apps")} active={!serverOpen && (view === "apps" || view === "store")} testId="rail-apps" count={counts.apps || undefined} />
        <NavButton icon="database" label={t("nav.databases")} {...item("databases")} testId="rail-databases" count={counts.databases || undefined} />
        <NavButton icon="deploy" label={t("nav.deployments")} {...item("deployments")} testId="rail-deployments" />
        <NavButton icon="globe" label={t("nav.domains")} {...item("domains")} testId="rail-domains" count={counts.domains || undefined} />
        <p className="nav-group">{t("nav.group.infrastructure")}</p>
        <NavButton icon="server" label={t("nav.servers")} {...item("servers")} testId="rail-servers" active={onServers} count={counts.servers || undefined} />
        <NavButton icon="archive" label={t("nav.backups")} {...item("backups")} testId="rail-backups" />
        <NavButton icon="puzzle" label={t("nav.integrations")} {...item("integrations")} testId="rail-integrations" />
        <NavButton icon="brain" label={t("nav.agents")} {...item("agents")} testId="rail-agents" />
        <p className="nav-group">{t("nav.group.monitoring")}</p>
        <NavButton icon="activity" label={t("nav.traffic")} {...item("traffic")} testId="rail-traffic" />
        <NavButton icon="lock" label={t("nav.security")} {...item("security")} testId="rail-security" />
        <NavButton icon="bell" label={t("nav.alarms")} {...item("alarms")} testId="rail-alarms" count={counts.alarms || undefined} alert />
        <NavButton icon="shield" label={t("nav.audit")} {...item("audit")} testId="rail-audit" />
        <NavButton icon="settings" label={t("nav.settings")} {...item("settings")} testId="nav-settings" />
        <NavButton icon="help" label={t("nav.help")} {...item("help")} testId="rail-help" />
      </nav>
    </aside>
  );
}
