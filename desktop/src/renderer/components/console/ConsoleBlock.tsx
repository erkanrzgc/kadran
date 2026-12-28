import { memo, useEffect, useState } from "react";

import { bridge, type Profile } from "../../bridge.ts";
import { useLanguage, useT } from "../../i18n/I18nProvider.tsx";
import { blockState, hasOutput, outputText, sameBlock, tookMs, type BlockState, type ConsoleBlock as Block } from "../../lib/consoleBlocks.ts";
import type { ConsoleLine } from "../../lib/consoleBuffer.ts";
import { runTime } from "../../lib/format.ts";
import { providerView } from "../../lib/providers.ts";
import { BrandTile } from "../BrandTile.tsx";
import { LineIcon } from "../LineIcon.tsx";

const COPIED_MS = 1500;

/** Satır nesnesi değişmedikçe yeniden çizilmez: 5.000 satırda yalnız yeni satırlar çizilir. */
const Line = memo(function Line({ line }: { line: ConsoleLine }) {
  return <div className={`console-line is-${line.stream}`}>{line.text}</div>;
});

/** Sürerken saniyede bir ilerler; bitince sabittir. */
function Took({ block, running }: { block: Block; running: boolean }) {
  const language = useLanguage();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!running) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [running]);
  const ms = tookMs(block, now);
  return ms === null ? null : <span className="console-took">{runTime(running ? Math.floor(ms / 1000) * 1000 : ms, language)}</span>;
}

const STATE_TEXT: Record<BlockState, string> = { running: "console.state_running", ok: "console.state_ok", bad: "console.state_bad", stopped: "console.state_stopped" };

function CopyOutput({ block }: { block: Block }) {
  const t = useT();
  const [label, setLabel] = useState("console.copy_output");
  useEffect(() => {
    if (label === "console.copy_output") return;
    const timer = setTimeout(() => setLabel("console.copy_output"), COPIED_MS);
    return () => clearTimeout(timer);
  }, [label]);
  const copy = () => bridge.copyText(outputText(block)).then(() => setLabel("vc.copied"), () => setLabel("vc.copyError"));
  return (
    <button type="button" className="console-act" onClick={() => void copy()} title={t(label)} aria-label={t(label)} data-testid="console-copy">
      <LineIcon name={label === "vc.copied" ? "check" : "copy"} size={13} />
    </button>
  );
}

interface Props {
  block: Block;
  open: boolean;
  /** Komutun sunucusunun kaydı; silinmişse nötr simge. */
  profile: Profile | undefined;
  onOpen: (id: number, open: boolean) => void;
  onStop: () => void;
}

/** Bir komut ve çıktısı. Metin düz yazıdır (React kaçırır), seçilip kopyalanabilir. */
export const ConsoleBlock = memo(function ConsoleBlock({ block, open, profile, onOpen, onStop }: Props) {
  const t = useT();
  const state = blockState(block);
  const head = block.head?.head;
  const tile = providerView(profile?.provider ?? "");
  const output = hasOutput(block);
  return (
    <article className="console-block" data-state={state ?? "none"} data-testid="console-block">
      {head && state ? (
        <header className="console-cmd">
          <BrandTile icon={tile.icon} color={tile.color} ink={tile.ink} size="xs" />
          <span className="console-on">{head.server}</span>
          <code className="console-line is-echo">{head.command}</code>
          <span className="console-result">
            {!open && block.lines.length > 0 ? <span className="console-took">{t("console.folded", { count: block.lines.length })}</span> : null}
            <Took block={block} running={state === "running"} />
            <span className="console-state">{t(STATE_TEXT[state], { code: block.head?.exit ?? 0 })}</span>
          </span>
          <span className="console-acts">
            {state === "running" ? <button type="button" className="console-act" onClick={onStop} title={`${t("console.stop")} (Ctrl+C)`} aria-label={t("console.stop")} data-testid="console-stop"><LineIcon name="stop" size={13} /></button> : null}
            {output ? <CopyOutput block={block} /> : null}
            {block.lines.length > 0 ? (
              <button type="button" className="console-act console-fold" onClick={() => onOpen(block.id, !open)} aria-expanded={open} title={t(open ? "console.hide_output" : "console.show_output")} aria-label={t(open ? "console.hide_output" : "console.show_output")} data-testid="console-fold"><LineIcon name="chevron" size={13} /></button>
            ) : null}
          </span>
        </header>
      ) : null}
      {open && block.lines.length > 0 ? <div className="console-lines">{block.lines.map((line) => <Line key={line.id} line={line} />)}</div> : null}
    </article>
  );
}, (a, b) => sameBlock(a.block, b.block) && a.open === b.open && a.profile === b.profile && a.onOpen === b.onOpen && a.onStop === b.onStop);
