import { useT } from "../i18n/I18nProvider.tsx";
import { stateKey as railwayStateKey } from "../lib/railway.ts";
import { stateKey as vercelStateKey } from "../lib/vercel.ts";

const SERVER_STATES = new Set(["built", "failed", "building"]);
const FAILED = new Set(["failed", "ERROR", "FAILED", "CRASHED"]);
const DONE = new Set(["built", "READY", "SUCCESS"]);
const RUNNING = new Set(["building", "BUILDING", "QUEUED", "INITIALIZING", "PENDING", "DEPLOYING", "WAITING"]);

export const isFailedRelease = (state: string): boolean => FAILED.has(state);

/** Yayının durumu, nerede yayınlandığından bağımsız. Tanınmayan platform durumu olduğu gibi yazılır. */
export function ReleaseState({ state }: { state: string }) {
  const t = useT();
  const key = SERVER_STATES.has(state) ? `release.RELEASE_STATUS_${state.toUpperCase()}` : railwayStateKey(state) ?? vercelStateKey(state);
  const tone = FAILED.has(state) ? "bad" : RUNNING.has(state) ? "warn" : DONE.has(state) ? "ok" : "muted";
  return <span className="release-state" data-level={tone}><i className={`dot is-${tone}`} aria-hidden="true" />{key ? t(key) : state}</span>;
}
