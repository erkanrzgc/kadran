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

/** Renkli karede marka logosu; logosu olmayan yerde çizgi simge. Adı yanında yazılıdır. */
export function BrandTile({ icon, color, ink, size = "md" }: Props) {
  const { className, glyph } = SIZES[size];
  return (
    <span className={className} style={color ? { background: color, color: ink } : undefined} aria-hidden="true">
      {isBrand(icon) ? <svg viewBox="0 0 24 24" width={glyph} height={glyph} fill="currentColor"><path d={BRANDS[icon]} /></svg> : <LineIcon name={icon} size={glyph} />}
    </span>
  );
}
