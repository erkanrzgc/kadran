import type { TileIcon } from "../lib/providers.ts";
import { BrandGlyph } from "./BrandTile.tsx";
import type { LineIconName } from "./LineIcon.tsx";

export interface PageTab<T extends string> {
  name: T;
  icon: LineIconName | TileIcon;
  label: string;
  /** Bilinmiyorsa verilmez; verilen 0 da yazılır. */
  count?: number | undefined;
  /** Sayı bakılması gereken bir şeyi sayıyor (alarm). */
  alert?: boolean;
  testId: string;
}

interface Props<T extends string> {
  label: string;
  tabs: readonly PageTab<T>[];
  active: T;
  onSelect: (name: T) => void;
  disabled?: boolean;
}

/** Sayfanın bölümleri: simge, ad, sayı. Seçili olanın zemini aydınlık, altında çizgi var. */
export function PageTabs<T extends string>({ label, tabs, active, onSelect, disabled = false }: Props<T>) {
  return (
    <nav className="page-tabs" aria-label={label}>
      {tabs.map(({ name, icon, label: text, count, alert = false, testId }) => (
        <button type="button" className={name === active ? "page-tab is-active" : "page-tab"} key={name} aria-current={name === active ? "page" : undefined} disabled={disabled} onClick={() => onSelect(name)} data-testid={testId}>
          <BrandGlyph icon={icon} />
          <span>{text}</span>
          {count !== undefined ? <span className={alert ? "nav-count is-alert" : "nav-count"}>{count}</span> : null}
        </button>
      ))}
    </nav>
  );
}
