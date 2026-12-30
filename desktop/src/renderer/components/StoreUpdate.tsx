import { useEffect, useState } from "react";

import { bridge } from "../bridge.ts";
import { useT } from "../i18n/I18nProvider.tsx";
import { storeUpdate, type CatalogApp } from "../lib/catalog.ts";
import type { AppSpec } from "../lib/types.ts";
import { LineIcon } from "./LineIcon.tsx";

/** Mağazadan kurulan uygulamanın canlı tarifi bu sürümünkinden farklıysa güvenli yükseltmeyi önerir (K-197). */
export function StoreUpdate({ spec, live, prepare }: { spec: AppSpec; live: string | undefined; prepare: (line: string) => void }) {
  const t = useT();
  const [catalog, setCatalog] = useState<CatalogApp[]>([]);
  useEffect(() => {
    let alive = true;
    // Katalog okunamazsa öneri çıkmaz; hatayı mağaza sayfası gösterir.
    bridge.catalog().then((list) => { if (alive) setCatalog(list); }, () => undefined);
    return () => { alive = false; };
  }, []);
  if (!storeUpdate(catalog, spec, live)) return null;
  return (
    <div className="store-update" role="status" data-testid="store-update">
      <div><strong>{t("store.update")}</strong><span className="meta">{t("store.update_help")}</span></div>
      <button type="button" className="btn btn-primary" onClick={() => prepare(`app upgrade ${spec.app_id}`)} data-testid="store-upgrade"><LineIcon name="deploy" />{t("store.update_action")}</button>
    </div>
  );
}
