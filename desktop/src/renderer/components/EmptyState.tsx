import type { TileIcon } from "../lib/providers.ts";
import { BrandGlyph } from "./BrandTile.tsx";
import type { LineIconName } from "./LineIcon.tsx";

export function EmptyState({ icon, title, body }: { icon: LineIconName | TileIcon; title: string; body: string }) {
  return (
    <div className="empty-state">
      <span className="empty-icon"><BrandGlyph icon={icon} size={22} /></span>
      <p className="empty-title">{title}</p>
      <p className="empty-body">{body}</p>
    </div>
  );
}
