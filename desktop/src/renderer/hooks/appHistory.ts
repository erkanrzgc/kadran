import { bridge } from "../bridge.ts";
import type { ManagedApp } from "../lib/types.ts";
import type { Release, Row } from "../lib/applications.ts";
import { releaseVersion } from "../lib/management.ts";

const SECOND_MS = 1000;

function took(started: string | null, finished: string | null): number | undefined {
  const seconds = Math.round((Date.parse(finished ?? "") - Date.parse(started ?? "")) / SECOND_MS);
  return seconds > 0 ? seconds : undefined;
}

/** Bir uygulamanın yayın geçmişi, en yeni önce; nerede çalıştığına göre okunur. */
export async function readHistory(row: Row): Promise<Release[]> {
  return (await readDetail(row)).releases;
}

export async function readApp(target: string, appId: string) {
  const data = await bridge.appGet(target, appId);
  if (data.app.spec.app_id !== appId) throw new Error("Unexpected application");
  return data;
}

// Geçmiş ve otomatik dağıtım tek AppGet yanıtından gelir. `live`, yayındaki sürümün tam commit'i.
export async function readDetail(row: Row): Promise<{ app?: ManagedApp; releases: Release[]; live?: string }> {
  if (row.platform) {
    const deployments = row.platform === "railway" ? await bridge.railwayDeployments(row.service!) : await bridge.vercelDeployments(row.name);
    return { releases: deployments.map((d) => ({ time: new Date(d.createdAt).toISOString(), state: d.state, commit: d.commitMessage })) };
  }
  const data = await readApp(row.profile!.target, row.name);
  const releases = data.releases.filter((r) => r.app_id === row.name).map((r) => {
    const seconds = took(r.started_at, r.finished_at);
    return {
      time: r.started_at ?? "", state: r.status.replace("RELEASE_STATUS_", "").toLowerCase(), commit: releaseVersion(r).slice(0, 7),
      ...(seconds === undefined ? {} : { took: seconds }),
    };
  });
  const live = data.releases.find((r) => r.release_id === data.active_release_id)?.commit_sha;
  return { app: data.app, releases, ...(live ? { live } : {}) };
}
