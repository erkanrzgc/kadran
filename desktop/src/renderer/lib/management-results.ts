/** Validate the fields the renderer consumes, rather than treating TypeScript as a runtime check. */
import { validAutoDeploy } from "./auto-deploy.ts";
import { validBuildInfo } from "./builds.ts";
import { backupDate, validID } from "./databases.ts";
type ObjectValue = Record<string, unknown>;
const object = (v: unknown): v is ObjectValue => !!v && typeof v === "object" && !Array.isArray(v);
const text = (v: unknown): v is string => typeof v === "string";
const uint = (v: unknown) => typeof v === "number" && Number.isSafeInteger(v) && v >= 0;
const u64 = (v: unknown) => text(v) && /^\d+$/.test(v);
/** Unix saniyesi; Date'in gösterebildiği aralığın dışı ekranı düşürürdü. */
const unix = (v: unknown) => u64(v) && Number(v) <= 8.64e12;
const time = (v: unknown) => v === null || text(v);
const strings = (v: unknown) => Array.isArray(v) && v.every(text);
const stringMap = (v: unknown) => object(v) && Object.values(v).every(text);
const texts = (v: ObjectValue, fields: string[]) => fields.every((field) => text(v[field]));
const array = (v: unknown, predicate: (item: unknown) => boolean) => Array.isArray(v) && v.every(predicate);
const volume = (v: unknown) => object(v) && texts(v, ["name", "mount_path"]) && typeof v.read_only === "boolean";
function dbBackup(v: unknown) {
  if (!object(v) || !text(v.name) || !u64(v.size)) return false;
  try { backupDate(v.name); return true; } catch { return false; }
}
function database(v: unknown) {
  return object(v) && text(v.state) && ["absent","unsupported","failed","running","stopped","creating","deleting"].includes(v.state)
    && u64(v.memory) && (v.last === undefined || dbBackup(v.last));
}
const part = (v: unknown) => object(v) && text(v.name) && validID(v.name) && (v.source == null || object(v.source) && texts(v.source, ["git_owner", "git_repo"]));
const appBackup = (v: unknown) => dbBackup(v) && object(v) && text(v.kind) && typeof v.postgres === "boolean" && typeof v.redis === "boolean";
const appBackups = (v: unknown) => object(v) && text(v.id) && validID(v.id) && typeof v.daily === "boolean" && (v.state === "read" || v.state === "failed") && array(v.backups, appBackup);
function app(v: unknown): boolean {
  if (!object(v) || !object(v.spec) || !uint(v.release_count) || !time(v.created_at) || !time(v.updated_at)) return false;
  const s = v.spec;
  return text(s.app_id) && validID(s.app_id)
    && texts(s, ["git_host", "git_owner", "git_repo", "git_branch", "dockerfile_path", "health_path", "domain"])
    && uint(s.container_port) && uint(s.replicas) && object(s.limits) && u64(s.limits.memory_bytes) && uint(s.limits.cpu_millis) && uint(s.limits.blkio_weight)
    && stringMap(s.env) && stringMap(s.build_args) && array(s.volumes, volume)
    && [s.image, s.image_user].every((x) => x === undefined || text(x))
    && (s.build == null || object(s.build) && typeof s.build.auto === "boolean" && texts(s.build, ["kind", "start"]))
    && (s.parts == null || object(s.parts) && array(s.parts.items, part))
    && validAutoDeploy(v.auto_deploy);
}
const release = (v: unknown) => object(v) && texts(v, ["release_id", "app_id", "commit_sha", "status", "image_id", "detail"]) && (v.image === undefined || text(v.image)) && time(v.started_at) && time(v.finished_at);
const alarm = (v: unknown) => object(v) && texts(v, ["id", "kind", "target", "severity", "detail"]) && unix(v.since_unix);
const backup = (v: unknown) => object(v) && text(v.path) && u64(v.bytes) && unix(v.taken_unix);

/**
 * Yalnız SİDECAR yanıtını doğrular. Tipli iptal burada geçmez: iptali yalnız
 * ana süreçteki yerel onay üretir (management-core). Sidecar'ın
 * `{cancelled:true}` yanıtı kabul edilseydi, sunucuda koşmuş bir işlem
 * "vazgeçildi, hiçbir şey değişmedi" diye gösterilirdi.
 */
export function validateManagementResult(method: string, value: unknown): unknown {
  let valid = false;
  if (object(value)) {
    switch (method) {
      case "databases.list": valid = array(value.apps, (v) => object(v) && text(v.id) && validID(v.id) && database(v.db) && database(v.redis)); break;
      case "databases.backups": valid = array(value.backups, dbBackup); break;
      case "apps.backups": valid = typeof value.supported === "boolean" && array(value.apps, appBackups); break;
      case "apps.list": valid = array(value.apps, app); break;
      case "apps.inspect": valid = validBuildInfo(value); break;
      case "apps.get": valid = app(value.app) && array(value.releases, release) && (value.active_release_id === undefined || text(value.active_release_id)); break;
      case "apps.create": case "apps.update": valid = app(value.app) && ["proxy_detail", "env_detail", "volume_detail"].every((k) => value[k] === undefined || text(value[k])); break;
      case "apps.deploy": valid = texts(value, ["release_id", "image_id", "output"]) && value.release_id !== "" && value.image_id !== "" && typeof value.truncated === "boolean"; break;
      case "apps.logs": valid = text(value.output) && typeof value.truncated === "boolean"; break;
      case "apps.rollback": valid = texts(value, ["app_id", "from_release_id", "to_release_id"]) && value.to_release_id !== "" && typeof value.recreated === "boolean"; break;
      case "apps.delete": valid = text(value.app_id) && uint(value.containers_removed) && uint(value.releases_deleted) && uint(value.deployments_deleted) && strings(value.volumes_kept); break;
      case "alarms.list": valid = array(value.alarms, alarm) && typeof value.delivery_is_local_only === "boolean"; break;
      case "backups.list": valid = array(value.backups, backup) && uint(value.keep); break;
      case "backups.create": valid = backup(value.backup) && typeof value.volumes_excluded === "boolean"; break;
    }
  }
  if (!valid) throw new Error(`invalid ${method} response; refresh and check the server version`);
  return value;
}
