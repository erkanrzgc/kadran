import type { Profile } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { healthKey, healthTone, type Health, type HealthReason } from "../lib/health.ts";
import { providerView } from "../lib/providers.ts";
import { BrandTile } from "./BrandTile.tsx";
import type { LineIconName } from "./LineIcon.tsx";
import { NavButton } from "./NavButton.tsx";
import { NavSlider } from "./NavSlider.tsx";

export type ServerView = "status" | "apps" | "alarms" | "backups" | "audit" | "github";

interface Props {
  view: ServerView;
  target: string;
  profile: Profile | null;
  health: Health;
  /** Sağlığın nedeni; ipucu ve ekran okuyucu metnine eklenir. */
  healthReason: HealthReason;
  onNavigate: (view: ServerView) => void;
}

/** Sunucunun kimliği: logo, ad ve sağlık. */
function ServerHead({ target, profile, health, healthReason }: Pick<Props, "target" | "profile" | "health" | "healthReason">) {
  const t = useT();
  const view = providerView(profile?.provider ?? "");
  const name = profile?.name ?? target;
  const text = t(healthKey(health));
  const reason = healthReason === null ? null : t(`health.reason.${healthReason}`);
  return (
    <div className="server-head">
      <BrandTile icon={view.icon} color={view.color} ink={view.ink} />
      <div className="server-who">
        <strong title={target}>{name}</strong>
        <span className={`server-health is-${healthTone(health)}`}>
          <i className="pill-dot" aria-hidden="true" />
          <span title={reason === null ? text : `${text}: ${reason}`} data-testid="health">{text}</span>
          {reason === null ? null : <span className="visually-hidden">{reason}</span>}
        </span>
      </div>
    </div>
  );
}

/** Sunucu sayfasının ikinci menüsü; dar pencerede CSS onu tek satıra çevirir. */
export function ServerSubnav({ view, onNavigate, ...head }: Props) {
  const t = useT();
  const button = (name: ServerView, icon: LineIconName, key: string) => (
    <NavButton icon={icon} label={t(key)} active={view === name} onClick={() => onNavigate(name)} testId={`nav-${name}`} />
  );
  return (
    <aside className="subnav" aria-label={t("sub.label")}>
      <ServerHead {...head} />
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
