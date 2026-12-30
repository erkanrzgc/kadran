import { useEffect, useMemo, useRef, useState } from "react";

import { bridge } from "../bridge.ts";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { searchText, sizeText } from "../lib/catalog.ts";
import type { Prepare } from "../lib/databases.ts";
import { errorText } from "../lib/errors.ts";
import type { FleetCard } from "../lib/fleet.ts";
import { addedServices, serviceApps, serviceLine, type AddedService, type ServiceInfo } from "../lib/services.ts";
import { LineIcon } from "./LineIcon.tsx";
import { StoreLogo } from "./StoreLogo.tsx";

interface Props {
  cards: readonly FleetCard[];
  prepare: Prepare;
}

function AddDialog({ service, cards, prepare, close }: Props & { service: ServiceInfo; close: () => void }) {
  const t = useT();
  const lang = useLanguage();
  const dialog = useRef<HTMLDialogElement>(null);
  const apps = serviceApps(cards, service.name);
  const [picked, setPicked] = useState("");
  const keyOf = (app: { target: string; id: string }) => `${app.target} ${app.id}`;
  const app = apps.find((a) => !a.blocked && keyOf(a) === picked) ?? apps.find((a) => !a.blocked);
  useEffect(() => {
    const el = dialog.current;
    el?.showModal();
    return () => el?.close();
  }, []);
  return (
    <dialog ref={dialog} className="operation-dialog store-dialog" aria-labelledby="service-title" onCancel={close} data-testid="service-dialog">
      <form onSubmit={(e) => { e.preventDefault(); if (!app) return; close(); prepare(app.server, serviceLine("add", app.id, service.name)); }}>
        <header className="store-head">
          <StoreLogo app={{ id: service.name, name: service.title }} />
          <div><h2 id="service-title" className="title">{service.title}</h2><p className="meta">{service.about[lang]}</p></div>
        </header>
        {app ? (
          <label className="form-field">{t("fleet.col_app")}
            <select className="sel" value={keyOf(app)} onChange={(e) => setPicked(e.target.value)} data-testid="service-app">
              {apps.map((a) => <option key={keyOf(a)} value={keyOf(a)} disabled={a.blocked !== null}>{a.id} · {a.server}{a.blocked ? ` (${t(`services.blocked.${a.blocked}`)})` : ""}</option>)}
            </select>
          </label>
        ) : <p className="fleet-note">{t(apps.length ? "services.no_free_app" : "services.no_app")}</p>}
        <p className="meta">{t("services.add_help", { memory: sizeText(service.memory_mb) })}{service.keeps_data ? ` ${t("services.keeps_data")}` : ""}</p>
        <div className="form-actions">
          <button type="button" className="btn btn-ghost" onClick={close} data-testid="service-cancel">{t("action.cancel")}</button>
          <button type="submit" className="btn btn-primary" disabled={!app} data-testid="service-prepare"><LineIcon name="terminal" />{t("db.prepare")}</button>
        </div>
      </form>
    </dialog>
  );
}

function Added({ rows, prepare }: { rows: readonly AddedService[]; prepare: Prepare }) {
  const t = useT();
  return <>
    <div className="service-list" data-testid="services-added">
      {rows.map(({ target, server, app, service }) => (
        <div className="service-row" key={`${target} ${app} ${service.name}`}>
          <StoreLogo app={{ id: service.name, name: service.title }} />
          <span className="store-name"><strong>{service.title}</strong><span className="meta">{app} · {server}</span></span>
          <button type="button" className="btn btn-ghost" onClick={() => prepare(server, serviceLine("remove", app, service.name))}
            aria-label={`${t("services.remove")}: ${service.title}, ${app}`} data-testid="service-remove"><LineIcon name="trash" />{t("services.remove")}</button>
        </div>
      ))}
    </div>
    <p className="meta">{t("services.remove_help")}</p>
  </>;
}

/** Hazır servisler (K-196): eklenmiş olanlar, arama ve eklenebilenler. Komut konsola yazılır. */
export function ReadyServices({ cards, prepare }: Props) {
  const t = useT();
  const lang = useLanguage();
  const [services, setServices] = useState<ServiceInfo[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [text, setText] = useState("");
  const [open, setOpen] = useState<ServiceInfo | null>(null);
  useEffect(() => {
    let alive = true;
    bridge.services().then((list) => { if (alive) setServices(list); }, (err: unknown) => { if (alive) setError(errorText(err)); });
    return () => { alive = false; };
  }, []);
  const added = useMemo(() => addedServices(cards, services), [cards, services]);
  const found = useMemo(() => services.filter((s) => searchText([s.name, s.title, s.about.en, s.about.tr], text)), [services, text]);
  return (
    <section className="services" data-testid="services">
      <h2 className="section-title"><LineIcon name="box" />{t("services.title")}</h2>
      <p className="meta">{t("services.about")}</p>
      {added.length > 0 ? <Added rows={added} prepare={prepare} /> : null}
      <label className="store-search"><LineIcon name="search" size={16} />
        <input type="search" className="field" value={text} placeholder={t("store.search")} aria-label={t("services.title")} onChange={(e) => setText(e.target.value)} data-testid="services-search" />
      </label>
      {error ? <p className="fleet-note" role="alert">{error}</p> : null}
      {services.length > 0 && found.length === 0 ? <p className="meta" role="status" data-testid="services-empty">{t("services.none")}</p> : null}
      <div className="store-grid">
        {found.map((service) => (
          <button type="button" className="store-app" key={service.name} onClick={() => setOpen(service)} data-testid="service-card" data-service={service.name}>
            <StoreLogo app={{ id: service.name, name: service.title }} />
            <span className="store-name"><strong>{service.title}</strong><span className="meta">{sizeText(service.memory_mb)}</span></span>
            <span className="store-about">{service.about[lang]}</span>
          </button>
        ))}
      </div>
      {open ? <AddDialog service={open} cards={cards} prepare={prepare} close={() => setOpen(null)} /> : null}
    </section>
  );
}
