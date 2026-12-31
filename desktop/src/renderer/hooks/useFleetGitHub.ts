import { useMemo } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { errorText } from "../lib/errors.ts";
import { githubRow, gitlabRow, type GitHubRow, type GitLabRow } from "../lib/integrations.ts";
import { useManagementQuery } from "./useManagementQuery.ts";

type Read<T> = (profile: Profile) => Promise<T>;

const readGitHub: Read<GitHubRow> = (profile) => bridge.githubStatus(profile.target).then(
  (connection) => githubRow(profile, { connection, error: null }),
  (error: unknown) => githubRow(profile, { connection: null, error: errorText(error) }),
);

const readGitLab: Read<GitLabRow> = (profile) => bridge.gitlabStatus(profile.target).then(
  (connection) => gitlabRow(profile, connection, null),
  (error: unknown) => gitlabRow(profile, null, errorText(error)),
);

/** Bütün sunucuların bağlantısı; sayfa açılınca ve `revision` değişince okunur. */
function useFleet<T>(profiles: readonly Profile[], revision: string, read: Read<T>) {
  const key = JSON.stringify(profiles);
  const load = useMemo(() => {
    const list = JSON.parse(key) as Profile[];
    return (): Promise<T[]> => Promise.all(list.map(read));
  }, [key, revision, read]);
  return useManagementQuery(load);
}

export const useFleetGitHub = (profiles: readonly Profile[], revision: string) => useFleet(profiles, revision, readGitHub);
export const useFleetGitLab = (profiles: readonly Profile[], revision: string) => useFleet(profiles, revision, readGitLab);
