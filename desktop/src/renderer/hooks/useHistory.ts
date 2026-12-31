/**
 * Sunucunun sakladığı geçmiş (K-218). Pencere görünürken dakikada bir okunur;
 * eski sunucuda ve oturum isterken durur, revision değişince baştan başlar.
 */

import { useEffect, useState } from "react";

import { bridge } from "../bridge.ts";
import { historyFailure, type History, type HistoryFailure } from "../lib/history.ts";

const POLL_MS = 60_000;

export interface HistoryView {
  state: "loading" | "ready" | HistoryFailure;
  history: History | null;
}

const LOADING: HistoryView = { state: "loading", history: null };

export function useHistory(target: string | null, appId: string, hours: number, revision = 0): HistoryView {
  const scope = JSON.stringify([target, appId, hours, revision]);
  const [held, setHeld] = useState<{ scope: string; view: HistoryView }>({ scope, view: LOADING });
  useEffect(() => {
    if (!target) return;
    let stopped = false;
    let busy = false;
    const read = async () => {
      if (busy || stopped || document.hidden) return;
      busy = true;
      try {
        const history = await bridge.history(target, appId, hours);
        if (!stopped) setHeld({ scope, view: { state: "ready", history } });
      } catch (error) {
        if (stopped) return;
        const state = historyFailure(error);
        // Okunmuş geçmiş bir hatayla silinmez: saatler zaten geçmişe ait.
        setHeld((old) => ({ scope, view: { state, history: state === "failed" && old.scope === scope ? old.view.history : null } }));
        if (state !== "failed") stopped = true;
      } finally {
        busy = false;
      }
    };
    const timer = window.setInterval(() => void read(), POLL_MS);
    const onVisible = () => void read();
    document.addEventListener("visibilitychange", onVisible);
    void read();
    return () => {
      stopped = true;
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [scope, target, appId, hours]);
  return held.scope === scope ? held.view : LOADING;
}
