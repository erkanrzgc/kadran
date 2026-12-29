import { useEffect, useRef, useState } from "react";

import { useT } from "../i18n/I18nProvider.tsx";
import { fromStore } from "../lib/applications.ts";
import { confirmationMatches } from "../lib/management.ts";
import { LineIcon } from "./LineIcon.tsx";

export type AppAction = "deploy" | "rollback" | "delete";

export function OperationDialog({ action, appId, branch, repository, image, pending, error, onConfirm, onClose }: { action: AppAction; appId: string; branch: string; repository: string; /** Hazır imajın adı: dal sorulmaz. */ image?: string; pending: boolean; error: string | null; onConfirm: (ref: string, confirmation: string) => void; onClose: () => void }) {
  const t = useT();
  const dialog = useRef<HTMLDialogElement>(null);
  const confirmationInput = useRef<HTMLInputElement>(null);
  const [confirmation, setConfirmation] = useState("");
  const [ref, setRef] = useState(branch || "main");
  // Mağaza uygulamasında dal sorulmaz: dalın ucu, çalışandan başka bir sürüm olabilir.
  const store = !image && fromStore(repository, branch);
  const fixed = store || Boolean(image);
  useEffect(() => {
    const el = dialog.current;
    const previous = document.activeElement;
    el?.showModal();
    confirmationInput.current?.focus();
    return () => { el?.close(); if (previous instanceof HTMLElement && previous.isConnected) previous.focus(); };
  }, []);
  return (
    <dialog ref={dialog} className="operation-dialog" aria-labelledby="operation-title" onCancel={(event) => { event.preventDefault(); if (!pending) onClose(); }} data-testid="operation-dialog">
      <form onSubmit={(event) => { event.preventDefault(); if (!pending && confirmationMatches(appId, confirmation) && (action !== "deploy" || fixed || ref.trim())) onConfirm(fixed ? "" : ref.trim(), confirmation); }}>
        <p className="eyebrow">{t("operation.review")}</p>
        <h2 id="operation-title" className="title">{t(`operation.${action}_title`, { app: appId })}</h2>
        <p className="meta">{t(`operation.${action}_body`)}</p>
        {action === "deploy" && image ? <p className="meta">{t("operation.deploy_image")} <span className="mono" data-testid="deploy-image">{image}</span></p> : action === "deploy" && store ? <p className="meta" data-testid="deploy-store">{t("operation.deploy_store")}</p> : action === "deploy" ? <label className="form-field">{t("operation.ref")}<input className="field mono" value={ref} disabled={pending} onChange={(event) => setRef(event.target.value)} data-testid="deploy-ref" /></label> : null}
        <label className="form-field">{t("operation.confirm_name", { app: appId })}<input ref={confirmationInput} className="field mono" autoComplete="off" value={confirmation} disabled={pending} onChange={(event) => setConfirmation(event.target.value)} data-testid="operation-confirmation" /></label>
        {error ? <p className="operation-message is-bad" role="alert" data-testid="operation-error">{error}</p> : null}
        <p className="meta" role="status">{pending ? t("operation.running") : t("operation.review_hint")}</p>
        <div className="form-actions">
          <button className="btn btn-ghost" type="button" disabled={pending} onClick={onClose} data-testid="operation-cancel">{t("action.cancel")}</button>
          <button className={action === "delete" ? "btn btn-danger" : "btn btn-primary"} type="submit" disabled={pending || !confirmationMatches(appId, confirmation) || (action === "deploy" && !fixed && !ref.trim())} data-testid="operation-submit"><LineIcon name={action === "delete" ? "trash" : action} />{pending ? t("operation.running") : t(`action.${action}`)}</button>
        </div>
      </form>
    </dialog>
  );
}
