/**
 * Konsol oturumunun React bağı. App'te yaşar: panel kapanınca ya da ekran
 * değişince bile çalışma, tampon ve olay aboneliği durur. Mantık
 * lib/consoleSession.ts'te; burada yalnız köprü çağrıları ve abonelik.
 * Arayüz hiçbir güvenlik kararı vermez: satırı Go'ya iletir, Go'nun
 * olaylarını gösterir.
 */

import { useCallback, useEffect, useLayoutEffect, useReducer, useRef, useState } from "react";

import { bridge } from "../bridge.ts";
import { errorText } from "../lib/errors.ts";
import { applyCompletion } from "../lib/consoleKeys.ts";
import { hasSecret } from "../lib/consoleRedact.ts";
import { choose as chooseWord } from "../lib/consoleSuggest.ts";
import { createHistory, current, edit, loaded, move, prepared, retarget, type HistoryState, type Prepared } from "../lib/consoleHistory.ts";
import {
  answer,
  answerFailed,
  applyEvent,
  begin,
  canRun,
  clearOutput,
  closeCard,
  setPanelOpen,
  initialSession,
  isBusy,
  promptServer,
  started,
  startFailed,
  stopping,
  validAnswer,
  type ConsoleSession,
} from "../lib/consoleSession.ts";
import { useSuggestions } from "./useSuggestions.ts";

type Update = (s: ConsoleSession) => ConsoleSession;
const apply = (s: ConsoleSession, update: Update): ConsoleSession => update(s);

export interface ConsoleApi {
  session: ConsoleSession;
  /** İstemde görünen sunucu: çalışırken başladığı, değilse seçili olan. */
  promptName: string;
  busy: boolean;
  /** Kaydedilmemiş gizli kart açık, çalışma yok: yeni satır çalışmaz (R17). */
  held: boolean;
  /** Girdi satırı komutun istemi için açık. */
  awaitingInput: boolean;
  /** İstem gizli bir değer istiyor. */
  hiddenInput: boolean;
  line: string;
  /** Geçmişte gezinirken görünmeyen taslak. */
  draft: string;
  prepared?: string;
  prepare: (line: Prepared) => void;
  edit: (text: string) => void;
  historyMove: (direction: "up" | "down") => void;
  run: () => void;
  submitInput: (text: string) => void;
  cancel: () => void;
  clear: () => void;
  /** `still` yanıt gelince imleç hâlâ yerinde mi diye sorar. */
  complete: (cursor: number, still: () => boolean) => Promise<{ line: string; cursor: number } | null>;
  suggestions: readonly string[];
  /** Seçilen aday satıra girer; imlecin yeni yeri döner. */
  choose: (word: string) => number;
  closeCard: () => void;
  /** Panel kapanırken: gizli kart kapanır, komut sürer. */
  setPanelOpen: (open: boolean) => void;
}

interface Options {
  /** Kenar çubuğunda seçili sunucunun adı; yoksa boş. */
  server: string;
  /** O adın şu anki ssh hedefi; kayıtlı değilse boş. */
  target: string;
  /** console:use: kenar çubuğu bu sunucuya geçsin. */
  onUse: (name: string) => void;
  /** "Gizli çıktı ayrı kartta gösterildi" satırı (çevrilmiş). */
  secretNote: string;
  /** Gönderilmeden reddedilen yanıtın nedeni. */
  answerNote: string;
  /** Çalışma bitti: satır, başladığı sunucu ve çıkış kodu. */
  onFinish?: (line: string, server: string, exit: number, database: boolean) => void;
}

export function useConsole({ server, target, onUse, secretNote, answerNote, onFinish }: Options): ConsoleApi {
  const [session, update] = useReducer(apply, undefined, initialSession);
  const [history, setHistory] = useState<HistoryState>(() => createHistory([]));
  const runInfo = useRef({ line: "", server: "", database: false });
  const live = useRef({ session, history, server, target, onUse, secretNote, answerNote, onFinish });
  live.current = { session, history, server, target, onUse, secretNote, answerNote, onFinish };
  const busy = isBusy(session);

  // Olaylar consoleRun dönmeden önce de gelir: abonelik panelden bağımsız, hep açık.
  useEffect(
    () =>
      bridge.onConsoleEvent((event) => {
        if (event.name === "console:use") live.current.onUse(event.data.server);
        else {
          if (event.name === "console:done" && isBusy(live.current.session)) {
            live.current.onFinish?.(runInfo.current.line, runInfo.current.server, event.data.exit, runInfo.current.database);
          }
          const at = Date.now();
          update((s) => applyEvent(s, event, live.current.secretNote, at));
        }
      }),
    [],
  );

  // Boyamadan önce: eski sunucunun geçmişi yeni sunucuda seçilemesin.
  useLayoutEffect(() => {
    setHistory((h) => retarget(h, { server, target }));
  }, [server, target]);

  // Geçmiş Go'dan gelir (arıtılmış): açılışta, sunucu değişince ve her komuttan sonra.
  useEffect(() => {
    if (busy) return;
    let cancelled = false;
    bridge.consoleState(server).then(
      (state) => {
        if (!cancelled) setHistory((h) => loaded(h, { server, target }, state.history));
      },
      () => {},
    );
    return () => {
      cancelled = true;
    };
  }, [server, target, busy]);

  const fail = useCallback((err: unknown) => {
    const at = Date.now();
    update((x) => startFailed(x, errorText(err), at));
  }, []);

  const run = useCallback(() => {
    const { session: s, server: name, target: at } = live.current;
    const text = current(history);
    // R17: kart açıkken satır köprüye gitmez; yazılan satır taslakta kalır.
    if (!canRun(s) || text.trim() === "") return;
    // Satır yalnız ait olduğu sunucuda çalışır.
    if (history.server !== name || history.target !== at) return;
    const fromDraft = history.cursor === history.entries.length;
    runInfo.current = { line: text, server: name, database: (fromDraft && history.prepared?.database) || false };
    const startedAt = Date.now();
    update((x) => begin(x, promptServer(x, name), text, startedAt));
    setHistory((h) => edit(h, ""));
    bridge.consoleRun(name, text).then(
      (id) => update((x) => started(x, id)),
      (err: unknown) => fail(err),
    );
  }, [history, fail]);

  const submitInput = useCallback((text: string) => {
    const { run: id } = live.current.session;
    if (id === null) return;
    if (!validAnswer(text)) {
      update((s) => answerFailed(s, id, live.current.answerNote));
      return;
    }
    // Yanıt yankılanmaz ve saklanmaz: istem satırı yerinde biter, metin köprüye gider.
    update(answer);
    bridge.consoleInput(id, text).catch((err: unknown) => update((s) => answerFailed(s, id, errorText(err))));
  }, []);

  const cancel = useCallback(() => {
    const { run: id } = live.current.session;
    if (id === null) return;
    update(stopping);
    void bridge.consoleCancel(id).catch(() => {});
  }, []);

  const line = current(history);
  const { list: suggestions, at: suggestedAt, pin } = useSuggestions({ open: session.panelOpen, line, busy, held: !busy && !canRun(session), awaitingInput: session.input }, server);

  const complete = useCallback(
    async (cursor: number, still: () => boolean) => {
      const text = current(history);
      // Gizli değer yazılmış satır, Enter'a basılana kadar yerinde kalır.
      if (hasSecret(text)) return null;
      let candidates: string[];
      try {
        candidates = await bridge.consoleComplete(live.current.server, text, cursor);
      } catch {
        return null;
      }
      // Yanıt gelene kadar satır ya da imleç değiştiyse adaylar ona ait değil.
      if (live.current.history !== history || !still()) return null;
      const done = applyCompletion(text, cursor, candidates);
      if (done.candidates.length > 0) pin(done.line, done.cursor, done.candidates);
      setHistory((h) => h === history ? edit(h, done.line) : h);
      return { line: done.line, cursor: done.cursor };
    },
    [history, pin],
  );

  const choose = useCallback((word: string) => {
    const next = chooseWord(line, word, suggestedAt);
    setHistory((h) => edit(h, next.line));
    return next.cursor;
  }, [line, suggestedAt]);
  const clear = useCallback(() => update(clearOutput), []);
  const dismissCard = useCallback(() => {
    const { cardRun } = live.current.session;
    if (cardRun !== null) void bridge.consoleSecretClosed(cardRun).catch(() => {});
    update(closeCard);
  }, []);
  const panelOpen = useCallback((open: boolean) => update((s) => setPanelOpen(s, open)), []);
  const editLine = useCallback((text: string) => setHistory((h) => edit(h, text)), []);
  const historyMove = useCallback((direction: "up" | "down") => setHistory((h) => move(h, direction)), []);

  return {
    session,
    promptName: promptServer(session, server),
    busy,
    held: !busy && !canRun(session),
    awaitingInput: session.input,
    hiddenInput: session.inputSecret,
    line,
    draft: history.draft,
    prepared: history.prepared?.line,
    prepare: (line) => setHistory((h) => prepared(h, line)),
    edit: editLine,
    historyMove,
    run,
    submitInput,
    cancel,
    clear,
    complete,
    suggestions,
    choose,
    closeCard: dismissCard,
    setPanelOpen: panelOpen,
  };
}
