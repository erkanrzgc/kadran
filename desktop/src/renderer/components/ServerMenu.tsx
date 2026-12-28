import { useEffect, useRef, useState } from "react";

import type { Profile } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { providerView } from "../lib/providers.ts";
import { BrandTile } from "./BrandTile.tsx";
import { LineIcon } from "./LineIcon.tsx";

interface Props {
  /** Sekmesi açık olmayan sunucular. */
  profiles: readonly Profile[];
  onOpen: (target: string) => void;
}

/** Sekmelerin yanındaki artı: sekmesi açık olmayan sunucuyu açar. Hepsi açıksa görünmez. */
export function ServerMenu({ profiles, onOpen }: Props) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!open) return;
    const close = (e: MouseEvent) => {
      if (box.current && !box.current.contains(e.target as Node)) setOpen(false);
    };
    const esc = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
        trigger.current?.focus();
      }
    };
    document.addEventListener("mousedown", close);
    document.addEventListener("keydown", esc);
    return () => {
      document.removeEventListener("mousedown", close);
      document.removeEventListener("keydown", esc);
    };
  }, [open]);

  if (profiles.length === 0) return null;
  return (
    <div className="server-menu-box" ref={box}>
      <button ref={trigger} type="button" className="bar-btn" title={t("tabs.open")} aria-label={t("tabs.open")} aria-expanded={open} data-testid="switcher" onClick={() => setOpen((o) => !o)}>
        <LineIcon name="plus" size={14} />
      </button>
      {open ? (
        <ul className="server-menu">
          {profiles.map((p) => {
            const view = providerView(p.provider ?? "");
            return (
              <li key={p.target}>
                <button type="button" className="menu-item" title={p.target} onClick={() => { setOpen(false); onOpen(p.target); }} data-testid={`switch-${p.target}`}>
                  <BrandTile icon={view.icon} color={view.color} ink={view.ink} size="sm" />
                  <span>{p.name}</span>
                </button>
              </li>
            );
          })}
        </ul>
      ) : null}
    </div>
  );
}
