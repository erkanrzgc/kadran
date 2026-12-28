import { useCallback, useEffect, useRef } from "react";

import { bridge } from "../bridge.ts";
import { useManagementQuery } from "./useManagementQuery.ts";

// Go tarafı eski sırayı reddeder; bu yüzden sayaç bütün ekranlarda ortaktır.
let sequence = Date.now();

/** Vercel projeleri. Ekran kapanınca yalnız kendi okumasını iptal eder. */
export function useVercelProjects(enabled = true, revision = 0) {
  const seq = useRef(0);
  const load = useCallback(() => {
    if (!enabled) return Promise.resolve({ projects: [], incomplete: false });
    seq.current = ++sequence;
    return bridge.vercelProjects(seq.current);
  }, [enabled, revision]);
  useEffect(() => () => { if (seq.current) void bridge.cancelVercel(seq.current).catch(() => {}); }, [enabled]);
  return useManagementQuery(load);
}
