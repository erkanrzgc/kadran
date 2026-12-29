/**
 * Filo kartlarının verisi: kayıtlı her sunucudan status, apps.list, alarms.list.
 *
 * Filo ekranı görünürken 15 sn'de bir, sunucu sekmesindeyken 60 sn'de bir
 * (sekme noktaları ve alarm sayısı bayatlamasın), pencere gizliyken hiç. Aynı
 * sunucuya aynı anda tek tur gider (lib/single-flight.ts). Hata bildirim olarak
 * fırlatılmaz, karta yazılır: bağlanamayan bir sunucu ekrana bildirim yağdırmasın.
 */

import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { cardData, cardOf, type CardData, type FleetCard } from "../lib/fleet.ts";
import { createSingleFlight } from "../lib/single-flight.ts";

const FAST_MS = 15_000;
const SLOW_MS = 60_000;

export function useFleet(profiles: readonly Profile[], foreground: boolean): { cards: FleetCard[]; refresh: () => void } {
  const [data, setData] = useState<ReadonlyMap<string, CardData>>(new Map());
  const [flight] = useState(() => createSingleFlight<void>());
  const latest = useRef(profiles);
  latest.current = profiles;

  const read = useCallback(async (target: string) => {
    const [status, apps, alarms] = await Promise.allSettled([bridge.status(target), bridge.appsList(target), bridge.alarmsList(target)]);
    const next = cardData(status, apps, alarms);
    setData((prev) => new Map(prev).set(target, next));
  }, []);

  const each = useCallback((run: (target: string) => Promise<void>) => {
    if (document.hidden) return;
    for (const p of latest.current) void run(p.target);
  }, []);
  const poll = useCallback(() => each((target) => flight(target, () => read(target))), [each, flight, read]);
  // Düğme ya da biten komut: süren tur olaydan önce okumuş olabilir, onun cevabı yetmez.
  const refresh = useCallback(() => each((target) => flight.after(target, () => read(target))), [each, flight, read]);

  const targets = profiles.map((p) => p.target).join("\n");
  useEffect(() => {
    poll();
    const timer = window.setInterval(poll, foreground ? FAST_MS : SLOW_MS);
    document.addEventListener("visibilitychange", poll);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", poll);
    };
  }, [foreground, targets, poll]);

  const cards = useMemo(() => profiles.map((p) => cardOf(p, data.get(p.target) ?? {})), [profiles, data]);
  return { cards, refresh };
}
