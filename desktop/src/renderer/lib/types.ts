/**
 * Sidecar'ın döndürdüğü JSON'un tipleri.
 *
 * Biçim protojson'dan (internal/cli/json.go): alanlar snake_case, uint64 ve
 * int64 METİN, enum'lar ad olarak, false/sıfır alanlar da yazılır, boş
 * mesaj alanı null. test/fixtures-shape.test.ts bu varsayımları gerçek
 * çıktıdan üretilen fikstürlere karşı ölçüyor.
 */

export type ChainStatusName =
  | "CHAIN_STATUS_UNSPECIFIED"
  | "CHAIN_STATUS_VALID"
  | "CHAIN_STATUS_INVALID"
  | "CHAIN_STATUS_UNREACHABLE";

export type AuditOutcomeName =
  | "AUDIT_OUTCOME_UNSPECIFIED"
  | "AUDIT_OUTCOME_SUCCESS"
  | "AUDIT_OUTCOME_FAILURE"
  | "AUDIT_OUTCOME_DENIED";

/** protojson'da 64 bit tamsayılar metin olarak gelir. */
export type U64 = string;

export interface HostInfo {
  os: string;
  kernel_version: string;
  architecture: string;
  cpu_count: number;
  memory_total_bytes: U64;
  memory_available_bytes: U64;
  docker_version: string;
  disk_total_bytes: U64;
  disk_available_bytes: U64;
}

export interface StatusPayload {
  daemon_version: string;
  hostname: string;
  daemon_uptime_seconds: U64;
  running_as_user: string;
  executor_reachable: boolean;
  executor_version: string;
  host: HostInfo | null;
  /** Bildirim göndericisinin durumu (K-185); eski sunucuda yok. Biçimi integrations.ts denetler. */
  notify?: unknown;
  /** Sunucunun güvenlik durumu (K-188); eski sunucuda yok. Biçimi security.ts denetler. */
  security?: unknown;
}

export interface Actor {
  ssh_key_fingerprint: string;
  source_ip: string;
  label: string;
  origin: string;
}

export interface AuditRecord {
  seq: U64;
  ts: string | null;
  actor: Actor | null;
  action: string;
  target: string;
  params_json: string;
  outcome: AuditOutcomeName;
  detail: string;
  source: string;
}

export interface AuditListPayload {
  records: AuditRecord[];
  latest_seq: U64;
}

export interface VerifyPayload {
  daemon_status: ChainStatusName;
  records_checked: U64;
  first_invalid_seq: U64;
  detail: string;
  executor_status: ChainStatusName;
  executor_records_checked: U64;
  executor_detail: string;
}

export interface VersionPayload {
  version: string;
  commit: string;
  protocol: number;
}

export interface ResourceLimits { memory_bytes: U64; cpu_millis: number; blkio_weight: number }
export interface AppVolume { name: string; mount_path: string; read_only: boolean }
/** kind ve start boşsa depodan bulunur. */
export interface AppBuild { auto: boolean; kind: string; start: string }
export interface AppSpec {
  app_id: string; git_host: string; git_owner: string; git_repo: string; git_branch: string;
  dockerfile_path: string; build_args: Record<string, string>; container_port: number;
  replicas: number; health_path: string; domain: string; limits: ResourceLimits;
  env: Record<string, string>; volumes: AppVolume[];
  /** Hazır imaj (K-200); boşsa uygulama depodan derlenir. */
  image?: string; image_user?: string;
  /** Dockerfile'ı Kadran mı yazıyor (K-209); eski sunucuda null. */
  build?: AppBuild | null;
  /** Dağıtım komutları (K-201); eski sunucuda da boştur. */
  pre_deploy?: string; post_deploy?: string;
  /** Bu kadar dakika istek gelmezse uygulama uyur (K-204); 0 hiç. */
  sleep_after_minutes?: number;
  /** Bir ziyaretçinin dakikadaki istek sınırı (K-210); 0 yok. */
  request_limit?: number;
  /** Dal önizlemeleri (K-202); kapalıysa ya da eski sunucuda boş. */
  previews?: { branches: string; domain: string; env_keys: string[] } | null;
  preview_of?: string; preview_branch?: string;
  /** Bakım ve hata sayfaları (K-220); eski sunucuda yoktur. */
  pages?: SitePages | null;
  /** Uygulamanın yanındaki konteynerler (K-194); eski sunucuda yoktur. */
  parts?: { items: AppPart[] } | null;
}
export interface SitePages { maintenance: boolean; maintenance_title: string; maintenance_text: string; error_title: string; error_text: string }
/** Kaynağı boş parça uygulamanın kendi deposundan derlenir. */
export interface AppPart { name: string; source?: { git_owner: string; git_repo: string } | null }
export interface AppUpdate {
  domain?: string; git_branch?: string; health_path?: string; replicas?: number;
  env?: Record<string, string>; env_remove?: string[]; volumes?: AppVolume[]; volume_remove?: string[];
  image?: string; image_user?: string; build?: AppBuild;
}
export interface AutoDeploy {
  enabled: boolean; paused: boolean; branch: string; seen_sha: string; checked_at: string | null;
  attempt_sha: string; release_id: string; outcome: string; detail: string; attempted_at: string | null; check_error: string;
}
export interface ManagedApp { spec: AppSpec; created_at: string | null; updated_at: string | null; release_count: number; auto_deploy?: AutoDeploy | null; asleep_since_unix?: U64 }
export interface AppRelease { release_id: string; app_id: string; commit_sha: string; status: string; image_id: string; started_at: string | null; finished_at: string | null; detail: string; image?: string }
export interface AppsListPayload { apps: ManagedApp[] }
export interface AppGetPayload { app: ManagedApp; releases: AppRelease[]; active_release_id?: string }
export interface AppWritePayload { app: ManagedApp; proxy_detail?: string; env_detail?: string; volume_detail?: string }
export interface AppDeletePayload { app_id: string; containers_removed: number; releases_deleted: number; deployments_deleted: number; volumes_kept: string[] }
export interface RollbackPayload { app_id: string; from_release_id: string; to_release_id: string; recreated: boolean }
export interface DeployPayload { release_id: string; image_id: string; output: string; truncated: boolean }
export interface LogsPayload { output: string; truncated: boolean }
export interface AlarmInfo { id: string; kind: string; target: string; severity: string; since_unix: U64; detail: string }
export interface AlarmsPayload { alarms: AlarmInfo[]; delivery_is_local_only: boolean }
export interface BackupInfo { path: string; bytes: U64; taken_unix: U64 }
export interface BackupsPayload { backups: BackupInfo[]; keep: number }
export interface BackupCreatePayload { backup: BackupInfo; volumes_excluded: boolean }
