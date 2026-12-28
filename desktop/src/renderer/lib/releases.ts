/** Yayın durumu, nerede yayınlandığından bağımsız (Kadran, Vercel, Railway). */

const FAILED = new Set(["failed", "ERROR", "FAILED", "CRASHED"]);

export const isFailedRelease = (state: string): boolean => FAILED.has(state);
