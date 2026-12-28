import { useCallback, useEffect, useRef } from "react";

import { bridge } from "../bridge.ts";
import { useManagementQuery } from "./useManagementQuery.ts";

// Go tarafı eski sırayı reddeder; bu yüzden sayaç bütün ekranlarda ortaktır.
let sequence = Date.now();

/** Railway servisleri. Ekran kapanınca yalnız kendi okumasını iptal eder. */
export function useRailwayServices(enabled = true, revision = 0) {
  const seq = useRef(0);
  const load = useCallback(() => {
    if (!enabled) return Promise.resolve({ services: [], incomplete: false });
    seq.current = ++sequence;
    return bridge.railwayServices(seq.current);
  }, [enabled, revision]);
  useEffect(() => () => { if (seq.current) void bridge.cancelRailway(seq.current).catch(() => {}); }, [enabled]);
  return useManagementQuery(load);
}
