import { useEffect, useRef, type ReactNode, type WheelEvent } from "react";

import type { Profile } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import { PLATFORMS, providerView, type Platform } from "../lib/providers.ts";
import { BrandTile } from "./BrandTile.tsx";
import { GlassIcon } from "./LineIcon.tsx";

interface Props {
  tabs: readonly string[];
  active: string | null;
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  onSelect: (target: string) => void;
  onClose: (target: string) => void;
  /** Açık platform sayfaları (Vercel, Railway). */
  platforms: readonly Platform[];
  activePlatform: Platform | null;
  onPlatform: (platform: Platform) => void;
  onClosePlatform: (platform: Platform) => void;
}

interface TabProps {
  id: string;
  name: string;
  title: string;
  on: boolean;
  tile: ReactNode;
  tone?: string;
  onSelect: () => void;
  onClose: () => void;
}

function Tab({ id, name, title, on, tile, tone, onSelect, onClose }: TabProps) {
  const t = useT();
  return (
    <div className={on ? "tab is-on" : "tab"} data-testid={`tab-${id}`}>
      <button type="button" className="tab-main" title={title} aria-current={on ? "page" : undefined} onClick={onSelect} data-testid={`tab-open-${id}`}>
        {tile}
        <span className="tab-name">{name}</span>
        {tone ? <span className={`dot is-${tone}`} aria-hidden="true" /> : null}
      </button>
      <button type="button" className="tab-close" aria-label={t("tabs.close", { name })} title={t("tabs.close", { name })} onClick={onClose} data-testid={`tab-close-${id}`}><GlassIcon name="close" size={12} /></button>
    </div>
  );
}

/** Açık sunucuların sekmeleri: logo, ad, durum noktası. Sunucunun adı yalnız burada yazar. */
export function Tabs({ tabs, active, profiles, cards, onSelect, onClose, platforms, activePlatform, onPlatform, onClosePlatform }: Props) {
  const t = useT();
  const strip = useRef<HTMLElement>(null);

  // Açık sekme her zaman görünür kalsın; kaydırma çubuğu gizli.
  useEffect(() => {
    strip.current?.querySelector(".tab.is-on")?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [active, activePlatform, tabs, platforms]);

  const wheel = (event: WheelEvent<HTMLElement>) => {
    event.currentTarget.scrollLeft += event.deltaY;
  };

  if (tabs.length + platforms.length === 0) return null;

  return (
    <nav className="tabs" aria-label={t("tabs.label")} ref={strip} onWheel={wheel}>
      {tabs.map((target) => {
        const profile = profiles.find((p) => p.target === target);
        const name = profile?.name ?? target;
        const view = providerView(profile?.provider ?? "");
        const tone = cards.find((c) => c.profile.target === target)?.tone ?? "muted";
        return <Tab key={target} id={target} name={name} title={target} on={active === target} tone={tone} tile={<BrandTile icon={view.icon} color={view.color} ink={view.ink} size="xs" />} onSelect={() => onSelect(target)} onClose={() => onClose(target)} />;
      })}
      {platforms.map((key) => {
        const { name, icon, color } = PLATFORMS[key];
        return <Tab key={`platform:${key}`} id={`platform-${key}`} name={name} title={name} on={activePlatform === key} tile={<BrandTile icon={icon} color={color} size="xs" />} onSelect={() => onPlatform(key)} onClose={() => onClosePlatform(key)} />;
      })}
    </nav>
  );
}
