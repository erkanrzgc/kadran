import { GLASS_ICONS } from "../lib/glass-icons.ts";
import { ICONS } from "../lib/icons.ts";

export type LineIconName = keyof typeof ICONS | "terminal" | "brain";
export type GlassIconName = keyof typeof GLASS_ICONS | "brain";

/** Konsol düğmesinin `>_` işareti; kullanıcı bu çizimi seçti, sette karşılığı yok. */
function Prompt({ size }: { size: number }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" style={{ flex: "none" }}>
      <path d="M5 7l5 5-5 5M13 17h6" />
    </svg>
  );
}

/** Agents simgesi: beyin ve devre (Lucide `brain-circuit`, ISC; scripts/lucide-LICENSE.txt). Kullanıcı seçti, Phosphor'da karşılığı yok. */
function Brain({ size, weight }: { size: number; weight: number }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor" strokeWidth={weight} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" style={{ flex: "none" }}>
      <path d="M12 13h4M12 18h6a2 2 0 0 1 2 2v1M12 8h8M12 9a4.17 4.17 0 0 1-3 4M16 8V5a2 2 0 0 1 2-2M6 18a4 4 0 0 1-2-7.465M6.004 5.125a4 4 0 0 0-2.526 5.77M6.294 6.294A3 3 0 1 1 12 5v13a4 4 0 1 1-7.967-.518" />
      <circle cx="16" cy="13" r=".5" fill="currentColor" /><circle cx="18" cy="3" r=".5" fill="currentColor" />
      <circle cx="20" cy="21" r=".5" fill="currentColor" /><circle cx="20" cy="8" r=".5" fill="currentColor" />
    </svg>
  );
}

/** Sayfa içindeki simge (Phosphor, ince çizim). Rengi yazıdan gelir. */
export function LineIcon({ name, size = 16 }: { name: LineIconName; size?: number }) {
  if (name === "terminal") return <Prompt size={size} />;
  if (name === "brain") return <Brain size={size} weight={1.5} />;
  return (
    <svg viewBox="0 0 256 256" width={size} height={size} fill="currentColor" aria-hidden="true" style={{ flex: "none" }}><path d={ICONS[name]} /></svg>
  );
}

/** Cam çerçevedeki simge (Phosphor): menü, arama ve sekmeler. Sayfanın adı da menüdeki simgesini taşır. */
export function GlassIcon({ name, size = 16 }: { name: GlassIconName; size?: number }) {
  if (name === "brain") return <Brain size={size} weight={2} />;
  return <svg viewBox="0 0 256 256" width={size} height={size} fill="currentColor" aria-hidden="true" style={{ flex: "none" }}><path d={GLASS_ICONS[name]} /></svg>;
}
