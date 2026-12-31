import { BRANDS } from "../lib/brands.ts";
import type { TileIcon } from "../lib/providers.ts";
import { LineIcon, type LineIconName } from "./LineIcon.tsx";

interface Props {
  icon: TileIcon | LineIconName;
  /** Zemin; null ise nötr rozet. */
  color?: string | null;
  ink?: string | undefined;
  size?: "xs" | "sm" | "md";
}

const SIZES = { xs: { className: "rozet rozet-xs", glyph: 11 }, sm: { className: "rozet rozet-sm", glyph: 13 }, md: { className: "rozet", glyph: 20 } } as const;

function isBrand(icon: string): icon is keyof typeof BRANDS {
  return Object.hasOwn(BRANDS, icon);
}

/** Marka logosu; logosu olmayan ad çizgi simgeye düşer. Rengi yazıdan gelir. */
export function BrandGlyph({ icon, size = 16 }: { icon: TileIcon | LineIconName; size?: number }) {
  return isBrand(icon)
    ? <svg viewBox="0 0 24 24" width={size} height={size} fill="currentColor" aria-hidden="true" style={{ flex: "none" }}><path d={BRANDS[icon]} /></svg>
    : <LineIcon name={icon} size={size} />;
}

/** Renkli karede marka logosu; logosu olmayan yerde çizgi simge. Adı yanında yazılıdır. */
export function BrandTile({ icon, color, ink, size = "md" }: Props) {
  const { className, glyph } = SIZES[size];
  return (
    <span className={className} style={color ? { background: color, color: ink } : undefined} aria-hidden="true">
      <BrandGlyph icon={icon} size={glyph} />
    </span>
  );
}

/** Uygulamanın geldiği yer: Docker imajı, GitLab ya da GitHub deposu. */
export function SourceTile({ image, host, size }: { image: boolean; host?: string | undefined; size: "xs" | "sm" }) {
  if (image) return <BrandTile icon="docker" color="#1d63ed" ink="#fff" size={size} />;
  return host === "gitlab.com" ? <BrandTile icon="gitlab" color="#fc6d26" ink="#fff" size={size} /> : <BrandTile icon="github" color="#24292f" size={size} />;
}
