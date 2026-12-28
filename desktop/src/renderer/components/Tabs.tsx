import { useEffect, useRef, type WheelEvent } from "react";

import type { Profile } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import { providerView } from "../lib/providers.ts";
import { BrandTile } from "./BrandTile.tsx";
import { LineIcon } from "./LineIcon.tsx";

interface Props {
  tabs: readonly string[];
  active: string | null;
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  onSelect: (target: string) => void;
  onClose: (target: string) => void;
}

/** Açık sunucuların sekmeleri: logo, ad, durum noktası. Sunucunun adı yalnız burada yazar. */
export function Tabs({ tabs, active, profiles, cards, onSelect, onClose }: Props) {
  const t = useT();
  const strip = useRef<HTMLElement>(null);

  // Açık sekme her zaman görünür kalsın; kaydırma çubuğu gizli.
  useEffect(() => {
    strip.current?.querySelector(".tab.is-on")?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [active, tabs]);

  const wheel = (event: WheelEvent<HTMLElement>) => {
    event.currentTarget.scrollLeft += event.deltaY;
  };

  if (tabs.length === 0) return null;

  return (
    <nav className="tabs" aria-label={t("tabs.label")} ref={strip} onWheel={wheel}>
      {tabs.map((target) => {
        const profile = profiles.find((p) => p.target === target);
        const name = profile?.name ?? target;
        const view = providerView(profile?.provider ?? "");
        const tone = cards.find((c) => c.profile.target === target)?.tone ?? "muted";
        return (
          <div className={active === target ? "tab is-on" : "tab"} key={target} data-testid={`tab-${target}`}>
            <button type="button" className="tab-main" title={target} aria-current={active === target ? "page" : undefined} onClick={() => onSelect(target)}><BrandTile icon={view.icon} color={view.color} ink={view.ink} size="xs" /><span className="tab-name">{name}</span><span className={`dot is-${tone}`} aria-hidden="true" /></button>
            <button type="button" className="tab-close" aria-label={t("tabs.close", { name })} title={t("tabs.close", { name })} onClick={() => onClose(target)} data-testid={`tab-close-${target}`}><LineIcon name="close" size={12} /></button>
          </div>
        );
      })}
    </nav>
  );
}
