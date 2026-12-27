import { PLATFORMS, type Platform } from "../lib/providers.ts";

interface Props {
  platform: Platform;
  subtitle: string;
  note: string;
  footer: string;
  onOpen: () => void;
}

/** Servers sayfasındaki platform kartı: sunucu değildir, platformun kendi sayfasını açar. */
export function PlatformCard({ platform, subtitle, note, footer, onOpen }: Props) {
  const { name, color } = PLATFORMS[platform];
  return (
    <article className="kart" data-testid={`card-${platform}`}>
      <button type="button" className="kart-main" title={note} onClick={onOpen} data-testid={`open-${platform}`}>
        <span className="kart-bas">
          <span className="rozet" style={{ background: color }} aria-hidden="true">{name[0]}</span>
          <span className="kart-kim">
            <span className="kart-ad"><span>{name}</span></span>
            <span className="sag-ad">{subtitle}</span>
          </span>
        </span>
        <span className="kart-acik">{note}</span>
      </button>
      <div className="kart-alt"><span>{footer}</span></div>
    </article>
  );
}
