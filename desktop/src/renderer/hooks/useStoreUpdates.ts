/** Mağazadan kurulan uygulamalardan bu sürümde yenisi olanlar, bütün sunucularda (K-223). */

import { useEffect, useMemo, useState } from "react";

import { bridge } from "../bridge.ts";
import { checkRound, fromStore, type Row } from "../lib/applications.ts";
import { storeUpdate } from "../lib/catalog.ts";

/** Aynı anda en çok bu kadar uygulama sorulur. */
const AT_ONCE = 4;

export interface StoreUpdates {
  /** Mağazadan kurulan ve okunabilen sunucudaki uygulamalar. */
  installed: number;
  updates: readonly Row[];
  /** Ayarı okunamayan uygulamalar; "güncel" sayılmaz. */
  unread: number;
  loading: boolean;
}

export const isStoreRow = (row: Row): boolean => !!row.profile && !row.locked && !row.seen && !!row.app && !row.app.previewOf && !!row.live && fromStore(row.app.repository, row.app.branch);

export function useStoreUpdates(rows: readonly Row[]): StoreUpdates {
  const store = rows.filter(isStoreRow);
  const signature = JSON.stringify(store.map((row) => [row.key, row.live?.commit]));
  const scope = useMemo(() => store, [signature]);
  const [found, setFound] = useState<{ scope: readonly Row[]; results: ReadonlyMap<string, boolean> } | null>(null);
  useEffect(() => {
    let current = true;
    void bridge.catalog().then(async (catalog) => {
      const results = await checkRound(scope, new Set(), () => current, async (row) => {
        const { app, releases, active_release_id: active } = await bridge.appGet(row.profile!.target, row.name);
        return { newer: storeUpdate(catalog, app.spec, releases.find((r) => r.release_id === active)?.commit_sha) };
      }, undefined, AT_ONCE);
      if (current && results) setFound({ scope, results: new Map([...results].map(([key, { newer }]) => [key, newer])) });
    }).catch(() => { if (current) setFound({ scope, results: new Map() }); });
    return () => { current = false; };
  }, [scope]);
  const results = found?.scope === scope ? found.results : null;
  return {
    installed: scope.length,
    updates: results ? scope.filter((row) => results.get(row.key)) : [],
    unread: results ? scope.filter((row) => !results.has(row.key)).length : 0,
    loading: results === null,
  };
}
