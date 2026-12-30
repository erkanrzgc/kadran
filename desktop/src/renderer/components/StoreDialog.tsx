import { useEffect, useRef, useState } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { APP_NAME, AUTO_DOMAIN, domainOf, fitOf, installLine, sizeText, type CatalogApp } from "../lib/catalog.ts";
import { errorText } from "../lib/errors.ts";
import type { FleetCard } from "../lib/fleet.ts";
import { humanBytes } from "../lib/format.ts";
import { useToast } from "../toast/ToastProvider.tsx";
import { LineIcon } from "./LineIcon.tsx";
import { StoreLogo } from "./StoreLogo.tsx";

interface Props {
  app: CatalogApp;
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  prepare: (name: string, line: string) => void;
  onServers: () => void;
  onClose: () => void;
}

/** Bir hazır uygulamanın ayrıntısı ve kurulum formu. */
export function StoreDialog({ app, profiles, cards, prepare, onServers, onClose }: Props) {
  const t = useT();
  const lang = useLanguage();
  const toast = useToast();
  const dialog = useRef<HTMLDialogElement>(null);
  const first = useRef<HTMLInputElement>(null);
  const [target, setTarget] = useState(() => (cards.find((card) => fitOf(app, card) === "fits") ?? cards[0])?.profile.target ?? profiles[0]?.target ?? "");
  const [address, setAddress] = useState("");
  const [free, setFree] = useState(false);
  const [name, setName] = useState(app.id);
  const [tried, setTried] = useState(false);
  useEffect(() => {
    const el = dialog.current;
    const previous = document.activeElement;
    el?.showModal();
    first.current?.focus();
    return () => {
      el?.close();
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, []);
  const server = profiles.find((p) => p.target === target);
  const card = cards.find((c) => c.profile.target === target);
  const host = card?.status?.host;
  const fit = fitOf(app, card);
  const domain = free ? AUTO_DOMAIN : domainOf(address);
  const taken = card?.apps?.apps.some((row) => row.spec.app_id === name) ?? false;
  const nameError = !APP_NAME.test(name) ? "store.name_invalid" : taken ? "store.name_taken" : null;
  const submit = () => {
    if (!server) return onServers();
    setTried(true);
    if (!domain || nameError) return;
    prepare(server.name, installLine(app, domain, name));
    onClose();
  };
  const facts: [string, string][] = [
    [t("store.memory"), sizeText(app.memory_mb)],
    [t("store.download"), sizeText(app.download_mb)],
    [t("store.database"), [...app.needs.map((need) => t(`store.need.${need}`)), ...app.parts].join(", ") || t("store.database_none")],
    [t("store.version"), app.version || "—"],
  ];
  return (
    <dialog ref={dialog} className="operation-dialog store-dialog" aria-labelledby="store-dialog-title" onCancel={(e) => { e.preventDefault(); onClose(); }} data-testid="store-dialog">
      <form noValidate onSubmit={(e) => { e.preventDefault(); submit(); }}>
        <header className="store-head">
          <StoreLogo app={app} />
          <div><h2 id="store-dialog-title" className="title">{app.name}</h2><p className="meta">{app.about[lang]}</p></div>
          <button type="button" className="btn btn-ghost" onClick={() => bridge.openCatalogSite(app.id).catch((err: unknown) => toast("toast.open_failed", { error: errorText(err) }))} data-testid="store-site"><LineIcon name="globe" />{t("store.site")}</button>
        </header>
        <dl className="store-table">{facts.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
        <p className="store-login"><LineIcon name="lock" size={16} /><span>{t(`store.login.${app.login}`)}</span></p>
        {profiles.length === 0 ? (
          <p className="fleet-note">{t("store.no_server")}</p>
        ) : <>
          <label className="form-field">{t("store.server")}
            <select className="sel" value={target} onChange={(e) => setTarget(e.target.value)} data-testid="store-server">
              {profiles.map((p) => <option key={p.target} value={p.target}>{p.name}</option>)}
            </select>
          </label>
          <p className="store-fit" data-level={fit === "fits" ? "ok" : fit === "unknown" ? "muted" : "bad"} role="status" data-testid="store-fit">
            {t(`store.fit.${fit}`, { memory: humanBytes(host?.memory_available_bytes ?? 0), disk: humanBytes(host?.disk_available_bytes ?? 0), need: sizeText(fit === "disk" ? app.disk_mb : app.memory_mb) })}
          </p>
          <label className="form-field">{t("store.address")}
            <input ref={first} className="field mono" value={free ? "" : address} disabled={free} placeholder={free ? t("store.free_name") : `${app.id}.example.com`} autoComplete="off" spellCheck={false} aria-invalid={tried && !domain} onChange={(e) => setAddress(e.target.value)} data-testid="store-address" />
            <span className="meta">{t(free ? "store.free_hint" : tried && !domain ? "store.address_invalid" : "store.address_hint")}</span>
          </label>
          <label className="store-free"><input type="checkbox" checked={free} onChange={(e) => setFree(e.target.checked)} data-testid="store-free" />{t("store.free")}</label>
          <label className="form-field">{t("store.name")}
            <input className="field mono" value={name} autoComplete="off" spellCheck={false} aria-invalid={nameError !== null} onChange={(e) => setName(e.target.value)} data-testid="store-name" />
            {nameError ? <span className="meta">{t(nameError)}</span> : null}
          </label>
        </>}
        <div className="form-actions">
          <button type="button" className="btn btn-ghost" onClick={onClose} data-testid="store-cancel">{t("action.cancel")}</button>
          <button type="submit" className="btn btn-primary" disabled={fit === "arch"} data-testid="store-install"><LineIcon name={server ? "play" : "server"} />{t(server ? "store.install" : "nav.servers")}</button>
        </div>
      </form>
    </dialog>
  );
}
