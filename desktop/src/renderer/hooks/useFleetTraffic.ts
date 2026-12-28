/**
 * Hazır sunucuların canlı trafiği, Overview için (K-180). Ziyaretçi adresleri
 * hiç istenmez. Sayfa açıkken ve pencere görünürken sorulur; her sunucunun
 * yoklaması ayrıdır, biri düşünce ötekiler sürer.
 */

import { useEffect, useState } from "react";

import { bridge } from "../bridge.ts";
import { trafficPoll } from "../lib/traffic-poll.ts";
import { trafficView, type TrafficView } from "../lib/traffic.ts";

export function useFleetTraffic(targets: readonly string[], intervalMs: number): ReadonlyMap<string, TrafficView> {
  const key = targets.join("\n");
  const [views, setViews] = useState<ReadonlyMap<string, TrafficView>>(new Map());
  useEffect(() => {
    const list = key ? key.split("\n") : [];
    // Listeden çıkan sunucunun sayıları kalmaz.
    setViews((old) => new Map(list.map((target) => [target, old.get(target) ?? trafficView.initial])));
    const polls = list.map((target) => trafficPoll(
      () => bridge.traffic(target, "", false),
      (step) => setViews((old) => new Map(old).set(target, step(old.get(target) ?? trafficView.initial))),
      Date.now,
    ));
    const tick = () => void (document.hidden || polls.forEach((poll) => void poll.tick()));
    const timer = window.setInterval(tick, intervalMs);
    document.addEventListener("visibilitychange", tick);
    tick();
    return () => {
      polls.forEach((poll) => poll.stop());
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", tick);
    };
  }, [key, intervalMs]);
  return views;
}
