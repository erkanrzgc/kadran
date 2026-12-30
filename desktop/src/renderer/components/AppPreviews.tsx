import { useEffect, useRef, useState } from "react";
import { useT } from "../i18n/I18nProvider.tsx";
import type { Row } from "../lib/applications.ts";
import { domainOf } from "../lib/catalog.ts";
import { missingEnv, previewLine, previewsOffLine, validPattern } from "../lib/previews.ts";
import type { AppSpec } from "../lib/types.ts";
import { LineIcon } from "./LineIcon.tsx";
import { ReleaseState } from "./ReleaseState.tsx";

const EXAMPLES = { branches: "feature/*", domain: "preview.example.com" };

interface Props {
  spec: AppSpec;
  prepare: (line: string) => void;
}

function PreviewDialog({ spec, prepare, close }: Props & { close: () => void }) {
  const t = useT();
  const dialog = useRef<HTMLDialogElement>(null);
  const [pattern, setPattern] = useState(spec.previews?.branches ?? "*");
  const [address, setAddress] = useState(spec.previews?.domain ?? "");
  const domain = address.trim() === "" ? "" : domainOf(address);
  useEffect(() => {
    const el = dialog.current;
    el?.showModal();
    return () => el?.close();
  }, []);
  return (
    <dialog className="operation-dialog" ref={dialog} aria-labelledby="previews-title" onCancel={close}>
      <form onSubmit={(e) => { e.preventDefault(); if (domain === null) return; close(); prepare(previewLine(spec.app_id, pattern.trim(), domain)); }}>
        <h2 className="title" id="previews-title">{t("previews.title")}</h2>
        <label className="form-field">{t("previews.branches")}
          <input className="field mono" data-testid="previews-pattern" value={pattern} spellCheck={false} autoComplete="off" placeholder={EXAMPLES.branches} onChange={(e) => setPattern(e.target.value)} />
        </label>
        <p className="meta">{t("previews.branches_help", { branch: spec.git_branch })}</p>
        <label className="form-field">{t("previews.domain")}
          <input className="field mono" data-testid="previews-domain" value={address} spellCheck={false} autoComplete="off" placeholder={EXAMPLES.domain} aria-invalid={domain === null} onChange={(e) => setAddress(e.target.value)} />
        </label>
        <p className="meta" role={domain === null ? "alert" : undefined}>{domain === null ? t("store.address_invalid") : domain ? t("previews.domain_help", { domain }) : t("previews.free")}</p>
        <p className="meta">{t("previews.empty_start")}</p>
        <div className="form-actions">
          <button type="button" className="btn btn-ghost" onClick={close} data-testid="previews-cancel">{t("action.cancel")}</button>
          <button type="submit" className="btn btn-primary" disabled={domain === null || !validPattern(pattern.trim())} data-testid="previews-prepare"><LineIcon name="terminal" />{t("db.prepare")}</button>
        </div>
      </form>
    </dialog>
  );
}

/** Dal önizlemeleri (K-202): ayar, açık önizlemeler ve onlara verilmeyen değişkenler. */
export function AppPreviews({ spec, prepare, rows, onOpen }: Props & { rows: readonly Row[]; onOpen: (row: Row) => void }) {
  const t = useT();
  const [editing, setEditing] = useState(false);
  const on = spec.previews;
  const missing = on ? missingEnv(spec) : [];
  return (
    <section className="panel" data-testid="app-previews">
      <div className="panel-head">
        <h2 className="section-title"><LineIcon name="branch" />{t("previews.title")}</h2>
        {on && <div className="panel-actions">
          <button type="button" className="btn btn-ghost" data-testid="previews-off" onClick={() => prepare(previewsOffLine(spec.app_id))}><LineIcon name="terminal" />{t("previews.off")}</button>
        </div>}
      </div>
      <div className="well app-lines">
        <div className="app-line">
          <div>{on ? <><code className="mono" dir="auto">{on.branches}</code><span className="meta">*.{on.domain}</span></> : <span className="meta">{t("previews.none")}</span>}</div>
          <button type="button" className="btn btn-ghost" data-testid="previews-edit" onClick={() => setEditing(true)}><LineIcon name={on ? "edit" : "plus"} />{t(on ? "jobs.change" : "previews.on")}</button>
        </div>
        {rows.map((row) => <div className="app-line" key={row.key} data-testid="preview-row">
          <div><strong className="mono" dir="auto">{row.app?.branch}</strong><span className="meta">{row.domain}</span></div>
          {row.asleep ? <span className="badge is-muted">{t("sites.asleep")}</span> : row.last && <ReleaseState state={row.last.state} />}
          <button type="button" className="btn btn-ghost" data-testid="preview-open" aria-label={`${t("previews.show")}: ${row.app?.branch}`} onClick={() => onOpen(row)}><LineIcon name="next" />{t("previews.show")}</button>
        </div>)}
        {on && rows.length === 0 && <p className="meta">{t("previews.waiting")}</p>}
        {missing.length > 0 && <p className="meta" data-testid="previews-missing">{t("previews.missing", { names: missing.join(", ") })}</p>}
      </div>
      {editing && <PreviewDialog spec={spec} prepare={prepare} close={() => setEditing(false)} />}
    </section>
  );
}
