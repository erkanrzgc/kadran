import { useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";

import { useT } from "../i18n/I18nProvider.tsx";
import { focusLeft } from "../lib/focus.ts";
import { searchProviders, type TileIcon } from "../lib/providers.ts";
import { BrandTile } from "./BrandTile.tsx";
import { LineIcon } from "./LineIcon.tsx";

/** "Başka" satırının değeri; kaydedilmez. */
export const OTHER = "__other__";

interface Row {
  key: string;
  name: string;
  icon: TileIcon;
  color: string | null;
  ink?: string | undefined;
  platform: boolean;
}

interface Props {
  value: string;
  disabled: boolean;
  /** Platformlar yalnız yeni sunucu eklerken seçilebilir. */
  platforms: boolean;
  onPick: (key: string) => void;
}

/** Logolu ve aramalı sağlayıcı seçici. Yerel seçim kutusu resim gösteremez. */
export function ProviderPicker({ value, disabled, platforms, onPick }: Props) {
  const t = useT();
  const id = useId();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [cursor, setCursor] = useState(0);
  const trigger = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);

  const none: Row = { key: "", name: t("fleet.no_provider"), icon: "server", color: null, platform: false };
  const other: Row = { key: OTHER, name: t("fleet.other_provider"), icon: "server", color: null, platform: false };
  const found = searchProviders(query, platforms);
  // "Başka" aramada da kalır: aranan sağlayıcı listede yoksa adı elle yazılır.
  const rows: Row[] = [...(query.trim() ? [] : [none]), ...found.filter((p) => !p.platform), other, ...found.filter((p) => p.platform)];
  const current = [none, other, ...searchProviders("", true)].find((row) => row.key === value) ?? other;
  const active = Math.min(cursor, rows.length - 1);

  useEffect(() => {
    if (open) list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
  }, [open, active, query]);

  const show = () => {
    setQuery("");
    // Sıra arama boşken: önce "yok", sonra liste.
    setCursor(Math.max(0, [none, ...searchProviders("", false), other, ...searchProviders("", platforms).filter((p) => p.platform)].findIndex((row) => row.key === value)));
    setOpen(true);
  };
  // Düğme liste kapanınca yeniden çizilir; odak ancak ondan sonra verilebilir.
  const refocus = useRef(false);
  useLayoutEffect(() => {
    if (open || !refocus.current) return;
    refocus.current = false;
    trigger.current?.focus();
  }, [open]);
  const close = () => {
    refocus.current = true;
    setOpen(false);
  };
  const pick = (row: Row | undefined) => {
    if (!row) return;
    close();
    onPick(row.key);
  };
  const onKey = (event: KeyboardEvent<HTMLInputElement>) => {
    // Harf birleştiren klavyede Enter ve oklar yazıya aittir.
    if (event.nativeEvent.isComposing) return;
    const step = event.key === "ArrowDown" ? 1 : event.key === "ArrowUp" ? -1 : 0;
    if (step === 0 && event.key !== "Enter" && event.key !== "Escape") return;
    // Escape yalnız listeyi kapatır, Enter formu göndermez.
    event.preventDefault();
    if (step !== 0) setCursor((active + step + rows.length) % rows.length);
    else if (event.key === "Enter") pick(rows[active]);
    else close();
  };

  if (!open) {
    return (
      <button ref={trigger} type="button" className="provider-now" disabled={disabled} aria-expanded={false} aria-label={`${t("fleet.provider")}: ${current.name}`} onClick={show} data-value={value} data-testid="server-provider">
        <BrandTile icon={current.icon} color={current.color} ink={current.ink} size="sm" />
        <span>{current.name}</span>
        <LineIcon name="chevron" size={12} />
      </button>
    );
  }
  return (
    <div className="provider-open" onBlur={(event) => { if (focusLeft(event)) setOpen(false); }}>
      <input autoFocus className="field" role="combobox" aria-expanded aria-controls={`${id}-list`} aria-activedescendant={`${id}-${active}`} aria-label={t("fleet.provider_search")} placeholder={t("fleet.provider_search")} value={query} onChange={(e) => { setQuery(e.target.value); setCursor(0); }} onKeyDown={onKey} spellCheck={false} autoComplete="off" data-testid="provider-search" />
      <div className="provider-list" role="listbox" id={`${id}-list`} aria-label={t("fleet.provider")} ref={list} tabIndex={-1}>
        {rows.map((row, i) => (
          <div key={row.key} role="option" id={`${id}-${i}`} aria-selected={i === active} className="provider-row" onMouseMove={() => { if (i !== active) setCursor(i); }} onClick={() => pick(row)} data-testid={`provider-${row.key || "none"}`}>
            <BrandTile icon={row.icon} color={row.color} ink={row.ink} size="sm" />
            <span>{row.name}</span>
            {row.platform ? <span className="provider-kind">{t("platform.kind")}</span> : null}
          </div>
        ))}
      </div>
    </div>
  );
}
