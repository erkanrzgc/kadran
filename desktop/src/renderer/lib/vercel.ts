import type { CardSite, SiteTone } from "./platform-card.ts";

export interface Deployment {
  id: string;
  state: string;
  createdAt: number;
  commitMessage: string;
  rollbackEligible: boolean;
}
export interface Project {
  id: string;
  name: string;
  address: string;
  autoAssignCustomDomains?: boolean;
  production: Deployment | null;
}
export interface ProjectList { projects: Project[]; incomplete: boolean }

const host = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$/i;
const word = /^[a-z0-9_][a-z0-9_-]{0,99}$/i;
const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === "object" && !Array.isArray(v);
const invalid = (): never => { throw new Error("Unrecognised Vercel response."); };

function deployment(v: unknown): v is Deployment {
  return object(v) && typeof v.id === "string" && v.id.startsWith("dpl_") && word.test(v.id.slice(4))
    && typeof v.state === "string" && word.test(v.state)
    && typeof v.createdAt === "number" && Number.isSafeInteger(v.createdAt) && v.createdAt > 0 && v.createdAt <= 8640000000000000
    && typeof v.commitMessage === "string" && !/[\r\n\u2028\u2029]/.test(v.commitMessage)
    && typeof v.rollbackEligible === "boolean";
}

function project(v: unknown): v is Project {
  return object(v) && typeof v.id === "string" && v.id.startsWith("prj_") && word.test(v.id.slice(4))
    && typeof v.name === "string" && /^[a-z0-9_][a-z0-9_.-]{0,99}$/i.test(v.name)
    && typeof v.address === "string" && (v.address === "" || (v.address.length <= 253 && host.test(v.address)))
    && (!("autoAssignCustomDomains" in v) || typeof v.autoAssignCustomDomains === "boolean")
    && (v.production === null || deployment(v.production));
}

export function projects(v: unknown): ProjectList {
  if (!object(v) || typeof v.incomplete !== "boolean" || !Array.isArray(v.projects) || v.projects.length > 100
    || !v.projects.every(project) || new Set(v.projects.map(p => p.name)).size !== v.projects.length) return invalid();
  return { projects: v.projects, incomplete: v.incomplete };
}

export function deployments(v: unknown): Deployment[] {
  return Array.isArray(v) && v.length <= 20 && v.every(deployment) && new Set(v.map(d => d.id)).size === v.length ? v : invalid();
}

export function installed(v: unknown): boolean {
  return typeof v === "boolean" ? v : invalid();
}

const states = new Map([
  ["READY", "vc.READY"], ["ERROR", "vc.ERROR"], ["BUILDING", "vc.BUILDING"],
  ["QUEUED", "vc.QUEUED"], ["CANCELED", "vc.CANCELED"], ["INITIALIZING", "vc.INITIALIZING"], ["PENDING", "vc.PENDING"], ["BLOCKED", "vc.BLOCKED"],
]);
/** Bilinmeyen durum için undefined: araç ne dediyse o gösterilir. */
export const stateKey = (state: string): string | undefined => states.get(state);
export const isBad = (state: string): boolean => state === "ERROR" || state === "BLOCKED";
const working = new Set(["BUILDING", "QUEUED", "INITIALIZING", "PENDING"]);

function toneOf(state: string): SiteTone {
  if (isBad(state)) return "bad";
  if (state === "READY") return "ok";
  return working.has(state) ? "warn" : "muted";
}

/** Projenin karttaki satırı: canlı yayının durumu. */
export function cardSite({ name, production }: Project): CardSite {
  if (!production) return { name, state: "vc.none", tone: "muted", at: 0 };
  return { name, state: stateKey(production.state) ?? production.state.replaceAll("_", " "), tone: toneOf(production.state), at: production.createdAt };
}

/** Servers sayfasındaki kartın tek satırı: proje adları ya da neden görünmedikleri. */
export function cardNote(list: ProjectList | null, error: string | null): { names: string } | { key: string } {
  if (error !== null) return { key: failure(error) === "vc.login" ? "vc.signIn" : failure(error) };
  if (list === null) return { key: "resource.loading" };
  if (list.projects.length > 0) return { names: list.projects.map((p) => p.name).join(", ") };
  return { key: list.incomplete ? "vc.partial" : "vc.empty" };
}

export function failure(message: string) {
  switch (message) {
    case "Result unknown. Refresh.": return "vc.unknown";
    case "Rollback restricted by plan.": return "vc.plan";
    case "Vercel refused the request.": return "vc.refused";
    case "Deployment changed. Refresh.": return "vc.stale";
    case "an operation for this app is already running":
    case "another confirmation is open; answer it first": return "vc.busy";
    case "Sign in with vercel login.": return "vc.login";
    case "Vercel request timed out.": return "vc.timeout";
    case "Vercel CLI is not installed.": return "vc.install";
    case "Unrecognised Vercel response.": return "vc.response";
    default: return "vc.error";
  }
}
