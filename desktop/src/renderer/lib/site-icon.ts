import { watched, type Row } from "./applications.ts";

/** İkonu olmayan ya da yanıtsız site bu süre dolmadan yeniden sorulmaz. */
const RETRY_MS = 5 * 60_000;

export interface IconRequest { place: "server" | "vercel" | "railway"; ref: string; name: string; domain: string }

/** Uygulamanın ikonu hangi siteden okunur? Alan adı okunamayan ve uyuyabilen satırın ikonu sorulmaz. */
export function iconRequest(row: Row): IconRequest | null {
  if (!row.domain) return null;
  if (row.platform) return { place: row.platform, ref: row.service ?? "", name: row.name, domain: row.domain };
  return watched(row) && row.profile ? { place: "server", ref: row.profile.target, name: row.name, domain: row.domain } : null;
}

/** Okunan ikon; `null` sitenin ikonu yok, `undefined` henüz bilinmiyor. */
export type Icon = string | null | undefined;

export interface IconCache {
  peek(request: IconRequest): Icon;
  load(request: IconRequest): Promise<string | null>;
}

/** Aynı sitenin ikonu bir kez okunur; aynı anda soran bütün satırlar o tek isteği bekler. */
export function iconCache(read: (request: IconRequest) => Promise<string>, now: () => number = Date.now): IconCache {
  const known = new Map<string, { icon: string | null; at: number }>();
  const running = new Map<string, Promise<string | null>>();
  const peek = ({ domain }: IconRequest): Icon => {
    const last = known.get(domain);
    return !last || (last.icon === null && now() - last.at >= RETRY_MS) ? undefined : last.icon;
  };
  return {
    peek,
    load(request) {
      const last = peek(request);
      if (last !== undefined) return Promise.resolve(last);
      const { domain } = request;
      const waiting = running.get(domain);
      if (waiting) return waiting;
      const next = read(request).then((icon) => icon.startsWith("data:image/") ? icon : null, () => null).then((icon) => {
        known.set(domain, { icon, at: now() });
        running.delete(domain);
        return icon;
      });
      running.set(domain, next);
      return next;
    },
  };
}

/** Uygulamanın ikonu yokken gösterilen harf: adın ilk harfi ya da rakamı. */
export function initial(name: string): string {
  return (name.match(/[\p{L}\p{N}]/u)?.[0] ?? "?").toUpperCase();
}

export type Plate = "full" | "dark" | "light" | "plain";

/**
 * İkon karede nasıl durur? Kendi zemini olan ikon kareyi doldurur ("full").
 * Zeminsiz ikon koyuysa açık, açıksa koyu temada kaybolur: "dark" ve "light"
 * kareye karşıt zemin verdirir. `rgba` ikonun küçültülmüş pikselleridir.
 */
export function plate(rgba: ArrayLike<number>): Plate {
  let solid = 0, light = 0;
  for (let i = 0; i < rgba.length; i += 4) {
    if (rgba[i + 3]! < 128) continue;
    solid++;
    light += (0.2126 * rgba[i]! + 0.7152 * rgba[i + 1]! + 0.0722 * rgba[i + 2]!) / 255;
  }
  if (solid === 0) return "plain";
  if (solid / (rgba.length / 4) > 0.85) return "full";
  const mean = light / solid;
  return mean < 0.22 ? "dark" : mean > 0.85 ? "light" : "plain";
}
