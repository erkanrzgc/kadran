import type { AppDraft } from "./management.ts";
import type { AppBuild, AppSpec } from "./types.ts";

/** Kadran'ın Dockerfile yazabildiği türler (internal/autobuild Kinds). */
export const BUILD_KINDS = ["go", "python", "node", "spa", "static"] as const;

/** Deponun nasıl derleneceği; problem, tanınmadığında sunucunun verdiği nedendir. */
export interface BuildInfo { supported: boolean; kind: string; start: string; problem: string }

const MAX_START = 1024;
const isKind = (kind: unknown): boolean => (BUILD_KINDS as readonly unknown[]).includes(kind);

export function validBuildInfo(value: unknown): value is BuildInfo {
  const v = value as BuildInfo | null;
  if (typeof v !== "object" || v === null || typeof v.supported !== "boolean") return false;
  if (![v.kind, v.start, v.problem].every((text) => typeof text === "string")) return false;
  return !v.supported || v.problem !== "" || v.kind === "dockerfile" || isKind(v.kind);
}

/** Dosya sunan sitelerin başlatma komutu yoktur. */
export const hasStart = (kind: string): boolean => kind !== "spa" && kind !== "static";

export const validStart = (start: string): boolean => new TextEncoder().encode(start.trim()).length <= MAX_START && !/\p{Cc}/u.test(start.trim());

/** Sunucunun okuyabildiği siteler (internal/githost); otomatik dağıtım, önizleme ve Dockerfile'sız derleme yalnız bunlarda var. */
export const readableHost = (host: string): boolean => host === "github.com" || host === "gitlab.com";

/** Kadran yalnız okuyabildiği depoya Dockerfile yazar; alanı bilmeyen sunucuda seçenek yoktur. */
export function buildChoice(draft: AppDraft, original?: AppSpec): boolean {
  if (draft.source !== "repository" || !readableHost(draft.gitHost)) return false;
  return !original || (original.build != null && ["", "Dockerfile"].includes(original.dockerfile_path));
}

export function draftBuild(draft: AppDraft): AppBuild {
  if (draft.build !== "auto") return { auto: false, kind: "", start: "" };
  return { auto: true, kind: draft.buildKind, start: hasStart(draft.buildKind) ? draft.buildStart.trim() : "" };
}

/** Sorulacak depo; ad ya da dal eksikse boş. */
export function repositoryKey({ gitHost, gitOwner, gitRepo, gitBranch }: AppDraft): string {
  const named = [gitOwner, gitRepo].every((part) => /^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$/.test(part));
  return named && gitBranch && !/\s/.test(gitBranch) ? `${gitHost}/${gitOwner}/${gitRepo}@${gitBranch}` : "";
}

/** Bulunan şeye göre önerilen seçim: yalnız tanınan ve Dockerfile'ı olmayan depo Kadran'a kalır. */
export function suggestedBuild(info: BuildInfo): AppDraft["build"] {
  return info.supported && !info.problem && info.kind !== "dockerfile" ? "auto" : "dockerfile";
}
