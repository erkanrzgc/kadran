import type { FleetMeter } from "../hooks/useFleetResources.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { diskUsedPercent, isBrokenInstall, orderByProvider, updateAvailable, type FleetCard } from "../lib/fleet.ts";
import { versionLabel } from "../lib/format.ts";
import { providerView, type Platform } from "../lib/providers.ts";
import { BrandTile } from "./BrandTile.tsx";
import { LineIcon } from "./LineIcon.tsx";
import { RailwayCard } from "./RailwayCard.tsx";
import { ResourceMeters } from "./ResourceMeters.tsx";
import { VercelCard } from "./VercelCard.tsx";

interface Props {
  cards: readonly FleetCard[];
  clientVersion: string | null;
  /** Canlı ölçerler (K-166); ölçülemeyen sunucu listede yok. */
  meters: ReadonlyMap<string, FleetMeter>;
  onOpen: (target: string) => void;
  onNewApp: (target: string) => void;
  onLogin: (name: string) => void;
  onEdit: (target: string) => void;
  /** Aracı kurulu platformlar; kartları sunuculardan sonra gelir. */
  platforms: readonly Platform[];
  onPlatform: (platform: Platform) => void;
}

/** Sunucu kartları: aynı sağlayıcı yan yana, kartın içinde sağlayıcısı. */
export function ServerCards({ cards, clientVersion, meters, onOpen, onNewApp, onLogin, onEdit, platforms, onPlatform }: Props) {
  return (
    <div className="izgara" data-testid="server-groups">
      {orderByProvider(cards).map((card) => (
        <Card key={card.profile.target} card={card} clientVersion={clientVersion} meter={card.state === "ready" ? meters.get(card.profile.target) : undefined} onOpen={onOpen} onNewApp={onNewApp} onLogin={onLogin} onEdit={onEdit} />
      ))}
      {platforms.includes("vercel") ? <VercelCard onOpen={() => onPlatform("vercel")} /> : null}
      {platforms.includes("railway") ? <RailwayCard onOpen={() => onPlatform("railway")} /> : null}
    </div>
  );
}

function subtitle(card: FleetCard, meter: FleetMeter | undefined, t: ReturnType<typeof useT>): string {
  if (card.state === "loading") return t("fleet.loading");
  if (card.state === "totp") return t("fleet.totp_required");
  if (card.state === "unreachable") return t("fleet.unreachable");
  if (isBrokenInstall(card.status)) return t("value.broken_install", { user: "root" });
  const parts = [card.status?.host?.os];
  // Disk ölçeri varsa yüzde alt yazıda ikinci kez yazılmaz.
  const disk = meter && meter.disk !== null ? null : diskUsedPercent(card.status?.host ?? null);
  if (disk !== null) parts.push(t("fleet.disk", { percent: disk }));
  if (card.alarmCount === null) parts.push(t("fleet.alarms_unknown"));
  else if (card.alarmCount > 0) parts.push(t("fleet.alarm_count", { count: card.alarmCount }));
  return parts.filter(Boolean).join(" · ");
}

interface CardProps {
  card: FleetCard;
  clientVersion: string | null;
  meter: FleetMeter | undefined;
  onOpen: (target: string) => void;
  onNewApp: (target: string) => void;
  onLogin: (name: string) => void;
  onEdit: (target: string) => void;
}

function Card({ card, clientVersion, meter, onOpen, onNewApp, onLogin, onEdit }: CardProps) {
  const t = useT();
  const { target, name } = card.profile;
  const provider = providerView(card.profile.provider ?? "");
  const version = card.status?.daemon_version ?? "";
  const stale = clientVersion !== null && updateAvailable(version, clientVersion);
  return (
    <article className="kart" data-provider={card.profile.provider ?? ""} data-testid={`card-${target}`} data-state={card.state} data-tone={card.tone}>
      <button type="button" className="kart-main" title={card.failure ?? target} onClick={() => onOpen(target)} data-testid={`server-${target}`}>
        <span className="kart-bas">
          <BrandTile icon={provider.icon} color={provider.color} ink={provider.ink} />
          <span className="kart-kim">
            <span className="kart-ad"><span>{name}</span><span className={`dot is-${card.tone}`} aria-hidden="true" /></span>
            <span className="sag-ad" lang="en">{provider.name || t("fleet.no_provider")}</span>
          </span>
        </span>
      </button>
      <span className="eylem">
        <button type="button" className="icon-btn" title={t("fleet.new_app")} aria-label={t("fleet.new_app")} disabled={card.state !== "ready"} onClick={() => onNewApp(target)} data-testid={`card-new-${target}`}><LineIcon name="plus" size={13} /></button>
        <button type="button" className="icon-btn" title={t("fleet.edit")} aria-label={t("fleet.edit")} onClick={() => onEdit(target)} data-testid={`card-edit-${target}`}><LineIcon name="settings" size={13} /></button>
      </span>
      <div className="kart-ic">
        <span className="kart-acik">{subtitle(card, meter, t)}</span>
        {meter ? <ResourceMeters meter={meter} /> : null}
      </div>
      <div className="kart-alt">
        {card.state === "totp" ? (
          <button type="button" className="btn btn-ghost" onClick={() => onLogin(name)} data-testid={`login-${target}`}><LineIcon name="lock" />{t("fleet.sign_in", { name })}</button>
        ) : (
          <>
            <span>{card.appCount !== null ? t("fleet.app_count", { count: card.appCount }) : "—"}</span>
            {version ? <span className={stale ? "mono is-warn" : "mono"}>{stale && clientVersion ? `${versionLabel(version)} → ${versionLabel(clientVersion)}` : versionLabel(version)}</span> : null}
          </>
        )}
      </div>
    </article>
  );
}
