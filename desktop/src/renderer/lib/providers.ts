/**
 * Sağlayıcı etiketleri. Kullanıcının elle seçtiği bir addır: Kadran bulut
 * hesabına bağlanmaz. Bilinmeyen etiket olduğu gibi gösterilir, renk uydurulmaz.
 * Etiket elle düzenlenmiş dosyadan gelebilir: "__proto__" gibi bir ad nesnenin
 * kendi özelliğine denk gelmesin diye Map.
 */

export interface ProviderView {
  name: string;
  letter: string;
  /** Rozet rengi; null ise nötr rozet. */
  color: string | null;
  /** Harfin rengi; yoksa beyaz. Harf rozette en az 4,5:1 okunur (test ölçer). */
  ink?: string;
}

export const PROVIDERS: ReadonlyMap<string, { name: string; color: string; ink?: string }> = new Map([
  ["alibaba-cloud", { name: "Alibaba Cloud", color: "#ff6a00", ink: "#111827" }],
  ["aws", { name: "AWS", color: "#ff9900", ink: "#232f3e" }],
  ["azure", { name: "Microsoft Azure", color: "#0078d4" }],
  ["contabo", { name: "Contabo", color: "#00a3e0", ink: "#111827" }],
  ["digitalocean", { name: "DigitalOcean", color: "#0069ff" }],
  ["exoscale", { name: "Exoscale", color: "#da291c" }],
  ["google-cloud", { name: "Google Cloud", color: "#1a73e8" }],
  ["hetzner", { name: "Hetzner", color: "#d50c2d" }],
  ["hostinger", { name: "Hostinger", color: "#673de6" }],
  ["ibm-cloud", { name: "IBM Cloud", color: "#0f62fe" }],
  ["infomaniak", { name: "Infomaniak", color: "#0098ff", ink: "#111827" }],
  ["ionos", { name: "IONOS", color: "#003d8f" }],
  ["kamatera", { name: "Kamatera", color: "#1a6acb" }],
  ["leaseweb", { name: "Leaseweb", color: "#5685c4", ink: "#111827" }],
  ["linode", { name: "Linode (Akamai)", color: "#00a95c", ink: "#111827" }],
  ["natro", { name: "Natro", color: "#e4572e", ink: "#111827" }],
  ["netcup", { name: "netcup", color: "#056473" }],
  ["oracle-cloud", { name: "Oracle Cloud", color: "#c74634" }],
  ["ovhcloud", { name: "OVHcloud", color: "#000e9c" }],
  ["racknerd", { name: "RackNerd", color: "#1b75bb" }],
  ["radore", { name: "Radore", color: "#e30613" }],
  ["scaleway", { name: "Scaleway", color: "#4f0599" }],
  ["tencent-cloud", { name: "Tencent Cloud", color: "#0067ea" }],
  ["turhost", { name: "Turhost", color: "#f26522", ink: "#111827" }],
  ["upcloud", { name: "UpCloud", color: "#7b00ff" }],
  ["vultr", { name: "Vultr", color: "#0069d9" }],
  ["home-server", { name: "Home server", color: "#4b5563" }],
]);

/** Sunucu olmayan yerler: SSH ile değil, kendi komut satırı araçlarıyla bağlanır. */
export type Platform = "vercel" | "railway";

export const PLATFORMS: Readonly<Record<Platform, { name: string; color: string; install: string; login: string }>> = {
  vercel: { name: "Vercel", color: "#52525b", install: "npm i -g vercel", login: "vercel login" },
  railway: { name: "Railway", color: "#853bce", install: "npm i -g @railway/cli", login: "railway login" },
};

export const PLATFORM_KEYS = Object.keys(PLATFORMS) as Platform[];

export function isPlatform(key: string): key is Platform {
  return Object.hasOwn(PLATFORMS, key);
}

export function providerView(provider: string): ProviderView {
  const known = PROVIDERS.get(provider);
  if (known) return { name: known.name, letter: known.name[0]!, color: known.color, ink: known.ink };
  return { name: provider, letter: [...provider][0]?.toUpperCase() ?? "?", color: null };
}
