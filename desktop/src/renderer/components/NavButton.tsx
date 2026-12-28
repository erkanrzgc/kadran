import type { TileIcon } from "../lib/providers.ts";
import { BrandGlyph } from "./BrandTile.tsx";
import type { LineIconName } from "./LineIcon.tsx";

interface NavButtonProps {
  icon: LineIconName | TileIcon;
  label: string;
  active?: boolean;
  onClick: () => void;
  testId: string;
  count?: number;
  /** Sayı bakılması gereken bir şeyi sayıyor (alarm). */
  alert?: boolean;
}

export function NavButton({ icon, label, active = false, onClick, testId, count, alert = false }: NavButtonProps) {
  return (
    <button
      type="button"
      className={active ? "nav-item is-active" : "nav-item"}
      aria-current={active ? "page" : undefined}
      data-testid={testId}
      title={label}
      onClick={onClick}
    >
      <BrandGlyph icon={icon} />
      <span className="nav-label">{label}</span>
      {count ? <span className={alert ? "nav-count is-alert" : "nav-count"}>{count}</span> : null}
    </button>
  );
}
