import { LineIcon, type LineIconName } from "./LineIcon.tsx";

export function EmptyState({ icon, title, body }: { icon: LineIconName; title: string; body: string }) {
  return (
    <div className="empty-state">
      <span className="empty-icon"><LineIcon name={icon} size={22} /></span>
      <p className="empty-title">{title}</p>
      <p className="empty-body">{body}</p>
    </div>
  );
}
