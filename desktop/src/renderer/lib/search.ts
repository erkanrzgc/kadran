import type { Profile } from "../bridge.ts";
import type { FleetView } from "../components/Rail.tsx";
import type { ServerView } from "../components/ServerPage.tsx";
import type { LineIconName } from "../components/LineIcon.tsx";
import type { Row } from "./applications.ts";
import { PLATFORMS, providerView, type Platform, type TileIcon } from "./providers.ts";

export const SETTINGS_SECTIONS = [
  { key: "appearance", icon: "palette" },
  { key: "security", icon: "lock" },
  { key: "connections", icon: "link" },
  { key: "servers", icon: "server" },
  { key: "notifications", icon: "bell" },
  { key: "console", icon: "terminal" },
  { key: "updates", icon: "refresh" },
  { key: "transfer", icon: "archive" },
] as const satisfies readonly { key: string; icon: LineIconName }[];
export type SettingsSection = (typeof SETTINGS_SECTIONS)[number]["key"];

export type SearchTarget =
  | { to: "app"; key: string }
  | { to: "server"; target: string; view: ServerView }
  | { to: "new_app"; target: string }
  | { to: "view"; view: FleetView }
  | { to: "platform"; platform: Platform }
  | { to: "settings"; section: SettingsSection }
  | { to: "add_server" }
  | { to: "console" }
  | { to: "theme" };

export const SEARCH_GROUPS = ["apps", "servers", "pages", "actions"] as const;
export type SearchGroup = (typeof SEARCH_GROUPS)[number];

export interface SearchItem {
  key: string;
  group: SearchGroup;
  label: string;
  /** İkinci satır; aramaya da girer. */
  detail: string;
  icon: TileIcon | LineIconName;
  /** Marka rengi; yoksa simge çizgi kalır. */
  color?: string | null;
  ink?: string | undefined;
  go: SearchTarget;
}

type Translate = (key: string, params?: Record<string, string | number>) => string;

export const SEARCH_PAGES = [
  { view: "overview", icon: "overview" },
  { view: "apps", icon: "layers" },
  { view: "store", icon: "plus" },
  { view: "databases", icon: "database" },
  { view: "deployments", icon: "deploy" },
  { view: "domains", icon: "globe" },
  { view: "servers", icon: "server" },
  { view: "backups", icon: "archive" },
  { view: "integrations", icon: "puzzle" },
  { view: "agents", icon: "brain", detail: "MCP" },
  { view: "traffic", icon: "activity" },
  { view: "security", icon: "lock" },
  { view: "alarms", icon: "bell" },
  { view: "audit", icon: "shield" },
  { view: "help", icon: "help" },
] as const satisfies readonly { view: FleetView; icon: LineIconName; detail?: string }[];

export interface SearchSources {
  rows: readonly Row[];
  profiles: readonly Profile[];
  platforms: readonly Platform[];
  dark: boolean;
  consoleOpen: boolean;
}

/** Aranabilen her şey: uygulamalar, sunucular, sayfalar ve eylemler. */
export function searchItems({ rows, profiles, platforms, dark, consoleOpen }: SearchSources, t: Translate): SearchItem[] {
  const apps = rows.map<SearchItem>((row) => {
    const brand = row.platform ? { ...PLATFORMS[row.platform], ink: undefined } : providerView(row.profile?.provider ?? "");
    return { key: `app:${row.key}`, group: "apps", label: row.name, detail: [row.domain, row.label].filter(Boolean).join(" · "), icon: brand.icon, color: brand.color, ink: brand.ink, go: { to: "app", key: row.key } };
  });
  const servers = profiles.map<SearchItem>(({ name, target, provider }) => {
    const { icon, color, ink } = providerView(provider ?? "");
    return { key: `server:${target}`, group: "servers", label: name, detail: target, icon, color, ink, go: { to: "server", target, view: "status" } };
  });
  const hosts = platforms.map<SearchItem>((platform) => {
    const { name, icon, color } = PLATFORMS[platform];
    return { key: `platform:${platform}`, group: "servers", label: name, detail: "", icon, color, go: { to: "platform", platform } };
  });
  const pages = SEARCH_PAGES.map<SearchItem>(({ view, icon, ...page }) => ({ key: `page:${view}`, group: "pages", label: t(`nav.${view}`), detail: "detail" in page ? page.detail : "", icon, go: { to: "view", view } }));
  const settings = SETTINGS_SECTIONS.map<SearchItem>(({ key, icon }) => ({ key: `settings:${key}`, group: "pages", label: t(`settings.section.${key}`), detail: t("nav.settings"), icon, go: { to: "settings", section: key } }));
  const actions: SearchItem[] = [
    { key: "action:add_server", group: "actions", label: t("fleet.add_title"), detail: "", icon: "plus", go: { to: "add_server" } },
    ...profiles.map<SearchItem>(({ name, target }) => ({ key: `action:new_app:${target}`, group: "actions", label: t("search.new_app", { name }), detail: "", icon: "plus", go: { to: "new_app", target } })),
    { key: "action:console", group: "actions", label: t(consoleOpen ? "console.close" : "console.open"), detail: "Ctrl+`", icon: "terminal", go: { to: "console" } },
    { key: "action:theme", group: "actions", label: t(dark ? "search.light" : "search.dark"), detail: "", icon: "palette", go: { to: "theme" } },
  ];
  return [...apps, ...servers, ...hosts, ...pages, ...settings, ...actions];
}

/** Büyük/küçük harf, aksan ve Türkçe ı/i farkını siler: "IŞIK", "ışık" ve "isik" aynıdır. */
export function fold(text: string): string {
  return text.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "").replaceAll("ı", "i");
}

const LIMIT = 8;

function rank(label: string, words: readonly string[]): number {
  const first = words[0] ?? "";
  if (label.startsWith(first)) return 0;
  if (label.split(/[\s._/-]+/).some((part) => part.startsWith(first))) return 1;
  return words.every((word) => label.includes(word)) ? 2 : 3;
}

/**
 * Her sözcüğü taşıyan satırlar; adı aranan sözle başlayan önce. Sıra gruplara
 * göredir ve grup başına en çok sekiz satır döner. Boş aramada uygulama ve
 * sunucular önce, eylemler sonda.
 */
export function find(items: readonly SearchItem[], query: string): SearchItem[] {
  const words = fold(query).split(/\s+/).filter(Boolean);
  const hits = items.flatMap((item, order) => {
    const label = fold(item.label);
    const all = `${label} ${fold(item.detail)}`;
    return words.every((word) => all.includes(word)) ? [{ item, order, rank: words.length ? rank(label, words) : 0 }] : [];
  });
  return SEARCH_GROUPS.flatMap((group) =>
    hits.filter((hit) => hit.item.group === group).sort((a, b) => a.rank - b.rank || a.order - b.order).slice(0, LIMIT).map((hit) => hit.item),
  );
}

/** Ok tuşlarıyla gezinme; uçlarda başa ve sona döner. */
export function step(index: number, key: string, length: number): number {
  if (length === 0) return 0;
  if (key === "ArrowDown") return (index + 1) % length;
  if (key === "ArrowUp") return (index - 1 + length) % length;
  if (key === "Home") return 0;
  if (key === "End") return length - 1;
  return index;
}
