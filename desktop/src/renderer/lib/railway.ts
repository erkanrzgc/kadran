import type { CardSite, SiteTone } from "./platform-card.ts";

export interface Service {
  key: string;
  name: string;
  project: string;
  environment: string;
  address: string;
  /** Boş: hiç yayınlanmamış. */
  state: string;
  stopped: boolean;
  /** 0: hiç yayınlanmamış. */
  deployedAt: number;
}
export interface ServiceList { services: Service[]; incomplete: boolean }
export interface Deployment { id: string; state: string; createdAt: number; commitMessage: string }
export interface LogLine { at: number; message: string }

const MAX_TIME = 8640000000000000;
const MAX_NAME = 100;
const host = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$/i;
const stateName = /^[A-Z][A-Z_]{0,39}$/;
const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);
const invalid = (): never => { throw new Error("Unrecognised Railway response."); };
const label = (v: unknown): v is string => typeof v === "string" && v !== "" && [...v].length <= MAX_NAME;
const time = (v: unknown): v is number => typeof v === "number" && Number.isSafeInteger(v) && v > 0 && v <= MAX_TIME;

function service(v: unknown): v is Service {
  return object(v) && typeof v.key === "string" && v.key !== "" && label(v.name) && label(v.project) && label(v.environment)
    && typeof v.address === "string" && (v.address === "" || (v.address.length <= 253 && host.test(v.address)))
    && typeof v.state === "string" && (v.state === "" || stateName.test(v.state))
    && typeof v.stopped === "boolean" && (v.deployedAt === 0 || time(v.deployedAt));
}

function deployment(v: unknown): v is Deployment {
  return object(v) && typeof v.id === "string" && v.id !== "" && typeof v.state === "string" && stateName.test(v.state)
    && time(v.createdAt) && typeof v.commitMessage === "string" && !/[\r\n\u2028\u2029]/.test(v.commitMessage);
}

export function services(v: unknown): ServiceList {
  if (!object(v) || typeof v.incomplete !== "boolean" || !Array.isArray(v.services) || !v.services.every(service)
    || new Set(v.services.map((s) => s.key)).size !== v.services.length) return invalid();
  return { services: v.services, incomplete: v.incomplete };
}

export function deployments(v: unknown): Deployment[] {
  return Array.isArray(v) && v.every(deployment) && new Set(v.map((d) => d.id)).size === v.length ? v : invalid();
}

export function logs(v: unknown): LogLine[] {
  return Array.isArray(v) && v.every((l) => object(l) && time(l.at) && typeof l.message === "string") ? v : invalid();
}

export function done(v: unknown): boolean {
  return typeof v === "boolean" ? v : invalid();
}

const states = new Map([
  ["SUCCESS", "rw.SUCCESS"], ["FAILED", "vc.ERROR"], ["CRASHED", "rw.CRASHED"], ["BUILDING", "vc.BUILDING"], ["DEPLOYING", "rw.DEPLOYING"],
  ["QUEUED", "vc.QUEUED"], ["WAITING", "vc.PENDING"], ["INITIALIZING", "vc.INITIALIZING"], ["REMOVED", "rw.REMOVED"], ["REMOVING", "rw.REMOVING"],
  ["SLEEPING", "rw.SLEEPING"], ["SKIPPED", "rw.SKIPPED"], ["STOPPED", "rw.STOPPED"],
]);

/** Bilinmeyen durum için undefined: araç ne dediyse o gösterilir. */
export const stateKey = (state: string): string | undefined => states.get(state);
export const isBad = (state: string): boolean => state === "FAILED" || state === "CRASHED";
const working = new Set(["BUILDING", "DEPLOYING", "QUEUED", "WAITING", "INITIALIZING", "REMOVING"]);

function toneOf(state: string, stopped: boolean): SiteTone {
  if (isBad(state)) return "bad";
  if (stopped) return "muted";
  if (state === "SUCCESS") return "ok";
  return working.has(state) ? "warn" : "muted";
}

/** Servisin karttaki satırı. Durdurulmuş servisin son yayını başarılı olsa da çalışıyor sayılmaz. */
export function cardSite({ name, state, stopped, deployedAt }: Service): CardSite {
  if (state === "") return { name, state: "rw.none", tone: "muted", at: 0 };
  const shown = stopped && !isBad(state) ? "rw.STOPPED" : (stateKey(state) ?? state.replaceAll("_", " "));
  return { name, state: shown, tone: toneOf(state, stopped), at: deployedAt };
}

export function failure(message: string): string {
  switch (message) {
    case "Result unknown. Refresh.": return "rw.unknown";
    case "Railway refused the request.": return "rw.refused";
    case "Deployment changed. Refresh.": return "vc.stale";
    case "an operation for this app is already running":
    case "another confirmation is open; answer it first": return "vc.busy";
    case "Sign in with railway login.": return "vc.login";
    case "Railway request timed out.": return "rw.timeout";
    case "Railway CLI is not installed.": return "rw.install";
    case "Unrecognised Railway response.": return "rw.response";
    default: return "rw.error";
  }
}

/** Tanınmayan işlem hatası "olmadı" demek değildir. */
export function operationFailure(message: string): string {
  const key = failure(message);
  return key === "rw.error" ? "rw.unknown" : key;
}

/** Servers sayfasındaki kartın tek satırı: servis adları ya da neden görünmedikleri. */
export function cardNote(list: ServiceList | null, error: string | null): { names: string } | { key: string } {
  if (error !== null) return { key: failure(error) === "vc.login" ? "vc.signIn" : failure(error) };
  if (list === null) return { key: "resource.loading" };
  if (list.services.length > 0) return { names: [...new Set(list.services.map((s) => s.name))].join(", ") };
  return { key: list.incomplete ? "rw.partial" : "rw.empty" };
}
