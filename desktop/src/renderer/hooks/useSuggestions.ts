/**
 * Yazarken komut önerileri. Go'ya sunucu adı BOŞ gider: komut, bayrak ve kayıtlı
 * sunucu adları yereldir, uygulama adları için ise ssh açılırdı (complete.go
 * appNames). Uygulama adlarını yalnız Tab ister ve sonucu `pin` ile buraya koyar.
 */

import { useCallback, useEffect, useRef, useState } from "react";

import { bridge } from "../bridge.ts";
import { offered, suggestionKey, wantsSuggestions, type PromptState } from "../lib/consoleSuggest.ts";

const TYPING_PAUSE_MS = 80;

export interface Suggestions {
  list: readonly string[];
  /** Tab'ın adayları: satır değişene kadar yazarken gelenlerin yerine durur. */
  pin: (line: string, candidates: readonly string[]) => void;
}

export function useSuggestions(state: PromptState, server: string): Suggestions {
  const { line } = state;
  // Bir sunucunun uygulama adları öbüründe görünmesin.
  const key = suggestionKey(server, line);
  const wanted = wantsSuggestions(state);
  const [found, setFound] = useState<{ key: string; words: readonly string[] }>({ key: "", words: [] });
  const pinned = useRef<string | null>(null);

  useEffect(() => {
    if (!wanted || pinned.current === key) return;
    pinned.current = null;
    let stale = false;
    const timer = setTimeout(() => {
      bridge.consoleComplete("", line, line.length).then(
        (candidates) => {
          if (!stale && pinned.current === null) setFound({ key, words: offered(line, candidates) });
        },
        () => {},
      );
    }, TYPING_PAUSE_MS);
    return () => {
      stale = true;
      clearTimeout(timer);
    };
  }, [wanted, line, key]);

  const pin = useCallback((at: string, candidates: readonly string[]) => {
    pinned.current = suggestionKey(server, at);
    setFound({ key: pinned.current, words: offered(at, candidates) });
  }, [server]);

  return { list: wanted && found.key === key ? found.words : [], pin };
}
