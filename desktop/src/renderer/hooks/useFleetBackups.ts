import { useMemo } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { backupDate, databaseReader, engines, type Engine } from "../lib/databases.ts";
import { errorText } from "../lib/errors.ts";
import { classifyFailure } from "../lib/fleet.ts";
import type { BackupInfo } from "../lib/types.ts";
import { useManagementQuery } from "./useManagementQuery.ts";

const reader = databaseReader(bridge.databasesList);

export interface DatabaseBackup { app: string; engine: Engine; at: string; bytes: string }

export interface ServerBackups {
  profile: Profile;
  /** Kadran'ın kendi verisinin yedekleri, en yeni önce; okunamadıysa null. */
  backups: BackupInfo[] | null;
  keep: number;
  /** Uygulama veritabanlarının son yedekleri; okunamadıysa null. */
  databases: DatabaseBackup[] | null;
  /** Yedeği hiç alınmamış çalışan veritabanları. */
  missing: { app: string; engine: Engine }[];
  failure: "totp" | "unreachable" | null;
}

async function readServer(profile: Profile, databasesOf: (target: string) => ReturnType<typeof bridge.databasesList>): Promise<ServerBackups> {
  const [own, databases] = await Promise.allSettled([bridge.backupsList(profile.target), databasesOf(profile.target)]);
  const apps = databases.status === "fulfilled" ? databases.value.apps : null;
  const present = (apps ?? []).flatMap((app) => engines.flatMap((engine) => (["running", "stopped"].includes(app[engine].state) ? [{ app: app.id, engine, last: app[engine].last }] : [])));
  return {
    profile,
    backups: own.status === "fulfilled" ? [...own.value.backups].sort((a, b) => Number(b.taken_unix) - Number(a.taken_unix)) : null,
    keep: own.status === "fulfilled" ? own.value.keep : 0,
    databases: apps && present.flatMap(({ app, engine, last }) => (last ? [{ app, engine, at: backupDate(last.name).toISOString(), bytes: last.size }] : [])),
    missing: present.filter((d) => !d.last).map(({ app, engine }) => ({ app, engine })),
    failure: own.status === "rejected" ? classifyFailure(errorText(own.reason)) : null,
  };
}

/** Bütün sunucuların yedekleri; sayfa açılınca ve `revision` değişince okunur. */
export function useFleetBackups(profiles: readonly Profile[], revision: string) {
  const key = JSON.stringify(profiles);
  const load = useMemo(() => {
    const read = reader();
    const list = JSON.parse(key) as Profile[];
    return () => Promise.all(list.map((profile) => readServer(profile, read)));
  }, [key, revision]);
  return useManagementQuery(load);
}
