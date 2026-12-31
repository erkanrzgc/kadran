import { buildChoice, draftBuild, validStart } from "./builds.ts";
import type { AppRelease, AppSpec, AppUpdate } from "./types.ts";

/** Uygulama nereden gelir: depodan derlenir ya da hazır imajdan çalışır (K-200). */
export type AppSource = "repository" | "image";
/** Vynk'ten alınacak ortam değişkenleri: kayıt ve adlar. Değer burada hiç yoktur (K-207). */
export interface VynkPick { readonly id: string; readonly keys: readonly string[] }
export interface AppDraft {
  vynk: VynkPick | null;
  source: AppSource; image: string; imageUser: string;
  appId: string; gitHost: string; gitOwner: string; gitRepo: string; gitBranch: string;
  /** Dockerfile depodan mı gelir, Kadran mı yazar (K-209). */
  build: "dockerfile" | "auto"; buildKind: string; buildStart: string;
  dockerfilePath: string; containerPort: string; replicas: string; healthPath: string; domain: string;
  memoryMiB: string; cpuMillis: string; blkioWeight: string; envText: string; envRemoveText: string; volumesText: string;
}

export function newAppDraft(): AppDraft {
  return { vynk: null, source: "repository", image: "", imageUser: "", appId: "", gitHost: "github.com", gitOwner: "", gitRepo: "", gitBranch: "main", build: "dockerfile", buildKind: "", buildStart: "", dockerfilePath: "Dockerfile", containerPort: "3000", replicas: "1", healthPath: "/healthz", domain: "", memoryMiB: "512", cpuMillis: "1000", blkioWeight: "100", envText: "", envRemoveText: "", volumesText: "" };
}

export function specToDraft(spec: AppSpec): AppDraft {
  return { vynk: null, source: spec.image ? "image" : "repository", image: spec.image ?? "", imageUser: spec.image_user ?? "", appId: spec.app_id, gitHost: spec.git_host, gitOwner: spec.git_owner, gitRepo: spec.git_repo, gitBranch: spec.git_branch, build: spec.build?.auto ? "auto" : "dockerfile", buildKind: spec.build?.kind ?? "", buildStart: spec.build?.start ?? "", dockerfilePath: spec.dockerfile_path, containerPort: String(spec.container_port), replicas: String(spec.replicas), healthPath: spec.health_path, domain: spec.domain, memoryMiB: String(Number(spec.limits.memory_bytes) / 1024 ** 2), cpuMillis: String(spec.limits.cpu_millis), blkioWeight: String(spec.limits.blkio_weight), envText: "", envRemoveText: "", volumesText: spec.volumes.map((v) => `${v.name}=${v.mount_path}${v.read_only ? ":ro" : ""}`).join("\n") };
}

// Formun önerdiği port ve denetim yolu kaynağa göre değişir: hazır imajın portu
// imajın kendisinden okunur, sağlık yolu da çoğunlukla ana sayfasıdır.
// Dockerfile'sız projede de "/healthz" beklenemez.
function formDefaults({ source, build }: AppDraft): Pick<AppDraft, "containerPort" | "healthPath"> {
  if (source === "image") return { containerPort: "", healthPath: "/" };
  return { containerPort: "3000", healthPath: build === "auto" ? "/" : "/healthz" };
}

/** Kaynağı ya da derleme yolunu değiştirir; elle değiştirilmiş port ve denetim yolu korunur. */
function switched(draft: AppDraft, change: Partial<Pick<AppDraft, "source" | "build">>): AppDraft {
  const from = formDefaults(draft), to = formDefaults({ ...draft, ...change });
  return { ...draft, ...change,
    containerPort: draft.containerPort === from.containerPort ? to.containerPort : draft.containerPort,
    healthPath: draft.healthPath === from.healthPath ? to.healthPath : draft.healthPath };
}

export const withSource = (draft: AppDraft, source: AppSource): AppDraft => switched(draft, { source });
export const withBuild = (draft: AppDraft, build: AppDraft["build"]): AppDraft => switched(draft, { build });

/** Sürümün kısa kimliği: commit'i ya da imajının özeti. */
export function releaseVersion(release: Pick<AppRelease, "commit_sha" | "image">): string {
  const digest = release.image?.split("@sha256:")[1];
  return digest ?? release.commit_sha;
}

const integer = (value: string, min: number, max: number) => /^\d+$/.test(value) && Number.isSafeInteger(Number(value)) && Number(value) >= min && Number(value) <= max;
const lines = (text: string) => text.split(/\r?\n/).filter((line) => line.trim() !== "");

function parseEnv(text: string): Record<string, string> | null {
  const env: Record<string, string> = {};
  for (const line of lines(text)) {
    const i = line.indexOf("=");
    const key = line.slice(0, i);
    if (i < 1 || !/^[A-Za-z_][A-Za-z0-9_]*$/.test(key) || Object.hasOwn(env, key) || line.includes("\0")) return null;
    Object.defineProperty(env, key, { value: line.slice(i + 1), enumerable: true, writable: true, configurable: true });
  }
  return env;
}

// Hacim kuralları sunucunun internal/api/volumevalidate.go dosyasıyla BİREBİR aynıdır
// (ne daha gevşek ne daha sıkı); ana süreçteki doğrulayıcı da aynı kuralı taşır.
// Tek fark: veritabanına ayrılmış adları (K-171) yalnız sunucu reddeder. Bu form
// uygulamanın var olan disklerini de doğruluyor; o adı daha önce almış bir
// uygulama burada takılır ve düzenlenemezdi.
const VOLUME_NAME = /^[a-z0-9][a-z0-9-]{0,63}$/;
const MAX_VOLUMES = 16;
const MAX_MOUNT_PATH = 4096;
const FORBIDDEN_MOUNT_ROOTS = ["/proc", "/sys", "/dev"];
const utf8Length = (value: string) => new TextEncoder().encode(value).length;

/** Mutlak bir yol için Go path.Clean(p) === p: "//", "." ve ".." parçaları ile sondaki "/" yok. */
function isCleanMountPath(p: string): boolean {
  if (p === "/") return true;
  return p.startsWith("/") && !p.endsWith("/") && !p.slice(1).split("/").some((part) => part === "" || part === "." || part === "..");
}

function validMountPath(p: string): boolean {
  if (p === "" || utf8Length(p) > MAX_MOUNT_PATH || !p.startsWith("/") || !isCleanMountPath(p) || p === "/") return false;
  return !FORBIDDEN_MOUNT_ROOTS.some((root) => p === root || p.startsWith(root + "/"));
}

const mountsOverlap = (a: string, b: string) => a === b || a.startsWith(b + "/") || b.startsWith(a + "/");

function parseVolumes(text: string): AppSpec["volumes"] | null {
  const volumes: AppSpec["volumes"] = [];
  for (const line of lines(text)) {
    const separator = line.indexOf("=");
    const name = line.slice(0, separator).trim();
    let path = line.slice(separator + 1).trim();
    const readOnly = path.endsWith(":ro");
    if (readOnly) path = path.slice(0, -3);
    if (separator < 1 || !VOLUME_NAME.test(name) || !validMountPath(path)) return null;
    if (volumes.some((v) => v.name === name || mountsOverlap(v.mount_path, path))) return null;
    volumes.push({ name, mount_path: path, read_only: readOnly });
  }
  return volumes.length > MAX_VOLUMES ? null : volumes;
}

export function validateAppDraft(draft: AppDraft, update = false): string | null {
  if (!/^[a-z][a-z0-9-]{0,31}$/.test(draft.appId)) return "form.invalid_id";
  if (draft.source === "image") {
    // Adın tam denetimi internal/imageref'te; burada yalnız yapıştırma hataları.
    if (!draft.image.trim() || /[\s\0]/.test(draft.image.trim()) || draft.image.includes("://")) return "form.invalid_image";
    if (draft.imageUser && !/^[1-9]\d{0,9}(?::\d{1,10})?$/.test(draft.imageUser)) return "form.invalid_image_user";
  } else if ((!update && (!/^[a-zA-Z0-9][a-zA-Z0-9.-]*$/.test(draft.gitHost) || !/^[a-zA-Z0-9_.-]+$/.test(draft.gitOwner) || !/^[a-zA-Z0-9_.-]+$/.test(draft.gitRepo))) || !draft.gitBranch || /[\s\0]/.test(draft.gitBranch)) return "form.invalid_source";
  if (!update && !(draft.source === "image" && draft.containerPort === "") && !integer(draft.containerPort, 1, 65535)) return "form.invalid_port";
  if (!integer(draft.replicas, 1, 64)) return "form.invalid_replicas";
  if (!update && (!integer(draft.memoryMiB, 6, 1048576) || !integer(draft.cpuMillis, 10, 64000) || !integer(draft.blkioWeight, 10, 1000))) return "form.invalid_limits";
  if (draft.source === "repository" && draft.build === "auto" && !validStart(draft.buildStart)) return "form.invalid_start";
  if (!update && draft.build === "dockerfile" && draft.dockerfilePath && (draft.dockerfilePath.startsWith("/") || /(?:^|\/)\.\.(?:\/|$)/.test(draft.dockerfilePath) || /[\0\\]/.test(draft.dockerfilePath))) return "form.invalid_dockerfile";
  if (draft.domain && (!/^[a-zA-Z0-9](?:[a-zA-Z0-9.-]*[a-zA-Z0-9])?$/.test(draft.domain) || draft.domain.includes(".."))) return "form.invalid_domain";
  if (draft.healthPath && (!draft.healthPath.startsWith("/") || /[\s\0]/.test(draft.healthPath))) return "form.invalid_health";
  const env = parseEnv(draft.envText);
  if (!env) return "form.invalid_env";
  const taken = vynkChoice(draft)?.keys ?? [];
  if (taken.some((key) => Object.hasOwn(env, key))) return "form.vynk_conflict";
  const removed = lines(draft.envRemoveText).map((line) => line.trim());
  if (removed.some((key) => !/^[A-Za-z_][A-Za-z0-9_]*$/.test(key) || Object.hasOwn(env, key) || taken.includes(key)) || new Set(removed).size !== removed.length) return "form.invalid_env_remove";
  if (!parseVolumes(draft.volumesText)) return "form.invalid_volumes";
  return null;
}

/** Köprüye giden seçim; hiçbir ad seçili değilse null. */
export function vynkChoice({ vynk }: AppDraft): VynkPick | null {
  return vynk && vynk.keys.length > 0 ? vynk : null;
}

export function draftToSpec(draft: AppDraft): AppSpec {
  const error = validateAppDraft(draft);
  if (error) throw new Error(error);
  const source = draft.source === "image"
    ? { image: draft.image.trim(), image_user: draft.imageUser, git_host: "", git_owner: "", git_repo: "", git_branch: "", dockerfile_path: "" }
    : { git_host: draft.gitHost, git_owner: draft.gitOwner, git_repo: draft.gitRepo, git_branch: draft.gitBranch, ...(draft.build === "auto" && buildChoice(draft) ? { build: draftBuild(draft), dockerfile_path: "" } : { dockerfile_path: draft.dockerfilePath }) };
  return { app_id: draft.appId, ...source, container_port: Number(draft.containerPort), replicas: Number(draft.replicas), health_path: draft.healthPath, domain: draft.domain, limits: { memory_bytes: String(Number(draft.memoryMiB) * 1024 ** 2), cpu_millis: Number(draft.cpuMillis), blkio_weight: Number(draft.blkioWeight) }, build_args: {}, env: parseEnv(draft.envText)!, volumes: parseVolumes(draft.volumesText)! };
}

/**
 * Yalnız DEĞİŞEN alanları gönderir. Sunucu env ve hacimleri ada göre birleştirir
 * (proto3 map/repeated varlık taşımaz), bu yüzden değişmeyen alanı yeniden
 * göndermek arada başka yerden (CLI) yapılmış değişikliği geri alırdı.
 * Hiçbir şey değişmediyse null döner: boş güncelleme sunucuda reddedilir.
 */
export function editableUpdate(draft: AppDraft, original: AppSpec): AppUpdate | null {
  const error = validateAppDraft(draft, true);
  if (error) throw new Error(error);
  const update: AppUpdate = {};
  if (draft.domain !== original.domain) update.domain = draft.domain;
  if (original.image) {
    if (draft.image.trim() !== original.image) update.image = draft.image.trim();
    if (draft.imageUser !== (original.image_user ?? "")) update.image_user = draft.imageUser;
  } else if (draft.gitBranch !== original.git_branch) update.git_branch = draft.gitBranch;
  const build = draftBuild(draft), before = original.build;
  if (before && buildChoice(draft, original) && (build.auto !== before.auto || build.kind !== before.kind || build.start !== before.start)) update.build = build;
  if (draft.healthPath !== original.health_path) update.health_path = draft.healthPath;
  if (Number(draft.replicas) !== original.replicas) update.replicas = Number(draft.replicas);
  // Özgün env değerleri sunucuda gizli (yalnız adlar); yazılan her satır bilinçli bir değişikliktir.
  const env = parseEnv(draft.envText)!;
  if (Object.keys(env).length > 0) update.env = env;
  const envRemove = lines(draft.envRemoveText).map((line) => line.trim());
  if (envRemove.length > 0) update.env_remove = envRemove;
  // Hacim metni düzenlenmediyse hacimlere hiç dokunulmaz (ro/yol bilgisi yeniden gönderilmez).
  if (draft.volumesText !== specToDraft(original).volumesText) {
    const next = parseVolumes(draft.volumesText)!;
    const changed = next.filter((v) => !original.volumes.some((o) => o.name === v.name && o.mount_path === v.mount_path && o.read_only === v.read_only));
    const removed = original.volumes.filter((o) => !next.some((v) => v.name === o.name)).map((o) => o.name);
    if (changed.length > 0) update.volumes = changed;
    if (removed.length > 0) update.volume_remove = removed;
  }
  return Object.keys(update).length === 0 && !vynkChoice(draft) ? null : update;
}

export function confirmationMatches(appId: string, value: string): boolean { return appId !== "" && value === appId; }
/**
 * Silme nereden yapılır: yayında olmayan uygulama onay penceresinden, yayındaki
 * konsoldan (sunucu her seferinde yeni bir kod ister, K-181). Etkin sürümünü
 * bildirmeyen eski sunucuda hiçbir yerden.
 */
export function deletePath(detail: { active_release_id?: string }): "dialog" | "console" | "unknown" {
  if (detail.active_release_id === undefined) return "unknown";
  return detail.active_release_id === "" ? "dialog" : "console";
}

export type RequestResult<T> = { status: "success"; value: T } | { status: "error"; error: Error } | { status: "discarded" };

/** Target changes, unmounts and newer reads invalidate previous responses. */
export function createRequestScope() {
  let generation = 0;
  return {
    invalidate() { generation++; },
    async run<T>(work: () => Promise<T>): Promise<RequestResult<T>> {
      const request = ++generation;
      try {
        const value = await work();
        return request === generation ? { status: "success", value } : { status: "discarded" };
      } catch (error) {
        return request === generation ? { status: "error", error: error instanceof Error ? error : new Error(String(error)) } : { status: "discarded" };
      }
    },
  };
}
