/**
 * Yazarken görünen komut önerileri (saf). Adayları Go verir; burada yalnız ne
 * zaman sorulacağı, hangilerinin gösterileceği ve seçimin satıra etkisi var.
 */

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

export function wantsSuggestions(p: PromptState): boolean {
  return p.open && !p.busy && !p.held && !p.awaitingInput && p.line.trim() !== "";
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

/** Aday, satırın sonundaki yarım sözcüğün yerine geçer. */
export function choose(line: string, word: string): string {
  return `${line.slice(0, line.length - lastWord(line).length)}${word} `;
}
