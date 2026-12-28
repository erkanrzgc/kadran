import { useCallback, useEffect, useRef, useState } from "react";
import { bridge } from "../bridge.ts";
import { useManagementQuery } from "../hooks/useManagementQuery.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { backupDate, databaseLine, engines, type Action, type AppRow, type Backup, type Engine, type Prepare } from "../lib/databases.ts";
import { humanBytes } from "../lib/format.ts";
import { createSingleFlight } from "../lib/single-flight.ts";
import { BrandTile } from "./BrandTile.tsx";

type Command = (action: Action, name?: string) => void;


function BackupLabel({ backup }: { backup: Backup }) {
  const language = useLanguage();
  return <span>{backupDate(backup.name).toLocaleString(language)} · {humanBytes(backup.size)}</span>;
}

function Backups({ app: { target, id }, engine, command }: { app: AppRow; engine: Engine; command: Command }) {
  const t = useT();
  const [flight] = useState(() => createSingleFlight<{ backups: Backup[] }>());
  const load = useCallback(() => flight(JSON.stringify([target, id, engine]), () => bridge.databaseBackups(target, id, engine)), [target, id, engine, flight]);
  const { data, loading, error } = useManagementQuery(load);
  if (loading || error) return <p role="status" className="meta">{error || t("resource.loading")}</p>;
  if (!data?.backups.length) return <p className="meta">{t("db.none")}</p>;
  return data.backups.map((backup) => (
    <div className="db-row" key={backup.name}>
      <BackupLabel backup={backup} />
      <button className="btn btn-ghost" data-testid="db-restore" onClick={() => command("restore", backup.name)}>{t("db.restore")}</button>
    </div>
  ));
}

function More({ command }: { command: Command }) {
  const t = useT();
  const trigger = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  const close = () => { setOpen(false); trigger.current?.focus(); };
  return (
    <div className="db-more" onBlur={(e) => { if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false); }}
      onKeyDown={(e) => { if (open && e.key === "Escape") { e.preventDefault(); close(); } }}>
      <button ref={trigger} className="btn btn-ghost" aria-expanded={open} onClick={() => setOpen(!open)}>{t("db.more")}</button>
      {open && <div className="db-menu">
        {(["upgrade", "delete"] as const).map((action) => (
          <button className="btn btn-ghost" key={action} onClick={() => { close(); command(action); }}>{t(`db.${action}`)}</button>
        ))}
      </div>}
    </div>
  );
}

export function DatabaseCard({ app, engine, prepare }: { app: AppRow; engine: Engine; prepare: Prepare }) {
  const t = useT();
  const [expanded, setExpanded] = useState(false);
  const { state, last, memory } = app[engine];
  const command: Command = (action, name) => prepare(app.server, databaseLine(engine, action, app.id, name));
  return (
    <article className="kart db-card" data-testid={`db-${app.target}-${app.id}-${engine}`}>
      <div className="kart-bas">
        <BrandTile icon={engine === "db" ? "postgresql" : "redis"} color={`var(--db-${engine === "db" ? "postgres" : "redis"})`} ink="var(--db-ink)" />
        <div className="kart-kim">
          <div className="kart-ad"><span>{app.id}</span><span className={state === "running" ? "live-dot is-on" : "live-dot db-warn"} /></div>
          <span className="sag-ad">{t(`db.${engine}`)} · {app.server}</span>
        </div>
      </div>
      <p className="meta">{t(`db.${state}`)}</p>
      <div className="db-row"><span className="meta">{t("db.last")}</span>{last ? <BackupLabel backup={last} /> : t("db.none")}</div>
      <div className="db-row"><span className="meta">{t("db.memory")}</span>{humanBytes(memory)}</div>
      <div className="kart-alt head-actions">
        {state === "creating" || state === "deleting" ?
          <button className="btn btn-ghost" onClick={() => command(state === "creating" ? "create" : "delete")}>{t(`db.resume_${state}`)}</button>
          : <>
            {state === "running" && <button className="btn btn-ghost" onClick={() => command("backup")}>{t("db.backup")}</button>}
            <button className="btn btn-ghost" data-testid="db-backups" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>{t("db.backups")}</button>
            <More command={command} />
          </>}
      </div>
      {expanded && <Backups app={app} engine={engine} command={command} />}
    </article>
  );
}

export function DatabaseDialog({ apps, prepare, close }: { apps: AppRow[]; prepare: Prepare; close: () => void }) {
  const t = useT();
  const dialog = useRef<HTMLDialogElement>(null);
  const [target, setTarget] = useState(apps[0]!.target);
  const [id, setId] = useState("");
  const [kind, setKind] = useState("");
  const servers = new Map(apps.map((a) => [a.target, a.server]));
  const choices = apps.filter((a) => a.target === target);
  const app = choices.find((a) => a.id === id) ?? choices[0]!;
  const available = engines.filter((engine) => app[engine].state === "absent");
  const engine = available.find((e) => e === kind) ?? available[0]!;
  useEffect(() => {
    const el = dialog.current;
    el?.showModal();
    return () => el?.close();
  }, []);
  return (
    <dialog className="operation-dialog" ref={dialog} aria-labelledby="db-title" onCancel={close}>
      <form onSubmit={(e) => { e.preventDefault(); close(); prepare(app.server, databaseLine(engine, "create", app.id)); }}>
        <h2 className="title" id="db-title">{t("db.new")}</h2>
        <label className="form-field">{t("fleet.col_server")}
          <select className="field" value={target} onChange={(e) => { setTarget(e.target.value); setId(""); setKind(""); }}>
            {[...servers].map(([key, name]) => <option value={key} key={key}>{name}</option>)}
          </select>
        </label>
        <label className="form-field">{t("fleet.col_app")}
          <select className="field" value={app.id} onChange={(e) => { setId(e.target.value); setKind(""); }}>
            {choices.map((a) => <option key={a.id}>{a.id}</option>)}
          </select>
        </label>
        <label className="form-field">{t("db.engine")}
          <select className="field" value={engine} onChange={(e) => setKind(e.target.value)}>
            {available.map((e) => <option value={e} key={e}>{t(`db.${e}`)}</option>)}
          </select>
        </label>
        <p className="meta">{t("db.hint")}</p>
        <div className="form-actions">
          <button type="button" className="btn btn-ghost" onClick={close}>{t("action.cancel")}</button>
          <button type="submit" className="btn btn-primary">{t("db.prepare")}</button>
        </div>
      </form>
    </dialog>
  );
}
