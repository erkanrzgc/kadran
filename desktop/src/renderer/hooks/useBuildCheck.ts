import { useEffect, useMemo, useState } from "react";

import { bridge } from "../bridge.ts";
import type { BuildInfo } from "../lib/builds.ts";
import { errorText } from "../lib/errors.ts";
import { createRequestScope, type AppDraft } from "../lib/management.ts";

interface Check { key: string; info: BuildInfo | null; error: string | null; loading: boolean }

/** Deponun nasıl derleneceğini sunucuya sorar; aynı depo bir kez sorulur. */
export function useBuildCheck(target: string) {
  const scope = useMemo(createRequestScope, [target]);
  const [check, setCheck] = useState<Check>({ key: "", info: null, error: null, loading: false });
  useEffect(() => () => scope.invalidate(), [scope]);
  const run = async (key: string, { gitHost, gitOwner, gitRepo, gitBranch }: AppDraft): Promise<BuildInfo | null> => {
    setCheck({ key, info: null, error: null, loading: true });
    const result = await scope.run(() => bridge.appInspect(target, gitHost, gitOwner, gitRepo, gitBranch));
    if (result.status === "discarded") return null;
    const info = result.status === "success" ? result.value : null;
    setCheck({ key, info, error: result.status === "error" ? errorText(result.error) : null, loading: false });
    return info;
  };
  return { ...check, run };
}
