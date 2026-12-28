import { useEffect, useMemo, useState } from "react";

import { checkRound, type Release, type Row } from "../lib/applications.ts";
import { newestFirst, type Deployment } from "../lib/overview.ts";
import { readHistory } from "./appHistory.ts";

/** Her geçmiş ayrı bir sunucu ya da platform çağrısı; küçük sunucuyu yormasın. */
const PARALLEL = 4;
const NOTHING: ReadonlySet<string> = new Set();

type History = Release[] | "failed";

export interface Deployments {
  items: Deployment[];
  loading: boolean;
  /** Geçmişi okunamayan uygulamalar. */
  failed: Row[];
}

/** Bütün uygulamaların yayınları, en yeni önce. Okunamayan ya da girişsiz satırda bilinen son yayın kalır. */
export function useDeployments(rows: readonly Row[], version: string): Deployments {
  const readable = rows.filter((row) => !row.locked && !row.seen && row.state !== "failed" && row.state !== "never");
  const signature = JSON.stringify([version, readable.map((row) => row.key)]);
  const scope = useMemo(() => ({ rows: readable }), [signature]);
  const [data, setData] = useState({ scope, histories: new Map<string, History>(), done: false });
  useEffect(() => {
    let active = true;
    const read = (row: Row): Promise<History> => readHistory(row).catch(() => "failed" as const);
    const publish = (key: string, history: History) => setData((d) => ({ scope, done: false, histories: new Map(d.histories).set(key, history) }));
    void checkRound(scope.rows, NOTHING, () => active, read, publish, PARALLEL).then((histories) => {
      if (active) setData({ scope, histories, done: true });
    });
    return () => { active = false; };
  }, [scope]);
  const items = rows.flatMap((row): Deployment[] => {
    const history = data.histories.get(row.key);
    if (Array.isArray(history)) return history.filter((release) => release.time).map((release) => ({ row, release }));
    return row.last?.time ? [{ row, release: row.last }] : [];
  }).sort(newestFirst);
  return { items, loading: data.scope !== scope || !data.done, failed: rows.filter((row) => data.histories.get(row.key) === "failed") };
}
