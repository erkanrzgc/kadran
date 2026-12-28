import type { FleetMeter } from "../../hooks/useFleetResources.ts";
import { useInventory } from "../../hooks/useInventory.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { isBrokenInstall, orderByProvider, updateAvailable, type FleetCard } from "../../lib/fleet.ts";
import { versionLabel } from "../../lib/format.ts";
import { PLATFORMS, providerView, type Platform } from "../../lib/providers.ts";
import { BrandTile } from "../BrandTile.tsx";
import { LineIcon } from "../LineIcon.tsx";
import { ResourceMeters } from "../ResourceMeters.tsx";

interface Props {
  cards: readonly FleetCard[];
  clientVersion: string | null;
  meters: ReadonlyMap<string, FleetMeter>;
  platforms: readonly Platform[];
  onOpen: (target: string) => void;
  onLogin: (name: string) => void;
  onPlatform: (platform: Platform) => void;
}

function stateText(card: FleetCard, t: ReturnType<typeof useT>): string {
  if (card.state === "loading") return t("fleet.loading");
  if (card.state === "totp") return t("overview.signed_out");
  if (card.state === "unreachable") return t("fleet.unreachable");
  if (isBrokenInstall(card.status)) return t("value.broken_install", { user: "root" });
  if (card.alarmCount === null) return t("fleet.alarms_unknown");
  if (card.alarmCount > 0) return t("fleet.alarm_count", { count: card.alarmCount });
  // Alarm yokken sarı kalan kartın nedeni başkadır (yürütücüye ulaşılamıyor); "sağlıklı" denmez.
  return t(card.tone === "ok" ? "overview.server_ok" : "overview.site_warn");
}

/** Sunucular ve platformlar, satır satır: kim, yükü ne, üstünde kaç uygulama var. */
export function Fleet({ cards, clientVersion, meters, platforms, onOpen, onLogin, onPlatform }: Props) {
  const t = useT();
  const { rows } = useInventory();
  return (
    <div className="ov-fleet">
      {orderByProvider(cards).map((card) => {
        const { target, name } = card.profile;
        const provider = providerView(card.profile.provider ?? "");
        const meter = card.state === "ready" ? meters.get(target) : undefined;
        const version = card.status?.daemon_version ?? "";
        const stale = clientVersion !== null && updateAvailable(version, clientVersion);
        return (
          <div className="ov-server" key={target} data-testid={`overview-server-${target}`} data-state={card.state}>
            <button type="button" className="ov-site" title={card.failure ?? target} onClick={() => onOpen(target)} data-testid={`overview-open-${target}`}>
              <BrandTile icon={provider.icon} color={provider.color} ink={provider.ink} size="sm" />
              <span><strong>{name}</strong><span lang="en">{provider.name || t("fleet.no_provider")}</span></span>
            </button>
            <span className={`ov-badge is-${card.tone}`}><i className={`dot is-${card.tone}`} aria-hidden="true" />{stateText(card, t)}</span>
            {meter ? <ResourceMeters meter={meter} /> : card.state === "totp"
              ? <button type="button" className="btn btn-ghost" onClick={() => onLogin(name)} data-testid={`overview-login-${target}`}><LineIcon name="lock" />{t("fleet.sign_in", { name })}</button> : <span />}
            <span className="ov-server-end">
              <span>{t("fleet.app_count", { count: rows.filter((row) => row.place === `server:${target}`).length })}</span>
              {version ? <span className={stale ? "mono is-warn" : "mono"}>{versionLabel(version)}</span> : null}
            </span>
          </div>
        );
      })}
      {platforms.map((platform) => {
        const view = PLATFORMS[platform];
        const mine = rows.filter((row) => row.platform === platform).length;
        return (
          <div className="ov-server" key={platform} data-testid={`overview-platform-${platform}`}>
            <button type="button" className="ov-site" onClick={() => onPlatform(platform)} data-testid={`overview-open-${platform}`}>
              <BrandTile icon={view.icon} color={view.color} size="sm" /><span><strong>{view.name}</strong><span>{t("platform.kind")}</span></span>
            </button>
            <span className="ov-badge is-ok"><i className="dot is-ok" aria-hidden="true" />{t("overview.connected")}</span><span />
            <span className="ov-server-end"><span>{t("fleet.app_count", { count: mine })}</span></span>
          </div>
        );
      })}
    </div>
  );
}
