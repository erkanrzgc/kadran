import type { ReactNode } from "react";
import { createPortal } from "react-dom";

import { useServerFrame } from "../hooks/useServerFrame.ts";

/** Sunucu sayfasındaki bir ekranın düğmeleri: üst şeridin sağında durur. */
export function HeadActions({ children }: { children: ReactNode }) {
  const { actions } = useServerFrame();
  return actions ? createPortal(children, actions) : null;
}
