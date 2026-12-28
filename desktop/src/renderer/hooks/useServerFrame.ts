import { createContext, useContext, useEffect } from "react";

import type { Crumb } from "../components/PageHead.tsx";

/** Sunucu sayfasının içinden açılan alt sayfa (bir uygulama); sunucunun başlığı ile sekmelerinin yerini alır. */
export interface ServerDetail {
  title: string;
  /** Alt sayfanın bir üstü: listeye dönüş. */
  parent: Crumb;
}

interface ServerFrame {
  /** Üst şeridin sağı: ekranlar düğmelerini buraya çizer. İlk çizimde henüz yok. */
  actions: HTMLElement | null;
  setDetail: (detail: ServerDetail | null) => void;
}

export const ServerFrameContext = createContext<ServerFrame>({ actions: null, setDetail: () => {} });

export const useServerFrame = () => useContext(ServerFrameContext);

/** Açık kaldığı sürece sunucunun başlığı yerine bu alt sayfanın yolu durur. */
export function useServerDetail({ title, parent }: ServerDetail): void {
  const { setDetail } = useServerFrame();
  const { label, onOpen, testId, disabled } = parent;
  useEffect(() => {
    setDetail({ title, parent: { label, onOpen, testId, disabled } });
  }, [setDetail, title, label, onOpen, testId, disabled]);
  useEffect(() => () => setDetail(null), [setDetail]);
}
