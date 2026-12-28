import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { bridge, type Profile } from "../bridge.ts";
import { linksFor, railwayRows, serverBatch, serverRows, vercelRows, type FleetSnapshot, type Link, type OverviewApp } from "../lib/applications.ts";
import { errorText } from "../lib/errors.ts";
import { classifyFailure, type FleetCard } from "../lib/fleet.ts";
import { Operations } from "../lib/operations.ts";
import type { Platform } from "../lib/providers.ts";
import { failure as railwayFailure } from "../lib/railway.ts";
import { failure as vercelFailure } from "../lib/vercel.ts";
import { useOperations } from "./useOperations.ts";
import { useRailwayServices } from "./useRailwayServices.ts";
import { useSiteChecks } from "./useSiteChecks.ts";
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

const without = (set: ReadonlySet<string>, item: string) => new Set([...set].filter(x => x !== item));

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
  // Uygulama listesi okunduysa yalnız durum ya da alarm okunamamıştır.
  if (card.apps) return undefined;
  if (card.state === "totp" || card.state === "unreachable") return card.state;
}

function useServerBatch(profiles: readonly Profile[], revision: string) {
  const targets = JSON.stringify(profiles.map(p => p.target));
  const scope = useMemo(() => ({ targets: JSON.parse(targets) as string[], batch: serverBatch() }), [targets, revision]);
  const [data, setData] = useState({ scope, servers: new Map<string, Server>(), pending: new Set(scope.targets) });
  const load = useCallback((target: string, updated?: string) =>
    scope.batch.read(target, () => readServer(target), server => {
      setData(d => {
        if (d.scope !== scope) return d;
        const revisions = new Map(d.servers.get(target)?.revisions);
        if (updated) revisions.set(updated, (revisions.get(updated) ?? 0) + 1);
        return { scope, servers: new Map(d.servers).set(target, { ...server, revisions }), pending: without(d.pending, target) };
      });
    }), [scope]);
  const reload = useCallback(async (key?: string) => {
    if (!key) return;
    const [, target] = JSON.parse(key) as string[];
    if (target && scope.targets.includes(target)) await load(target, key);
  }, [scope, load]);
  // Saklanan liste silindi ya da kapatıldı: bellekteki kopyası da gider. Eski
  // listeyi okumuş olabilecek bekleyen istekler yeniden başlatılır.
  const forget = useCallback(() => {
    setData(d => ({ ...d, servers: new Map([...d.servers].map(([target, server]) => [target, { ...server, saved: {}, links: server.links.filter(link => !link.seen) }])) }));
    for (const target of scope.batch.waiting()) void load(target);
  }, [scope, load]);
  const ops = useOperations(operations, reload);
  useEffect(() => {
    // Yenilenirken eski satırlar kalır; listeden çıkan sunucununkiler gider.
    setData(d => ({ scope, pending: new Set(scope.targets), servers: new Map([...d.servers].filter(([target]) => scope.targets.includes(target))) }));
    for (const target of scope.targets) void load(target);
    return scope.batch.stop;
  }, [scope, load]);
  return { data, setData, scope, ops, load, forget };
}

function useServers(profiles: readonly Profile[], cards: readonly FleetCard[], revision: string) {
  const { data, setData, scope, ops, load, forget } = useServerBatch(profiles, revision);
  const previous = useRef(cards);
  // Filo yoklaması yeni bir kesinti bildirebilir. Başarılı overview, tek başına
  // status okunamadı diye atılmaz. Yoklama yalnız düşen sunucu geri gelince
  // yeni bir overview başlatır (kullanıcı konsoldan giriş yaptı ya da ağ düzeldi).
  useEffect(() => {
    const before = new Map(previous.current.map(c => [c.profile.target, c]));
    previous.current = cards;
    for (const card of cards) {
      const target = card.profile.target;
      const old = before.get(target);
      const failure = cardFailure(card);
      if (!scope.targets.includes(target)) continue;
      if (!failure && old && cardFailure(old)) void load(target);
      if (!failure || !old?.apps) continue;
      scope.batch.invalidate(target);
      setData(d => {
        const server = d.servers.get(target);
        if (d.scope !== scope || !server) return d;
        const next = { ...server, apps: null, failure, links: linksFor(null, server.saved) };
        return { ...d, servers: new Map(d.servers).set(target, next) };
      });
      void scope.batch.read(target, () => bridge.fleetSnapshot(target).catch(() => ({})), saved => {
        const server = { apps: null, failure, saved, links: linksFor(null, saved) };
        setData(d => d.scope !== scope ? d : { scope, servers: new Map(d.servers).set(target, server), pending: without(d.pending, target) });
      });
    }
  }, [cards, scope, setData, load]);
  return { ops, forget, servers: data.servers, loading: data.scope !== scope || data.pending.size > 0 };
}

/** Yenilenirken son başarılı liste; hata gelince boş (sebep ayrıca yazılır). */
function useLast<T>({ data, error }: { data: T | null; error: string | null }): T | null {
  const last = useRef<T | null>(null);
  if (data !== null) last.current = data;
  else if (error !== null) last.current = null;
  return last.current;
}

/** Bundan eski bilgi, sayfa değişince arkada yeniden okunur. */
const STALE_MS = 60_000;

interface Scope {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  platforms: readonly Platform[];
  revision: number;
  /** Açık sayfa; sunucu sekmesindeyken null. */
  view: string | null;
  /** Site ölçümü isteyen bir sayfa açık. */
  watchSites: boolean;
}

/**
 * Her yerdeki uygulamalar (K-179). Tek kopyası App'te yaşar: Vercel ve Railway
 * okumaları tek sıradan geçer, iki ayrı okuma birbirini iptal ederdi.
 */
export function useApplications({ profiles, cards, platforms, revision, view, watchSites }: Scope) {
  const [refresh, setRefresh] = useState(0);
  const version = [revision, refresh].join(":");
  const { ops, forget, servers, loading } = useServers(profiles, cards, version);
  const vercel = useVercelProjects(platforms.includes("vercel"), refresh);
  const railway = useRailwayServices(platforms.includes("railway"), refresh);
  const projects = useLast(vercel);
  const services = useLast(railway);
  const readAt = useRef(0);
  useEffect(() => { readAt.current = Date.now(); }, [version]);
  useEffect(() => {
    if (view && Date.now() - readAt.current > STALE_MS) setRefresh(n => n + 1);
  }, [view]);
  const rows = [
    ...profiles.flatMap(profile => {
      const server = servers.get(profile.target);
      return server ? serverRows(profile, server.apps, server.saved, server.failure === "totp") : [];
    }),
    ...vercelRows(projects?.projects ?? []),
    ...railwayRows(services?.services ?? []),
  ];
  const site = useSiteChecks(rows, version, watchSites);
  const problems: string[] = [];
  if (vercel.error) problems.push(vercelFailure(vercel.error) === "vc.login" ? "sites.vcLogin" : vercelFailure(vercel.error));
  if (railway.error) problems.push(railwayFailure(railway.error) === "vc.login" ? "sites.rwLogin" : railwayFailure(railway.error));
  if (projects?.incomplete) problems.push("vc.partial");
  if (services?.incomplete) problems.push("rw.partial");
  const failed = (reason: Failure) => profiles.filter(p => servers.get(p.target)?.failure === reason);
  // Hiç okunmamış bir yer varken "sorun yok" denemez; yenilerken eskisi bilinir.
  const unread = profiles.some(p => !servers.has(p.target)) || (vercel.loading && !projects) || (railway.loading && !services);
  return { rows, site, servers, ops, forget, unread, loading: loading || vercel.loading || railway.loading, version, problems, login: failed("totp"), down: failed("unreachable"),
    vercel: { ...vercel, last: projects }, railway: { ...railway, last: services },
    refresh: () => { ops.clearNotices(); setRefresh(n => n + 1); } };
}

export type Inventory = ReturnType<typeof useApplications>;
