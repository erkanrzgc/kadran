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
  ["hetzner", { name: "Hetzner", color: "#d50c2d" }],
  ["google-cloud", { name: "Google Cloud", color: "#1a73e8" }],
  ["hostinger", { name: "Hostinger", color: "#673de6" }],
  ["digitalocean", { name: "DigitalOcean", color: "#0069ff" }],
  ["aws", { name: "AWS", color: "#ff9900", ink: "#232f3e" }],
]);

export function providerView(provider: string): ProviderView {
  const known = PROVIDERS.get(provider);
  if (known) return { name: known.name, letter: known.name[0]!, color: known.color, ink: known.ink };
  return { name: provider, letter: provider ? provider[0]!.toUpperCase() : "?", color: null };
}
