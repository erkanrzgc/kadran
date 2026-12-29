import { useEffect, useState } from "react";

import { bridge } from "../bridge.ts";
import type { Row } from "../lib/applications.ts";
import { iconCache, iconRequest, plate, type Icon, type Plate } from "../lib/site-icon.ts";

const cache = iconCache(({ place, ref, name, domain }) => bridge.siteIcon(place, ref, name, domain));
const plates = new Map<string, Plate>();
const SAMPLE = 24;

/** Yüklenen ikonun zeminini piksellerinden belirler. Ölçülemeyen ikon düz karede durur. */
export function measurePlate(image: HTMLImageElement): Plate {
  const known = plates.get(image.src);
  if (known) return known;
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = SAMPLE;
  const context = canvas.getContext("2d", { willReadFrequently: true });
  if (!context) return "plain";
  context.drawImage(image, 0, 0, SAMPLE, SAMPLE);
  const result = plate(context.getImageData(0, 0, SAMPLE, SAMPLE).data);
  plates.set(image.src, result);
  return result;
}

/** Uygulamanın kendi ikonu (data: adresi). `null` ikonu yok, `undefined` okunuyor. */
export function useSiteIcon(row: Row): Icon {
  const request = iconRequest(row);
  const key = request && JSON.stringify(request);
  const [read, setRead] = useState<{ key: string; icon: string | null } | null>(null);
  useEffect(() => {
    if (!key) return;
    let active = true;
    void cache.load(JSON.parse(key)).then((icon) => { if (active) setRead({ key, icon }); });
    return () => { active = false; };
  }, [key]);
  if (!request) return null;
  return read?.key === key ? read.icon : cache.peek(request);
}
