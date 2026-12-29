import { useEffect, useRef, useState } from "react";
import { useT } from "../i18n/I18nProvider.tsx";
import { deployCommandLine, filesLine, MAX_COMMAND, validCommand, type When } from "../lib/app-jobs.ts";
import type { AppSpec } from "../lib/types.ts";
import { LineIcon } from "./LineIcon.tsx";

interface Props {
  spec: AppSpec;
  prepare: (line: string) => void;
}

function CommandDialog({ spec, when, prepare, close }: Props & { when: When; close: () => void }) {
  const t = useT();
  const dialog = useRef<HTMLDialogElement>(null);
  const [command, setCommand] = useState((when === "pre" ? spec.pre_deploy : spec.post_deploy) ?? "");
  useEffect(() => {
    const el = dialog.current;
    el?.showModal();
    return () => el?.close();
  }, []);
  return (
    <dialog className="operation-dialog" ref={dialog} aria-labelledby="jobs-title" onCancel={close}>
      <form onSubmit={(e) => { e.preventDefault(); close(); prepare(deployCommandLine(spec.app_id, when, command)); }}>
        <h2 className="title" id="jobs-title">{t(`jobs.${when}`)}</h2>
        <label className="form-field">{t("jobs.command")}
          <input className="field mono" data-testid="jobs-input" value={command} maxLength={MAX_COMMAND} spellCheck={false} autoComplete="off"
            placeholder={when === "pre" ? "npm run migrate" : "npm run warm-cache"} onChange={(e) => setCommand(e.target.value)} />
        </label>
        <p className="meta">{t(`jobs.${when}_help`)}</p>
        <p className="meta">{t("jobs.runs_as")}{spec.volumes.length > 0 && ` ${t("jobs.no_disks")}`}</p>
        <div className="form-actions">
          <button type="button" className="btn btn-ghost" onClick={close} data-testid="jobs-cancel">{t("action.cancel")}</button>
          <button type="submit" className="btn btn-primary" disabled={!validCommand(command)} data-testid="jobs-prepare"><LineIcon name="terminal" />{t("db.prepare")}</button>
        </div>
      </form>
    </dialog>
  );
}

/** Dağıtımdan önce ve sonra çalışan komutlar (K-201). */
export function DeployCommands({ spec, prepare }: Props) {
  const t = useT();
  const [editing, setEditing] = useState<When | null>(null);
  return (
    <section className="panel" data-testid="deploy-commands">
      <div className="panel-head"><h2 className="section-title"><LineIcon name="terminal" />{t("jobs.title")}</h2></div>
      <div className="well app-lines">
        {(["pre", "post"] as const).map((when) => {
          const command = when === "pre" ? spec.pre_deploy : spec.post_deploy;
          return <div className="app-line" key={when}>
            <div><strong>{t(`jobs.${when}`)}</strong>
              {command ? <code className="mono" dir="auto">{command}</code> : <span className="meta">{t(`jobs.${when}_none`)}</span>}</div>
            <button type="button" className="btn btn-ghost" data-testid={`jobs-edit-${when}`} onClick={() => setEditing(when)}
              aria-label={`${t(command ? "jobs.change" : "jobs.add")}: ${t(`jobs.${when}`)}`}>
              <LineIcon name={command ? "edit" : "plus"} />{t(command ? "jobs.change" : "jobs.add")}</button>
            {command && <button type="button" className="icon-btn" data-testid={`jobs-remove-${when}`} title={t("jobs.remove")}
              aria-label={`${t("jobs.remove")}: ${t(`jobs.${when}`)}`} onClick={() => prepare(deployCommandLine(spec.app_id, when, ""))}>
              <LineIcon name="trash" /></button>}
          </div>;
        })}
      </div>
      {editing && <CommandDialog spec={spec} when={editing} prepare={prepare} close={() => setEditing(null)} />}
    </section>
  );
}

/** Canlı sürümün klasörleri; liste konsola yazılır (K-203). */
export function AppFolders({ spec, prepare }: Props) {
  const t = useT();
  const folders = [...spec.volumes.map((v) => ({ path: v.mount_path, name: t("folders.disk", { name: v.name }) })), { path: "/", name: t("folders.image") }];
  return (
    <section className="panel" data-testid="app-folders">
      <div className="panel-head"><h2 className="section-title"><LineIcon name="disk" />{t("folders.title")}</h2></div>
      <div className="well app-lines">
        {folders.map(({ path, name }) => <div className="app-line" key={path}>
          <div><code className="mono" dir="auto">{path}</code><span className="meta">{name}</span></div>
          <button type="button" className="btn btn-ghost" data-testid="folders-list" aria-label={`${t("folders.list")}: ${path}`}
            onClick={() => prepare(filesLine(spec.app_id, path))}><LineIcon name="list" />{t("folders.list")}</button>
        </div>)}
        <p className="meta">{t("folders.help")}</p>
      </div>
    </section>
  );
}
