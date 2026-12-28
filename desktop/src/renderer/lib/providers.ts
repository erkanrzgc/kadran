/**
 * Sağlayıcı etiketleri. Kullanıcının elle seçtiği bir addır: Kadran bulut
 * hesabına bağlanmaz. Bilinmeyen etiket olduğu gibi gösterilir, renk uydurulmaz.
 * Etiket elle düzenlenmiş dosyadan gelebilir: "__proto__" gibi bir ad nesnenin
 * kendi özelliğine denk gelmesin diye Map.
 */

import type { BrandName } from "./brands.ts";

/** Rozetteki simge: marka logosu, yoksa çizgi simge. */
export type TileIcon = BrandName | "server" | "home";

export interface ProviderView {
  name: string;
  icon: TileIcon;
  /** Rozet rengi; null ise nötr rozet. */
  color: string | null;
  /** Simgenin rengi; yoksa beyaz. Rozette en az 4,5:1 okunur (test ölçer). */
  ink?: string;
}

export const PROVIDERS: ReadonlyMap<string, { name: string; icon: TileIcon; color: string; ink?: string }> = new Map([
  ["alibaba-cloud", { name: "Alibaba Cloud", icon: "alibabacloud", color: "#ff6a00", ink: "#111827" }],
  ["aws", { name: "AWS", icon: "server", color: "#ff9900", ink: "#232f3e" }],
  ["azure", { name: "Microsoft Azure", icon: "server", color: "#0078d4" }],
  ["contabo", { name: "Contabo", icon: "contabo", color: "#00a3e0", ink: "#111827" }],
  ["digitalocean", { name: "DigitalOcean", icon: "digitalocean", color: "#0069ff" }],
  ["exoscale", { name: "Exoscale", icon: "exoscale", color: "#da291c" }],
  ["google-cloud", { name: "Google Cloud", icon: "googlecloud", color: "#1a73e8" }],
  ["hetzner", { name: "Hetzner", icon: "hetzner", color: "#d50c2d" }],
  ["hostinger", { name: "Hostinger", icon: "hostinger", color: "#673de6" }],
  ["ibm-cloud", { name: "IBM Cloud", icon: "server", color: "#0f62fe" }],
  ["infomaniak", { name: "Infomaniak", icon: "infomaniak", color: "#0098ff", ink: "#111827" }],
  ["ionos", { name: "IONOS", icon: "ionos", color: "#003d8f" }],
  ["kamatera", { name: "Kamatera", icon: "server", color: "#1a6acb" }],
  ["leaseweb", { name: "Leaseweb", icon: "server", color: "#5685c4", ink: "#111827" }],
  ["linode", { name: "Linode (Akamai)", icon: "akamai", color: "#00a95c", ink: "#111827" }],
  ["natro", { name: "Natro", icon: "server", color: "#e4572e", ink: "#111827" }],
  ["netcup", { name: "netcup", icon: "netcup", color: "#056473" }],
  ["oracle-cloud", { name: "Oracle Cloud", icon: "server", color: "#c74634" }],
  ["ovhcloud", { name: "OVHcloud", icon: "ovh", color: "#000e9c" }],
  ["racknerd", { name: "RackNerd", icon: "server", color: "#1b75bb" }],
  ["radore", { name: "Radore", icon: "server", color: "#e30613" }],
  ["scaleway", { name: "Scaleway", icon: "scaleway", color: "#4f0599" }],
  ["tencent-cloud", { name: "Tencent Cloud", icon: "server", color: "#0067ea" }],
  ["turhost", { name: "Turhost", icon: "server", color: "#f26522", ink: "#111827" }],
  ["upcloud", { name: "UpCloud", icon: "upcloud", color: "#7b00ff" }],
  ["vultr", { name: "Vultr", icon: "vultr", color: "#0069d9" }],
  ["home-server", { name: "Home server", icon: "home", color: "#4b5563" }],
]);

/** Sunucu olmayan yerler: SSH ile değil, kendi komut satırı araçlarıyla bağlanır. */
export type Platform = "vercel" | "railway";

export const PLATFORMS: Readonly<Record<Platform, { name: string; icon: BrandName; color: string; install: string; login: string }>> = {
  vercel: { name: "Vercel", icon: "vercel", color: "#52525b", install: "npm i -g vercel", login: "vercel login" },
  railway: { name: "Railway", icon: "railway", color: "#853bce", install: "npm i -g @railway/cli", login: "railway login" },
};

export const PLATFORM_KEYS = Object.keys(PLATFORMS) as Platform[];

export function isPlatform(key: string): key is Platform {
  return Object.hasOwn(PLATFORMS, key);
}

export function providerView(provider: string): ProviderView {
  return PROVIDERS.get(provider) ?? { name: provider, icon: "server", color: null };
}

export interface ProviderChoice extends ProviderView {
  key: string;
  platform: boolean;
}

/** Seçicinin satırları. Platformlar yalnız yeni sunucu eklerken sunulur. */
export function searchProviders(query: string, platforms: boolean): ProviderChoice[] {
  const servers = [...PROVIDERS].map(([key, view]) => ({ ...view, key, platform: false }));
  const hosted = platforms ? PLATFORM_KEYS.map((key) => ({ key, name: PLATFORMS[key].name, icon: PLATFORMS[key].icon, color: PLATFORMS[key].color, platform: true })) : [];
  const wanted = query.trim().toLowerCase();
  return [...servers, ...hosted].filter((p) => p.name.toLowerCase().includes(wanted) || p.key.includes(wanted));
}
