/**
 * Konsol panelinin yüksekliği: en az 120 px, en çok pencerenin %70'i; gizli
 * çıktı kartı panelin üstünde açıldığı için ona da yer kalır.
 */

export const MIN_HEIGHT = 120;
export const MAX_RATIO = 0.7;
/** Panelin altındaki boşluk; console.css .console `bottom` ile aynı. */
export const FLOAT_PX = 20;
/** Kartın üstünde ve altında bırakılan boşluk (panelin altı, 8 px ara, pencere kenarı). */
export const CARD_GAP_PX = FLOAT_PX + 32;
/** Çok küçük pencerede bile kartın başlığı, bir parça gövdesi ve düğmesi görünür. */
export const CARD_MIN_PX = 160;
/** Go'daki appearance.DefaultConsoleHeight ile aynı. */
export const DEFAULT_HEIGHT = 340;

export function clampHeight(height: number, windowHeight: number): number {
  if (!Number.isFinite(height)) return DEFAULT_HEIGHT;
  const max = Math.max(MIN_HEIGHT, Math.min(Math.floor(windowHeight * MAX_RATIO), windowHeight - CARD_GAP_PX - CARD_MIN_PX));
  return Math.min(max, Math.max(MIN_HEIGHT, Math.round(height)));
}
