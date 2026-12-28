import { useMemo, useState, type ReactNode } from "react";

import type { Profile } from "../bridge.ts";
import { ServerFrameContext, type ServerDetail } from "../hooks/useServerFrame.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import { versionLabel } from "../lib/format.ts";
import { healthKey, healthTone, type Health, type HealthReason } from "../lib/health.ts";
import { providerView } from "../lib/providers.ts";
import { BrandGlyph, BrandTile } from "./BrandTile.tsx";
import { LineIcon } from "./LineIcon.tsx";
import { PageHead } from "./PageHead.tsx";
import { PageTabs, type PageTab } from "./PageTabs.tsx";

export type ServerView = "status" | "apps" | "alarms" | "backups" | "audit" | "github";

interface Props {
  view: ServerView;
  target: string;
  profile: Profile | null;
  health: Health;
  /** Sağlığın nedeni; ipucu ve ekran okuyucu metnine eklenir. */
  healthReason: HealthReason;
  onNavigate: (view: ServerView) => void;
  onServers: () => void;
  /** Filonun son okuması; sayılar ve künye buradan. Kaydı olmayan sunucuda yok. */
  card: FleetCard | null;
  onLogin: (name: string) => void;
  children: ReactNode;
}

/** Uygulama açıkken kimlik satırı yoktur; kötü sağlık (kurcalama şüphesi gibi) yine de söylenir. */
function HealthNotice({ name, health, healthReason }: { name: string } & Pick<Props, "health" | "healthReason">) {
  const t = useT();
  const tone = healthTone(health);
  if (tone !== "warn" && tone !== "bad") return null;
  return (
    <div className={`page-notice is-${tone}`} role="status">
      <LineIcon name="alert" />
      <p>
        <strong data-testid="health">{name}: {t(healthKey(health))}</strong>
        {healthReason === null ? null : <span>{t(`health.reason.${healthReason}`)}</span>}
      </p>
    </div>
  );
}

/** Sunucunun kimliği: logo, ad, sağlık; sağda sağlayıcı, sistem ve sürüm. */
function Identity({ target, profile, health, healthReason, card }: Pick<Props, "target" | "profile" | "health" | "healthReason" | "card">) {
  const t = useT();
  const view = providerView(profile?.provider ?? "");
  const text = t(healthKey(health));
  const reason = healthReason === null ? null : t(`health.reason.${healthReason}`);
  const status = card?.status ?? null;
  return (
    <div className="server-head">
      <BrandTile icon={view.icon} color={view.color} ink={view.ink} />
      <strong className="server-name" title={target}>{profile?.name ?? target}</strong>
      <span className={`ov-badge is-${healthTone(health)}`}>
        <i className="dot" aria-hidden="true" />
        <span title={reason === null ? text : `${text}: ${reason}`} data-testid="health">{text}</span>
        {reason === null ? null : <span className="visually-hidden">{reason}</span>}
      </span>
      <div className="server-chips">
        {profile?.provider ? <span className="chip"><BrandGlyph icon={view.icon} size={13} />{view.name}</span> : null}
        {status?.host?.os ? <span className="chip">{status.host.os}</span> : null}
        {status ? <span className="chip mono">{versionLabel(status.daemon_version)}</span> : null}
      </div>
    </div>
  );
}

/**
 * Sunucu sayfasının çerçevesi: üstte yol ve düğmeler, altında kimlik ve bölümler.
 * İçerideki ekran değişirken bunlar yerinde kalır, odak kaybolmaz.
 */
export function ServerPage({ view, target, profile, onNavigate, onServers, card, onLogin, children, ...health }: Props) {
  const t = useT();
  const [actions, setActions] = useState<HTMLElement | null>(null);
  const [detail, setDetail] = useState<ServerDetail | null>(null);
  const frame = useMemo(() => ({ actions, setDetail }), [actions]);
  const name = profile?.name ?? target;
  const servers = { label: t("nav.servers"), onOpen: onServers, testId: "crumb-servers" };
  const tabs: readonly PageTab<ServerView>[] = [
    { name: "status", icon: "overview", label: t("sub.status"), testId: "nav-status" },
    { name: "apps", icon: "layers", label: t("sub.apps"), count: card?.appCount ?? undefined, testId: "nav-apps" },
    { name: "alarms", icon: "bell", label: t("sub.alarms"), count: card?.alarmCount ?? undefined, alert: (card?.alarmCount ?? 0) > 0, testId: "nav-alarms" },
    { name: "backups", icon: "archive", label: t("sub.backups"), testId: "nav-backups" },
    { name: "audit", icon: "shield", label: t("sub.audit"), testId: "nav-audit" },
    { name: "github", icon: "github", label: t("sub.github"), testId: "nav-github" },
  ];
  return (
    <main className="stage">
      <PageHead
        icon="server"
        parents={detail ? [servers, { label: name, onOpen: () => onNavigate("status"), testId: "crumb-server", disabled: detail.parent.disabled }, detail.parent] : [servers]}
        title={detail?.title ?? name}
      >
        <div className="head-actions" ref={setActions} />
      </PageHead>
      {detail ? <HealthNotice name={name} {...health} /> : (
        <div className="page-top">
          <Identity target={target} profile={profile} card={card} {...health} />
          <PageTabs label={t("sub.label")} tabs={tabs} active={view} onSelect={onNavigate} />
        </div>
      )}
      {card?.state === "totp" ? (
        <div className="page-notice" role="status">
          <LineIcon name="lock" />
          <p>{t("sub.locked")}</p>
          <button type="button" className="btn btn-ghost" onClick={() => onLogin(card.profile.name)} data-testid="server-login"><LineIcon name="lock" />{t("sub.sign_in")}</button>
        </div>
      ) : null}
      <ServerFrameContext value={frame}>{children}</ServerFrameContext>
    </main>
  );
}
