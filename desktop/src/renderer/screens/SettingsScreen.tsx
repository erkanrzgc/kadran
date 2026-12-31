import type { Profile } from "../bridge.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { AppearanceSettings } from "../components/settings/AppearanceSettings.tsx";
import { ConnectionSettings } from "../components/settings/ConnectionSettings.tsx";
import { ConsoleSettings } from "../components/settings/ConsoleSettings.tsx";
import { NotificationSettings } from "../components/settings/NotificationSettings.tsx";
import { SecuritySettings } from "../components/settings/SecuritySettings.tsx";
import { ServerSettings } from "../components/settings/ServerSettings.tsx";
import { TransferSettings } from "../components/settings/TransferSettings.tsx";
import { UpdateSettings } from "../components/settings/UpdateSettings.tsx";
import type { Installed } from "../hooks/usePlatforms.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import type { FleetCard } from "../lib/fleet.ts";
import type { Platform } from "../lib/providers.ts";
import { SETTINGS_SECTIONS, type SettingsSection } from "../lib/search.ts";
import type { VersionPayload } from "../lib/types.ts";
import type { ServerView } from "../components/ServerPage.tsx";
import { PageHead } from "../components/PageHead.tsx";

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
  /** İçe aktarılan listenin son hâli. */
  onServers: (profiles: Profile[]) => void;
  prepare: (server: string, line: string) => void;
}

/** Ayarlar: solda bölümler, sağda seçilen bölüm. */
export function SettingsScreen({ section, onSection, profiles, version, cards, installed, onRemoveProfile, onPlatform, onOpen, onLogin, onServers, prepare }: Props) {
  const t = useT();
  return (
    <form className="screen settings" onSubmit={(event) => event.preventDefault()} data-testid="screen-settings">
      <PageHead icon="settings" title={t("settings.title")} note={t("settings.appearance_meta")} />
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
          {section === "updates" ? <UpdateSettings version={version} cards={cards} prepare={prepare} /> : null}
          {section === "transfer" ? <TransferSettings onServers={onServers} /> : null}
        </div>
      </div>
    </form>
  );
}
