import type { FleetCard } from "./fleet.ts";
import { validID } from "./databases.ts";
import type { AppPart } from "./types.ts";

/** Bir uygulamanın yanına eklenebilen hazır servis (K-196, internal/catalog). */
export interface ServiceInfo {
  name: string;
  title: string;
  about: { en: string; tr: string };
  memory_mb: number;
  keeps_data: boolean;
}

/** Servisin eklenemediği uygulamanın nedeni. */
export type Blocked = "image" | "added" | "taken";
export interface ServiceApp { target: string; server: string; id: string; blocked: Blocked | null }
export interface AddedService { target: string; server: string; app: string; service: ServiceInfo }

/** Kaynağı Kadran'ın katalog dalı olan parça hazır servistir; ötekiler uygulamanın kendi parçası. */
const isService = ({ source }: AppPart) => source?.git_owner.toLowerCase() === "erkanrzgc" && source.git_repo.toLowerCase() === "kadran";

// Dal önizlemesine servis ve veritabanı eklenmez (K-202).
const apps = (cards: readonly FleetCard[]) => cards.flatMap(({ profile, apps }) => (apps?.apps ?? []).filter(({ spec }) => !spec.preview_of)
  .map(({ spec }) => ({ target: profile.target, server: profile.name, id: spec.app_id, image: !!spec.image, parts: spec.parts?.items ?? [] })));

export function serviceApps(cards: readonly FleetCard[], service: string): ServiceApp[] {
  return apps(cards).map(({ image, parts, ...app }) => {
    const part = parts.find(({ name }) => name === service);
    return { ...app, blocked: image ? "image" : !part ? null : isService(part) ? "added" : "taken" };
  });
}

export function addedServices(cards: readonly FleetCard[], services: readonly ServiceInfo[]): AddedService[] {
  return apps(cards).flatMap(({ target, server, id, parts }) => parts.filter(isService).flatMap((part) => {
    const service = services.find(({ name }) => name === part.name);
    return service ? [{ target, server, app: id, service }] : [];
  }));
}

export function serviceLine(action: "add" | "remove", app: string, service: string): string {
  if (!validID(app) || !validID(service)) throw new Error("invalid service");
  return `service ${action} ${app} ${service}`;
}
