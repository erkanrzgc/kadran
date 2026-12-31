import { useEffect, useRef, useState } from "react";

import { useT } from "../i18n/I18nProvider.tsx";
import { MAX_TEXT, MAX_TITLE, maintenanceLine, pageLine, pageOf, validPage, type PageKind } from "../lib/site-pages.ts";
import type { AppSpec, SitePages } from "../lib/types.ts";
import { LineIcon } from "./LineIcon.tsx";

interface Props {
  spec: AppSpec;
  prepare: (line: string) => void;
}

/** Sunucunun kendi sözleri (internal/deploy/pages.go); ziyaretçiye İngilizce gider. */
const DEFAULTS = { maintenance: { title: "Down for maintenance", text: "Please try again in a few minutes." }, error: { title: "", text: "" } };

function PageDialog({ id, pages, kind, prepare, close }: { id: string; pages: SitePages; kind: PageKind; prepare: (line: string) => void; close: () => void }) {
  const t = useT();
  const dialog = useRef<HTMLDialogElement>(null);
  const [page, setPage] = useState(() => pageOf(pages, kind));
  useEffect(() => {
    const el = dialog.current;
    el?.showModal();
    return () => el?.close();
  }, []);
  const seen = page.title === "" && page.text === "" ? DEFAULTS[kind] : page;
  return (
    <dialog className="operation-dialog" ref={dialog} aria-labelledby="pages-title" onCancel={close}>
      <form onSubmit={(e) => { e.preventDefault(); close(); prepare(pageLine(id, kind, page)); }}>
        <h2 className="title" id="pages-title">{t(`pages.${kind}`)}</h2>
        <label className="form-field">{t("pages.title_field")}
          <input className="field" data-testid="pages-title-input" value={page.title} maxLength={MAX_TITLE} autoComplete="off" placeholder={DEFAULTS[kind].title || "Something went wrong"} onChange={(e) => setPage({ ...page, title: e.target.value })} />
        </label>
        <label className="form-field">{t("pages.text_field")}
          <input className="field" data-testid="pages-text-input" value={page.text} maxLength={MAX_TEXT} autoComplete="off" placeholder={DEFAULTS[kind].text || "Please try again in a few minutes."} onChange={(e) => setPage({ ...page, text: e.target.value })} />
        </label>
        <p className="meta">{t(`pages.${kind}_empty`)}</p>
        <div className="visitor-view" role="img" aria-label={t("pages.preview")} data-testid="pages-preview">
          {seen.title ? <><strong>{seen.title}</strong><span>{seen.text}</span></> : <span>{t("pages.no_page")}</span>}
        </div>
        <div className="form-actions">
          <button type="button" className="btn btn-ghost" onClick={close} data-testid="pages-cancel">{t("action.cancel")}</button>
          <button type="submit" className="btn btn-primary" disabled={!validPage(page)} data-testid="pages-prepare"><LineIcon name="terminal" />{t("db.prepare")}</button>
        </div>
      </form>
    </dialog>
  );
}

/** Bakım modu ve uygulama yanıt vermeyince görünen sayfa (K-220). Komutlar konsola yazılır. */
export function AppPages({ spec, prepare }: Props) {
  const t = useT();
  const [editing, setEditing] = useState<PageKind | null>(null);
  const pages = spec.pages;
  const head = <div className="panel-head"><h2 className="section-title"><LineIcon name="settings" />{t("pages.title")}</h2></div>;
  if (!pages) return <section className="panel" data-testid="app-pages">{head}<div className="well"><p className="meta">{t("pages.old")}</p></div></section>;
  const edit = (kind: PageKind) => (
    <button type="button" className="btn btn-ghost" data-testid={`pages-edit-${kind}`} onClick={() => setEditing(kind)} aria-label={`${t("pages.edit")}: ${t(`pages.${kind}`)}`}>
      <LineIcon name="edit" />{t("pages.edit")}</button>
  );
  const shown = pageOf(pages, "maintenance").title || DEFAULTS.maintenance.title;
  return (
    <section className="panel" data-testid="app-pages" data-maintenance={pages.maintenance}>
      {head}
      <div className="well app-lines">
        <div className="app-line">
          <div><strong>{t("pages.maintenance")}</strong><span className={pages.maintenance ? "meta is-warn" : "meta"}>{t(pages.maintenance ? "pages.on" : "pages.off", { title: shown })}</span></div>
          {edit("maintenance")}
          <button type="button" role="switch" className="switch" aria-checked={pages.maintenance} aria-label={t("pages.maintenance")} onClick={() => prepare(maintenanceLine(spec.app_id, !pages.maintenance))} data-testid="maintenance-switch" />
        </div>
        <div className="app-line">
          <div><strong>{t("pages.error")}</strong><span className="meta">{pages.error_title || t("pages.error_none")}</span></div>
          {edit("error")}
        </div>
      </div>
      {editing ? <PageDialog id={spec.app_id} pages={pages} kind={editing} prepare={prepare} close={() => setEditing(null)} /> : null}
    </section>
  );
}
