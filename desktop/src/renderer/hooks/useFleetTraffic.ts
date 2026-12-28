/**
 * Hazır sunucuların canlı trafiği, Overview için (K-180). Ziyaretçi adresleri
 * hiç istenmez. Sayfa açıkken ve pencere görünürken sorulur; her sunucunun
 * yoklaması ayrıdır: biri düşünce ya da listeye yeni sunucu gelince ötekiler sürer.
 */

import { useEffect, useRef, useState } from "react";

import { bridge } from "../bridge.ts";
import { trafficPoll, type TrafficPoll } from "../lib/traffic-poll.ts";
import { trafficView, type TrafficView } from "../lib/traffic.ts";

export function useFleetTraffic(targets: readonly string[], intervalMs: number): ReadonlyMap<string, TrafficView> {
  const key = targets.join("\n");
  const [views, setViews] = useState<ReadonlyMap<string, TrafficView>>(new Map());
  const polls = useRef(new Map<string, TrafficPoll>());

  useEffect(() => {
    const list = key ? key.split("\n") : [];
    // Listeden çıkan sunucunun sayıları kalmaz.
    setViews((old) => new Map(list.map((target) => [target, old.get(target) ?? trafficView.initial])));
    for (const [target, poll] of [...polls.current]) {
      if (list.includes(target)) continue;
      poll.stop();
      polls.current.delete(target);
    }
    for (const target of list) {
      if (polls.current.has(target)) continue;
      const poll = trafficPoll(
        () => bridge.traffic(target, "", false),
        (step) => setViews((old) => new Map(old).set(target, step(old.get(target) ?? trafficView.initial))),
        Date.now,
      );
      polls.current.set(target, poll);
      if (!document.hidden) void poll.tick();
    }
  }, [key]);

  useEffect(() => {
    const tick = () => void (document.hidden || polls.current.forEach((poll) => void poll.tick()));
    const timer = window.setInterval(tick, intervalMs);
    document.addEventListener("visibilitychange", tick);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", tick);
    };
  }, [intervalMs]);

  useEffect(() => () => {
    polls.current.forEach((poll) => poll.stop());
    polls.current.clear();
  }, []);

  return views;
}
