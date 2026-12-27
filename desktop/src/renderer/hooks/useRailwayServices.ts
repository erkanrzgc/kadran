import { useCallback, useEffect, useRef } from "react";

import { bridge } from "../bridge.ts";
import { useManagementQuery } from "./useManagementQuery.ts";

// Go tarafı eski sırayı reddeder; bu yüzden sayaç bütün ekranlarda ortaktır.
let sequence = Date.now();

/** Railway servisleri. Ekran kapanınca yalnız kendi okumasını iptal eder. */
export function useRailwayServices() {
  const seq = useRef(0);
  const load = useCallback(() => {
    seq.current = ++sequence;
    return bridge.railwayServices(seq.current);
  }, []);
  useEffect(() => () => { void bridge.cancelRailway(seq.current).catch(() => {}); }, []);
  return useManagementQuery(load);
}
