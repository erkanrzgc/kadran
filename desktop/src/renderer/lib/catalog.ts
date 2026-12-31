import type { FleetCard } from "./fleet.ts";
import { fromStore } from "./applications.ts";
import type { AppSpec } from "./types.ts";

/** İlk girişin türü (internal/catalog). */
export type CatalogLogin = "signup" | "secret" | "default" | "logs" | "none" | "public";

export interface CatalogApp {
  id: string;
  name: string;
  about: { en: string; tr: string };
  category: string;
  version: string;
  /** Bu sürümdeki tarifin commit'i. */
  commit: string;
  memory_mb: number;
  download_mb: number;
  /** Kurulum için aranan boş disk. */
  disk_mb: number;
  arch: string[];
  needs: string[];
  /** Birlikte kurulan servislerin adları (MariaDB, MongoDB). */
  parts: string[];
  keeps_data: boolean;
  login: CatalogLogin;
}

/** Önce aranan uygulamalar: mağaza açılınca en üstte durur. */
export const POPULAR = ["n8n", "uptime-kuma", "vaultwarden", "umami", "ghost", "grafana", "nextcloud", "gitea", "directus", "immich", "jellyfin", "home-assistant"];

export const CATEGORIES = ["ai", "analytics", "automation", "business", "cms", "communication", "databases", "development", "files", "finance", "games", "home", "media", "monitoring", "productivity", "security", "tools"] as const;

const fold = (text: string) => text.toLocaleLowerCase("en").normalize("NFKD").replace(/[̀-ͯ]/g, "").replaceAll("ı", "i");

/** Aramadaki her sözcük metinlerden birinde geçiyor mu? Büyük/küçük harf ve aksan ayrılmaz. */
export function searchText(texts: readonly string[], search: string): boolean {
  const all = fold(texts.join(" "));
  return fold(search).split(/\s+/).every((word) => all.includes(word));
}

/** Adı aramayla başlayan önce, adı içeren sonra, yalnız açıklaması uyan en son. */
export function searchCatalog(apps: readonly CatalogApp[], text: string, category: string): CatalogApp[] {
  const words = fold(text).split(/\s+/).filter(Boolean);
  const rank = (app: CatalogApp) => {
    if (words.length === 0) {
      const place = POPULAR.indexOf(app.id);
      return place < 0 ? POPULAR.length : place;
    }
    const name = fold(app.name);
    return name.startsWith(words[0]!) || app.id.startsWith(words[0]!) ? 0 : words.every((w) => name.includes(w) || app.id.includes(w)) ? 1 : 2;
  };
  return apps
    .filter((app) => !category || app.category === category)
    .filter((app) => searchText([app.id, app.name, app.about.en, app.about.tr, app.category], text))
    .map((app) => ({ app, rank: rank(app) }))
    .sort((a, b) => a.rank - b.rank || a.app.name.localeCompare(b.app.name, "en"))
    .map(({ app }) => app);
}

/** Uygulaması olan kategoriler ve sayıları. */
export function categoryCounts(apps: readonly CatalogApp[]): { name: string; count: number }[] {
  return CATEGORIES.map((name) => ({ name, count: apps.filter((app) => app.category === name).length })).filter(({ count }) => count > 0);
}

/** Sunucuya değil bu bilgisayara kurulan tek uygulama (K-207); sunucu tariflerinin listesinde yoktur. */
export const VYNK = { id: "vynk", name: "Vynk", category: "security" } as const;

/** Vynk kartı bu arama ve kategoride görünür mü? */
export function showsVynk(about: string, text: string, category: string): boolean {
  return (!category || category === VYNK.category) && searchText([VYNK.name, about, VYNK.category], text);
}

/** Kendi logosu bulunamayan projeler; baş harfleri gösterilir. */
export const LETTER_ONLY: readonly string[] = ["httpbin", "ackee", "tika"];

export type Fit = "fits" | "memory" | "disk" | "arch" | "unknown";

const MB = 1024 ** 2;

/** Kurulumun sunucuya sığıp sığmadığı; komut aynı denetimi güncel sayılarla yineler. */
export function fitOf(app: CatalogApp, card: FleetCard | undefined): Fit {
  const host = card?.status?.host;
  if (!host) return "unknown";
  if (host.architecture && !app.arch.includes(host.architecture)) return "arch";
  const memory = Number(host.memory_available_bytes);
  const disk = Number(host.disk_available_bytes);
  if (memory > 0 && memory < app.memory_mb * MB) return "memory";
  if (disk > 0 && disk < app.disk_mb * MB) return "disk";
  return host.architecture && memory > 0 && disk > 0 ? "fits" : "unknown";
}

/** Tarifin yuvarlak sayıları: "512 MB", "1.5 GB". */
export function sizeText(mb: number): string {
  return mb < 1024 ? `${mb} MB` : `${Number((mb / 1024).toFixed(1))} GB`;
}

export const APP_NAME = /^[a-z][a-z0-9-]{0,31}$/;
const DOMAIN = /^(?=.{4,253}$)(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$/;

/** `-domain auto`: sunucunun IP'sinden hazır deneme adresi (K-199). */
export const AUTO_DOMAIN = "auto";

/** Yapıştırılan adresten alan adını çıkarır; alan adı değilse null. */
export function domainOf(text: string): string | null {
  const host = text.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/\/.*$/, "").replace(/\.$/, "");
  return DOMAIN.test(host) ? host : null;
}

/** Mağazadan kurulan uygulamanın yayındaki tarifi bu sürümünkinden farklı mı? Yayındaki bilinmiyorsa hayır. */
export function storeUpdate(apps: readonly CatalogApp[], spec: AppSpec, live: string | undefined): boolean {
  if (spec.image || spec.git_owner.toLowerCase() !== "erkanrzgc" || !fromStore(spec.git_repo, spec.git_branch) || !live) return false;
  const recipe = apps.find((app) => `${app.id}/Dockerfile` === spec.dockerfile_path);
  return !!recipe && recipe.commit !== live;
}

/** Konsola yazılan komut. Alan adı ve ad yukarıdaki kalıplardan geçmiş olmalı. */
export function installLine(app: CatalogApp, domain: string, name: string): string {
  return `app install -domain ${domain} ${name === app.id ? "" : `-name ${name} `}${app.id}`;
}
