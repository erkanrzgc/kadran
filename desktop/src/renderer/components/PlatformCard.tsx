import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { relativeTime } from "../lib/format.ts";
import { cardSites, type CardSite } from "../lib/platform-card.ts";
import { PLATFORMS, type Platform } from "../lib/providers.ts";
import { BrandTile } from "./BrandTile.tsx";

interface Props {
  platform: Platform;
  /** Okunabilen siteler; okunamadıysa boş, nedeni `note`. */
  sites: readonly CardSite[];
  note: string;
  footer: string;
  onOpen: () => void;
}

/** Servers sayfasındaki platform kartı: sunucu kartı gibi, ölçerlerin yerinde siteleri. */
export function PlatformCard({ platform, sites, note, footer, onOpen }: Props) {
  const t = useT();
  const language = useLanguage();
  const { name, icon, color } = PLATFORMS[platform];
  const { rows, more, tone, last } = cardSites(sites);
  return (
    <article className="kart" data-testid={`card-${platform}`} data-tone={tone}>
      <button type="button" className="kart-main" title={note} onClick={onOpen} data-testid={`open-${platform}`}>
        <span className="kart-bas">
          <BrandTile icon={icon} color={color} />
          <span className="kart-kim">
            <span className="kart-ad"><span>{name}</span><span className={`dot is-${tone}`} aria-hidden="true" /></span>
            <span className="sag-ad">{t("platform.card")}</span>
          </span>
        </span>
      </button>
      <div className="kart-ic">
        {rows.length === 0 ? <span className="kart-acik">{note}</span> : (
          <span className="kart-siteler">
            {rows.map((site, i) => (
              <span className="kart-site" key={`${site.name}:${i}`}>
                <span className={`dot is-${site.tone}`} aria-hidden="true" />
                <span className="kart-site-ad">{site.name}</span>
                <span className="kart-site-durum">{t(site.state)}</span>
              </span>
            ))}
            {more > 0 ? <span className="kart-site-durum">{t("platform.more", { count: more })}</span> : null}
          </span>
        )}
      </div>
      <div className="kart-alt">
        <span>{footer}</span>
        {last === null ? null : <time dateTime={new Date(last).toISOString()} title={new Date(last).toLocaleString(language)}>{relativeTime(new Date(last).toISOString(), Date.now(), language)}</time>}
      </div>
    </article>
  );
}
