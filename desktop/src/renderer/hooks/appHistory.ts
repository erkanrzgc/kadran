import { bridge } from "../bridge.ts";
import type { Release, Row } from "../lib/applications.ts";

const SECOND_MS = 1000;

function took(started: string | null, finished: string | null): number | undefined {
  const seconds = Math.round((Date.parse(finished ?? "") - Date.parse(started ?? "")) / SECOND_MS);
  return seconds > 0 ? seconds : undefined;
}

/** Bir uygulamanın yayın geçmişi, en yeni önce; nerede çalıştığına göre okunur. */
export async function readHistory(row: Row): Promise<Release[]> {
  if (row.platform) {
    const deployments = row.platform === "railway" ? await bridge.railwayDeployments(row.service!) : await bridge.vercelDeployments(row.name);
    return deployments.map((d) => ({ time: new Date(d.createdAt).toISOString(), state: d.state, commit: d.commitMessage }));
  }
  const data = await bridge.appGet(row.profile!.target, row.name);
  if (data.app.spec.app_id !== row.name) throw new Error("Unexpected application");
  return data.releases.filter((r) => r.app_id === row.name).map((r) => {
    const seconds = took(r.started_at, r.finished_at);
    return {
      time: r.started_at ?? "", state: r.status.replace("RELEASE_STATUS_", "").toLowerCase(), commit: r.commit_sha.slice(0, 7),
      ...(seconds === undefined ? {} : { took: seconds }),
    };
  });
}
