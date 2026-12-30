import { useState } from "react";
import type { Profile } from "../bridge.ts";
import { AppBackups } from "../components/AppBackups.tsx";
import { BrandTile } from "../components/BrandTile.tsx";
import { LineIcon } from "../components/LineIcon.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { useFleetBackups, type ServerBackups } from "../hooks/useFleetBackups.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import type { Prepare } from "../lib/databases.ts";
import { formatTime, humanBytes, relativeTime } from "../lib/format.ts";
import { providerView } from "../lib/providers.ts";

const SHOWN = 5;

interface Props {
  profiles: readonly Profile[];
  /** Konsolda bir komut bitince artar. */
  revision: number;
  onOpen: (target: string) => void;
  onLogin: (name: string) => void;
  onDatabases: () => void;
  prepare: Prepare;
}

function When({ at, bytes, now }: { at: string; bytes: string | number; now: number }) {
  const language = useLanguage();
  return <><time dateTime={at} title={formatTime(at, language)}>{relativeTime(at, now, language)}</time><span className="cell-faint">{humanBytes(bytes)}</span></>;
}

function ServerCard({ server, onOpen, onLogin, onDatabases }: { server: ServerBackups } & Pick<Props, "onOpen" | "onLogin" | "onDatabases">) {
  const t = useT();
  const now = Date.now();
  const { profile, backups, keep, databases, missing, failure } = server;
  const view = providerView(profile.provider ?? "");
  const hasDatabases = databases !== null && databases.length + missing.length > 0;
  return (
    <article className="kart backup-card" data-testid={`backups-${profile.target}`}>
      <div className="kart-bas">
        <BrandTile icon={view.icon} color={view.color} ink={view.ink} />
        <span className="kart-kim">
          <span className="kart-ad"><span>{profile.name}</span></span>
          <span className="sag-ad">{backups ? t("backups.kept", { count: backups.length, keep }) : t(failure === "totp" ? "fleet.totp_required" : "fleet.unreachable")}</span>
        </span>
      </div>
      {backups || hasDatabases ? <div className="kart-ic">
        {backups ? (
          <div className="backup-group"><h3>{t("backups.control")}</h3>
            {backups.length === 0 ? <p className="meta">{t("backups.never")}</p> : backups.slice(0, SHOWN).map((b) => <div className="backup-line" key={b.path} title={b.path}><LineIcon name="archive" size={14} /><When at={new Date(Number(b.taken_unix) * 1000).toISOString()} bytes={b.bytes} now={now} /></div>)}
          </div>
        ) : null}
        {hasDatabases ? (
          <div className="backup-group"><h3>{t("nav.databases")}</h3>
            {databases.map((d) => <div className="backup-line" key={`${d.app}:${d.engine}`}><BrandTile icon={d.engine === "db" ? "postgresql" : "redis"} color={d.engine === "db" ? "var(--db-postgres)" : "var(--db-redis)"} size="xs" /><span className="ov-line-name">{d.app}</span><When at={d.at} bytes={d.bytes} now={now} /></div>)}
            {missing.map((d) => <div className="backup-line" key={`${d.app}:${d.engine}`}><BrandTile icon={d.engine === "db" ? "postgresql" : "redis"} color={d.engine === "db" ? "var(--db-postgres)" : "var(--db-redis)"} size="xs" /><span className="ov-line-name">{d.app}</span><span className="is-warn">{t("backups.never")}</span></div>)}
          </div>
        ) : null}
      </div> : null}
      <div className="kart-alt head-actions">
        {failure === "totp" ? <button type="button" className="btn btn-ghost" onClick={() => onLogin(profile.name)} data-testid={`backups-login-${profile.target}`}><LineIcon name="lock" />{t("fleet.sign_in", { name: profile.name })}</button>
          : <button type="button" className="btn btn-ghost" disabled={failure !== null} onClick={() => onOpen(profile.target)} data-testid={`backups-open-${profile.target}`}><LineIcon name="archive" />{t("backups.open")}</button>}
        {hasDatabases ? <button type="button" className="btn btn-ghost" onClick={onDatabases} data-testid={`backups-databases-${profile.target}`}><LineIcon name="database" />{t("nav.databases")}</button> : null}
      </div>
    </article>
  );
}

/** Bütün sunucuların ve uygulamaların yedekleri. Kadran'ın kendi yedeği sunucunun sayfasında alınır. */
export function FleetBackupsScreen({ profiles, revision, onOpen, onLogin, onDatabases, prepare }: Props) {
  const t = useT();
  const { data, loading, reload } = useFleetBackups(profiles, String(revision));
  const [refreshes, setRefreshes] = useState(0);
  return (
    <div className="screen" data-testid="screen-fleet-backups">
      <PageHead icon="archive" title={t("nav.backups")} note={t("backups.fleet_subtitle")}>
        <div className="head-actions">
          <RefreshButton disabled={loading} onClick={() => { setRefreshes(refreshes + 1); void reload(); }} testId="backups-refresh" />
        </div>
      </PageHead>
      {loading ? <p className="meta" role="status">{t("resource.loading")}</p> : profiles.length === 0 ? <p className="meta">{t("settings.no_servers")}</p>
        : <div className="izgara">{data?.map((server) => <ServerCard key={server.profile.target} server={server} onOpen={onOpen} onLogin={onLogin} onDatabases={onDatabases} />)}</div>}
      {profiles.length > 0 ? <AppBackups profiles={profiles} revision={`${revision} ${refreshes}`} prepare={prepare} /> : null}
    </div>
  );
}
