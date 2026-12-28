import { useState } from "react";

import type { Profile } from "../bridge.ts";
import { LineIcon, type LineIconName } from "../components/LineIcon.tsx";
import { AboutSettings } from "../components/settings/AboutSettings.tsx";
import { AppearanceSettings } from "../components/settings/AppearanceSettings.tsx";
import { ConnectionSettings } from "../components/settings/ConnectionSettings.tsx";
import { ConsoleSettings } from "../components/settings/ConsoleSettings.tsx";
import { SecuritySettings } from "../components/settings/SecuritySettings.tsx";
import { ServerSettings } from "../components/settings/ServerSettings.tsx";
import type { Installed } from "../hooks/usePlatforms.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { Platform } from "../lib/providers.ts";
import type { VersionPayload } from "../lib/types.ts";
import type { ServerView } from "../components/ServerSubnav.tsx";

const SECTIONS = [
  { key: "appearance", icon: "palette" },
  { key: "security", icon: "lock" },
  { key: "connections", icon: "link" },
  { key: "servers", icon: "server" },
  { key: "console", icon: "terminal" },
  { key: "about", icon: "info" },
] as const satisfies readonly { key: string; icon: LineIconName }[];
type Section = (typeof SECTIONS)[number]["key"];

interface Props {
  profiles: readonly Profile[];
  version: VersionPayload | null;
  installed: Installed;
  onRemoveProfile: (target: string) => void;
  onPlatform: (platform: Platform) => void;
  onOpen: (target: string, view: ServerView) => void;
  onLogin: (name: string) => void;
}

/** Ayarlar: solda bölümler, sağda seçilen bölüm. Açılınca Görünüm. */
export function SettingsScreen({ profiles, version, installed, onRemoveProfile, onPlatform, onOpen, onLogin }: Props) {
  const t = useT();
  const [section, setSection] = useState<Section>("appearance");
  return (
    <form className="screen settings" onSubmit={(event) => event.preventDefault()} data-testid="screen-settings">
      <header className="stage-head">
        <h1 className="title">{t("settings.title")}</h1>
        <p className="meta">{t("settings.appearance_meta")}</p>
      </header>
      <div className="settings-body">
        <nav className="settings-nav" aria-label={t("settings.title")}>
          {SECTIONS.map(({ key, icon }) => (
            <button key={key} type="button" className={section === key ? "settings-link is-on" : "settings-link"} aria-current={section === key ? "page" : undefined} onClick={() => setSection(key)} data-testid={`settings-${key}`}>
              <LineIcon name={icon} />
              <span>{t(`settings.section.${key}`)}</span>
            </button>
          ))}
        </nav>
        <div className="settings-main">
          {section === "appearance" ? <AppearanceSettings /> : null}
          {section === "security" ? <SecuritySettings profiles={profiles} onOpen={(target) => onOpen(target, "status")} onLogin={onLogin} /> : null}
          {section === "connections" ? <ConnectionSettings profiles={profiles} installed={installed} onPlatform={onPlatform} onGitHub={(target) => onOpen(target, "github")} /> : null}
          {section === "servers" ? <ServerSettings profiles={profiles} onRemove={onRemoveProfile} /> : null}
          {section === "console" ? <ConsoleSettings /> : null}
          {section === "about" ? <AboutSettings version={version} /> : null}
        </div>
      </div>
    </form>
  );
}
