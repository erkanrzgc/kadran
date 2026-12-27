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
