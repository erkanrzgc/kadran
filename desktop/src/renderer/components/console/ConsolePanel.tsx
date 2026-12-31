import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";

import type { Profile } from "../../bridge.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import type { ConsoleApi } from "../../hooks/useConsole.ts";
import { shouldFocusPrompt } from "../../lib/consoleKeys.ts";
import { CARD_GAP_PX, CARD_MIN_PX, clampHeight, FLOAT_PX } from "../../lib/consoleLayout.ts";
import { LineIcon } from "../LineIcon.tsx";
import { ConsoleOutput } from "./ConsoleOutput.tsx";
import { ConsolePrompt } from "./ConsolePrompt.tsx";
import { ConsoleSuggestions } from "./ConsoleSuggestions.tsx";
import { SecretCard } from "./SecretCard.tsx";

/** Tutamaç okla bu kadar piksel oynar. */
const KEY_STEP_PX = 24;
const SHORTCUT = "Ctrl+`";

interface Props {
  api: ConsoleApi;
  profiles: readonly Profile[];
  promptFocus: number;
  open: boolean;
  /** Kayıtlı yükseklik; sürüklerken yerel tutulur, bırakınca onHeight ile kaydedilir. */
  height: number;
  onToggle: () => void;
  onHeight: (height: number) => void;
}

function useWindowHeight(): number {
  const [value, setValue] = useState(window.innerHeight);
  useEffect(() => {
    const onResize = () => setValue(window.innerHeight);
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);
  return value;
}

/**
 * Sayfanın üstünde yüzen konsol; sayfayı itmez. Kapalıyken yer kaplamaz; üst
 * çubuktaki düğme ya da Ctrl+` açar. Altında kalan satırlar kaydırılıp
 * görülebilsin diye sayfanın sonuna panelin yüksekliği kadar boşluk eklenir.
 */
export function ConsolePanel({ promptFocus, api, profiles, open, height, onToggle, onHeight }: Props) {
  const t = useT();
  const windowHeight = useWindowHeight();
  const [drag, setDrag] = useState<{ startY: number; startHeight: number; height: number } | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const shown = clampHeight(drag?.height ?? height, windowHeight);

  // Açılınca, komut bitince ve gizli kart kapanınca girdi satırına odaklan.
  useEffect(() => {
    if (shouldFocusPrompt(open)) input.current?.focus();
  }, [open, promptFocus, api.busy, api.awaitingInput, api.held]);

  useLayoutEffect(() => {
    const page = document.documentElement.style;
    if (open) page.setProperty("--console-space", `${shown + FLOAT_PX}px`);
    return () => void page.removeProperty("--console-space");
  }, [open, shown]);

  if (!open) return null;
  const write = (act: () => void) => {
    act();
    input.current?.focus();
  };
  const choose = (word: string) => {
    const cursor = api.choose(word);
    input.current?.focus();
    requestAnimationFrame(() => input.current?.setSelectionRange(cursor, cursor));
  };

  const onDown = (e: PointerEvent<HTMLDivElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId);
    setDrag({ startY: e.clientY, startHeight: shown, height: shown });
  };
  const onMove = (e: PointerEvent<HTMLDivElement>) => {
    if (drag) setDrag({ ...drag, height: clampHeight(drag.startHeight + drag.startY - e.clientY, windowHeight) });
  };
  const onUp = () => {
    if (drag) onHeight(clampHeight(drag.height, windowHeight));
    setDrag(null);
  };
  const onGripKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = e.key === "ArrowUp" ? KEY_STEP_PX : e.key === "ArrowDown" ? -KEY_STEP_PX : 0;
    if (step === 0) return;
    e.preventDefault();
    onHeight(clampHeight(shown + step, windowHeight));
  };

  return (
    <section className="console" style={{ height: shown }} aria-label={t("console.title")} data-testid="console">
      <SecretCard key={api.session.cardRun} content={api.session.card} kept={api.session.kept} run={api.session.cardRun} onClose={api.closeCard} maxHeight={Math.max(CARD_MIN_PX, windowHeight - shown - CARD_GAP_PX)} />
      <div
        className="console-grip"
        role="separator"
        aria-orientation="horizontal"
        aria-label={t("console.resize")}
        aria-valuenow={shown}
        tabIndex={0}
        onPointerDown={onDown}
        onPointerMove={onMove}
        onPointerUp={onUp}
        onPointerCancel={onUp}
        onKeyDown={onGripKey}
        data-testid="console-grip"
      />
      <header className="console-head">
        <span className="console-title"><LineIcon name="terminal" size={14} /><strong>{t("console.title")}</strong></span>
        <button type="button" className="bar-btn" onClick={() => write(api.clear)} title={`${t("console.clear")} (Ctrl+L)`} aria-label={t("console.clear")} data-testid="console-clear"><LineIcon name="trash" size={13} /></button>
        <button type="button" className="bar-btn" onClick={onToggle} title={`${t("console.close")} (${SHORTCUT})`} aria-label={t("console.close")} data-testid="console-close"><LineIcon name="close" size={12} /></button>
      </header>
      <ConsoleOutput lines={api.session.buffer.lines} profiles={profiles} onBlankClick={() => input.current?.focus()} onStop={api.cancel} onStarter={(line) => write(() => api.edit(line))} />
      <ConsoleSuggestions words={api.suggestions} onChoose={choose} />
      <ConsolePrompt
        ref={input}
        promptName={api.promptName}
        root={api.session.root}
        busy={api.busy}
        held={api.held}
        awaitingInput={api.awaitingInput}
        hiddenInput={api.hiddenInput}
        line={api.line}
        onEdit={api.edit}
        onRun={api.run}
        onAnswer={api.submitInput}
        onHistory={api.historyMove}
        onComplete={api.complete}
        onCancel={api.cancel}
        onClear={api.clear}
      />
    </section>
  );
}
