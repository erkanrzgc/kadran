import { useEffect, useRef, useState, type KeyboardEvent } from "react";

import { useT } from "../i18n/I18nProvider.tsx";
import { find, step, type SearchItem, type SearchTarget } from "../lib/search.ts";
import { BrandTile } from "./BrandTile.tsx";
import { LineIcon } from "./LineIcon.tsx";

interface Props {
  items: readonly SearchItem[];
  onChoose: (target: SearchTarget) => void;
  onClose: () => void;
}

const optionId = (index: number) => `search-option-${index}`;

/** Ctrl+K araması. Odak hep alandadır; ok tuşları seçimi gezdirir (combobox + listbox). */
export function SearchDialog({ items, onChoose, onClose }: Props) {
  const t = useT();
  const dialog = useRef<HTMLDialogElement>(null);
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState(0);
  const found = find(items, query);
  const selected = Math.min(index, Math.max(found.length - 1, 0));

  useEffect(() => {
    const el = dialog.current;
    const previous = document.activeElement;
    el?.showModal();
    return () => {
      el?.close();
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, []);
  useEffect(() => {
    document.getElementById(optionId(selected))?.scrollIntoView({ block: "nearest" });
  }, [selected, query]);

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    // Harf birleştiren giriş yöntemlerinde Enter ve oklar yöntemindir.
    if (event.nativeEvent.isComposing) return;
    if (event.key === "Enter") {
      event.preventDefault();
      const item = found[selected];
      if (item) onChoose(item.go);
      return;
    }
    if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    setIndex(step(selected, event.key, found.length));
  };

  return (
    <dialog ref={dialog} className="search-dialog" aria-label={t("search.title")} onCancel={(event) => { event.preventDefault(); onClose(); }} onMouseDown={(event) => { if (event.target === event.currentTarget) onClose(); }} data-testid="search">
      <div className="search-box">
        <div className="search-field">
          <LineIcon name="search" />
          <input autoFocus role="combobox" aria-expanded="true" aria-controls="search-list" aria-activedescendant={found.length ? optionId(selected) : undefined} aria-label={t("search.title")} placeholder={t("search.placeholder")} autoComplete="off" spellCheck={false} value={query} onChange={(event) => { setQuery(event.target.value); setIndex(0); }} onKeyDown={onKeyDown} data-testid="search-input" />
        </div>
        <ul id="search-list" className="search-list" role="listbox" aria-label={t("search.title")}>
          {found.map((item, i) => (
            <li key={item.key} role="presentation">
              {item.group === found[i - 1]?.group ? null : <p className="search-group" aria-hidden="true">{t(`search.group.${item.group}`)}</p>}
              <div id={optionId(i)} role="option" aria-selected={i === selected} className="search-option" onMouseMove={() => { if (i !== selected) setIndex(i); }} onClick={() => onChoose(item.go)} data-testid={`search-${item.key}`}>
                {item.color ? <BrandTile icon={item.icon} color={item.color} ink={item.ink} size="sm" /> : <BrandTile icon={item.icon} size="sm" />}
                <span className="search-label">{item.label}</span>
                {item.detail ? <span className="search-detail">{item.detail}</span> : null}
              </div>
            </li>
          ))}
        </ul>
        {found.length === 0 ? <p className="search-none" role="status" data-testid="search-none">{t("search.none", { query })}</p> : null}
        <p className="search-keys">{t("search.keys")}</p>
      </div>
    </dialog>
  );
}
