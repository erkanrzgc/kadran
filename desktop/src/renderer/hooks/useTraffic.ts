/**
 * Bir sunucunun canlı trafiği (K-180). Sayfa açıkken ve pencere görünürken
 * sorulur. Ziyaretçi adresleri yalnız withVisitors iken istenir: sunucu onları
 * yalnız istendikçe toplar.
 *
 * Eski sunucuda ve oturum isterken yoklama durur; revision değişince (konsoldan
 * giriş ya da çıkış) baştan başlar.
 */

import { useEffect, useState } from "react";

import { bridge } from "../bridge.ts";
import { trafficView, type TrafficView } from "../lib/traffic.ts";
import { trafficPoll } from "../lib/traffic-poll.ts";

export function useTraffic(target: string | null, appId: string, withVisitors: boolean, intervalMs: number, revision = 0): TrafficView {
  const scope = JSON.stringify([target, appId, revision]);
  const [held, setHeld] = useState<{ scope: string | null; view: TrafficView }>({ scope, view: trafficView.initial });

  // Bırakılan seçimin adresleri bellekte beklemez: ona dönülünce okunmadan
  // canlıymış gibi çizilirdi.
  useEffect(() => () => setHeld({ scope: null, view: trafficView.initial }), [scope]);

  useEffect(() => {
    if (!target) return;
    const apply = (step: (view: TrafficView) => TrafficView) =>
      setHeld((old) => ({ scope, view: step(old.scope === scope ? old.view : trafficView.initial) }));
    if (!withVisitors) apply(trafficView.hide); // bellekte de kalmaz
    const poll = trafficPoll(() => bridge.traffic(target, appId, withVisitors), apply, Date.now);
    const tick = () => void (document.hidden || poll.tick());
    const onVisibility = () => (document.hidden ? poll.forget() : tick());
    const timer = window.setInterval(tick, intervalMs);
    document.addEventListener("visibilitychange", onVisibility);
    tick();
    return () => {
      poll.stop();
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [scope, target, appId, withVisitors, intervalMs]);

  // Seçim değiştiği anda eski yerin sayıları, gizlendiği anda adresler çizilmez.
  if (held.scope !== scope) return trafficView.initial;
  return withVisitors ? held.view : trafficView.hide(held.view);
}
