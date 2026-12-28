/**
 * Konsol çıktısını komut komut bloklara ayırır (saf). Bloklar tamponun
 * satırlarından türetilir, ayrı bir kayıt yoktur: başlık yankı satırının
 * arıtılmış metnidir, gizli kartın içeriği buraya hiç uğramaz.
 */

import type { ConsoleLine } from "./consoleBuffer.ts";

export interface ConsoleBlock {
  /** İlk satırın kimliği: komut sürdükçe değişmez. */
  readonly id: number;
  /** Komutun yankı satırı; 5.000 satır sınırıyla düştüyse null. */
  readonly head: ConsoleLine | null;
  readonly lines: readonly ConsoleLine[];
}

export type BlockState = "running" | "ok" | "bad" | "stopped";

/** Bundan uzun eski çıktı kapalı gelir; başlığı durur. */
export const FOLD_OVER = 6;
/** Go'daki guard.MaxCopy ile aynı (UTF-16 birimi). */
export const COPY_MAX = 65_536;

export function toBlocks(lines: readonly ConsoleLine[]): ConsoleBlock[] {
  const blocks: { id: number; head: ConsoleLine | null; lines: ConsoleLine[] }[] = [];
  for (const line of lines) {
    if (line.stream === "echo") blocks.push({ id: line.id, head: line, lines: [] });
    else if (blocks.length === 0) blocks.push({ id: line.id, head: null, lines: [line] });
    else blocks[blocks.length - 1]!.lines.push(line);
  }
  return blocks;
}

export function blockState(block: ConsoleBlock): BlockState | null {
  if (block.head === null) return null;
  if (block.head.exit === null) return "running";
  if (block.head.exit === 0) return "ok";
  return block.head.head?.stopped ? "stopped" : "bad";
}

/** Komutun süresi (ms); sürüyorsa şimdiye kadar geçen. */
export function tookMs(block: ConsoleBlock, now: number): number | null {
  const head = block.head?.head;
  return head ? Math.max(0, (head.endedAt ?? now) - head.startedAt) : null;
}

/** Son komut açık, eskiler yalnız kısaysa açık; kullanıcının seçimi ikisini de geçer. Başlığı düşen blokta düğme yoktur, hep açıktır. */
export function isOpen(block: ConsoleBlock, latest: boolean, chosen: ReadonlyMap<number, boolean>): boolean {
  return block.head === null || (chosen.get(block.id) ?? (latest || block.lines.length <= FOLD_OVER));
}

const isOutput = (line: ConsoleLine): boolean => line.stream === "out" || line.stream === "err";

export function hasOutput(block: ConsoleBlock): boolean {
  return block.lines.some(isOutput);
}

/** Panoya giden metin: yalnız komutun çıktısı. Uzunsa sonu, satır başından. */
export function outputText(block: ConsoleBlock): string {
  const text = block.lines.filter(isOutput).map((l) => l.text).join("\n");
  if (text.length <= COPY_MAX) return text;
  const tail = text.slice(-COPY_MAX);
  return tail.slice(tail.indexOf("\n") + 1).replace(/^[\uDC00-\uDFFF]/, "");
}

/**
 * İki blok aynı mı çizilir. Tampon satırları değişmezdir ve blokta yalnız son
 * satır büyür, baştan düşer: iki uç ve sayı yeter, 5.000 satır karşılaştırılmaz.
 */
export function sameBlock(a: ConsoleBlock, b: ConsoleBlock): boolean {
  return a.head === b.head && a.lines.length === b.lines.length && a.lines[0] === b.lines[0] && a.lines.at(-1) === b.lines.at(-1);
}
