import type { Profile } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { healthKey, healthTone, type Health, type HealthReason } from "../lib/health.ts";
import { useFleetResources } from "../hooks/useFleetResources.ts";
import { useNarrow } from "../hooks/useNarrow.ts";
import type { FleetCard } from "../lib/fleet.ts";
import { humanDuration, versionLabel } from "../lib/format.ts";
import { providerView, type TileIcon } from "../lib/providers.ts";
import { BrandTile } from "./BrandTile.tsx";
import { LineIcon, type LineIconName } from "./LineIcon.tsx";
import { NavButton } from "./NavButton.tsx";
import { ResourceMeters } from "./ResourceMeters.tsx";

const METER_POLL_MS = 5_000;

export type ServerView = "status" | "apps" | "alarms" | "backups" | "audit" | "github";

interface Props {
  view: ServerView;
  target: string;
  profile: Profile | null;
  health: Health;
  /** Sağlığın nedeni; ipucu ve ekran okuyucu metnine eklenir. */
  healthReason: HealthReason;
  onNavigate: (view: ServerView) => void;
  /** Filonun son okuması; sayılar ve künye buradan. Kaydı olmayan sunucuda yok. */
  card: FleetCard | null;
  onLogin: (name: string) => void;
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

/** Menünün altı: yük, sonra künye. Oturum yoksa ikisinin yerine giriş düğmesi. */
function ServerFacts({ card, onLogin }: { card: FleetCard; onLogin: (name: string) => void }) {
  const t = useT();
  const { target, name, provider = "" } = card.profile;
  // Dar pencerede bu bölüm görünmez; görünmeyen ölçer sorulmaz.
  const narrow = useNarrow();
  const meter = useFleetResources(card.state === "ready" && !narrow ? [target] : [], METER_POLL_MS).get(target);
  if (card.state === "totp") {
    return (
      <div className="server-facts">
        <p className="meta">{t("sub.locked")}</p>
        <button type="button" className="btn btn-ghost" onClick={() => onLogin(name)} data-testid="subnav-login"><LineIcon name="lock" />{t("sub.sign_in")}</button>
      </div>
    );
  }
  const { status } = card;
  if (!status) return null;
  const facts: ReadonlyArray<readonly [string, string]> = [
    [t("fleet.provider"), providerView(provider).name],
    [t("sub.system"), status.host?.os ?? ""],
    [t("sub.uptime"), meter?.uptime == null ? "" : humanDuration(meter.uptime)],
    [t("sub.version"), versionLabel(status.daemon_version)],
  ];
  return (
    <div className="server-facts" data-testid="subnav-facts">
      {meter ? <ResourceMeters meter={meter} /> : null}
      <dl>{facts.filter(([, value]) => value !== "").map(([label, value]) => <div key={label}><dt>{label}</dt><dd title={value}>{value}</dd></div>)}</dl>
    </div>
  );
}

/** Sunucu sayfasının ikinci menüsü; dar pencerede CSS onu tek satıra çevirir. */
export function ServerSubnav({ view, onNavigate, card, onLogin, ...head }: Props) {
  const t = useT();
  const button = (name: ServerView, icon: LineIconName | TileIcon, key: string, count?: number | null) => (
    <NavButton icon={icon} label={t(key)} active={view === name} onClick={() => onNavigate(name)} testId={`nav-${name}`} count={count ?? undefined} alert={name === "alarms" && (count ?? 0) > 0} />
  );
  return (
    <aside className="subnav" aria-label={t("sub.label")}>
      <ServerHead {...head} />
      <nav className="nav">
        {button("status", "server", "sub.status")}
        {button("apps", "layers", "sub.apps", card?.appCount)}
        {button("alarms", "bell", "sub.alarms", card?.alarmCount)}
        {button("backups", "archive", "sub.backups")}
        {button("audit", "shield", "sub.audit")}
        {button("github", "github", "sub.github")}
      </nav>
      {card ? <ServerFacts key={card.profile.target} card={card} onLogin={onLogin} /> : null}
    </aside>
  );
}
