/**
 * Arayüzün masaüstüyle konuştuğu tek yer. Yöntemler Go'da
 * (desktop/internal/bridge, Wails ile bağlanıyor; K-165) ve bir beyaz liste:
 * arayüz yalnız bunları çağırabilir. Go tarafı her girdiyi doğrular,
 * durum değiştiren işlemde yerel onay ister ve hatayı arıtılmış döndürür.
 *
 * Buradaki tek iş: Go yöntemlerini arayüzün beklediği biçime bağlamak ve
 * yönetim yanıtlarının biçimini denetlemek (management-results).
 */

import type { BuildInfo } from "./lib/builds.ts";
import type { AppBackups } from "./lib/app-backups.ts";
import type { CatalogApp } from "./lib/catalog.ts";
import type { ServiceInfo } from "./lib/services.ts";
import { parseGitLabConnection, type GitLabConnection } from "./lib/gitlab.ts";
import type { CloudflareState } from "./lib/integrations.ts";
import type { Appearance, Material } from "../shared/appearance.ts";
import type { FleetSnapshot, OverviewApp, SiteResult } from "./lib/applications.ts";
import { isCancelled, type Cancellable } from "../shared/management.ts";
import { parseGitHubConnection, parseGitHubPrompt, type GitHubConnection, type GitHubPrompt } from "./lib/github.ts";
import type { VynkPick } from "./lib/management.ts";
import { validateManagementResult } from "./lib/management-results.ts";
import { parseResources, type ResourceSnapshot } from "./lib/resources.ts";
import { parseHistory, type History } from "./lib/history.ts";
import { parseTraffic, type Traffic } from "./lib/traffic.ts";
import type { AuditListPayload, StatusPayload, VerifyPayload, VersionPayload } from "./lib/types.ts";
import { parseSignIn, type SignIn } from "./lib/sign-in.ts";
import * as rw from "./lib/railway.ts";
import * as vc from "./lib/vercel.ts";
import type { Backup, DatabaseApp, Engine } from "./lib/databases.ts";
import type { AppSpec, AppUpdate, AppsListPayload, AppGetPayload, AppWritePayload, AppDeletePayload, RollbackPayload, DeployPayload, LogsPayload, AlarmsPayload, BackupsPayload, BackupCreatePayload } from "./lib/types.ts";

/** Bu bilgisayardaki Vynk (internal/vynk); "unknown": kurulu sürüm durumunu söyleyemiyor. */
export type VynkState = "missing" | "running" | "stopped" | "unknown";

/** Mağazadaki Vynk kartının durumu (desktop/internal/vynkapp). */
export interface VynkStatus {
  state: VynkState;
  /** Kadran kurdu; değilse kullanıcının kendi kopyası, Kadran ona dokunmaz. */
  managed: boolean;
  version?: string;
  /** Kurulabilecek ya da güncellenebilecek sürüm. */
  available?: string;
  /** Kasanın dizini. */
  data?: string;
  /** Kurma, güncelleme ya da kaldırma sürüyor. */
  busy: boolean;
}

/** `kadran mcp` ile bağlanan yardımcının izne bağlı işleri (internal/agents). */
export type AgentAction = "read" | "deploy" | "rollback" | "backup";

export type AgentPermissions = Record<AgentAction, boolean> & {
  /** Dağıtma ve geri alma yalnız bunlarda geçer. */
  apps: string[];
};

export interface AgentEntry {
  id: string;
  at: string;
  /** Yardımcının kendi söylediği ad. */
  agent: string;
  tool: string;
  app?: string;
  outcome: "started" | "done" | "failed" | "denied";
}

export interface AgentState {
  permissions: AgentPermissions;
  /** Hiç kaydedilmediyse false: tek komutluk bağlantı burada bir şey yapamaz (K-222). */
  saved: boolean;
  /** Boş değilse izin dosyası okunamadı ve hiçbir şeye izin yok. */
  problem: "" | "damaged" | "newer" | "unreadable";
  entries: AgentEntry[];
}

/** Bu bilgisayardaki `kadran` komutu. */
export interface AgentCommand {
  installed: boolean;
  version: string;
}

/** Vynk'te köprüye açık bir ortam değişkeni kaydı: yalnız adlar. */
export interface VynkEntry {
  readonly id: string;
  readonly title: string;
  readonly app: string;
  readonly server: string;
  readonly fields: readonly string[];
}

export interface Profile {
  name: string;
  target: string;
  /** Elle seçilen sağlayıcı etiketi; kart gruplarını belirler. */
  provider?: string;
  /** `kadran bootstrap -s <ad>` için yönetici hedefi kayıtlı mı? Hedefin kendisi arayüze gelmez. */
  hasAdmin?: boolean;
}

/** Ayar dosyasının yapacağı değişiklik; uygulanmadan önce gösterilir. */
export interface ImportPreview {
  cancelled: boolean;
  added: Profile[];
  /** Adresi zaten kayıtlı olanlar; onlara dokunulmaz. */
  known: number;
  skipped: { target: string; reason: string }[];
  appearance: boolean;
}

export interface AppearanceBundle {
  appearance: Appearance;
  defaults: Appearance;
  material: Material;
}

/** Konsol olayları (Go: console.Runner; adlar ve alanlar runner.go'daki *Data türleri). */
export type ConsoleEvent =
  | { name: "console:output"; data: { run: string; stream: "out" | "err"; data: string } }
  | { name: "console:input"; data: { run: string; prompt: string; secret: boolean } }
  | { name: "console:secret"; data: { run: string; data: string; keep: boolean } }
  | { name: "console:done"; data: { run: string; exit: number } }
  | { name: "console:use"; data: { server: string } }
  | { name: "console:clear"; data: Record<string, never> };

/** Panelin açılışta okuduğu konsol durumu. */
export interface ConsoleState {
  history: string[];
  admin: boolean;
}

export type WindowAction = "minimize" | "maximize" | "close";

export interface KadranBridge {
  appsOverview(target: string): Promise<{ apps: OverviewApp[] }>;
  fleetEnabled(): Promise<boolean>;
  setFleetEnabled(on: boolean): Promise<void>;
  clearFleet(): Promise<void>;
  fleetSnapshot(target: string): Promise<FleetSnapshot>;
  /** domain, ekranda yazan ad: Kadran'ın okuduğu artık başkaysa çağrı reddedilir. */
  checkSite(target: string, id: string, domain: string): Promise<SiteResult>;
  /** Uygulamanın kendi ikonu (data: adresi); ikonu yoksa reddeder. */
  siteIcon(place: string, ref: string, name: string, domain: string): Promise<string>;
  openApp(target: string, id: string, domain: string): Promise<void>;
  railwayInstalled(): Promise<boolean>;
  railwayServices(seq: number): Promise<rw.ServiceList>;
  railwayDeployments(key: string): Promise<rw.Deployment[]>;
  railwayLogs(key: string): Promise<rw.LogLine[]>;
  railwayDeploy(key: string): Promise<boolean>;
  railwayRestart(key: string): Promise<boolean>;
  openRailway(key: string): Promise<void>;
  cancelRailway(seq: number): Promise<void>;
  vercelPromote(name: string): Promise<boolean>;
  vercelRedeploy(name: string): Promise<boolean>;
  vercelRollback(name: string, id: string): Promise<boolean>;
  vercelInstalled(): Promise<boolean>;
  vercelProjects(seq: number): Promise<vc.ProjectList>;
  vercelDeployments(name: string): Promise<vc.Deployment[]>;
  openVercel(name: string): Promise<void>;
  cancelVercel(seq: number): Promise<void>;
  readonly platform: string;
  version(): Promise<VersionPayload>;
  /** Son yayınlanan sürümün etiketi; yalnız kullanıcı isteyince sorulur. */
  latestRelease(): Promise<string>;
  testNotification(): Promise<void>;
  openRelease(): Promise<void>;
  /** Hazır uygulamalar; sunucuya sormaz. */
  catalog(): Promise<CatalogApp[]>;
  cloudflare(): Promise<CloudflareState>;
  /** Bir uygulamaya eklenebilen hazır servisler; sunucuya sormaz. */
  services(): Promise<ServiceInfo[]>;
  openCatalogSite(id: string): Promise<void>;
  /** Yardım konusunu tarayıcıda açar; adres masaüstünün listesinden gelir. */
  openHelp(topic: string): Promise<void>;
  status(target: string): Promise<StatusPayload>;
  /** Canlı kaynak kullanımı (K-166); biçim denetlenmiş anlık görüntü. */
  resources(target: string, includeApps: boolean): Promise<ResourceSnapshot>;
  /** Son dakikanın istekleri; appId boşsa bütün uygulamalar. */
  traffic(target: string, appId: string, includeVisitors: boolean): Promise<Traffic>;
  /** Saatlik trafik ve kaynak geçmişi (K-218); en çok 720 saat. */
  history(target: string, appId: string, hours: number): Promise<History>;
  auditList(target: string, afterSeq: number, limit: number): Promise<AuditListPayload>;
  auditVerify(target: string): Promise<VerifyPayload>;
  signIn(target: string): Promise<SignIn>;
  databasesList(target: string): Promise<{ apps: DatabaseApp[] }>;
  databaseBackups(target: string, id: string, engine: Engine): Promise<{ backups: Backup[] }>;
  appBackups(target: string): Promise<AppBackups>;
  appsList(target: string): Promise<AppsListPayload>;
  appGet(target: string, appId: string): Promise<AppGetPayload>;
  /** Daha kurulmamış depo nasıl derlenir (K-209). */
  appInspect(target: string, host: string, owner: string, repo: string, branch: string): Promise<BuildInfo>;
  /** `fromVynk`: değerleri onaydan sonra Vynk'ten okunacak ortam değişkenleri. */
  appCreate(target: string, spec: AppSpec, fromVynk: VynkPick | null): Promise<Cancellable<AppWritePayload>>;
  appUpdate(target: string, appId: string, update: AppUpdate, fromVynk: VynkPick | null): Promise<Cancellable<AppWritePayload>>;
  appDelete(target: string, appId: string, confirmation: string): Promise<Cancellable<AppDeletePayload>>;
  appDeploy(target: string, appId: string, ref: string): Promise<Cancellable<DeployPayload>>;
  appRollback(target: string, appId: string, confirmation: string): Promise<Cancellable<RollbackPayload>>;
  appLogs(target: string, appId: string, tail: number): Promise<LogsPayload>;
  alarmsList(target: string): Promise<AlarmsPayload>;
  backupsList(target: string): Promise<BackupsPayload>;
  backupCreate(target: string): Promise<Cancellable<BackupCreatePayload>>;
  listServers(): Promise<Profile[]>;
  addServer(profile: Profile): Promise<Profile[]>;
  updateServer(target: string, change: { name: string; provider: string }): Promise<Profile[]>;
  removeServer(target: string): Promise<Profile[]>;
  /** Eski listenin göç sonucu; Wails sürümünde göç yok (K-165), hep null. */
  serversImportStatus(): Promise<{ result: "imported" | "already" | "failed"; skipped: string[] } | null>;
  /** Ayar dosyası (K-223): yeri Windows'un kutusunda seçilir; false: vazgeçildi. */
  exportSettings(): Promise<boolean>;
  readSettingsFile(): Promise<ImportPreview>;
  /** Son okunan dosyayı uygular. */
  importSettings(withAppearance: boolean): Promise<{ servers: Profile[]; appearance: Appearance | null }>;
  loadAppearance(): Promise<AppearanceBundle>;
  saveAppearance(appearance: Appearance): Promise<Appearance>;
  windowControl(action: WindowAction): Promise<void>;
  copyText(text: string): Promise<void>;
  /** GitHub bağlantısı (K-167): durum, cihaz akışını başlatma, bağlantıyı kesme. */
  githubStatus(target: string): Promise<GitHubConnection>;
  githubConnect(target: string): Promise<GitHubPrompt>;
  gitlabStatus(target: string): Promise<GitLabConnection>;
  githubDisconnect(target: string, confirmation: string): Promise<Cancellable<unknown>>;
  /** Yalnız GitHub bağlantı akışının dört adresi; Go tarafı başkasını reddeder. */
  openGitHub(url: string): Promise<void>;
  /** Konsol: satırı çalıştırır, çalıştırma kimliğini döner; sınıf ve onay Go'da. */
  consoleRun(server: string, line: string): Promise<string>;
  consoleInput(runId: string, text: string): Promise<void>;
  consoleCancel(runId: string): Promise<void>;
  consoleComplete(server: string, line: string, cursor: number): Promise<string[]>;
  consoleState(server: string): Promise<ConsoleState>;
  consoleSetAdmin(on: boolean): Promise<boolean>;
  /** Gizli kart kapandı: değerler Go tarafında da silinir. */
  consoleSecretClosed(runId: string): Promise<void>;
  /** Bu bilgisayardaki parola yöneticisi (K-207). */
  agentState(target: string): Promise<AgentState>;
  /** İzin genişliyorsa yerel onay ister. */
  agentPermissions(target: string, permissions: AgentPermissions): Promise<Cancellable<AgentState>>;
  agentCommand(): Promise<AgentCommand>;
  vynkInstalled(): Promise<boolean>;
  vynkEnvRecords(): Promise<VynkEntry[]>;
  vynkStatus(): Promise<VynkStatus>;
  vynkInstall(): Promise<void>;
  vynkUpdate(): Promise<void>;
  /** Programı siler, kasa kalır. */
  vynkRemove(): Promise<void>;
  /** Arka planda başlatır ve kendi penceresini açar. */
  vynkOpen(): Promise<void>;
  vynkStop(): Promise<void>;
  /** Kasa anahtarı Vynk'e kaydedilmiş sunucular: hedef → tarih. */
  vaultCopies(): Promise<Readonly<Record<string, string>>>;
  /** Karttaki değerleri Vynk'e kaydeder; kullanıcı Vynk'te onaylayana kadar bekler. */
  vynkSaveSecret(runId: string): Promise<void>;
  /**
   * Konsol olaylarına abone olur; dönen işlev aboneliği bırakır. İki şeye
   * hazır ol: bir çalıştırmanın olayları consoleRun kimliği döndürmeden ÖNCE
   * gelebilir, ve nadiren bir output olayı done olayından sonra gelir.
   */
  onConsoleEvent(handler: (event: ConsoleEvent) => void): () => void;
}

/** Go'daki yöntemler (desktop/internal/bridge); Wails `window.go` altına koyar. */
interface GoBridge {
  AppsOverview(target: string): Promise<unknown>;
  FleetSnapshot(target: string): Promise<unknown>;
  FleetEnabled(): Promise<unknown>;
  SetFleetEnabled(on: boolean): Promise<unknown>;
  ClearFleet(): Promise<unknown>;
  CheckSite(target: string, id: string, domain: string): Promise<unknown>;
  SiteIcon(place: string, ref: string, name: string, domain: string): Promise<string>;
  OpenApp(target: string, id: string, domain: string): Promise<void>;
  RailwayInstalled(): Promise<unknown>;
  RailwayServices(seq: number): Promise<unknown>;
  RailwayDeployments(key: string): Promise<unknown>;
  RailwayLogs(key: string): Promise<unknown>;
  RailwayDeploy(key: string): Promise<unknown>;
  RailwayRestart(key: string): Promise<unknown>;
  OpenRailway(key: string): Promise<void>;
  CancelRailway(seq: number): Promise<void>;
  VercelPromote(name: string): Promise<boolean>;
  VercelRedeploy(name: string): Promise<boolean>;
  VercelRollback(name: string, id: string): Promise<boolean>;
  VercelInstalled(): Promise<unknown>;
  VercelProjects(seq: number): Promise<unknown>;
  VercelDeployments(name: string): Promise<unknown>;
  OpenVercel(name: string): Promise<void>;
  CancelVercel(seq: number): Promise<void>;
  Version(): Promise<unknown>;
  LatestRelease(): Promise<string>;
  TestNotification(): Promise<void>;
  OpenRelease(): Promise<void>;
  Catalog(): Promise<CatalogApp[]>;
  Services(): Promise<ServiceInfo[]>;
  Cloudflare(): Promise<CloudflareState>;
  OpenCatalogSite(id: string): Promise<void>;
  OpenHelp(topic: string): Promise<void>;
  Status(target: string): Promise<unknown>;
  ResourceUsage(target: string, includeApps: boolean): Promise<unknown>;
  Traffic(target: string, appId: string, includeVisitors: boolean): Promise<unknown>;
  History(target: string, appId: string, hours: number): Promise<unknown>;
  AuditList(target: string, afterSeq: number, limit: number): Promise<unknown>;
  AuditVerify(target: string): Promise<unknown>;
  SessionStatus(target: string): Promise<unknown>;
  DatabasesList(target: string): Promise<unknown>;
  DatabaseBackups(target: string, id: string, engine: Engine): Promise<unknown>;
  AppBackups(target: string): Promise<unknown>;
  AppsList(target: string): Promise<unknown>;
  AppGet(target: string, appId: string): Promise<unknown>;
  AppInspect(target: string, host: string, owner: string, repo: string, branch: string): Promise<unknown>;
  AppCreate(target: string, spec: AppSpec, fromVynk: VynkPick | null): Promise<unknown>;
  AppUpdate(target: string, appId: string, update: AppUpdate, fromVynk: VynkPick | null): Promise<unknown>;
  AppDelete(target: string, appId: string, confirmation: string): Promise<unknown>;
  AppDeploy(target: string, appId: string, ref: string): Promise<unknown>;
  AppRollback(target: string, appId: string, confirmation: string): Promise<unknown>;
  AppLogs(target: string, appId: string, tail: number): Promise<unknown>;
  AlarmsList(target: string): Promise<unknown>;
  BackupsList(target: string): Promise<unknown>;
  BackupCreate(target: string): Promise<unknown>;
  ListServers(): Promise<Profile[]>;
  AddServer(profile: Profile): Promise<Profile[]>;
  UpdateServer(target: string, change: { name: string; provider: string }): Promise<Profile[]>;
  RemoveServer(target: string): Promise<Profile[]>;
  ExportSettings(): Promise<boolean>;
  ReadSettingsFile(): Promise<ImportPreview>;
  ImportSettings(withAppearance: boolean): Promise<{ servers: Profile[]; appearance: Appearance | null }>;
  LoadAppearance(): Promise<AppearanceBundle>;
  SaveAppearance(appearance: Appearance): Promise<Appearance>;
  WindowControl(action: WindowAction): Promise<void>;
  CopyText(text: string): Promise<void>;
  GitHubStatus(target: string): Promise<unknown>;
  GitLabStatus(target: string): Promise<unknown>;
  GitHubConnect(target: string): Promise<unknown>;
  GitHubDisconnect(target: string, confirmation: string): Promise<unknown>;
  OpenGitHub(url: string): Promise<void>;
  ConsoleRun(server: string, line: string): Promise<string>;
  ConsoleInput(runId: string, text: string): Promise<void>;
  ConsoleCancel(runId: string): Promise<void>;
  ConsoleComplete(server: string, line: string, cursor: number): Promise<string[]>;
  ConsoleState(server: string): Promise<ConsoleState>;
  ConsoleSetAdmin(on: boolean): Promise<boolean>;
  ConsoleSecretClosed(runId: string): Promise<void>;
  AgentState(target: string): Promise<AgentState>;
  AgentPermissions(target: string, permissions: AgentPermissions): Promise<unknown>;
  AgentCommand(): Promise<AgentCommand>;
  VynkInstalled(): Promise<boolean>;
  VynkEnvRecords(): Promise<VynkEntry[]>;
  VynkStatus(): Promise<VynkStatus>;
  VynkInstall(): Promise<void>;
  VynkUpdate(): Promise<void>;
  VynkRemove(): Promise<void>;
  VynkOpen(): Promise<void>;
  VynkStop(): Promise<void>;
  VaultCopies(): Promise<Record<string, string>>;
  VynkSaveSecret(runId: string): Promise<void>;
}

/** Wails çalışma zamanından yalnız olay aboneliği. */
interface WailsEvents {
  EventsOn(name: string, callback: (data: unknown) => void): () => void;
}

declare global {
  interface Window {
    readonly go?: { readonly bridge?: { readonly Bridge?: GoBridge } };
    readonly runtime?: Partial<WailsEvents>;
  }
}

const consoleEventNames = ["console:output", "console:input", "console:secret", "console:done", "console:use", "console:clear"] as const;

/** Konsol olaylarının aboneliği; Wails çalışma zamanı yoksa hiçbir şey yapmaz. */
function subscribeConsole(handler: (event: ConsoleEvent) => void): () => void {
  const runtime = window.runtime;
  if (!runtime?.EventsOn) return () => {};
  const offs = consoleEventNames.map((name) => runtime.EventsOn!(name, (data) => handler({ name, data } as ConsoleEvent)));
  return () => offs.forEach((off) => off());
}

/** Bağlar sayfa yüklenince kurulur; çağrı anında aranır. */
function goBridge(): GoBridge {
  const found = window.go?.bridge?.Bridge;
  if (!found) throw new Error("the desktop bridge is not available");
  return found;
}

/** Çağrı: bağ yoksa eşzamanlı hata da reddedilmiş söz olur. */
function call<T>(run: (go: GoBridge) => Promise<unknown>): Promise<T> {
  return Promise.resolve().then(() => run(goBridge())) as Promise<T>;
}

/**
 * Yönetim yanıtı: biçimi denetlenir. İptal yalnız Go'daki yerel onaydan
 * gelir ve olduğu gibi geçer.
 */
function managed<T>(method: string, run: (go: GoBridge) => Promise<unknown>): Promise<T> {
  return call<unknown>(run).then((value) => (!method.startsWith("databases.") && isCancelled(value) ? value : validateManagementResult(method, value))) as Promise<T>;
}

/** Başlık çubuğu macOS'ta trafik ışıklarına yer bırakır. */
function platformOf(userAgent: string): string {
  if (/Macintosh|Mac OS X/.test(userAgent)) return "darwin";
  if (/Windows/.test(userAgent)) return "win32";
  return "linux";
}

export const bridge: KadranBridge = {
  appsOverview: target => call(go => go.AppsOverview(target)),
  fleetEnabled: () => call((go) => go.FleetEnabled()).then(vc.installed),
  setFleetEnabled: (on) => call((go) => go.SetFleetEnabled(on)),
  clearFleet: () => call((go) => go.ClearFleet()),
  fleetSnapshot: target => call(go => go.FleetSnapshot(target)),
  checkSite: (target, id, domain) => call(go => go.CheckSite(target, id, domain)),
  siteIcon: (place, ref, name, domain) => call(go => go.SiteIcon(place, ref, name, domain)),
  openApp: (target, id, domain) => call(go => go.OpenApp(target, id, domain)),
  railwayInstalled: () => call((go) => go.RailwayInstalled()).then(rw.done),
  railwayServices: (seq) => call((go) => go.RailwayServices(seq)).then(rw.services),
  railwayDeployments: (key) => call((go) => go.RailwayDeployments(key)).then(rw.deployments),
  railwayLogs: (key) => call((go) => go.RailwayLogs(key)).then(rw.logs),
  railwayDeploy: (key) => call((go) => go.RailwayDeploy(key)).then(rw.done),
  railwayRestart: (key) => call((go) => go.RailwayRestart(key)).then(rw.done),
  openRailway: (key) => call((go) => go.OpenRailway(key)),
  cancelRailway: (seq) => call((go) => go.CancelRailway(seq)),
  vercelInstalled: () => call((go) => go.VercelInstalled()).then(vc.installed),
  vercelProjects: (seq) => call((go) => go.VercelProjects(seq)).then(vc.projects),
  vercelDeployments: (name) => call((go) => go.VercelDeployments(name)).then(vc.deployments),
  openVercel: (name) => call((go) => go.OpenVercel(name)),
  cancelVercel: (seq) => call((go) => go.CancelVercel(seq)),
  vercelPromote: (name) => call((go) => go.VercelPromote(name)).then(vc.installed),
  vercelRedeploy: (name) => call((go) => go.VercelRedeploy(name)).then(vc.installed),
  vercelRollback: (name, id) => call((go) => go.VercelRollback(name, id)).then(vc.installed),
  platform: platformOf(navigator.userAgent),
  version: () => call((go) => go.Version()),
  latestRelease: () => call((go) => go.LatestRelease()),
  testNotification: () => call((go) => go.TestNotification()),
  openRelease: () => call((go) => go.OpenRelease()),
  catalog: () => call((go) => go.Catalog()),
  services: () => call((go) => go.Services()),
  cloudflare: () => call((go) => go.Cloudflare()),
  openCatalogSite: (id) => call((go) => go.OpenCatalogSite(id)),
  openHelp: (topic) => call((go) => go.OpenHelp(topic)),
  status: (target) => call((go) => go.Status(target)),
  resources: (target, includeApps) => call<unknown>((go) => go.ResourceUsage(target, includeApps)).then(parseResources),
  history: (target, appId, hours) => call<unknown>((go) => go.History(target, appId, hours)).then(parseHistory),
  traffic: (target, appId, includeVisitors) => call<unknown>((go) => go.Traffic(target, appId, includeVisitors)).then(parseTraffic),
  auditList: (target, afterSeq = 0, limit = 50) => call((go) => go.AuditList(target, afterSeq, limit)),
  auditVerify: (target) => call((go) => go.AuditVerify(target)),
  signIn: (target) => call((go) => go.SessionStatus(target)).then(parseSignIn),
  databasesList: (target) => managed("databases.list", (go) => go.DatabasesList(target)),
  databaseBackups: (target, id, engine) => managed("databases.backups", (go) => go.DatabaseBackups(target, id, engine)),
  appBackups: (target) => managed("apps.backups", (go) => go.AppBackups(target)),
  appsList: (target) => managed("apps.list", (go) => go.AppsList(target)),
  appGet: (target, appId) => managed("apps.get", (go) => go.AppGet(target, appId)),
  appInspect: (target, host, owner, repo, branch) => managed("apps.inspect", (go) => go.AppInspect(target, host, owner, repo, branch)),
  appCreate: (target, spec, fromVynk) => managed("apps.create", (go) => go.AppCreate(target, spec, fromVynk)),
  appUpdate: (target, appId, update, fromVynk) => managed("apps.update", (go) => go.AppUpdate(target, appId, update, fromVynk)),
  appDelete: (target, appId, confirmation) => managed("apps.delete", (go) => go.AppDelete(target, appId, confirmation)),
  appDeploy: (target, appId, ref) => managed("apps.deploy", (go) => go.AppDeploy(target, appId, ref)),
  appRollback: (target, appId, confirmation) => managed("apps.rollback", (go) => go.AppRollback(target, appId, confirmation)),
  appLogs: (target, appId, tail) => managed("apps.logs", (go) => go.AppLogs(target, appId, tail)),
  alarmsList: (target) => managed("alarms.list", (go) => go.AlarmsList(target)),
  backupsList: (target) => managed("backups.list", (go) => go.BackupsList(target)),
  backupCreate: (target) => managed("backups.create", (go) => go.BackupCreate(target)),
  listServers: () => call((go) => go.ListServers()),
  addServer: (profile) => call((go) => go.AddServer(profile)),
  updateServer: (target, change) => call((go) => go.UpdateServer(target, change)),
  removeServer: (target) => call((go) => go.RemoveServer(target)),
  serversImportStatus: () => Promise.resolve(null),
  exportSettings: () => call((go) => go.ExportSettings()),
  readSettingsFile: () => call((go) => go.ReadSettingsFile()),
  importSettings: (withAppearance) => call((go) => go.ImportSettings(withAppearance)),
  loadAppearance: () => call((go) => go.LoadAppearance()),
  saveAppearance: (appearance) => call((go) => go.SaveAppearance(appearance)),
  windowControl: (action) => call((go) => go.WindowControl(action)),
  copyText: (text) => call((go) => go.CopyText(text)),
  githubStatus: (target) => call<unknown>((go) => go.GitHubStatus(target)).then(parseGitHubConnection),
  gitlabStatus: (target) => call<unknown>((go) => go.GitLabStatus(target)).then(parseGitLabConnection),
  githubConnect: (target) =>
    call<unknown>((go) => go.GitHubConnect(target)).then((value) => {
      const prompt = parseGitHubPrompt(value);
      if (!prompt) throw new Error("invalid github.connect response; refresh and check the server version");
      return prompt;
    }),
  githubDisconnect: (target, confirmation) => call<Cancellable<unknown>>((go) => go.GitHubDisconnect(target, confirmation)),
  openGitHub: (url) => call((go) => go.OpenGitHub(url)),
  consoleRun: (server, line) => call((go) => go.ConsoleRun(server, line)),
  consoleInput: (runId, text) => call((go) => go.ConsoleInput(runId, text)),
  consoleCancel: (runId) => call((go) => go.ConsoleCancel(runId)),
  consoleComplete: (server, line, cursor) => call((go) => go.ConsoleComplete(server, line, cursor)),
  consoleState: (server) => call((go) => go.ConsoleState(server)),
  consoleSetAdmin: (on) => call((go) => go.ConsoleSetAdmin(on)),
  consoleSecretClosed: (runId) => call((go) => go.ConsoleSecretClosed(runId)),
  agentState: (target) => call((go) => go.AgentState(target)),
  agentPermissions: (target, permissions) => call<Cancellable<AgentState>>((go) => go.AgentPermissions(target, permissions)),
  agentCommand: () => call((go) => go.AgentCommand()),
  vynkInstalled: () => call((go) => go.VynkInstalled()),
  vynkEnvRecords: () => call((go) => go.VynkEnvRecords()),
  vynkStatus: () => call((go) => go.VynkStatus()),
  vynkInstall: () => call((go) => go.VynkInstall()),
  vynkUpdate: () => call((go) => go.VynkUpdate()),
  vynkRemove: () => call((go) => go.VynkRemove()),
  vynkOpen: () => call((go) => go.VynkOpen()),
  vynkStop: () => call((go) => go.VynkStop()),
  vaultCopies: () => call((go) => go.VaultCopies()),
  vynkSaveSecret: (runId) => call((go) => go.VynkSaveSecret(runId)),
  onConsoleEvent: subscribeConsole,
};
