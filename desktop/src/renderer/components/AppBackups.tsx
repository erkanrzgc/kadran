import { useMemo, useState } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { useInventory } from "../hooks/useInventory.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { BACKUP_KINDS, backupLine, nightlyLine, restoreLine, type AppBackup, type AppBackupRow, type AppBackups as Answer } from "../lib/app-backups.ts";
import { backupDate, type Prepare } from "../lib/databases.ts";
import { errorText } from "../lib/errors.ts";
import { classifyFailure } from "../lib/fleet.ts";
import { humanBytes } from "../lib/format.ts";
import { initial } from "../lib/site-icon.ts";
import { AppIcon } from "./AppIcon.tsx";
import { LineIcon } from "./LineIcon.tsx";

interface ServerAnswer { profile: Profile; answer: Answer | null; reason: "totp" | "unreachable" | null }

async function readServer(profile: Profile): Promise<ServerAnswer> {
  try {
    return { profile, answer: await bridge.appBackups(profile.target), reason: null };
  } catch (err) {
    return { profile, answer: null, reason: classifyFailure(errorText(err)) };
  }
}

function BackupText({ backup }: { backup: AppBackup }) {
  const t = useT();
  const language = useLanguage();
  const kind = BACKUP_KINDS.find((k) => k === backup.kind);
  const parts = [humanBytes(backup.size), kind ? t(`appbackups.kind.${kind}`) : "", backup.postgres ? t("db.db") : "", backup.redis ? t("db.redis") : ""];
  return <span>{backupDate(backup.name).toLocaleString(language)}<span className="meta"> · {parts.filter(Boolean).join(" · ")}</span></span>;
}

function Card({ profile, app, prepare }: { profile: Profile; app: AppBackupRow; prepare: Prepare }) {
  const t = useT();
  const { rows } = useInventory();
  const [open, setOpen] = useState(false);
  const row = rows.find((r) => r.profile?.target === profile.target && r.name === app.id);
  const send = (line: string) => prepare(profile.name, line);
  const last = app.backups[0];
  return (
    <article className="kart db-card" data-testid={`appbackup-${profile.target}-${app.id}`}>
      <div className="kart-bas">
        {row ? <AppIcon row={row} /> : <span className="app-icon" data-icon="letter" aria-hidden="true">{initial(app.id)}</span>}
        <span className="kart-kim"><span className="kart-ad"><span>{app.id}</span></span><span className="sag-ad">{profile.name}</span></span>
      </div>
      <div className="kart-ic">
        {app.state === "failed" ? <p className="is-warn">{t("appbackups.failed")}</p>
          : <div className="db-row"><span className="meta">{t("db.last")}</span>{last ? <BackupText backup={last} /> : <span className="is-warn">{t("backups.never")}</span>}</div>}
        <div className="db-row"><span className="meta">{t("appbackups.nightly")}</span>
          <button type="button" className="btn btn-ghost" onClick={() => send(nightlyLine(app.id, !app.daily))} data-testid="appbackup-nightly">
            <LineIcon name="clock" />{t(app.daily ? "appbackups.nightly_off" : "appbackups.nightly_on")}</button></div>
      </div>
      <div className="kart-alt head-actions">
        <button type="button" className="btn btn-ghost" onClick={() => send(backupLine(app.id))} data-testid="appbackup-now"><LineIcon name="archive" />{t("appbackups.now")}</button>
        {app.backups.length > 0 ? <button type="button" className="btn btn-ghost" aria-expanded={open} onClick={() => setOpen(!open)} data-testid="appbackup-list"><LineIcon name="list" />{t("db.backups")}</button> : null}
      </div>
      {open ? <div className="kart-ic is-ek">
        {app.backups.map((backup) => <div className="db-row" key={backup.name}><BackupText backup={backup} />
          <button type="button" className="btn btn-ghost" onClick={() => send(restoreLine(app.id, backup.name))} data-testid="appbackup-restore"><LineIcon name="rollback" />{t("db.restore")}</button></div>)}
      </div> : null}
    </article>
  );
}

/** Uygulamaların disk yedekleri (K-197). Komutlar konsola yazılır; `revision` değişince yeniden okunur. */
export function AppBackups({ profiles, revision, prepare }: { profiles: readonly Profile[]; revision: string; prepare: Prepare }) {
  const t = useT();
  const key = JSON.stringify(profiles);
  const load = useMemo(() => () => Promise.all((JSON.parse(key) as Profile[]).map(readServer)), [key, revision]);
  const { data, loading } = useManagementQuery(load);
  // Giriş isteyen sunucuyu üstteki kart söyler.
  const failed = (data ?? []).filter(({ reason }) => reason === "unreachable");
  const old = (data ?? []).filter(({ answer }) => answer?.supported === false);
  const cards = (data ?? []).flatMap(({ profile, answer }) => (answer?.apps ?? []).map((app) => ({ profile, app })));
  const names = (list: ServerAnswer[]) => list.map(({ profile }) => profile.name).join(", ");
  const read = (data ?? []).some(({ answer }) => answer?.supported);
  return (
    <section className="services" data-testid="app-backups">
      <h2 className="section-title"><LineIcon name="layers" />{t("appbackups.title")}</h2>
      <p className="meta">{t("appbackups.about")}</p>
      {old.length > 0 ? <p className="fleet-note">{t("appbackups.old", { names: names(old) })}</p> : null}
      {failed.length > 0 ? <p className="fleet-note">{t("fleet.unread", { names: names(failed) })}</p> : null}
      {loading ? <p className="meta" role="status">{t("resource.loading")}</p>
        : cards.length > 0 ? <div className="izgara">{cards.map(({ profile, app }) => <Card key={`${profile.target} ${app.id}`} profile={profile} app={app} prepare={prepare} />)}</div>
          : read ? <p className="meta" data-testid="appbackups-empty">{t("appbackups.empty")}</p> : null}
    </section>
  );
}
