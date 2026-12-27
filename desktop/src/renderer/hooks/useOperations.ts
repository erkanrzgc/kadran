import { useEffect, useRef, useState } from "react";

import type { Notice, Operations } from "../lib/operations.ts";

/** Süren işlemler ve sonuçları. Biten işlem listeyi yeniler, odağı Refresh'e taşır. */
export function useOperations(operations: Operations, reload: () => Promise<void>) {
  const refresh = useRef<HTMLButtonElement>(null);
  const [busy, setBusy] = useState(() => new Set(operations.pending));
  const [notices, setNotices] = useState<Notice[]>([]);
  useEffect(() => {
    function update(notice?: Notice) {
      setBusy(new Set(operations.pending));
      if (!notice) return;
      setNotices([notice]);
      if (document.activeElement?.closest(".vc-grid")) refresh.current?.focus();
      void reload();
    }
    operations.listeners.add(update);
    setBusy(new Set(operations.pending));
    const unread = operations.takeUnread();
    if (unread.length > 0) setNotices(unread);
    return () => { operations.listeners.delete(update); };
  }, [operations, reload]);
  return { refresh, busy, notices, clearNotices: () => setNotices([]) };
}
