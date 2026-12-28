import { useMemo } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { errorText } from "../lib/errors.ts";
import { githubRow, type GitHubRow } from "../lib/integrations.ts";
import { useManagementQuery } from "./useManagementQuery.ts";

/** Bütün sunucuların GitHub bağlantısı; sayfa açılınca ve `revision` değişince okunur. */
export function useFleetGitHub(profiles: readonly Profile[], revision: string) {
  const key = JSON.stringify(profiles);
  const load = useMemo(() => {
    const list = JSON.parse(key) as Profile[];
    return (): Promise<GitHubRow[]> => Promise.all(list.map((profile) => bridge.githubStatus(profile.target).then(
      (connection) => githubRow(profile, { connection, error: null }),
      (error: unknown) => githubRow(profile, { connection: null, error: errorText(error) }),
    )));
  }, [key, revision]);
  return useManagementQuery(load);
}
