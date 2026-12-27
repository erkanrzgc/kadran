import { useCallback, useEffect, useRef } from "react";

import { bridge } from "../bridge.ts";
import { useManagementQuery } from "./useManagementQuery.ts";

// Go tarafı eski sırayı reddeder; bu yüzden sayaç bütün ekranlarda ortaktır.
let sequence = Date.now();

/** Vercel projeleri. Ekran kapanınca yalnız kendi okumasını iptal eder. */
export function useVercelProjects() {
  const seq = useRef(0);
  const load = useCallback(() => {
    seq.current = ++sequence;
    return bridge.vercelProjects(seq.current);
  }, []);
  useEffect(() => () => { void bridge.cancelVercel(seq.current).catch(() => {}); }, []);
  return useManagementQuery(load);
}
