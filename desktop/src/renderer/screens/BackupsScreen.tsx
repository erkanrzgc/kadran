import { useCallback, useState } from "react";

import { bridge } from "../bridge.ts";
import { EmptyState } from "../components/EmptyState.tsx";
import { RefreshButton } from "../components/RefreshButton.tsx";
import { useManagementOperation } from "../hooks/useManagementOperation.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { formatUnix, humanBytes } from "../lib/format.ts";
import type { BackupCreatePayload } from "../lib/types.ts";
import { LineIcon } from "../components/LineIcon.tsx";

export function BackupsScreen({ target }: { target: string | null }) {
  const t = useT();
  if (!target) return <EmptyState icon="archive" title={t("backups.title")} body={t("apps.connect_first")} />;
  return <BackupList target={target} />;
}

function BackupList({ target }: { target: string }) {
  const t = useT();
  const language = useLanguage();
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
  return <div className="screen" data-testid="screen-backups"><header className="stage-head resource-head"><div><h1 className="title">{t("backups.title")}</h1><p className="meta">{t("backups.subtitle")}</p></div><button type="button" className="btn btn-primary" disabled={operation.pending} onClick={() => void create()} data-testid="backup-create"><LineIcon name="archive" />{operation.pending ? t("operation.running") : t("backups.create")}</button></header>
    <p className="scope-banner" data-testid="backups-scope">{t("backups.volumes_excluded")}</p>
    {operation.notice ? <p className="scope-note" role="status" data-testid="operation-notice">{operation.notice}</p> : null}
    {operation.error ? <p className="operation-message is-bad" role="alert" data-testid="backup-error">{operation.error}</p> : null}
    {created?.backup ? <section className="panel" role="status" data-testid="backup-result"><div className="well"><p className="is-ok" style={{ margin: 0 }}>{t("backups.created")}</p><p className="mono operation-message">{created.backup.path}</p>{created.volumes_excluded ? <p className="scope-note">{t("backups.volumes_excluded")}</p> : null}</div></section> : null}
    <section className="panel"><div className="panel-head"><h2 className="section-title">{t("backups.saved")}</h2><RefreshButton disabled={query.loading || operation.pending} onClick={() => void query.reload()} testId="backup-refresh" /></div>
      <div className="well">{query.loading ? <p className="meta" role="status">{t("resource.loading")}</p> : null}{query.error ? <p className="operation-message is-bad" role="alert">{query.error}</p> : null}{query.data ? <p className="scope-note">{t("backups.retention", { count: query.data.keep })}</p> : null}{query.data?.backups.length === 0 ? <p className="meta">{t("backups.empty")}</p> : null}
      <div className="backup-list">{query.data?.backups.map((backup) => <article className="backup-row" key={backup.path} data-testid="backup-row"><p className="mono operation-message">{backup.path}</p><div className="resource-card-foot"><span>{formatUnix(backup.taken_unix, language)}</span><span>{humanBytes(backup.bytes)}</span></div></article>)}</div></div>
    </section><p className="scope-note">{t("backups.restore_help")}</p></div>;
}
