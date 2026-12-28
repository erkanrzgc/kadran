import { LineIcon, type LineIconName } from "./LineIcon.tsx";

/** Tablonun sütun başlığı: soluk simge ve ad. */
export function Th({ icon, label, className }: { icon: LineIconName; label: string; className?: string }) {
  return <th scope="col" className={className}><span className="ov-th"><LineIcon name={icon} size={14} />{label}</span></th>;
}
