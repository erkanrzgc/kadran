import { useT } from "../i18n/I18nProvider.tsx";
import type { Notice } from "../lib/operations.ts";

/** Biten işlemlerin sonuçları: hangi hedef, ne oldu. */
export function Notices({ notices, id }: { notices: readonly Notice[]; id: string }) {
  const t = useT();
  return <div role="status" className="fleet-note" data-testid={id}>
    {notices.map((notice, i) => <span key={i}>{notice.label} · {t(notice.result)}</span>)}
  </div>;
}
