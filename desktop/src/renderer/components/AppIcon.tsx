import { useState } from "react";

import { measurePlate, useSiteIcon } from "../hooks/useSiteIcon.ts";
import type { Row } from "../lib/applications.ts";
import { PLATFORMS, providerView } from "../lib/providers.ts";
import { initial, type Plate } from "../lib/site-icon.ts";
import { BrandGlyph } from "./BrandTile.tsx";

/** Uygulamanın kendi ikonu; sitesinin ikonu yoksa adının ilk harfi. Ad yanında yazılıdır. */
export function AppIcon({ row, size = "md" }: { row: Row; size?: "sm" | "md" }) {
  const icon = useSiteIcon(row);
  const [shown, setShown] = useState<{ icon: string; plate: Plate } | null>(null);
  const [broken, setBroken] = useState<string | null>(null);
  const usable = icon && icon !== broken;
  return (
    <span className={size === "sm" ? "app-icon app-icon-sm" : "app-icon"} data-plate={usable && shown?.icon === icon ? shown.plate : undefined}
      data-icon={usable ? "site" : icon === undefined ? "loading" : "letter"} aria-hidden="true">
      {usable
        ? <img src={icon} alt="" width={36} height={36} draggable={false}
          onLoad={(event) => setShown({ icon, plate: measurePlate(event.currentTarget) })} onError={() => setBroken(icon)} />
        : icon === undefined ? null : initial(row.name)}
    </span>
  );
}

/** Uygulamanın durduğu yer: küçük, zeminsiz sağlayıcı logosu ve adı. */
export function PlaceLabel({ row }: { row: Row }) {
  const { icon } = row.platform ? PLATFORMS[row.platform] : providerView(row.profile?.provider ?? "");
  return <span className="place-label" title={row.label}><BrandGlyph icon={icon} size={12} /><span>{row.label}</span></span>;
}
