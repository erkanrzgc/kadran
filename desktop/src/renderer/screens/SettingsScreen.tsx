import type { Profile } from "../bridge.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { AppearanceSettings } from "../components/settings/AppearanceSettings.tsx";
import { ConnectionSettings } from "../components/settings/ConnectionSettings.tsx";
import { ConsoleSettings } from "../components/settings/ConsoleSettings.tsx";
import { NotificationSettings } from "../components/settings/NotificationSettings.tsx";
import { SecuritySettings } from "../components/settings/SecuritySettings.tsx";
import { ServerSettings } from "../components/settings/ServerSettings.tsx";
import { UpdateSettings } from "../components/settings/UpdateSettings.tsx";
import type { Installed } from "../hooks/usePlatforms.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import type { Platform } from "../lib/providers.ts";
import { SETTINGS_SECTIONS, type SettingsSection } from "../lib/search.ts";
import type { VersionPayload } from "../lib/types.ts";
import type { ServerView } from "../components/ServerSubnav.tsx";

interface Props {
  section: SettingsSection;
  onSection: (section: SettingsSection) => void;
  profiles: readonly Profile[];
  version: VersionPayload | null;
  cards: readonly FleetCard[];
  installed: Installed;
  onRemoveProfile: (target: string) => void;
  onPlatform: (platform: Platform) => void;
  onOpen: (target: string, view: ServerView) => void;
  onLogin: (name: string) => void;
}

/** Ayarlar: solda bölümler, sağda seçilen bölüm. */
export function SettingsScreen({ section, onSection, profiles, version, cards, installed, onRemoveProfile, onPlatform, onOpen, onLogin }: Props) {
  const t = useT();
  return (
    <form className="screen settings" onSubmit={(event) => event.preventDefault()} data-testid="screen-settings">
      <header className="stage-head">
        <h1 className="title">{t("settings.title")}</h1>
        <p className="meta">{t("settings.appearance_meta")}</p>
      </header>
      <div className="settings-body">
        <nav className="settings-nav" aria-label={t("settings.title")}>
          {SETTINGS_SECTIONS.map(({ key, icon }) => (
            <button key={key} type="button" className={section === key ? "settings-link is-on" : "settings-link"} aria-current={section === key ? "page" : undefined} onClick={() => onSection(key)} data-testid={`settings-${key}`}>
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
          {section === "notifications" ? <NotificationSettings /> : null}
          {section === "console" ? <ConsoleSettings /> : null}
          {section === "updates" ? <UpdateSettings version={version} cards={cards} /> : null}
        </div>
      </div>
    </form>
  );
}
