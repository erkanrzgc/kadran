import { useEffect, useMemo, useState } from "react";

import { bridge } from "../bridge.ts";
import { checkRound, knownChecks, offline, siteQueue, type Checked, type Row, type Site, type SiteResult } from "../lib/applications.ts";

const ROUND_MS = 60_000;
const START_MS = 100;
// Sayfalar ve turlar arasında tek sıra: yeni tur, süren tur bitmeden başlamaz.
const enqueue = siteQueue();

/** Ekranda görünen satırlar; tur önce bunları ölçer. */
function visibleKeys(): Set<string> {
  const keys = new Set<string>();
  const detail = document.querySelector<HTMLElement>(".sites-detail");
  if (detail?.dataset.key) keys.add(detail.dataset.key);
  for (const el of document.querySelectorAll<HTMLElement>(".sites-row")) {
    const box = el.getBoundingClientRect();
    const list = el.parentElement!.getBoundingClientRect();
    if (box.height && box.bottom > Math.max(0, list.top) && box.top < Math.min(innerHeight, list.bottom)) keys.add(el.dataset.key!);
  }
  return keys;
}

/**
 * Siteler PC'den yanıt veriyor mu (K-179)? Yalnız `watch` iken ve pencere
 * görünürken, 60 saniyede bir. `revision` değişince hemen yeni tur başlar.
 */
export function useSiteChecks(rows: readonly Row[], revision: string, watch: boolean) {
  const signature = JSON.stringify(rows.filter((r) => r.checkable).map((r) => ({ key: r.key, target: r.profile!.target, name: r.name, domain: r.domain })));
  const scope = useMemo(() => JSON.parse(signature) as Site[], [signature, revision]);
  const [data, setData] = useState({ scope, checked: new Map<string, Checked>(), complete: false });
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!watch) return;
    let active = true, busy = false, generation = 0;
    const tick = async () => {
      if (busy || document.hidden || !active) return;
      setNow(Date.now());
      busy = true;
      const round = generation;
      const current = () => active && !document.hidden && round === generation;
      const domains = new Map(scope.map((site) => [site.key, site.domain]));
      const publish = (key: string, result: SiteResult) => setData((d) => ({
        scope, complete: false, checked: new Map(d.checked).set(key, { domain: domains.get(key)!, result }),
      }));
      const results = await enqueue(current, () => checkRound(scope, visibleKeys(), current, (site) => bridge.checkSite(site.target, site.name, site.domain), publish));
      busy = false;
      // Bu turda ölçülemeyen sitenin eski sonucu da silinir.
      if (current() && results) setData({ scope, complete: true, checked: new Map([...results].map(([key, result]) => [key, { domain: domains.get(key)!, result }])) });
      else if (active && !document.hidden) void tick();
    };
    const visibility = () => { generation++; void tick(); };
    const start = window.setTimeout(tick, START_MS);
    const timer = window.setInterval(tick, ROUND_MS);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      active = false;
      window.clearTimeout(start);
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [scope, watch]);
  const checks = useMemo(() => knownChecks(scope, data.checked), [scope, data.checked]);
  const ready = data.scope === scope && data.complete;
  return { checks, ready, now, offline: ready && offline([...checks.values()]) };
}
