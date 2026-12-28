/**
 * Canlı trafiğin yoklaması (K-180). React'siz: zamanlayıcı ve pencere useTraffic'te,
 * geç gelen yanıtın ne olacağı burada ve testlerde.
 */

import { trafficFailure, trafficView, type Traffic, type TrafficView } from "./traffic.ts";

export interface TrafficPoll {
  /** Bir okuma; öncekinin yanıtı beklenirken yeni istek gitmez. */
  tick(): Promise<void>;
  /** Pencere gizlendi: ekrandaki adresler silinir, yoldaki yanıt atılır. */
  forget(): void;
  /** Son yanıt da atılır. */
  stop(): void;
}

export function trafficPoll(read: () => Promise<Traffic>, apply: (step: (view: TrafficView) => TrafficView) => void, now: () => number): TrafficPoll {
  // Her tur bir sayı: forget ve stop'tan önce sorulmuş yanıt eski turundur.
  let turn = 0;
  let busy = false;
  let stopped = false;
  return {
    async tick() {
      if (busy || stopped) return;
      busy = true;
      const mine = turn;
      try {
        const next = await read();
        if (mine === turn) apply((view) => trafficView.read(view, next, now()));
      } catch (error) {
        if (mine !== turn) return;
        const failure = trafficFailure(error);
        // Eski sunucu ve oturum isteyen sunucu: sormayı sürdürmenin anlamı yok.
        if (failure !== "failed") stopped = true;
        apply((view) => trafficView.fail(view, failure, now()));
      } finally {
        if (mine === turn) busy = false;
      }
    },
    forget() {
      turn += 1;
      busy = false;
      apply(trafficView.hide);
    },
    stop() {
      turn += 1;
      stopped = true;
    },
  };
}
