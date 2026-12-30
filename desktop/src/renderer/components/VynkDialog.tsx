import { useCallback, useEffect, useRef, useState } from "react";

import { bridge, type VynkState, type VynkStatus } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { VYNK } from "../lib/catalog.ts";
import { errorText } from "../lib/errors.ts";
import { vynkErrorText } from "../lib/vynk.ts";
import { useToast } from "../toast/ToastProvider.tsx";
import { LineIcon } from "./LineIcon.tsx";
import { StoreLogo } from "./StoreLogo.tsx";

/** Kurulum sürerken kart kapatılıp açılırsa durum bu aralıkla yenilenir. */
const POLL_MS = 1500;

const TONE = { running: "ok", stopped: "muted", unknown: "muted", missing: "warn" } as const satisfies Record<VynkState, string>;

/** Vynk: sunucuya değil bu bilgisayara kurulan parola yöneticisi (K-207). Kasası Kadran'dan hiç geçmez. */
export function VynkDialog({ onClose }: { onClose: () => void }) {
  const t = useT();
  const toast = useToast();
  const dialog = useRef<HTMLDialogElement>(null);
  const [status, setStatus] = useState<VynkStatus | null>(null);
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    const el = dialog.current;
    const previous = document.activeElement;
    el?.showModal();
    return () => {
      el?.close();
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, []);
  const read = useCallback(() => bridge.vynkStatus().then(setStatus, (err: unknown) => setError(vynkErrorText(t, err))), [t]);
  useEffect(() => void read(), [read]);
  const working = busy || status?.busy === true;
  useEffect(() => {
    if (busy || !status?.busy) return;
    const timer = setTimeout(() => void read(), POLL_MS);
    return () => clearTimeout(timer);
  }, [busy, status, read]);
  const act = async (work: () => Promise<void>) => {
    setBusy(true);
    setRemoving(false);
    setError(null);
    try {
      await work();
    } catch (err) {
      setError(vynkErrorText(t, err));
    }
    await read();
    setBusy(false);
  };
  const site = () => bridge.openCatalogSite(VYNK.id).catch((err: unknown) => toast("toast.open_failed", { error: errorText(err) }));
  const { state, managed, version, available, data } = status ?? {};
  const installed = status !== null && state !== "missing";
  const notes = status === null || working ? [] : [
    managed ? t("vynk.managed", { version: version ?? "", data: data ?? "" }) : installed ? t("vynk.own") : t(available ? "vynk.install_hint" : "vynk.no_install", { version: available ?? "" }),
    ...(managed && available ? [t("vynk.update_hint")] : []),
  ];
  return (
    <dialog ref={dialog} className="operation-dialog store-dialog" aria-labelledby="vynk-dialog-title" onCancel={(e) => { e.preventDefault(); onClose(); }} data-testid="vynk-dialog">
      <form noValidate onSubmit={(e) => e.preventDefault()}>
        <header className="store-head">
          <StoreLogo app={VYNK} />
          <div><h2 id="vynk-dialog-title" className="title">{VYNK.name}</h2><p className="meta">{t("vynk.about")}</p></div>
          <button type="button" className="btn btn-ghost" onClick={() => void site()} data-testid="vynk-site"><LineIcon name="globe" />{t("store.site")}</button>
        </header>
        <p className="store-login" role="status" data-testid="vynk-state" data-state={working ? "working" : state ?? "loading"}>
          {working ? t("vynk.working") : state === undefined ? t("resource.loading") : <><span className={`dot is-${TONE[state]}`} aria-hidden="true" /><span>{t(`vynk.state.${state}`)}</span></>}
        </p>
        {notes.map((note) => <p className="store-login vynk-note" key={note}><LineIcon name="info" size={16} /><span>{note}</span></p>)}
        <p className="store-login"><LineIcon name="lock" size={16} /><span>{t("vynk.local")}</span></p>
        {error ? <p className="operation-message is-bad" role="alert" data-testid="vynk-dialog-error">{error}</p> : null}
        {removing && managed && !working ? (
          <div className="store-update vynk-remove-ask" data-testid="vynk-remove-ask">
            <div><span>{t("vynk.remove_hint", { data: data ?? "" })}</span></div>
            <button type="button" className="btn btn-ghost" onClick={() => setRemoving(false)} data-testid="vynk-keep"><LineIcon name="lock" />{t("vynk.keep")}</button>
            <button type="button" className="btn btn-danger" onClick={() => void act(bridge.vynkRemove)} data-testid="vynk-remove-confirm"><LineIcon name="trash" />{t("vynk.remove_confirm")}</button>
          </div>
        ) : null}
        <div className="form-actions">
          {managed && !working && !removing ? <button type="button" className="btn btn-ghost vynk-remove" onClick={() => setRemoving(true)} data-testid="vynk-remove"><LineIcon name="trash" />{t("vynk.remove")}</button> : null}
          <button type="button" className="btn btn-ghost" onClick={onClose} data-testid="vynk-cancel">{t("window.close")}</button>
          {managed && available ? <button type="button" className="btn btn-ghost" disabled={working} onClick={() => void act(bridge.vynkUpdate)} data-testid="vynk-update"><LineIcon name="refresh" />{t("vynk.update", { version: available })}</button> : null}
          {state === "running" ? <button type="button" className="btn btn-ghost" disabled={working} onClick={() => void act(bridge.vynkStop)} data-testid="vynk-stop"><LineIcon name="lock" />{t("vynk.stop")}</button> : null}
          {installed ? <button type="button" className="btn btn-primary" disabled={working} onClick={() => void act(bridge.vynkOpen)} data-testid="vynk-start"><LineIcon name="play" />{t("vynk.open")}</button>
            : available ? <button type="button" className="btn btn-primary" disabled={working} onClick={() => void act(bridge.vynkInstall)} data-testid="vynk-install"><LineIcon name="play" />{t("vynk.install")}</button> : null}
        </div>
      </form>
    </dialog>
  );
}
