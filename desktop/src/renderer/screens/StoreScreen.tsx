import { useEffect, useMemo, useRef, useState } from "react";

import { bridge, type Profile } from "../bridge.ts";
import { LineIcon } from "../components/LineIcon.tsx";
import { PageHead } from "../components/PageHead.tsx";
import { StoreDialog } from "../components/StoreDialog.tsx";
import { StoreLogo } from "../components/StoreLogo.tsx";
import { useLanguage, useT } from "../i18n/I18nProvider.tsx";
import { categoryCounts, searchCatalog, sizeText, type CatalogApp } from "../lib/catalog.ts";
import { errorText } from "../lib/errors.ts";
import type { FleetCard } from "../lib/fleet.ts";

interface Props {
  profiles: readonly Profile[];
  cards: readonly FleetCard[];
  prepare: (name: string, line: string) => void;
  onApps: () => void;
  onServers: () => void;
}

/** Uygulama mağazası: hazır uygulamalar. Kurulum komutu konsola yazılır, kullanıcı Enter'a basar. */
export function StoreScreen({ profiles, cards, prepare, onApps, onServers }: Props) {
  const t = useT();
  const lang = useLanguage();
  const [apps, setApps] = useState<CatalogApp[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [text, setText] = useState("");
  const [category, setCategory] = useState("");
  const [open, setOpen] = useState<CatalogApp | null>(null);
  const search = useRef<HTMLInputElement>(null);
  useEffect(() => {
    let alive = true;
    bridge.catalog().then((list) => { if (alive) setApps(list); }, (err: unknown) => { if (alive) setError(errorText(err)); });
    search.current?.focus();
    return () => { alive = false; };
  }, []);
  const groups = useMemo(() => categoryCounts(apps ?? []), [apps]);
  const found = useMemo(() => searchCatalog(apps ?? [], text, category), [apps, text, category]);
  return (
    <div className="screen store" data-testid="screen-store">
      <PageHead icon="layers" parents={[{ label: t("nav.apps"), onOpen: onApps, testId: "store-back" }]} title={t("store.title")} note={apps ? t("store.count", { count: apps.length }) : undefined} summary />
      <div className="store-bar">
        <label className="store-search"><LineIcon name="search" size={16} />
          <input ref={search} type="search" className="field" value={text} placeholder={t("store.search")} aria-label={t("store.search")} onChange={(e) => setText(e.target.value)} data-testid="store-search" />
        </label>
      </div>
      <div className="store-split">
        <nav className="store-groups" aria-label={t("store.categories")}>
          {[{ name: "", count: apps?.length ?? 0 }, ...groups].map(({ name, count }) => (
            <button type="button" key={name} aria-pressed={category === name} onClick={() => setCategory(name)} data-testid={`store-category-${name || "all"}`}>
              <span>{t(`store.category.${name || "all"}`)}</span><span className="meta">{count}</span>
            </button>
          ))}
        </nav>
        {error ? <p className="fleet-note" role="alert">{error}</p> : found.length === 0 ? (
          <p className="meta" role="status" data-testid="store-empty">{t(apps ? "store.none" : "resource.loading")}</p>
        ) : (
          <div className="store-grid" data-testid="store-grid">
            {found.map((app) => (
              <button type="button" className="store-app" key={app.id} onClick={() => setOpen(app)} data-testid="store-app" data-app={app.id}>
                <StoreLogo app={app} />
                <span className="store-name"><strong>{app.name}</strong><span className="meta">{t(`store.category.${app.category}`)}</span></span>
                <span className="store-about">{app.about[lang]}</span>
                <span className="store-facts meta">{sizeText(app.memory_mb)}{app.needs.map((need) => <span key={need}>{t(`store.need.${need}`)}</span>)}</span>
              </button>
            ))}
          </div>
        )}
      </div>
      {open ? <StoreDialog app={open} profiles={profiles} cards={cards} prepare={prepare} onServers={onServers} onClose={() => setOpen(null)} /> : null}
    </div>
  );
}
