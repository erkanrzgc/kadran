import { useCallback, useEffect, useRef, useState } from "react";

import { bridge, type VynkState } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { VYNK } from "../lib/catalog.ts";
import { errorText } from "../lib/errors.ts";
import { vynkErrorText } from "../lib/vynk.ts";
import { useToast } from "../toast/ToastProvider.tsx";
import { LineIcon } from "./LineIcon.tsx";
import { StoreLogo } from "./StoreLogo.tsx";

const TONE = { running: "ok", stopped: "muted", unknown: "muted", missing: "warn" } as const satisfies Record<VynkState, string>;

/** Vynk: sunucuya değil bu bilgisayara kurulan parola yöneticisi (K-207). Kasası Kadran'dan hiç geçmez. */
export function VynkDialog({ onClose }: { onClose: () => void }) {
  const t = useT();
  const toast = useToast();
  const dialog = useRef<HTMLDialogElement>(null);
  const [state, setState] = useState<VynkState | null>(null);
  const [busy, setBusy] = useState(false);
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
  const read = useCallback(() => bridge.vynkState().then(setState, () => setState("unknown")), []);
  useEffect(() => void read(), [read]);
  const act = async (work: () => Promise<void>) => {
    setBusy(true);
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
  return (
    <dialog ref={dialog} className="operation-dialog store-dialog" aria-labelledby="vynk-dialog-title" onCancel={(e) => { e.preventDefault(); onClose(); }} data-testid="vynk-dialog">
      <form noValidate onSubmit={(e) => e.preventDefault()}>
        <header className="store-head">
          <StoreLogo app={VYNK} />
          <div><h2 id="vynk-dialog-title" className="title">{VYNK.name}</h2><p className="meta">{t("vynk.about")}</p></div>
          <button type="button" className="btn btn-ghost" onClick={() => void site()} data-testid="vynk-site"><LineIcon name="globe" />{t("store.site")}</button>
        </header>
        <p className="store-login" role="status" data-testid="vynk-state" data-state={state ?? "loading"}>
          {state === null ? t("resource.loading") : <><span className={`dot is-${TONE[state]}`} aria-hidden="true" /><span>{t(`vynk.state.${state}`)}</span></>}
        </p>
        <p className="store-login"><LineIcon name="lock" size={16} /><span>{t("vynk.local")}</span></p>
        {error ? <p className="operation-message is-bad" role="alert" data-testid="vynk-dialog-error">{error}</p> : null}
        <div className="form-actions">
          <button type="button" className="btn btn-ghost" onClick={onClose} data-testid="vynk-cancel">{t("window.close")}</button>
          {state === "running" ? <button type="button" className="btn btn-ghost" disabled={busy} onClick={() => void act(bridge.vynkStop)} data-testid="vynk-stop"><LineIcon name="lock" />{t("vynk.stop")}</button> : null}
          {state === null || state === "missing" ? null : <button type="button" className="btn btn-primary" disabled={busy} onClick={() => void act(bridge.vynkOpen)} data-testid="vynk-start"><LineIcon name="play" />{t(busy ? "operation.running" : "vynk.open")}</button>}
        </div>
      </form>
    </dialog>
  );
}
