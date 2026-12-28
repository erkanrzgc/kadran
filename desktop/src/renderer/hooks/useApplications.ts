import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { bridge, type Profile } from "../bridge.ts";
import { checkRound, linksFor, offline, railwayRows, serverBatch, serverRows, siteQueue, vercelRows,
  type FleetSnapshot, type Link, type OverviewApp, type Row, type SiteResult } from "../lib/applications.ts";
import { errorText } from "../lib/errors.ts";
import { classifyFailure, type FleetCard } from "../lib/fleet.ts";
import { Operations } from "../lib/operations.ts";
import type { Platform } from "../lib/providers.ts";
import { failure as railwayFailure } from "../lib/railway.ts";
import { failure as vercelFailure } from "../lib/vercel.ts";
import { useOperations } from "./useOperations.ts";
import { useRailwayServices } from "./useRailwayServices.ts";
import { useVercelProjects } from "./useVercelProjects.ts";

export const operations = new Operations();
type Failure = "totp" | "unreachable";
interface Server {
  apps: OverviewApp[] | null;
  failure?: Failure;
  saved: FleetSnapshot;
  links: Link[];
  revisions?: Map<string, number>;
}

async function readServer(target: string): Promise<Server> {
  const [overview, databases] = await Promise.allSettled([bridge.appsOverview(target), bridge.databasesList(target)]);
  const saved: FleetSnapshot = await bridge.fleetSnapshot(target).catch(() => ({}));
  const apps = overview.status === "fulfilled" ? overview.value.apps : null;
  const failure = overview.status === "rejected" ? classifyFailure(errorText(overview.reason)) : undefined;
  const links = linksFor(databases.status === "fulfilled" ? databases.value.apps : null, saved);
  return { apps, failure, saved, links };
}

function cardFailure(card: FleetCard): Failure | undefined {
  if (card.appsFailure) return classifyFailure(card.appsFailure);
  if (card.state === "totp" || card.state === "unreachable") return card.state;
}

function useServerBatch(profiles: readonly Profile[], revision: string) {
  const targets = JSON.stringify(profiles.map(p => p.target));
  const scope = useMemo(() => ({ targets: JSON.parse(targets) as string[], batch: serverBatch() }), [targets, revision]);
  const [data, setData] = useState({ scope, servers: new Map<string, Server>() });
  const load = useCallback((target: string, updated?: string) =>
    scope.batch.read(target, () => readServer(target), server => {
      setData(d => {
        if (d.scope !== scope) return d;
        const revisions = new Map(d.servers.get(target)?.revisions);
        if (updated) revisions.set(updated, (revisions.get(updated) ?? 0) + 1);
        return { scope, servers: new Map(d.servers).set(target, { ...server, revisions }) };
      });
    }), [scope]);
  const reload = useCallback(async (key?: string) => {
    if (!key) return;
    const [, target] = JSON.parse(key) as string[];
    if (target && scope.targets.includes(target)) await load(target, key);
  }, [scope, load]);
  const ops = useOperations(operations, reload);
  useEffect(() => {
    setData({ scope, servers: new Map() });
    for (const target of scope.targets) void load(target);
    return scope.batch.stop;
  }, [scope, load]);
  return { data, setData, scope, ops };
}

function useServers(profiles: readonly Profile[], cards: readonly FleetCard[], revision: string) {
  const { data, setData, scope, ops } = useServerBatch(profiles, revision);
  const previous = useRef(cards);
  // Filo yoklaması yeni bir kesinti bildirebilir. Başarılı overview, tek başına
  // status okunamadı diye atılmaz. Yoklama yeni bir overview başlatmaz.
  useEffect(() => {
    const before = new Map(previous.current.map(c => [c.profile.target, c]));
    previous.current = cards;
    for (const card of cards) {
      const target = card.profile.target;
      const old = before.get(target);
      const failure = cardFailure(card);
      if (!failure || !old?.apps || !scope.targets.includes(target)) continue;
      scope.batch.invalidate(target);
      setData(d => {
        const server = d.servers.get(target);
        if (d.scope !== scope || !server) return d;
        const next = { ...server, apps: null, failure, links: linksFor(null, server.saved) };
        return { ...d, servers: new Map(d.servers).set(target, next) };
      });
      void scope.batch.read(target, () => bridge.fleetSnapshot(target).catch(() => ({})), saved => {
        const server = { apps: null, failure, saved, links: linksFor(null, saved) };
        setData(d => d.scope !== scope ? d : { scope, servers: new Map(d.servers).set(target, server) });
      });
    }
  }, [cards, scope, setData]);
  return { ops, servers: data.scope === scope ? data.servers : new Map<string, Server>() };
}

const enqueue = siteQueue();
function visibleKeys() {
  const keys = new Set<string>();
  const detail = document.querySelector<HTMLElement>(".sites-detail");
  if (detail?.dataset.key) keys.add(detail.dataset.key);
  for (const el of document.querySelectorAll<HTMLElement>(".sites-row")) {
    const box = el.getBoundingClientRect();
    const list = el.parentElement!.getBoundingClientRect();
    if (box.height && box.bottom > Math.max(0, list.top) && box.top < Math.min(innerHeight, list.bottom)) {
      keys.add(el.dataset.key!);
    }
  }
  return keys;
}

function useSiteChecks(rows: Row[], revision: string) {
  const signature = JSON.stringify(rows.filter(r => r.checkable).map(r => [r.key, r.profile!.target, r.name, r.domain]));
  const scope = useMemo(() => {
    const sites = JSON.parse(signature) as [string, string, string, string][];
    return sites.map(([key, target, name]) => ({ key, target, name }));
  }, [signature, revision]);
  const [data, setData] = useState({ scope, checks: new Map<string, SiteResult>(), complete: false });
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    let active = true, busy = false, generation = 0;
    const tick = async () => {
      if (busy || document.hidden || !active) return;
      setNow(Date.now());
      busy = true;
      const round = generation;
      const current = () => active && !document.hidden && round === generation;
      const publish = (key: string, result: SiteResult) => setData(d => ({
        scope, complete: false, checks: new Map(d.scope === scope ? d.checks : []).set(key, result),
      }));
      const checks = await enqueue(current, () => checkRound(scope, visibleKeys(), current,
        row => bridge.checkSite(row.target, row.name), publish));
      busy = false;
      if (current() && checks) setData({ scope, checks, complete: true });
      else if (active && !document.hidden) void tick();
    };
    const visibility = () => { generation++; void tick(); };
    const start = window.setTimeout(tick, 100);
    const timer = window.setInterval(tick, 60_000);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      active = false;
      window.clearTimeout(start);
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [scope]);
  const ready = data.scope === scope && data.complete;
  const checks = data.scope === scope ? data.checks : new Map<string, SiteResult>();
  return { checks, ready, now, offline: ready && offline([...checks.values()]) };
}

export function useApplications(profiles: readonly Profile[], cards: readonly FleetCard[], platforms: readonly Platform[], revision: number) {
  const [refresh, setRefresh] = useState(0);
  const version = [revision, refresh].join(":");
  const { ops, servers } = useServers(profiles, cards, version);
  const vc = useVercelProjects(platforms.includes("vercel"), refresh);
  const rw = useRailwayServices(platforms.includes("railway"), refresh);
  const rows = profiles.flatMap(profile => {
    const server = servers.get(profile.target);
    return server ? serverRows(profile, server.apps, server.saved, server.failure === "totp") : [];
  });
  const site = useSiteChecks(rows, version);
  const problems: string[] = [];
  if (vc.error) problems.push(vercelFailure(vc.error) === "vc.login" ? "sites.vcLogin" : vercelFailure(vc.error));
  if (rw.error) problems.push(railwayFailure(rw.error) === "vc.login" ? "sites.rwLogin" : railwayFailure(rw.error));
  if (vc.data?.incomplete) problems.push("vc.partial");
  if (rw.data?.incomplete) problems.push("rw.partial");
  rows.push(...vercelRows(vc.data?.projects ?? []), ...railwayRows(rw.data?.services ?? []));
  const failed = (reason: Failure) => profiles.filter(p => servers.get(p.target)?.failure === reason);
  const loading = servers.size < profiles.length || vc.loading || rw.loading;
  return { rows, site, servers, ops, loading, version, problems, login: failed("totp"), down: failed("unreachable"),
    refresh: () => { ops.clearNotices(); setRefresh(n => n + 1); } };
}
