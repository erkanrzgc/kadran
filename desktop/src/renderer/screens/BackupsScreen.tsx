import { useCallback, useState } from "react";

import { bridge } from "../bridge.ts";
import { EmptyState } from "../components/EmptyState.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { useConsoleCommand } from "../hooks/useConsoleCommand.ts";
import { useManagementOperation } from "../hooks/useManagementOperation.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { backupRestoreLine } from "../lib/app-jobs.ts";
import { formatUnix, humanBytes } from "../lib/format.ts";
import type { BackupCreatePayload } from "../lib/types.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { HeadActions } from "../components/HeadActions.tsx";
import { Panel } from "../components/Panel.tsx";

export function BackupsScreen({ target }: { target: string | null }) {
  const t = useT();
  if (!target) return <EmptyState icon="archive" title={t("backups.title")} body={t("apps.connect_first")} />;
  return <BackupList target={target} />;
}

function BackupList({ target }: { target: string }) {
  const t = useT();
  const language = useLanguage();
  const toConsole = useConsoleCommand();
  const load = useCallback(() => bridge.backupsList(target), [target]);
  const query = useManagementQuery(load);
  const operation = useManagementOperation();
  const [created, setCreated] = useState<BackupCreatePayload | null>(null);
  const create = async () => {
    setCreated(null);
    const result = await operation.run(() => bridge.backupCreate(target), undefined, "backup create");
    if (!result) return;
    setCreated(result);
    await query.reload();
  };
  return <div className="screen" data-testid="screen-backups"><HeadActions><RefreshButton disabled={query.loading || operation.pending} onClick={() => void query.reload()} testId="backup-refresh" /><button type="button" className="btn btn-primary" disabled={operation.pending} onClick={() => void create()} data-testid="backup-create"><LineIcon name="archive" />{operation.pending ? t("operation.running") : t("backups.create")}</button></HeadActions>
    <p className="scope-banner" data-testid="backups-scope">{t("backups.volumes_excluded")}</p>
    {operation.notice ? <p className="scope-note" role="status" data-testid="operation-notice">{operation.notice}</p> : null}
    {operation.error ? <p className="operation-message is-bad" role="alert" data-testid="backup-error">{operation.error}</p> : null}
    {created?.backup ? <section className="panel" role="status" data-testid="backup-result"><div className="well"><p className="is-ok" style={{ margin: 0 }}>{t("backups.created")}</p><p className="mono operation-message">{created.backup.path}</p>{created.volumes_excluded ? <p className="scope-note">{t("backups.volumes_excluded")}</p> : null}</div></section> : null}
    <Panel icon="archive" title={t("backups.saved")} note={t("backups.subtitle")}>
      {query.loading ? <p className="meta" role="status">{t("resource.loading")}</p> : null}{query.error ? <p className="operation-message is-bad" role="alert">{query.error}</p> : null}{query.data ? <p className="scope-note">{t("backups.retention", { count: query.data.keep })}</p> : null}{query.data?.backups.length === 0 ? <p className="meta">{t("backups.empty")}</p> : null}
      <div className="backup-list">{query.data?.backups.map((backup) => { const restore = backupRestoreLine(backup.path); return <article className="backup-row" key={backup.path} data-testid="backup-row"><p className="mono operation-message">{backup.path}</p><div className="resource-card-foot"><span>{formatUnix(backup.taken_unix, language)}</span><span>{humanBytes(backup.bytes)}</span>
        {restore ? <button type="button" className="btn btn-ghost" onClick={() => toConsole(restore)} data-testid="backup-restore"><LineIcon name="rollback" />{t("backups.restore")}</button> : null}</div></article>; })}</div>
    </Panel><p className="scope-note">{t("backups.restore_help")}</p></div>;
}
