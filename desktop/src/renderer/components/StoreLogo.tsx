import { useState } from "react";

import { measurePlate } from "../hooks/useSiteIcon.ts";
import { LETTER_ONLY, type CatalogApp } from "../lib/catalog.ts";
import { initial, type Plate } from "../lib/site-icon.ts";

/** Uygulamanın ya da servisin resmî logosu (scripts/vendor-app-logos.py); yoksa adının ilk harfi. */
export function StoreLogo({ app }: { app: Pick<CatalogApp, "id" | "name"> }) {
  const [plate, setPlate] = useState<Plate>();
  const [broken, setBroken] = useState(LETTER_ONLY.includes(app.id));
  return (
    <span className="app-icon store-logo" data-plate={plate} data-icon={broken ? "letter" : "logo"} aria-hidden="true">
      {broken ? initial(app.name)
        : <img src={`./logos/apps/${app.id}.webp`} alt="" width={44} height={44} loading="lazy" draggable={false} onLoad={(e) => setPlate(measurePlate(e.currentTarget))} onError={() => setBroken(true)} />}
    </span>
  );
}
