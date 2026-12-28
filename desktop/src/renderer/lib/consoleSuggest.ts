/**
 * Yazarken görünen komut önerileri (saf). Adayları Go verir; burada yalnız ne
 * zaman sorulacağı, hangilerinin gösterileceği ve seçimin satıra etkisi var.
 */

import { maskSecretWords } from "./consoleSession.ts";

export interface PromptState {
  open: boolean;
  line: string;
  busy: boolean;
  held: boolean;
  /** Komut bir istem bekliyor: yazılan metin kod olabilir, öneri için bile okunmaz. */
  awaitingInput: boolean;
}

export const SUGGESTIONS_MAX = 8;
/** Boş konsolda gösterilen, yalnız okuyan komutlar. */
export const STARTERS = ["/help", "status", "app list", "audit list"] as const;

/** Konsolda gizlenecek bir değer (-env, kod) yazılmışsa satır öneri için de gönderilmez. */
export function wantsSuggestions(p: PromptState): boolean {
  return p.open && !p.busy && !p.held && !p.awaitingInput && p.line.trim() !== "" && maskSecretWords(p.line) === p.line;
}

/** Adayların ait olduğu yer: sunucu ya da satır değişince eskileri gösterilmez. */
export function suggestionKey(server: string, line: string): string {
  return JSON.stringify([server, line]);
}

const lastWord = (line: string): string => /\S*$/.exec(line)![0];

/** Gösterilecek adaylar: zaten tam yazılmış sözcük aday değildir. */
export function offered(line: string, candidates: readonly string[]): string[] {
  const word = lastWord(line);
  return candidates.filter((c) => c !== word).slice(0, SUGGESTIONS_MAX);
}

/** Aday, `at` konumunun solundaki yarım sözcüğün yerine geçer; gerisi yerinde kalır. */
export function choose(line: string, word: string, at: number): { line: string; cursor: number } {
  const before = line.slice(0, at);
  const head = `${before.slice(0, before.length - lastWord(before).length)}${word} `;
  return { line: head + line.slice(at).replace(/^\s/, ""), cursor: head.length };
}
