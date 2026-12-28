import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";

import type { Profile } from "../../bridge.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { isOpen, toBlocks } from "../../lib/consoleBlocks.ts";
import type { ConsoleLine } from "../../lib/consoleBuffer.ts";
import { STARTERS } from "../../lib/consoleSuggest.ts";
import { ConsoleBlock } from "./ConsoleBlock.tsx";

/** Alta bu kadar piksel yakınsa çıktı akarken en alta yapışık kalınır. */
const STICK_PX = 24;

interface Props {
  lines: readonly ConsoleLine[];
  profiles: readonly Profile[];
  /** Boş alana tıklayınca girdi satırına odaklanılır. */
  onBlankClick: () => void;
  onStop: () => void;
  /** Başlangıç komutu satıra yazılır, çalıştırılmaz. */
  onStarter: (line: string) => void;
}

/** Çıktı: her komut kendi bloğunda, en yenisi altta. */
export function ConsoleOutput({ lines, profiles, onBlankClick, onStop, onStarter }: Props) {
  const t = useT();
  const box = useRef<HTMLDivElement>(null);
  const stuck = useRef(true);
  const [chosen, setChosen] = useState<ReadonlyMap<number, boolean>>(new Map());
  const blocks = useMemo(() => toBlocks(lines), [lines]);
  const onOpen = useCallback((id: number, open: boolean) => setChosen((m) => new Map(m).set(id, open)), []);

  useLayoutEffect(() => {
    const el = box.current;
    if (el && stuck.current) el.scrollTop = el.scrollHeight;
  }, [lines]);

  // Öneri satırı açılınca ya da panel boyu değişince de en alttaki satır görünür kalır.
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const watch = new ResizeObserver(() => {
      if (stuck.current) el.scrollTop = el.scrollHeight;
    });
    watch.observe(el);
    return () => watch.disconnect();
  }, []);

  return (
    <div
      ref={box}
      className="console-output"
      data-testid="console-output"
      onScroll={(e) => {
        const el = e.currentTarget;
        stuck.current = el.scrollHeight - el.scrollTop - el.clientHeight < STICK_PX;
      }}
      onClick={(e) => {
        if (!(e.target as Element).closest("button") && window.getSelection()?.isCollapsed !== false) onBlankClick();
      }}
    >
      {blocks.length === 0 ? (
        <div className="console-empty">
          <p>{t("console.empty")}</p>
          <div className="console-chips">
            {STARTERS.map((line) => <button key={line} type="button" className="console-chip" onClick={() => onStarter(line)} data-testid="console-starter">{line}</button>)}
          </div>
        </div>
      ) : null}
      {blocks.map((block, i) => (
        <ConsoleBlock key={block.id} block={block} open={isOpen(block, i === blocks.length - 1, chosen)} profile={profiles.find((p) => p.name === block.head?.head?.server)} onOpen={onOpen} onStop={onStop} />
      ))}
    </div>
  );
}
