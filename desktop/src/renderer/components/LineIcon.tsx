import { GLASS_ICONS } from "../lib/glass-icons.ts";
import { ICONS } from "../lib/icons.ts";

export type LineIconName = keyof typeof ICONS | "terminal";
export type GlassIconName = keyof typeof GLASS_ICONS;

/** Konsol düğmesinin `>_` işareti; kullanıcı bu çizimi seçti, sette karşılığı yok. */
function Prompt({ size }: { size: number }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" style={{ flex: "none" }}>
      <path d="M5 7l5 5-5 5M13 17h6" />
    </svg>
  );
}

/** Arayüz simgesi (Reicon): yer ve konu dolu, yön ve eylem işaretleri ince. Rengi yazıdan gelir. */
export function LineIcon({ name, size = 16 }: { name: LineIconName; size?: number }) {
  if (name === "terminal") return <Prompt size={size} />;
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="currentColor" aria-hidden="true" style={{ flex: "none" }}>
      {ICONS[name].map((path) => <path key={path.d} {...path} />)}
    </svg>
  );
}

/** Cam çerçevedeki simge (Phosphor): menü, arama ve sekmeler. Sayfanın adı da menüdeki simgesini taşır. */
export function GlassIcon({ name, size = 16 }: { name: GlassIconName; size?: number }) {
  return <svg viewBox="0 0 256 256" width={size} height={size} fill="currentColor" aria-hidden="true" style={{ flex: "none" }}><path d={GLASS_ICONS[name]} /></svg>;
}
