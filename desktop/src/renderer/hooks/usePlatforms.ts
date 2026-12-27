import { useCallback, useEffect, useState } from "react";

import { bridge } from "../bridge.ts";
import type { Platform } from "../lib/providers.ts";

/** null: henüz bakılmadı. */
export type Installed = Record<Platform, boolean | null>;

const absent = () => false;

/** Platform araçları kurulu mu? `check`, kullanıcı aracı kurduktan sonra yeniden bakar. */
export function usePlatforms(): { installed: Installed; check: () => Promise<void> } {
  const [installed, setInstalled] = useState<Installed>({ vercel: null, railway: null });
  const check = useCallback(async () => {
    const [vercel, railway] = await Promise.all([bridge.vercelInstalled().catch(absent), bridge.railwayInstalled().catch(absent)]);
    setInstalled({ vercel, railway });
  }, []);
  useEffect(() => { void check(); }, [check]);
  return { installed, check };
}
