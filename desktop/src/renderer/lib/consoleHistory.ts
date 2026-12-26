/**
 * Girdi satırının geçmiş gezintisi (saf, değişmez). Geçmişin kendisi Go'dan
 * gelir ve orada arıtılır (-env değerleri, istem girdisi); arayüz kendi
 * geçmişini yazmaz, yalnız gezer. İmleç `entries.length` ise yazılmakta olan
 * taslaktayız.
 */

/** Konsolun baktığı sunucu. Ad değiştirilebilir; ssh hedefi kaydın değişmeyen kimliğidir. */
export interface Place {
  readonly server: string;
  readonly target: string;
}

/** Bir düğmenin yazdığı satır ve ait olduğu sunucu. */
export interface Prepared extends Place {
  readonly line: string;
  readonly database: boolean;
}

export interface HistoryState extends Place {
  /** Eskiden yeniye. */
  readonly entries: readonly string[];
  readonly cursor: number;
  readonly draft: string;
  readonly prepared?: Prepared;
}

const same = (a: Place, b: Place): boolean => a.server === b.server && a.target === b.target;

export function createHistory(entries: readonly string[]): HistoryState {
  return { server: "", target: "", entries, cursor: entries.length, draft: "" };
}

/** Kullanıcı yazdı: metin taslak olur, imleç taslağa döner. Metin aynıysa hazırlık bozulmaz. */
export function edit(state: HistoryState, text: string): HistoryState {
  if (state.cursor === state.entries.length && state.draft === text) return state;
  return { server: state.server, target: state.target, entries: state.entries, cursor: state.entries.length, draft: text };
}

export function prepared(state: HistoryState, line: Prepared): HistoryState {
  return { ...edit(state, line.line), prepared: line };
}

/** Sunucu değişti: eskisinin geçmişi ve onun için hazırlanmış satır gider, kullanıcının yazdığı kalır. */
export function retarget(state: HistoryState, place: Place): HistoryState {
  if (same(state, place)) return state;
  const keep = !state.prepared || same(state.prepared, place);
  return { ...createHistory([]), ...place, draft: keep ? state.draft : "", prepared: keep ? state.prepared : undefined };
}

/** Geçmiş geldi. Başka sunucununki atılır; seçili geçmiş satırı yerinde durmuyorsa eskisi kalır. */
export function loaded(state: HistoryState, place: Place, entries: readonly string[]): HistoryState {
  if (!same(state, place)) return state;
  if (state.cursor === state.entries.length) return { ...state, entries, cursor: entries.length };
  return entries[state.cursor] === state.entries[state.cursor] ? { ...state, entries } : state;
}

export function move(state: HistoryState, direction: "up" | "down"): HistoryState {
  const cursor = direction === "up" ? Math.max(0, state.cursor - 1) : Math.min(state.entries.length, state.cursor + 1);
  return cursor === state.cursor ? state : { ...state, cursor };
}

/** Satırda görünecek metin. */
export function current(state: HistoryState): string {
  return state.cursor < state.entries.length ? (state.entries[state.cursor] ?? "") : state.draft;
}
