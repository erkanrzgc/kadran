import { useCallback } from "react";

import { bridge, type Profile } from "../../bridge.ts";
import { useInventory } from "../../hooks/useInventory.ts";
import { useManagementQuery } from "../../hooks/useManagementQuery.ts";
import type { Installed } from "../../hooks/usePlatforms.ts";
import { useT } from "../../i18n/I18nProvider.tsx";
import { classifyFailure } from "../../lib/fleet.ts";
import { PLATFORMS, type Platform } from "../../lib/providers.ts";
import { failure as railwayFailure } from "../../lib/railway.ts";
import { failure as vercelFailure } from "../../lib/vercel.ts";
import { BrandTile } from "../BrandTile.tsx";
import { CommandLine } from "../CommandLine.tsx";
import { LineIcon } from "../LineIcon.tsx";

interface Props {
  profiles: readonly Profile[];
  installed: Installed;
  onPlatform: (platform: Platform) => void;
  onGitHub: (target: string) => void;
}

interface LineProps {
  platform: Platform;
  state: string;
  /** Kullanıcının terminalde çalıştıracağı komut. */
  command: string | null;
  onOpen: (() => void) | null;
}

function PlatformLine({ platform, state, command, onOpen }: LineProps) {
  const t = useT();
  const { name, icon, color } = PLATFORMS[platform];
  return (
    <div className="set-line" data-testid={`connection-${platform}`}>
      <BrandTile icon={icon} color={color} size="sm" />
      <div className="set-label"><strong>{name}</strong><span>{state}</span>{command ? <CommandLine command={command} /> : null}</div>
      {onOpen ? <button type="button" className="btn btn-ghost" onClick={onOpen} data-testid={`connection-open-${platform}`}><LineIcon name="next" />{t("connections.open")}</button> : null}
    </div>
  );
}

function Vercel({ onOpen }: { onOpen: () => void }) {
  const t = useT();
  const { last: data, error } = useInventory().vercel;
  const key = error === null ? null : vercelFailure(error);
  const state = key ? t(key) : data ? t("vc.count", { count: data.projects.length }) : t("resource.loading");
  return <PlatformLine platform="vercel" state={state} command={key === "vc.login" ? PLATFORMS.vercel.login : null} onOpen={onOpen} />;
}

function Railway({ onOpen }: { onOpen: () => void }) {
  const t = useT();
  const { last: data, error } = useInventory().railway;
  const key = error === null ? null : railwayFailure(error);
  const state = key ? t(key) : data ? t("rw.count", { count: data.services.length }) : t("resource.loading");
  return <PlatformLine platform="railway" state={state} command={key === "vc.login" ? PLATFORMS.railway.login : null} onOpen={onOpen} />;
}

/** GitHub bağlantısı sunucuya aittir: her sunucunun kendi izni var. */
function GitHubLine({ profile, onGitHub }: { profile: Profile; onGitHub: (target: string) => void }) {
  const t = useT();
  const load = useCallback(() => bridge.githubStatus(profile.target), [profile.target]);
  const { data, error, loading } = useManagementQuery(load);
  const state = loading ? t("resource.loading")
    : error !== null ? t(classifyFailure(error) === "totp" ? "fleet.totp_required" : "fleet.unreachable")
    : data?.state === "connected" ? t("connections.github_as", { login: data.login }) : t("connections.github_none");
  return (
    <div className="set-line" data-testid={`connection-github-${profile.target}`}>
      <BrandTile icon="github" color="#24292f" size="sm" />
      <div className="set-label"><strong>{profile.name}</strong><span>{state}</span></div>
      <button type="button" className="btn btn-ghost" onClick={() => onGitHub(profile.target)} data-testid={`connection-open-github-${profile.target}`}><LineIcon name="next" />{t("connections.open")}</button>
    </div>
  );
}

export function ConnectionSettings({ profiles, installed, onPlatform, onGitHub }: Props) {
  const t = useT();
  const missing = (platform: Platform) => <PlatformLine platform={platform} state={t(installed[platform] === null ? "resource.loading" : "connections.not_installed")} command={installed[platform] === null ? null : PLATFORMS[platform].install} onOpen={null} />;
  return (
    <>
      <section>
        <h2 className="section-title">{t("connections.platforms")}</h2>
        <div className="set-card">
          <p className="hint">{t("connections.platforms_hint")}</p>
          {installed.vercel ? <Vercel onOpen={() => onPlatform("vercel")} /> : missing("vercel")}
          {installed.railway ? <Railway onOpen={() => onPlatform("railway")} /> : missing("railway")}
        </div>
      </section>
      <section>
        <h2 className="section-title">{t("sub.github")}</h2>
        <div className="set-card">
          <p className="hint">{t("connections.github_hint")}</p>
          {profiles.length === 0 ? <span className="empty">{t("settings.no_servers")}</span> : profiles.map((p) => <GitHubLine key={p.target} profile={p} onGitHub={onGitHub} />)}
        </div>
      </section>
    </>
  );
}
