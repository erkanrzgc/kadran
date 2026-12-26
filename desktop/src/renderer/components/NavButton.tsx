import { LineIcon, type LineIconName } from "./LineIcon.tsx";

interface NavButtonProps {
  icon: LineIconName;
  label: string;
  active?: boolean;
  onClick: () => void;
  testId: string;
  count?: number;
}

export function NavButton({ icon, label, active = false, onClick, testId, count }: NavButtonProps) {
  return (
    <button
      type="button"
      className={active ? "nav-item is-active" : "nav-item"}
      aria-current={active ? "page" : undefined}
      data-testid={testId}
      title={label}
      onClick={onClick}
    >
      <LineIcon name={icon} />
      <span className="nav-label">{label}</span>
      {count ? <span className="nav-count">{count}</span> : null}
    </button>
  );
}
